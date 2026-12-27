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

type paymentFixture struct {
	*galleryFixture
	pay      *memory.PaymentProvider
	checkout app.StartCheckout
	record   app.RecordPayment
	thanks   app.ShowThanks
}

func newPaymentFixture(t *testing.T) paymentFixture {
	t.Helper()
	ctx := context.Background()
	f := newGalleryFixture()
	lac := f.photo(t, "lac", func(p *domain.Photo) { p.Title = "Lac d'hiver" })
	if err := f.mem.Products.Save(ctx, domain.Product{ID: "a3", PortfolioID: f.pid, Kind: domain.ProductPrint, Label: "Tirage A3",
		PriceCents: 6500, Currency: "EUR", Active: true}); err != nil {
		t.Fatal(err)
	}
	if err := f.mem.Photos.SetProducts(ctx, f.pid, lac.ID, []domain.ProductID{"a3"}); err != nil {
		t.Fatal(err)
	}
	pay := &memory.PaymentProvider{}
	clock := memory.NewClock(time.Date(2026, 12, 21, 9, 30, 0, 0, time.UTC))
	return paymentFixture{
		galleryFixture: f, pay: pay,
		checkout: app.StartCheckout{Photos: f.mem.Photos, Payments: memory.Payments{Provider: pay}},
		record: app.RecordPayment{Payments: memory.Payments{Provider: pay}, Orders: f.mem.Orders, Photos: f.mem.Photos, Products: f.mem.Products,
			IDs: &memory.IDGenerator{}, Clock: clock},
		thanks: app.ShowThanks{Orders: f.mem.Orders, Photos: f.mem.Photos, Products: f.mem.Products, Provider: "memory"},
	}
}

func (f paymentFixture) open(t *testing.T, qty int) string {
	t.Helper()
	s, err := f.checkout.Execute(context.Background(), f.pid, app.CheckoutInput{Lines: []app.CartLine{{PhotoSlug: "lac", Product: "a3", Quantity: qty}}, BaseURL: "https://g.fr"})
	if err != nil {
		t.Fatal(err)
	}
	return s.Ref
}

var camille = domain.Address{Name: "Camille Rivière", Line1: "12 rue des Lilas", PostalCode: "35000", City: "Rennes", Country: "FR"}

func TestRecordPayment(t *testing.T) {
	ctx := context.Background()
	f := newPaymentFixture(t)
	ref := f.open(t, 2)

	if _, err := f.thanks.Execute(ctx, f.pid, ref); !errors.Is(err, app.ErrOrderNotFound) {
		t.Errorf("thanks before the webhook: %v", err)
	}
	payload, sig := f.pay.Notify("paid", ref, "Camille Rivière", "camille@example.com", camille)
	res, err := f.record.Execute(ctx, app.PaymentEndpoint{}, payload, sig)
	if err != nil || !res.Created {
		t.Fatalf("%+v, %v", res, err)
	}
	o := res.Order
	if o.Number != 1 || o.Status != domain.OrderPaid || o.Pieces() != 2 || o.AmountCents != 13000 || o.Currency != "EUR" ||
		o.PaymentProvider != "memory" || o.PaymentRef != ref || o.CustomerEmail != "camille@example.com" || o.Shipping != camille ||
		len(o.Items) != 1 || o.Items[0] != (domain.OrderItem{PhotoID: "p01", ProductID: "a3", Quantity: 2, UnitAmountCents: 6500, PhotoTitle: "Lac d'hiver", ProductLabel: "Tirage A3"}) || !o.CreatedAt.Equal(time.Date(2026, 12, 21, 9, 30, 0, 0, time.UTC)) {
		t.Errorf("order: %+v", o)
	}

	// S-06: the same notification, received again, creates nothing.
	again, err := f.record.Execute(ctx, app.PaymentEndpoint{}, payload, sig)
	if err != nil || again.Created || again.Order.ID != o.ID {
		t.Errorf("second reception: %+v, %v", again, err)
	}
	if list, _ := f.mem.Orders.List(ctx, f.pid); len(list) != 1 {
		t.Errorf("%d commandes", len(list))
	}

	v, err := f.thanks.Execute(ctx, f.pid, ref)
	if err != nil || v.Order.ID != o.ID || len(v.Items) != 1 || v.Items[0].Photo.Title != "Lac d'hiver" || v.Items[0].Product.Label != "Tirage A3" {
		t.Errorf("thanks: %+v, %v", v, err)
	}
	if _, err := f.thanks.Execute(ctx, "other", ref); !errors.Is(err, app.ErrOrderNotFound) {
		t.Errorf("thanks from another portfolio: %v", err)
	}
}

func TestRecordPaymentConcurrentDeliveries(t *testing.T) {
	f := newPaymentFixture(t)
	payload, sig := f.pay.Notify("paid", f.open(t, 1), "C", "c@example.com", camille)
	var wg sync.WaitGroup
	var mu sync.Mutex
	created := 0
	for range 8 {
		wg.Go(func() {
			res, err := f.record.Execute(context.Background(), app.PaymentEndpoint{}, payload, sig)
			if err != nil {
				t.Error(err)
			}
			mu.Lock()
			defer mu.Unlock()
			if res.Created {
				created++
			}
		})
	}
	wg.Wait()
	if list, _ := f.mem.Orders.List(context.Background(), f.pid); created != 1 || len(list) != 1 {
		t.Errorf("%d creations, %d orders", created, len(list))
	}
}

func TestRecordPaymentRefusals(t *testing.T) {
	ctx := context.Background()
	f := newPaymentFixture(t)
	ref := f.open(t, 1)
	payload, sig := f.pay.Notify("paid", ref, "C", "c@example.com", camille)
	if _, err := f.record.Execute(ctx, app.PaymentEndpoint{}, payload, "00"+sig[2:]); !errors.Is(err, app.ErrInvalidWebhook) {
		t.Errorf("wrong signature: %v", err)
	}
	pending, psig := f.pay.Notify("pending", ref, "C", "c@example.com", camille)
	if res, err := f.record.Execute(ctx, app.PaymentEndpoint{}, pending, psig); err != nil || res.Order.ID != "" {
		t.Errorf("pending payment: %+v, %v", res, err)
	}
	// Photo hidden after the purchase: the order is honored.
	p, _ := f.mem.Photos.FindBySlug(ctx, f.pid, "lac")
	p.Status = domain.PhotoHidden
	_ = f.mem.Photos.Save(ctx, p)
	if res, err := f.record.Execute(ctx, app.PaymentEndpoint{}, payload, sig); err != nil || !res.Created {
		t.Errorf("hidden photo: %+v, %v", res, err)
	}
	// Photo deleted before the notification: error, the provider will retry and the admin will see
	// it.
	ref2 := f.open2(t)
	_ = f.mem.Photos.Delete(ctx, f.pid, "p02")
	payload2, sig2 := f.pay.Notify("paid", ref2, "C", "c@example.com", camille)
	if _, err := f.record.Execute(ctx, app.PaymentEndpoint{}, payload2, sig2); !errors.Is(err, app.ErrPaymentTarget) {
		t.Errorf("deleted photo: %v", err)
	}
}

// open2 opens a payment for a second photo.
func (f paymentFixture) open2(t *testing.T) string {
	t.Helper()
	ctx := context.Background()
	ph := f.photo(t, "dune")
	_ = f.mem.Photos.SetProducts(ctx, f.pid, ph.ID, []domain.ProductID{"a3"})
	s, err := f.checkout.Execute(ctx, f.pid, app.CheckoutInput{Lines: []app.CartLine{{PhotoSlug: "dune", Product: "a3", Quantity: 1}}, BaseURL: "https://g.fr"})
	if err != nil {
		t.Fatal(err)
	}
	return s.Ref
}

func TestRecordPaymentCart(t *testing.T) {
	// Cart (Q-03): one payment, one order, one item per line, at the price of the payment.
	ctx := context.Background()
	f := newPaymentFixture(t)
	dune := f.photo(t, "dune", func(p *domain.Photo) { p.Title = "Dune" })
	_ = f.mem.Photos.SetProducts(ctx, f.pid, dune.ID, []domain.ProductID{"a3"})
	s, err := f.checkout.Execute(ctx, f.pid, app.CheckoutInput{Lines: []app.CartLine{
		{PhotoSlug: "lac", Product: "a3", Quantity: 2}, {PhotoSlug: "dune", Product: "a3", Quantity: 1}}, BaseURL: "https://g.fr", FromCart: true})
	if err != nil {
		t.Fatal(err)
	}
	payload, sig := f.pay.Notify("paid", s.Ref, "C", "c@example.com", camille)
	res, err := f.record.Execute(ctx, app.PaymentEndpoint{}, payload, sig)
	if err != nil || !res.Created {
		t.Fatalf("%+v, %v", res, err)
	}
	o := res.Order
	want := []domain.OrderItem{
		{PhotoID: "p01", ProductID: "a3", Quantity: 2, UnitAmountCents: 6500, PhotoTitle: "Lac d'hiver", ProductLabel: "Tirage A3"},
		{PhotoID: dune.ID, ProductID: "a3", Quantity: 1, UnitAmountCents: 6500, PhotoTitle: "Dune", ProductLabel: "Tirage A3"},
	}
	if o.AmountCents != 19500 || len(o.Items) != 2 || o.Items[0] != want[0] || o.Items[1] != want[1] {
		t.Errorf("order: %+v", o)
	}
}

func TestRecordPaymentClipsCustomerText(t *testing.T) {
	// Texts entered at the provider: bounded before the admin and the email (J4 QA, B5).
	f := newPaymentFixture(t)
	long := strings.Repeat("a", 100000)
	payload, sig := f.pay.Notify("paid", f.open(t, 1), long, "camille@example.com", domain.Address{Name: long, Line1: long, City: "Rennes"})
	res, err := f.record.Execute(context.Background(), app.PaymentEndpoint{}, payload, sig)
	if err != nil {
		t.Fatal(err)
	}
	o := res.Order
	for _, s := range []string{o.CustomerName, o.Shipping.Name, o.Shipping.Line1} {
		if n := len([]rune(s)); n != app.MaxCustomerField {
			t.Errorf("%d caractères", n)
		}
	}
}
