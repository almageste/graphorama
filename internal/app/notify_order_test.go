package app_test

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/almageste/graphorama/internal/app"
	"github.com/almageste/graphorama/internal/app/memory"
	"github.com/almageste/graphorama/internal/domain"
)

// fakeTemplates formats the emails without a theme: the templates are tested in web.
type fakeTemplates struct{}

func (fakeTemplates) OrderMail(to domain.OrderRecipient, m app.OrderMail) (string, string, error) {
	return string(to) + " " + m.Order.Reference(), m.OrderURL + " " + m.Items[0].PhotoURL + " " + m.Items[0].Product.Label, nil
}

func (fakeTemplates) SignInMail(m app.SignInMail) (string, string, error) {
	return "sign-in", m.Client, nil
}

func (fakeTemplates) PrintFailedMail(m app.PrintFailedMail) (string, string, error) {
	return "print " + m.Order.Reference(), string(m.Problem) + " " + m.OrderURL, nil
}

type notifyFixture struct {
	paymentFixture
	mailer     *memory.Mailer
	portfolios *memory.PortfolioRepository
	notify     app.NotifyOrder
	order      domain.Order
}

func newNotifyFixture(t *testing.T, notifyEmail string) notifyFixture {
	t.Helper()
	ctx := context.Background()
	f := newPaymentFixture(t)
	portfolios := &memory.PortfolioRepository{}
	p, _ := domain.NewPortfolio(f.pid, "alex", "Alex · Photographies", nil, time.Now())
	p.Settings.NotifyEmail = notifyEmail
	if err := portfolios.Create(ctx, p); err != nil {
		t.Fatal(err)
	}
	users := memory.NewUserRepository()
	for i, email := range []string{"alex@example.com", "dominique@example.com"} {
		u := domain.User{ID: domain.UserID([]string{"u1", "u2"}[i]), Email: email, PasswordHash: "x"}
		_ = users.Create(ctx, u)
		_ = users.AddMembership(ctx, domain.Membership{PortfolioID: f.pid, UserID: u.ID, Role: domain.RolePortfolioAdmin})
	}
	mailer := &memory.Mailer{}
	nf := notifyFixture{paymentFixture: f, mailer: mailer, portfolios: portfolios,
		notify: app.NotifyOrder{Mailer: mailer, Templates: fakeTemplates{}, Portfolios: portfolios, Users: users, Orders: f.mem.Orders,
			Photos: f.mem.Photos, Products: f.mem.Products, Clock: memory.NewClock(time.Date(2026, 12, 21, 9, 31, 0, 0, time.UTC))}}
	payload, sig := f.pay.Notify("paid", f.open(t, 1), "Camille", "Camille@Example.com", camille)
	res, err := f.record.Execute(ctx, app.PaymentEndpoint{}, payload, sig)
	if err != nil {
		t.Fatal(err)
	}
	nf.order = res.Order
	return nf
}

func base(domain.Portfolio) string { return "https://photos.example.com" }

func TestNotifyOrder(t *testing.T) {
	ctx := context.Background()
	f := newNotifyFixture(t, "orders@example.com")
	res, err := f.notify.Execute(ctx, f.pid, f.order.ID, base)
	if err != nil || !res.Sent[domain.RecipientAdmin] || !res.Sent[domain.RecipientCustomer] {
		t.Fatalf("%+v, %v", res, err)
	}
	sent := f.mailer.Sent()
	if len(sent) != 2 {
		t.Fatalf("%d emails", len(sent))
	}
	admin, customer := sent[0], sent[1]
	wantURL := "https://photos.example.com/admin/orders/" + string(f.order.ID)
	if strings.Join(admin.To, ",") != "orders@example.com" || admin.ReplyTo != "camille@example.com" ||
		!strings.HasPrefix(admin.Text, wantURL+" https://photos.example.com/photos/lac Tirage A3") {
		t.Errorf("email to the photographer: %+v", admin)
	}
	if strings.Join(customer.To, ",") != "camille@example.com" || customer.ReplyTo != "orders@example.com" || customer.Subject != "customer 2026-0001" {
		t.Errorf("email to the buyer: %+v", customer)
	}
	// S-01: never a link to the print file in an email.
	for _, e := range sent {
		if strings.Contains(e.Text, "/files/") || strings.Contains(e.Text, "signature") {
			t.Errorf("signed link in the email: %s", e.Text)
		}
	}
	o, _ := f.mem.Orders.FindByID(ctx, f.pid, f.order.ID)
	if o.AdminNotifiedAt == nil || o.CustomerNotifiedAt == nil {
		t.Errorf("sends not recorded: %+v", o)
	}
	// A second run (notification sent again) sends nothing.
	if res, err := f.notify.Execute(ctx, f.pid, f.order.ID, base); err != nil || len(res.Sent) != 0 || len(f.mailer.Sent()) != 2 {
		t.Errorf("second run: %+v, %v, %d emails", res, err, len(f.mailer.Sent()))
	}
	if _, err := f.notify.Execute(ctx, "other", f.order.ID, base); !errors.Is(err, app.ErrOrderNotFound) {
		t.Errorf("other portfolio: %v", err)
	}
}

func TestNotifyOrderFallsBackToMembers(t *testing.T) {
	f := newNotifyFixture(t, "")
	if _, err := f.notify.Execute(context.Background(), f.pid, f.order.ID, base); err != nil {
		t.Fatal(err)
	}
	if to := strings.Join(f.mailer.Sent()[0].To, ","); to != "alex@example.com,dominique@example.com" {
		t.Errorf("recipients: %s", to)
	}
}

func TestNotifyOrderRetriesFailures(t *testing.T) {
	ctx := context.Background()
	f := newNotifyFixture(t, "orders@example.com")
	f.mailer.Down = true
	if _, err := f.notify.Execute(ctx, f.pid, f.order.ID, base); !errors.Is(err, app.ErrMailUnavailable) {
		t.Fatalf("outage: %v", err)
	}
	if o, _ := f.mem.Orders.FindByID(ctx, f.pid, f.order.ID); o.AdminNotifiedAt != nil || o.CustomerNotifiedAt != nil {
		t.Errorf("recorded as sent despite the failure: %+v", o)
	}
	f.mailer.Down = false
	if res, err := f.notify.Execute(ctx, f.pid, f.order.ID, base); err != nil || len(res.Sent) != 2 {
		t.Errorf("catch-up: %+v, %v", res, err)
	}
}

func TestNotifyOrderWithoutDelivery(t *testing.T) {
	// Without an email server (log), nothing is recorded as sent: the admin shows it.
	ctx := context.Background()
	f := newNotifyFixture(t, "orders@example.com")
	f.notify.Mailer = journal{}
	if res, err := f.notify.Execute(ctx, f.pid, f.order.ID, base); err != nil || len(res.Sent) != 0 {
		t.Errorf("%+v, %v", res, err)
	}
	if o, _ := f.mem.Orders.FindByID(ctx, f.pid, f.order.ID); o.AdminNotifiedAt != nil {
		t.Errorf("recorded as sent: %+v", o)
	}
}

type journal struct{}

func (journal) Send(context.Context, app.Email) error { return nil }
func (journal) Delivers() bool                        { return false }

func TestNotifyOrderConcurrentSendsOnce(t *testing.T) {
	// Simultaneous provider retries, double click in the admin: one email of each kind (J4 QA, M1).
	ctx := context.Background()
	f := newNotifyFixture(t, "orders@example.com")
	var wg sync.WaitGroup
	for range 20 {
		wg.Go(func() { _, _ = f.notify.Execute(ctx, f.pid, f.order.ID, base) })
	}
	wg.Wait()
	if n := len(f.mailer.Sent()); n != 2 {
		t.Errorf("%d emails sent, want 2", n)
	}
}

func TestNotifyOrderCustomerReplyTo(t *testing.T) {
	// Without a notification address, the buyer does not receive the sign-in identifier of an
	// account (J4 QA, B2).
	f := newNotifyFixture(t, "")
	if _, err := f.notify.Execute(context.Background(), f.pid, f.order.ID, base); err != nil {
		t.Fatal(err)
	}
	for _, m := range f.mailer.Sent() {
		if m.To[0] == "camille@example.com" && m.ReplyTo != "" {
			t.Errorf("buyer's Reply-To: %q", m.ReplyTo)
		}
	}
}

func TestNotifyOrderRejectsUnicodeAddress(t *testing.T) {
	// A Unicode address is clearly refused, and the failure points to the buyer (B3).
	ctx := context.Background()
	f := newNotifyFixture(t, "orders@example.com")
	payload, sig := f.pay.Notify("paid", f.open(t, 1), "Élodie", "élodie@example.com", camille)
	res, err := f.record.Execute(ctx, app.PaymentEndpoint{}, payload, sig)
	if err != nil {
		t.Fatal(err)
	}
	out, err := f.notify.Execute(ctx, f.pid, res.Order.ID, base)
	if !errors.Is(err, app.ErrInvalidEmail) || !errors.Is(out.Failed[domain.RecipientCustomer], app.ErrInvalidEmail) || !out.Sent[domain.RecipientAdmin] {
		t.Fatalf("%+v, %v", out, err)
	}
	if strings.Contains(err.Error(), "élodie") {
		t.Errorf("address in clear text in the error (log): %v", err)
	}
}

func TestMaskEmail(t *testing.T) {
	for in, want := range map[string]string{"camille@example.com": "c***@example.com", "élodie@example.com": "é***@example.com", "": "***", "@x.fr": "***"} {
		if got := app.MaskEmail(in); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
}
