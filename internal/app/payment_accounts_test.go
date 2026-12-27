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

// accountPay is the provider of one account: it remembers the secrets it was opened with.
type accountPay struct {
	*memory.PaymentProvider
	key, webhook string
}

// sitesFixture is an instance with two portfolios, “first” (the oldest) and “second”.
type sitesFixture struct {
	pay      app.SitePayments
	accounts *memory.PaymentAccountRepository
	box      *memory.SecretBox
	clock    *memory.Clock
	server   *memory.PaymentProvider
}

func newSites(t *testing.T) sitesFixture {
	t.Helper()
	at := time.Date(2026, 12, 25, 12, 0, 0, 0, time.UTC)
	portfolios := &memory.PortfolioRepository{}
	for i, id := range []domain.PortfolioID{"first", "second"} {
		p, err := domain.NewPortfolio(id, string(id), "P", nil, at.Add(time.Duration(i)*time.Hour))
		if err != nil {
			t.Fatal(err)
		}
		if err := portfolios.Create(context.Background(), p); err != nil {
			t.Fatal(err)
		}
	}
	f := sitesFixture{accounts: &memory.PaymentAccountRepository{Portfolios: portfolios}, box: &memory.SecretBox{},
		clock: memory.NewClock(at), server: &memory.PaymentProvider{}}
	f.pay = app.SitePayments{Accounts: f.accounts, Portfolios: portfolios, Box: f.box, Clock: f.clock, Server: f.server,
		Open: func(_, key, webhook string) (app.PaymentProvider, error) {
			return accountPay{&memory.PaymentProvider{}, key, webhook}, nil
		}}
	return f
}

func (f sitesFixture) activate(t *testing.T, pid domain.PortfolioID, id domain.PaymentAccountID) app.PaymentAccount {
	t.Helper()
	a := app.PaymentAccount{ID: id, PortfolioID: pid, Provider: "memory", CreatedAt: f.clock.Now()}
	a.SecretKey, _ = f.box.Seal("key-"+string(id), app.PaymentKeyContext(a))
	a.WebhookSecret, _ = f.box.Seal("hook-"+string(id), app.PaymentWebhookContext(a))
	if err := f.accounts.Activate(context.Background(), a); err != nil {
		t.Fatal(err)
	}
	return a
}

func TestSitePayments(t *testing.T) {
	ctx := context.Background()
	f := newSites(t)

	// The account of the server collects for the first portfolio only.
	if p, err := f.pay.For(ctx, "first"); err != nil || p != app.PaymentProvider(f.server) {
		t.Errorf("first portfolio: %v, %v", p, err)
	}
	if _, err := f.pay.For(ctx, "second"); !errors.Is(err, app.ErrSalesClosed) {
		t.Errorf("second portfolio without an account: %v", err)
	}
	for pid, want := range map[domain.PortfolioID]bool{"first": true, "second": false} {
		if ok, err := f.pay.Available(ctx, pid); err != nil || ok != want {
			t.Errorf("sales of %s: %v, %v", pid, ok, err)
		}
	}

	f.activate(t, "first", "a1")
	f.activate(t, "second", "b1")
	for pid, key := range map[domain.PortfolioID]string{"first": "key-a1", "second": "key-b1"} {
		if p, err := f.pay.For(ctx, pid); err != nil || p.(accountPay).key != key {
			t.Errorf("account of %s: %+v, %v", pid, p, err)
		}
	}
	// The address of the server keeps working for the payments already open.
	if p, err := f.pay.ForEndpoint(ctx, app.PaymentEndpoint{}); err != nil || p != app.PaymentProvider(f.server) {
		t.Errorf("address of the server: %v, %v", p, err)
	}
	if _, err := f.pay.ForEndpoint(ctx, app.PaymentEndpoint{Portfolio: "first", Account: "b1"}); !errors.Is(err, app.ErrNoPaymentAccount) {
		t.Errorf("account at the address of another portfolio: %v", err)
	}
}

func TestSitePaymentsRetiredAccount(t *testing.T) {
	ctx := context.Background()
	f := newSites(t)
	f.activate(t, "second", "b1")
	f.clock.Advance(time.Hour)
	f.activate(t, "second", "b2")
	old := app.PaymentEndpoint{Portfolio: "second", Account: "b1"}
	p, err := f.pay.ForEndpoint(ctx, old)
	if err != nil || p.(accountPay).webhook != "hook-b1" || p.(accountPay).key != "" {
		t.Errorf("replaced account: %+v, %v", p, err)
	}
	f.clock.Advance(app.RetiredAccountGrace + time.Minute)
	if _, err := f.pay.ForEndpoint(ctx, old); !errors.Is(err, app.ErrNoPaymentAccount) {
		t.Errorf("account replaced long ago: %v", err)
	}
}

// An unreadable key must never send the money to the account of the server.
func TestSitePaymentsUnreadableKey(t *testing.T) {
	ctx := context.Background()
	f := newSites(t)
	f.activate(t, "first", "a1")
	f.box.Off = true
	if p, err := f.pay.For(ctx, "first"); !errors.Is(err, app.ErrPaymentUnavailable) || p != nil {
		t.Errorf("without the encryption key: %v, %v", p, err)
	}
}

// The owner of an account signs notifications as they like: they only create orders at home (F-51).
func TestRecordPaymentStaysInItsPortfolio(t *testing.T) {
	ctx := context.Background()
	f := newPaymentFixture(t)
	payload, sig := f.pay.Notify("paid", f.open(t, 1), "C", "c@example.com", camille)
	res, err := f.record.Execute(ctx, app.PaymentEndpoint{Portfolio: "another", Account: "x"}, payload, sig)
	if err != nil || res.Created || res.Order.ID != "" {
		t.Errorf("payment of another portfolio: %+v, %v", res, err)
	}
	if list, _ := f.mem.Orders.List(ctx, f.pid); len(list) != 0 {
		t.Errorf("%d orders created in the other portfolio", len(list))
	}
	if res, err = f.record.Execute(ctx, app.PaymentEndpoint{Portfolio: f.pid, Account: "x"}, payload, sig); err != nil || !res.Created {
		t.Errorf("payment of the portfolio: %+v, %v", res, err)
	}
}
