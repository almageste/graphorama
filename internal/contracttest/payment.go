package contracttest

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/almageste/graphorama/internal/app"
	"github.com/almageste/graphorama/internal/domain"
)

// Buyer is the buyer that the simulator makes pay.
type Buyer struct {
	Name, Email string
	Shipping    domain.Address
}

// PaymentSimulator plays the payment provider during the test: it pays a page opened by
// CreateCheckout and returns the signed notification that the provider would send to the webhook.
type PaymentSimulator interface {
	// Pay pays the page ref and returns the “payment confirmed” notification.
	Pay(t *testing.T, ref string, b Buyer) (payload []byte, signature string)
	// Pending returns the notification of a page paid with a deferred method (bank transfer…), not
	// yet collected.
	Pending(t *testing.T, ref string, b Buyer) (payload []byte, signature string)
	// Unrelated returns a signed notification that has nothing to do with an order.
	Unrelated(t *testing.T) (payload []byte, signature string)
	// SetDown makes the provider unreachable (true) or restores it.
	SetDown(down bool)
}

// PaymentProvider checks the contract of app.PaymentProvider (F-40, F-41, S-06).
func PaymentProvider(t *testing.T, newProvider func(t *testing.T) (app.PaymentProvider, PaymentSimulator)) {
	ctx := context.Background()
	// Three items (cart, Q-03), the last one a book, without a photo (F-44): the provider returns them in order, with their price.
	req := app.CheckoutRequest{
		Portfolio: "10000000-0000-4000-8000-0000000000f1",
		Items: []app.CheckoutItem{
			{Photo: "20000000-0000-4000-8000-0000000000f1", Product: "50000000-0000-4000-8000-0000000000f1",
				Label: "Lac d'hiver · Tirage 30 × 40 cm", ImageURL: "https://images.example.com/lac/1200.jpg", Quantity: 2, UnitAmountCents: 6500},
			{Photo: "20000000-0000-4000-8000-0000000000f2", Product: "50000000-0000-4000-8000-0000000000f2",
				Label: "Dune · Tirage 20 × 30 cm", Quantity: 1, UnitAmountCents: 4500, Limited: true},
			{Product: "50000000-0000-4000-8000-0000000000f3", Label: "North Coast · Hardcover", Quantity: 1, UnitAmountCents: 4900},
		},
		Currency:      "EUR",
		ShippingCents: 590, ShippingLabel: "Frais de port",
		SuccessURL: "https://photos.example.com/thanks", CancelURL: "https://photos.example.com/cart",
		CardOnly: true, Reservation: "90000000-0000-4000-8000-0000000000f1",
	}
	buyer := Buyer{Name: "Camille Rivière", Email: "camille@example.com", Shipping: domain.Address{
		Name: "Camille Rivière", Line1: "12 rue des Lilas", Line2: "Bâtiment B", PostalCode: "35000", City: "Rennes", Country: "FR"}}

	open := func(t *testing.T, p app.PaymentProvider) app.CheckoutSession {
		t.Helper()
		s, err := p.CreateCheckout(ctx, req)
		if err != nil {
			t.Fatal(err)
		}
		if s.Ref == "" || !(strings.HasPrefix(s.URL, "https://") || strings.HasPrefix(s.URL, "http://")) {
			t.Fatalf("payment page: %+v", s)
		}
		return s
	}

	t.Run("opens a payment page, then reads the confirmed payment", func(t *testing.T) {
		p, sim := newProvider(t)
		if p.Name() == "" {
			t.Error("provider without a name")
		}
		if !p.TestMode() {
			t.Error("the tests run in test mode")
		}
		s := open(t, p)
		payload, sig := sim.Pay(t, s.Ref, buyer)
		got, paid, err := p.ParseWebhook(payload, sig)
		if err != nil || !paid {
			t.Fatalf("payment: paid=%v, %v", paid, err)
		}
		want := app.Payment{Provider: p.Name(), Ref: s.Ref, Test: true, Portfolio: req.Portfolio, Reservation: req.Reservation,
			Items: []app.PaymentItem{
				{Photo: req.Items[0].Photo, Product: req.Items[0].Product, Quantity: 2, UnitAmountCents: 6500},
				{Photo: req.Items[1].Photo, Product: req.Items[1].Product, Quantity: 1, UnitAmountCents: 4500, Limited: true},
				{Product: req.Items[2].Product, Quantity: 1, UnitAmountCents: 4900},
			},
			AmountCents: 22990, ShippingCents: 590, Currency: "EUR", CustomerName: buyer.Name, CustomerEmail: buyer.Email, Shipping: buyer.Shipping}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("payment read:\n%+v\nwant:\n%+v", got, want)
		}
	})

	t.Run("two pages have two references", func(t *testing.T) {
		p, _ := newProvider(t)
		if a, b := open(t, p), open(t, p); a.Ref == b.Ref {
			t.Errorf("same reference %q", a.Ref)
		}
	})

	t.Run("refuses a badly signed or altered notification", func(t *testing.T) {
		p, sim := newProvider(t)
		s := open(t, p)
		payload, sig := sim.Pay(t, s.Ref, buyer)
		other, otherSig := sim.Unrelated(t)
		forged := []byte(strings.Replace(string(payload), "camille@", "pirate@", 1))
		if string(forged) == string(payload) {
			t.Fatal("the notification does not contain the buyer's address")
		}
		for name, c := range map[string]struct {
			payload []byte
			sig     string
		}{
			"without signature":            {payload, ""},
			"signature of another one":     {payload, otherSig},
			"altered content":              {forged, sig},
			"unreadable signature":         {payload, "anything"},
			"content of another one":       {other, sig},
			"truncated and signed content": {payload[:len(payload)/2], sig},
		} {
			if _, paid, err := p.ParseWebhook(c.payload, c.sig); !errors.Is(err, app.ErrInvalidWebhook) || paid {
				t.Errorf("%s: paid=%v, %v", name, paid, err)
			}
		}
	})

	t.Run("ignores a pending payment and another event", func(t *testing.T) {
		p, sim := newProvider(t)
		s := open(t, p)
		payload, sig := sim.Pending(t, s.Ref, buyer)
		if _, paid, err := p.ParseWebhook(payload, sig); err != nil || paid {
			t.Errorf("pending payment: paid=%v, %v", paid, err)
		}
		payload, sig = sim.Unrelated(t)
		if _, paid, err := p.ParseWebhook(payload, sig); err != nil || paid {
			t.Errorf("other event: paid=%v, %v", paid, err)
		}
	})

	t.Run("reports a provider outage", func(t *testing.T) {
		p, sim := newProvider(t)
		sim.SetDown(true)
		if _, err := p.CreateCheckout(ctx, req); !errors.Is(err, app.ErrPaymentUnavailable) {
			t.Errorf("outage: %v", err)
		}
		sim.SetDown(false)
		open(t, p)
	})
}
