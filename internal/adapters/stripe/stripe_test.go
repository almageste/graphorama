package stripe

import (
	"context"
	"errors"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/almageste/graphorama/internal/adapters/stripe/stripetest"
	"github.com/almageste/graphorama/internal/app"
	"github.com/almageste/graphorama/internal/contracttest"
	"github.com/almageste/graphorama/internal/domain"
)

const (
	testKey    = "sk_test_key"
	testSecret = "whsec_secret"
)

func newFake(t *testing.T) (*Provider, *stripetest.Server) {
	t.Helper()
	fake := &stripetest.Server{SecretKey: testKey, WebhookSecret: testSecret}
	srv := httptest.NewServer(fake)
	t.Cleanup(srv.Close)
	fake.Base = srv.URL
	p, err := New(Options{SecretKey: testKey, WebhookSecret: testSecret, APIBase: srv.URL, ShippingCountries: []string{"fr", "BE"}})
	if err != nil {
		t.Fatal(err)
	}
	return p, fake
}

// TestConnector runs the contract of the connection of an account (F-47) on the fake Stripe.
func TestConnector(t *testing.T) {
	contracttest.PaymentConnector(t, func(t *testing.T) (app.PaymentConnector, contracttest.ConnectorKeys) {
		fake := &stripetest.Server{SecretKey: testKey, LimitedKey: "rk_test_limited",
			Accounts: map[string]string{"sk_test_a1": "a", "rk_test_a2": "a", "sk_test_b": "b"}}
		srv := httptest.NewServer(fake)
		t.Cleanup(srv.Close)
		return Connector{APIBase: srv.URL}, contracttest.ConnectorKeys{Key: "sk_test_a1", Renewed: "rk_test_a2", Other: "sk_test_b",
			Malformed: "pk_test_a1", Unknown: "sk_test_unknown", Limited: "rk_test_limited", SetDown: fake.SetDown}
	})
}

func TestConnectorLiveKey(t *testing.T) {
	if test, err := (Connector{}).TestMode("rk_live_x"); err != nil || test {
		t.Errorf("live key: %v, %v", test, err)
	}
	for _, key := range []string{"rk_live_x", "sk_test_a b", "sk_test_é", ""} {
		if _, err := (Connector{APIBase: "http://localhost:1"}).TestMode(key); !errors.Is(err, app.ErrPaymentKey) {
			t.Errorf("%q with a fake Stripe: %v", key, err)
		}
	}
}

type sim struct{ fake *stripetest.Server }

func buyerOf(b contracttest.Buyer) stripetest.Buyer {
	return stripetest.Buyer{Name: b.Name, Email: b.Email, Line1: b.Shipping.Line1, Line2: b.Shipping.Line2,
		PostalCode: b.Shipping.PostalCode, City: b.Shipping.City, Country: b.Shipping.Country}
}

func (s sim) signed(payload []byte) ([]byte, string) {
	return payload, stripetest.Sign(testSecret, payload, time.Now())
}
func (s sim) Pay(_ *testing.T, ref string, b contracttest.Buyer) ([]byte, string) {
	return s.signed(s.fake.Event("checkout.session.completed", ref, buyerOf(b), "paid"))
}
func (s sim) Pending(_ *testing.T, ref string, b contracttest.Buyer) ([]byte, string) {
	return s.signed(s.fake.Event("checkout.session.completed", ref, buyerOf(b), "unpaid"))
}
func (s sim) Unrelated(*testing.T) ([]byte, string) {
	return s.signed([]byte(`{"id":"evt_1","object":"event","type":"customer.created","data":{"object":{"id":"cus_1"}}}`))
}
func (s sim) SetDown(down bool) { s.fake.SetDown(down) }

func TestContract(t *testing.T) {
	contracttest.PaymentProvider(t, func(t *testing.T) (app.PaymentProvider, contracttest.PaymentSimulator) {
		p, fake := newFake(t)
		return p, sim{fake}
	})
}

func request() app.CheckoutRequest {
	return app.CheckoutRequest{Portfolio: "p1", Items: []app.CheckoutItem{
		{Photo: "ph1", Product: "pr1", Label: "Lac · A3", Quantity: 3, UnitAmountCents: 4550, ImageURL: "https://img.example.com/a.jpg"},
		{Photo: "ph2", Product: "pr2", Label: "Dune · A4", Quantity: 1, UnitAmountCents: 2000},
	}, Currency: "EUR", SuccessURL: "https://g.example.com/thanks", CancelURL: "https://g.example.com/cart"}
}

func TestCheckoutRequestShape(t *testing.T) {
	p, fake := newFake(t)
	s, err := p.CreateCheckout(context.Background(), request())
	if err != nil {
		t.Fatal(err)
	}
	got, _ := fake.Session(s.Ref)
	for k, want := range map[string]string{
		"mode": "payment", "locale": "fr", "adaptive_pricing[enabled]": "false", "line_items[0][quantity]": "3", "line_items[0][price_data][unit_amount]": "4550",
		"line_items[0][price_data][currency]": "eur", "line_items[0][price_data][product_data][name]": "Lac · A3",
		"line_items[0][price_data][product_data][images][0]": "https://img.example.com/a.jpg",
		"shipping_address_collection[allowed_countries][0]":  "FR", "shipping_address_collection[allowed_countries][1]": "BE",
		"line_items[1][quantity]": "1", "line_items[1][price_data][unit_amount]": "2000", "line_items[1][price_data][currency]": "eur",
		"line_items[1][price_data][product_data][name]": "Dune · A4",
		"metadata[graphorama_portfolio]":                "p1", "metadata[graphorama_item_0]": "ph1 pr1 3 4550", "metadata[graphorama_item_1]": "ph2 pr2 1 2000",
		"payment_intent_data[metadata][graphorama_item_1]": "ph2 pr2 1 2000",
		"success_url": "https://g.example.com/thanks", "cancel_url": "https://g.example.com/cart",
	} {
		if v := got.Form.Get(k); v != want {
			t.Errorf("%s = %q, want %q", k, v, want)
		}
	}
	if got.AmountTotal != 15650 {
		t.Errorf("total %d", got.AmountTotal)
	}
	if got.Form.Has("metadata[graphorama_shipping]") {
		t.Error("shipping costs on a site that sets none")
	}
	shipped := request()
	shipped.ShippingCents, shipped.ShippingLabel = 590, "Frais de port"
	if s, err = p.CreateCheckout(context.Background(), shipped); err != nil {
		t.Fatal(err)
	}
	if l, _ := fake.Session(s.Ref); l.AmountTotal != 16240 || l.Form.Get("line_items[2][price_data][unit_amount]") != "590" || l.Form.Get("line_items[2][quantity]") != "1" ||
		l.Form.Get("line_items[2][price_data][product_data][name]") != "Frais de port" || l.Form.Get("metadata[graphorama_shipping]") != "590" || l.Form.Has("metadata[graphorama_item_2]") {
		t.Errorf("shipping costs (F-80): %v", l.Form)
	}
	// Limited prints (F-72): card only, and the reservation comes back with the payment.
	if got.Form.Has("allowed_payment_method_types[0]") || got.Form.Has("metadata[graphorama_reservation]") {
		t.Error("an ordinary cart keeps the payment methods of the account")
	}
	limited := request()
	limited.CardOnly, limited.Reservation = true, "r1"
	if s, err = p.CreateCheckout(context.Background(), limited); err != nil {
		t.Fatal(err)
	}
	if l, _ := fake.Session(s.Ref); l.Form.Get("allowed_payment_method_types[0]") != "card" || l.Form.Has("allowed_payment_method_types[1]") || l.Form.Get("metadata[graphorama_reservation]") != "r1" {
		t.Errorf("limited prints: %v", l.Form)
	}
	if got.Form.Has("line_items[1][price_data][product_data][images][0]") || got.Form.Has("line_items[2][quantity]") {
		t.Error("extra item")
	}
	for locale, want := range map[domain.Locale]string{"": "fr", domain.LocaleFrench: "fr", domain.LocaleEnglish: "en"} {
		req := request()
		req.Locale = locale
		s, _ := p.CreateCheckout(context.Background(), req)
		if got, _ := fake.Session(s.Ref); got.Form.Get("locale") != want {
			t.Errorf("locale %q: payment page in %q, want %q", locale, got.Form.Get("locale"), want)
		}
	}
	// An http thumbnail (local storage) is not passed on: Stripe requires https.
	req := request()
	req.Items[0].ImageURL = "http://localhost:3000/media/a.jpg"
	s, _ = p.CreateCheckout(context.Background(), req)
	if got, _ := fake.Session(s.Ref); got.Form.Has("line_items[0][price_data][product_data][images][0]") {
		t.Error("http thumbnail passed on")
	}
}

func TestCheckoutRejectedKey(t *testing.T) {
	p, fake := newFake(t)
	fake.SecretKey = "sk_test_other"
	_, err := p.CreateCheckout(context.Background(), request())
	if !errors.Is(err, app.ErrPaymentUnavailable) || !strings.Contains(err.Error(), "Invalid API Key") {
		t.Errorf("key refused: %v", err)
	}
}

func TestWebhookFreshness(t *testing.T) {
	p, fake := newFake(t)
	s, _ := p.CreateCheckout(context.Background(), request())
	payload := fake.Event("checkout.session.completed", s.Ref, stripetest.Buyer{Name: "A", Email: "a@b.fr", Country: "FR"}, "paid")
	now := time.Now()
	for name, c := range map[string]struct {
		at time.Time
		ok bool
	}{
		"just now":           {now, true},
		"il y a 4 minutes":   {now.Add(-4 * time.Minute), true},
		"il y a 6 minutes":   {now.Add(-6 * time.Minute), false},
		"in 6 minutes":       {now.Add(6 * time.Minute), false},
		"il y a trois jours": {now.Add(-72 * time.Hour), false},
	} {
		_, paid, err := p.ParseWebhook(payload, stripetest.Sign(testSecret, payload, c.at))
		if c.ok != (err == nil && paid) {
			t.Errorf("%s: paid=%v, %v", name, paid, err)
		}
		if !c.ok && !errors.Is(err, app.ErrInvalidWebhook) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestWebhookSecretRotation(t *testing.T) {
	// During a secret change, Stripe sends one v1 signature per active secret.
	p, fake := newFake(t)
	s, _ := p.CreateCheckout(context.Background(), request())
	payload := fake.Event("checkout.session.completed", s.Ref, stripetest.Buyer{Name: "A", Email: "a@b.fr"}, "paid")
	old := stripetest.Sign("whsec_old", payload, time.Now())
	cur := stripetest.Sign(testSecret, payload, time.Now())
	header := old + ",v1=" + strings.Split(cur, "v1=")[1] + ",v0=deadbeef"
	if _, paid, err := p.ParseWebhook(payload, header); err != nil || !paid {
		t.Errorf("two signatures: paid=%v, %v", paid, err)
	}
}

func TestWebhookLegacyShippingDetails(t *testing.T) {
	// Endpoint set to a version of the API before 2025-03-31.
	p, _ := newFake(t)
	payload := []byte(`{"type":"checkout.session.async_payment_succeeded","data":{"object":{"id":"cs_1","mode":"payment",
	"payment_status":"paid","amount_total":6500,"currency":"eur",
	"metadata":{"graphorama_portfolio":"p","graphorama_photo":"ph","graphorama_product":"pr","graphorama_quantity":"1"},
	"customer_details":{"name":"Payer","email":"payeur@example.com","address":{"country":"FR"}},
	"shipping_details":{"name":"Recipient","address":{"line1":"1 place du Marché","postal_code":"29000","city":"Quimper","country":"FR"}}}}}`)
	got, paid, err := p.ParseWebhook(payload, stripetest.Sign(testSecret, payload, time.Now()))
	if err != nil || !paid {
		t.Fatalf("paid=%v, %v", paid, err)
	}
	want := domain.Address{Name: "Recipient", Line1: "1 place du Marché", PostalCode: "29000", City: "Quimper", Country: "FR"}
	if got.Shipping != want || got.CustomerName != "Payer" || got.AmountCents != 6500 || got.Currency != "EUR" || got.Ref != "cs_1" {
		t.Errorf("%+v", got)
	}
	// Session from before the cart: one item, unit price derived from the total.
	if len(got.Items) != 1 || got.Items[0] != (app.PaymentItem{Photo: "ph", Product: "pr", Quantity: 1, UnitAmountCents: 6500}) {
		t.Errorf("items: %+v", got.Items)
	}
}

func TestCheckoutItemCount(t *testing.T) {
	p, _ := newFake(t)
	for name, n := range map[string]int{"no item": 0, "21 articles": 21} {
		req := request()
		req.Items = make([]app.CheckoutItem, n)
		for i := range req.Items {
			req.Items[i] = app.CheckoutItem{Photo: "ph", Product: "pr", Label: "x", Quantity: 1, UnitAmountCents: 100}
		}
		if _, err := p.CreateCheckout(context.Background(), req); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

func TestWebhookUnreadableItems(t *testing.T) {
	// Genuine notification but unreadable items: to be looked into, not a forgery.
	p, _ := newFake(t)
	for name, meta := range map[string]string{
		"zero quantity (old format)": `"graphorama_quantity":"0"`,
		"no item":                    `"graphorama_other":"x"`,
		"truncated item":             `"graphorama_item_0":"ph pr 2"`,
		"unreadable quantity":        `"graphorama_item_0":"ph pr two 100"`,
		"zero quantity":              `"graphorama_item_0":"ph pr 0 100"`,
	} {
		payload := []byte(`{"type":"checkout.session.completed","data":{"object":{"id":"cs_1","mode":"payment","payment_status":"paid",
		"amount_total":100,"currency":"eur","metadata":{"graphorama_portfolio":"p",` + meta + `}}}}`)
		if _, paid, err := p.ParseWebhook(payload, stripetest.Sign(testSecret, payload, time.Now())); !errors.Is(err, app.ErrUnexpectedPayment) || paid {
			t.Errorf("%s: paid=%v, %v", name, paid, err)
		}
	}
}

func TestWebhookIgnoresForeignSessions(t *testing.T) {
	p, _ := newFake(t)
	for name, obj := range map[string]string{
		"without metadata":    `{"id":"cs_1","mode":"payment","payment_status":"paid","amount_total":100,"currency":"eur","metadata":{}}`,
		"subscription":        `{"id":"cs_1","mode":"subscription","payment_status":"paid","metadata":{"graphorama_portfolio":"p"}}`,
		"payment in progress": `{"id":"cs_1","mode":"payment","payment_status":"unpaid","metadata":{"graphorama_portfolio":"p"}}`,
	} {
		payload := []byte(`{"type":"checkout.session.completed","data":{"object":` + obj + `}}`)
		if _, paid, err := p.ParseWebhook(payload, stripetest.Sign(testSecret, payload, time.Now())); err != nil || paid {
			t.Errorf("%s: paid=%v, %v", name, paid, err)
		}
	}
}

func TestNewChecksConfiguration(t *testing.T) {
	for name, o := range map[string]Options{
		"publishable key": {SecretKey: "pk_test_x", WebhookSecret: testSecret},
		"empty key":       {SecretKey: "", WebhookSecret: testSecret},
		"webhook secret":  {SecretKey: testKey, WebhookSecret: "secret"},
		"invalid country": {SecretKey: testKey, WebhookSecret: testSecret, ShippingCountries: []string{"France"}},
		"remote http API": {SecretKey: testKey, WebhookSecret: testSecret, APIBase: "http://stripe.example.com"},
	} {
		if _, err := New(o); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	p, err := New(Options{SecretKey: testKey, WebhookSecret: testSecret})
	if err != nil || !p.TestMode() || p.CheckoutOrigin() != "https://checkout.stripe.com" {
		t.Errorf("%v %v", p, err)
	}
	if live, _ := New(Options{SecretKey: "sk_live_x", WebhookSecret: testSecret}); live.TestMode() {
		t.Error("live key taken for a test key")
	}
}

// A retired account (F-47) has no key left: it reads its last notifications and opens no payment.
func TestVerifyOnly(t *testing.T) {
	_, fake := newFake(t)
	p, err := New(Options{WebhookSecret: testSecret, VerifyOnly: true, APIBase: fake.Base})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.CreateCheckout(context.Background(), request()); !errors.Is(err, app.ErrPaymentUnavailable) {
		t.Errorf("payment opened on a retired account: %v", err)
	}
	payload, sig := sim{fake}.Unrelated(t)
	if _, _, err := p.ParseWebhook(payload, sig); err != nil {
		t.Errorf("notification of a retired account: %v", err)
	}
	if _, err := New(Options{SecretKey: "sk_live_x", WebhookSecret: testSecret, APIBase: fake.Base}); err == nil {
		t.Error("live key accepted with a fake Stripe")
	}
}
