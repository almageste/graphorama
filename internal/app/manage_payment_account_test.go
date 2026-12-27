package app_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/almageste/graphorama/internal/app"
	"github.com/almageste/graphorama/internal/app/memory"
	"github.com/almageste/graphorama/internal/domain"
)

// failingAccounts refuses to save.
type failingAccounts struct{ app.PaymentAccountRepository }

func (failingAccounts) Activate(context.Context, app.PaymentAccount) error {
	return errors.New("database down")
}

func TestManagePaymentAccount(t *testing.T) {
	ctx := context.Background()
	clock := memory.NewClock(time.Date(2026, 12, 25, 21, 0, 0, 0, time.UTC))
	portfolios := &memory.PortfolioRepository{}
	for i, slug := range []string{"alpha", "beta"} {
		p, err := domain.NewPortfolio(domain.PortfolioID(slug), slug, slug, []string{slug + ".test"}, clock.Now().Add(time.Duration(i)*time.Second))
		if err != nil {
			t.Fatal(err)
		}
		if err := portfolios.Create(ctx, p); err != nil {
			t.Fatal(err)
		}
	}
	accounts := &memory.PaymentAccountRepository{Portfolios: portfolios}
	connector := &memory.PaymentConnector{}
	box := &memory.SecretBox{}
	var opened []string
	uc := app.ManagePaymentAccount{Connector: connector, IDs: &memory.IDGenerator{}, WebhookBase: "https://photos.test/webhooks/pay",
		Payments: app.SitePayments{Accounts: accounts, Portfolios: portfolios, Box: box, Clock: clock,
			Open: func(_, key, _ string) (app.PaymentProvider, error) {
				opened = append(opened, key)
				return &memory.PaymentProvider{}, nil
			}}}

	connect := func(pid domain.PortfolioID, key string) app.PaymentAccount {
		t.Helper()
		if err := uc.Connect(ctx, pid, key); err != nil {
			t.Fatalf("%s: %v", key, err)
		}
		st, err := uc.State(ctx, pid)
		if err != nil || st.Account == nil || st.Unreadable || st.Server || !st.CanStore {
			t.Fatalf("state after %s: %+v, %v", key, st, err)
		}
		if opened[len(opened)-1] != key {
			t.Fatalf("key in use: %q, want %q", opened[len(opened)-1], key)
		}
		return *st.Account
	}
	first := connect("alpha", "test-a-0001")
	if !first.TestMode || first.KeyHint != "0001" || !app.IsSealed(first.SecretKey) || !app.IsSealed(first.WebhookSecret) {
		t.Errorf("first account: %+v", first)
	}
	// Same account, new key: the webhook stays.
	if renewed := connect("alpha", "test-a-0002"); renewed.ID != first.ID || renewed.KeyHint != "0002" || connector.Hooks() != 1 {
		t.Errorf("renewed key: %+v, %d webhooks", renewed, connector.Hooks())
	}
	// Another account: the previous one is retired and its webhook stays for the open payments.
	second := connect("alpha", "live-b-0003")
	if second.ID == first.ID || second.TestMode || connector.Hooks() != 2 {
		t.Errorf("other account: %+v, %d webhooks", second, connector.Hooks())
	}
	if old, err := accounts.Find(ctx, "alpha", first.ID); err != nil || old.RetiredAt == nil || old.SecretKey != "" {
		t.Errorf("previous account: %+v, %v", old, err)
	}
	if st, err := uc.State(ctx, "beta"); err != nil || st.Account != nil {
		t.Errorf("the account of a portfolio shows in another one: %+v, %v", st, err)
	}

	// Refusals: the account in use does not change.
	for key, want := range map[string]error{"nonsense": app.ErrPaymentKey, "live-unknown-1": app.ErrPaymentKey, "live-c-limited": app.ErrPaymentKeyRights} {
		if err := uc.Connect(ctx, "alpha", key); !errors.Is(err, want) {
			t.Errorf("%s: %v", key, err)
		}
	}
	http := uc
	http.WebhookBase = "http://photos.test/webhooks/pay"
	if err := http.Connect(ctx, "alpha", "live-c-1"); !errors.Is(err, app.ErrLiveKeyNeedsHTTPS) {
		t.Errorf("live key over http: %v", err)
	}
	noKey := uc
	noKey.Payments.Box = &memory.SecretBox{Off: true}
	if err := noKey.Connect(ctx, "alpha", "test-c-1"); !errors.Is(err, app.ErrNoSecretsKey) {
		t.Errorf("without SECRETS_KEY: %v", err)
	}
	if st, err := noKey.State(ctx, "alpha"); err != nil || !st.Unreadable || st.CanStore {
		t.Errorf("state without SECRETS_KEY: %+v, %v", st, err)
	}
	// An account that cannot be saved leaves no webhook behind.
	broken := uc
	broken.Payments.Accounts = failingAccounts{accounts}
	if err := broken.Connect(ctx, "beta", "test-c-1"); err == nil || connector.Hooks() != 2 {
		t.Errorf("failed save: %v, %d webhooks", err, connector.Hooks())
	}
	if st, err := uc.State(ctx, "alpha"); err != nil || st.Account.ID != second.ID {
		t.Errorf("after the refusals: %+v, %v", st, err)
	}

	if err := uc.Withdraw(ctx, "alpha"); err != nil {
		t.Fatal(err)
	}
	if err := uc.Withdraw(ctx, "alpha"); !errors.Is(err, app.ErrNoPaymentAccount) {
		t.Errorf("second withdrawal: %v", err)
	}
	if st, err := uc.State(ctx, "alpha"); err != nil || st.Account != nil || st.Server {
		t.Errorf("after the withdrawal: %+v, %v", st, err)
	}
	// The account of the server takes over for the first portfolio only.
	uc.Payments.Server = &memory.PaymentProvider{}
	for pid, want := range map[domain.PortfolioID]bool{"alpha": true, "beta": false} {
		if st, err := uc.State(ctx, pid); err != nil || st.Server != want {
			t.Errorf("account of the server for %s: %+v, %v", pid, st, err)
		}
	}
}
