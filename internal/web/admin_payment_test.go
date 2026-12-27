package web

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/almageste/graphorama/internal/app"
	"github.com/almageste/graphorama/internal/app/memory"
)

// The “Payment” page (F-47): password asked, key never shown, sites apart.
func TestAdminPayment(t *testing.T) {
	connector, box := &memory.PaymentConnector{}, &memory.SecretBox{}
	var accounts *memory.PaymentAccountRepository
	f := newAdminFixture(t, func(o *Options) {
		portfolios := o.Portfolios.Portfolios
		accounts = &memory.PaymentAccountRepository{Portfolios: portfolios}
		o.Admin.Payment = &AdminPayment{
			Confirm: app.ConfirmPassword{Hasher: o.Admin.Login.Hasher, Throttle: memory.NewLoginThrottle(), Clock: o.Admin.Login.Clock},
			Manage: app.ManagePaymentAccount{Connector: connector, IDs: &memory.IDGenerator{}, WebhookBase: "http://alpha.test/webhooks/pay",
				Payments: app.SitePayments{Accounts: accounts, Portfolios: portfolios, Box: box, Clock: o.Admin.Login.Clock,
					Open: func(string, string, string) (app.PaymentProvider, error) { return &memory.PaymentProvider{}, nil }}}}
	})
	b := f.browser(t, "alpha.test")
	if rec := f.browser(t, "alpha.test").do("GET", "/admin/payment", nil); rec.Code != http.StatusSeeOther {
		t.Errorf("without signing in: %d", rec.Code)
	}
	csrf := b.signIn()
	page := func() string { return b.do("GET", "/admin/payment", nil).Body.String() }
	if got := page(); !strings.Contains(got, "Aucun compte") || !strings.Contains(got, `aria-current="page"`) {
		t.Errorf("page without an account:\n%s", got)
	}
	send := func(path, key, password string) (int, string) {
		rec := b.do("POST", path, url.Values{"csrf": {csrf}, "key": {key}, "password": {password}})
		return rec.Code, rec.Body.String() + rec.Header().Get("Location")
	}
	for name, c := range map[string]struct {
		key, password string
		code          int
		text          string
	}{
		"wrong password": {"test-a-1", "wrong", 422, "Mot de passe actuel incorrect"},
		"not a key":      {"hello", f.admin.Password, 422, "accepte pas cette clé"},
		"missing right":  {"test-a-limited", f.admin.Password, 422, "manque une autorisation"},
		"live on http":   {"live-a-1", f.admin.Password, 422, "servi en https"},
	} {
		code, body := send("/admin/payment", c.key, c.password)
		if code != c.code || !strings.Contains(body, c.text) || strings.Contains(body, c.key+`"`) {
			t.Errorf("%s: %d\n%s", name, code, body)
		}
	}
	connector.Down = true
	if code, body := send("/admin/payment", "test-a-1", f.admin.Password); code != http.StatusBadGateway || !strings.Contains(body, "Rien n") {
		t.Errorf("outage: %d\n%s", code, body)
	}
	connector.Down = false
	if connector.Hooks() != 0 {
		t.Errorf("%d webhooks after refusals", connector.Hooks())
	}

	const key = "test-a-secret-9876"
	if code, to := send("/admin/payment", key, f.admin.Password); code != http.StatusSeeOther || !strings.HasSuffix(to, "/admin/payment?ok=connected") {
		t.Fatalf("connection: %d %s", code, to)
	}
	if got := page(); !strings.Contains(got, "clé finissant par 9876") || !strings.Contains(got, "mode test") || strings.Contains(got, key) {
		t.Errorf("page with an account:\n%s", got)
	}
	if _, err := accounts.Active(context.Background(), "p-beta"); err == nil {
		t.Error("the account also serves the other site")
	}
	if code, _ := send("/admin/payment/disconnect", "", "wrong"); code != 422 {
		t.Errorf("disconnection with a wrong password: %d", code)
	}
	for range 2 { // the second time, from another tab
		if code, to := send("/admin/payment/disconnect", "", f.admin.Password); code != http.StatusSeeOther || !strings.HasSuffix(to, "ok=disconnected") {
			t.Errorf("disconnection: %d %s", code, to)
		}
	}
	if _, err := accounts.Active(context.Background(), f.alpha.ID); err == nil {
		t.Error("account still in use")
	}
	box.Off = true
	if got := page(); !strings.Contains(got, "SECRETS_KEY") || strings.Contains(got, `name="key"`) {
		t.Errorf("page without SECRETS_KEY:\n%s", got)
	}
}
