package contracttest

import (
	"context"
	"errors"
	"reflect"
	"sync"
	"testing"
	"time"

	"github.com/almageste/graphorama/internal/app"
	"github.com/almageste/graphorama/internal/domain"
)

// PaymentAccounts checks the contract of app.PaymentAccountRepository (F-47).
func PaymentAccounts(t *testing.T, newRepos func(t *testing.T) (app.PortfolioRepository, app.PaymentAccountRepository)) {
	ctx := context.Background()
	at := time.Date(2026, 12, 25, 12, 0, 0, 0, time.UTC)
	const (
		a = domain.PortfolioID("10000000-0000-4000-8000-0000000000a1")
		b = domain.PortfolioID("10000000-0000-4000-8000-0000000000a2")
	)
	portfolios, repo := newRepos(t)
	for pid, slug := range map[domain.PortfolioID]string{a: "pay-a", b: "pay-b"} {
		p, _ := domain.NewPortfolio(pid, slug, "P", nil, at)
		if err := portfolios.Create(ctx, p); err != nil {
			t.Fatal(err)
		}
	}
	account := func(pid domain.PortfolioID, id string, created time.Time) app.PaymentAccount {
		return app.PaymentAccount{ID: domain.PaymentAccountID("70000000-0000-4000-8000-0000000000" + id), PortfolioID: pid, Provider: "stripe",
			SecretKey: "v1:key-" + id, WebhookSecret: "v1:hook-" + id, EndpointRef: "we_" + id, KeyHint: "x" + id, TestMode: true, CreatedAt: created}
	}
	none := func(what string, err error) {
		t.Helper()
		if !errors.Is(err, app.ErrNoPaymentAccount) {
			t.Errorf("%s: %v", what, err)
		}
	}
	_, err := repo.Active(ctx, a)
	none("portfolio without an account", err)
	none("nothing to retire", repo.Retire(ctx, a, at))

	first, other := account(a, "01", at), account(b, "02", at)
	for _, x := range []app.PaymentAccount{first, other} {
		if err := repo.Activate(ctx, x); err != nil {
			t.Fatal(err)
		}
	}
	for _, x := range []app.PaymentAccount{first, other} {
		if got, err := repo.Active(ctx, x.PortfolioID); err != nil || !reflect.DeepEqual(got, x) {
			t.Errorf("account in use: %+v, %v\nwant %+v", got, err, x)
		}
	}
	_, err = repo.Find(ctx, b, first.ID)
	none("account of another portfolio (F-51)", err)
	_, err = repo.Find(ctx, a, "not-a-uuid")
	none("invalid account identifier", err)
	_, err = repo.Find(ctx, "not-a-uuid", first.ID)
	none("invalid portfolio identifier", err)

	// Replacement: the old account stays readable to check its last notifications, without its key.
	later := at.Add(time.Hour)
	second := account(a, "03", later)
	if err := repo.Activate(ctx, second); err != nil {
		t.Fatal(err)
	}
	if got, err := repo.Active(ctx, a); err != nil || got.ID != second.ID {
		t.Errorf("after the replacement: %+v, %v", got, err)
	}
	if got, err := repo.Find(ctx, a, first.ID); err != nil || got.RetiredAt == nil || !got.RetiredAt.Equal(later) || got.SecretKey != "" || got.WebhookSecret != first.WebhookSecret {
		t.Errorf("replaced account: %+v, %v", got, err)
	}
	none("key of a retired account", repo.ReplaceKey(ctx, a, first.ID, "v1:new", "new"))
	none("key of an account of another portfolio", repo.ReplaceKey(ctx, b, second.ID, "v1:new", "new"))
	if err := repo.ReplaceKey(ctx, a, second.ID, "v1:new", "new"); err != nil {
		t.Fatal(err)
	}
	if got, err := repo.Active(ctx, a); err != nil || got.SecretKey != "v1:new" || got.KeyHint != "new" || got.WebhookSecret != second.WebhookSecret {
		t.Errorf("after the renewal of the key: %+v, %v", got, err)
	}
	if err := repo.Retire(ctx, a, later); err != nil {
		t.Fatal(err)
	}
	_, err = repo.Active(ctx, a)
	none("after the withdrawal", err)
	if got, err := repo.Active(ctx, b); err != nil || got.ID != other.ID {
		t.Errorf("the other portfolio lost its account: %+v, %v", got, err)
	}
	if err := repo.Activate(ctx, account("10000000-0000-4000-8000-0000000000a9", "04", at)); !errors.Is(err, app.ErrPortfolioNotFound) {
		t.Errorf("unknown portfolio: %v", err)
	}

	// Two saves at once leave a single account in use.
	var wg sync.WaitGroup
	for _, id := range []string{"11", "12", "13", "14", "15", "16"} {
		wg.Go(func() {
			if err := repo.Activate(ctx, account(a, id, later)); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	active := 0
	for _, id := range []string{"11", "12", "13", "14", "15", "16"} {
		if got, err := repo.Find(ctx, a, account(a, id, later).ID); err != nil {
			t.Error(err)
		} else if got.RetiredAt == nil {
			active++
		}
	}
	if active != 1 {
		t.Errorf("%d accounts in use", active)
	}
}
