package web

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/almageste/graphorama/internal/app"
	"github.com/almageste/graphorama/internal/app/memory"
	"github.com/almageste/graphorama/internal/domain"
)

// salesFixture: the gallery of pages_test, with online sales through the in-memory provider. mutate
// completes the options (subfolder…).
func salesFixture(t *testing.T, mutate ...func(*Options)) (fixture, *memory.PaymentProvider) {
	t.Helper()
	pay := &memory.PaymentProvider{}
	saleClock := memory.NewClock(time.Date(2026, 12, 21, 10, 0, 0, 0, time.UTC))
	f := newFixtureWith(t, func(o *Options, g memory.Gallery) {
		for _, m := range mutate {
			m(o)
		}
		o.Checkout = &app.StartCheckout{Photos: g.Photos, Books: g.Books, Images: &memory.PublicFileStore{}, Payments: memory.Payments{Provider: pay},
			Editions: g.Editions, Clock: saleClock, IDs: &memory.IDGenerator{}, Shipping: g.Shipping}
		o.Gallery.Editions = g.Editions
		o.Cart = &app.ShowCart{Shipping: g.Shipping, Photos: g.Photos, Books: g.Books, Editions: g.Editions, Payments: memory.Payments{Provider: pay}}
		o.PaymentBy, o.CheckoutOrigin = "Stripe", "https://checkout.stripe.com"
		o.PaymentWebhook = &PaymentWebhook{Path: "/webhooks/test", SignatureHeader: "Test-Signature", Record: app.RecordPayment{
			Payments: memory.Payments{Provider: pay}, Orders: g.Orders, Photos: g.Photos, Products: g.Products, Books: g.Books, IDs: &memory.IDGenerator{}, Clock: saleClock, Editions: g.Editions}}
		o.Thanks = &app.ShowThanks{Books: g.Books, Orders: g.Orders, Photos: g.Photos, Products: g.Products, Provider: "memory"}
	}, portfolio(t, "p1", "alex", "Photos d'Alex"))
	seedGallery(t, f)
	ctx := context.Background()
	for _, p := range []domain.Product{
		{ID: "pr0", PortfolioID: "p1", Kind: domain.ProductObject, Label: "Carte offerte", PriceCents: 0, Currency: "EUR", Active: true},
		{ID: "pr2", PortfolioID: "p1", Kind: domain.ProductPrint, Label: "Tirage 30 × 40", PriceCents: 6550, Currency: "EUR", Active: true},
	} {
		if err := f.gallery.Products.Save(ctx, p); err != nil {
			t.Fatal(err)
		}
	}
	if err := f.gallery.Photos.SetProducts(ctx, "p1", "b", []domain.ProductID{"pr0", "pr1", "pr2"}); err != nil {
		t.Fatal(err)
	}
	return f, pay
}

func postForm(h http.Handler, target string, form url.Values, header map[string]string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(http.MethodPost, target, strings.NewReader(form.Encode()))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	r.Host = "localhost"
	for k, v := range header {
		r.Header.Set(k, v)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

func TestPhotoPageOrderForm(t *testing.T) {
	f, _ := salesFixture(t)
	body := get(f.handler, "localhost", "/photos/lac").Body.String()
	for _, want := range []string{
		`<form class="purchase__form" method="post" action="/checkout" data-checkout>`,
		`<input type="hidden" name="photo" value="lac">`,
		// Increasing prices; the €0 format stays visible but cannot be ordered online, and the
		// first orderable format is chosen by default.
		`value="pr0" data-price="0" disabled required>`,
		`value="pr2" data-price="6550" checked required>`,
		`value="pr1" data-price="125000" required>`,
		`max="10"`,
		"Paiement sécurisé par Stripe.",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("missing: %s", want)
		}
	}
	if strings.Contains(body, "pas encore ouverte") {
		t.Error("“sales closed” message shown")
	}

	// Without online sales, the price list stays, without a form.
	closed := galleryFixture(t)
	body = get(closed.handler, "localhost", "/photos/lac").Body.String()
	if strings.Contains(body, "/checkout") || !strings.Contains(body, "pas encore ouverte") {
		t.Errorf("sales closed:\n%s", body)
	}
	if w := postForm(closed.handler, "/checkout", url.Values{"photo": {"lac"}}, nil); w.Code != http.StatusNotFound && w.Code != http.StatusMethodNotAllowed {
		t.Errorf("POST /checkout without sales: %d", w.Code)
	}
}

func TestCheckoutRedirectsToPayment(t *testing.T) {
	f, pay := salesFixture(t)
	w := postForm(f.handler, "/checkout", url.Values{"photo": {"lac"}, "product": {"pr2"}, "quantity": {"3"}},
		map[string]string{"Sec-Fetch-Site": "same-origin"})
	if w.Code != http.StatusSeeOther || w.Header().Get("Location") != "https://paiement.exemple/pay_1" || w.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("code %d, Location %q, cache %q", w.Code, w.Header().Get("Location"), w.Header().Get("Cache-Control"))
	}
	req, _ := pay.Session("pay_1")
	if len(req.Items) != 1 || req.Items[0].Quantity != 3 || req.Items[0].UnitAmountCents != 6550 || req.Items[0].Product != "pr2" || req.Items[0].Photo != "b" ||
		req.SuccessURL != "https://photos.alex.example/thanks?order={CHECKOUT_SESSION_ID}" || req.CancelURL != "https://photos.alex.example/photos/lac#purchase" {
		t.Errorf("request: %+v", req)
	}
	// The form does not choose the price: an added “price” field is ignored.
	postForm(f.handler, "/checkout", url.Values{"photo": {"lac"}, "product": {"pr2"}, "price": {"1"}, "unit_amount": {"1"}}, nil)
	if req, _ := pay.Session("pay_2"); req.Items[0].UnitAmountCents != 6550 || req.Items[0].Quantity != 1 {
		t.Errorf("default price or quantity: %+v", req)
	}
}

func TestCheckoutErrors(t *testing.T) {
	f, pay := salesFixture(t)
	for name, c := range map[string]struct {
		form     url.Values
		code     int
		location string
	}{
		"€0 format":               {url.Values{"photo": {"lac"}, "product": {"pr0"}}, http.StatusSeeOther, "/photos/lac?purchase=format#purchase"},
		"unknown format":          {url.Values{"photo": {"lac"}, "product": {"x"}}, http.StatusSeeOther, "/photos/lac?purchase=format#purchase"},
		"quantity 11":             {url.Values{"photo": {"lac"}, "product": {"pr2"}, "quantity": {"11"}}, http.StatusSeeOther, "/photos/lac?purchase=format#purchase"},
		"unreadable quantity":     {url.Values{"photo": {"lac"}, "product": {"pr2"}, "quantity": {"two"}}, http.StatusSeeOther, "/photos/lac?purchase=format#purchase"},
		"draft photo":             {url.Values{"photo": {"draft"}, "product": {"pr2"}}, http.StatusNotFound, ""},
		"format of another photo": {url.Values{"photo": {"aube"}, "product": {"pr2"}}, http.StatusSeeOther, "/photos/aube?purchase=format#purchase"},
		"slug with a path":        {url.Values{"photo": {"../admin"}, "product": {"pr2"}}, http.StatusNotFound, ""},
	} {
		w := postForm(f.handler, "/checkout", c.form, nil)
		if w.Code != c.code || w.Header().Get("Location") != c.location {
			t.Errorf("%s: %d %q", name, w.Code, w.Header().Get("Location"))
		}
	}
	pay.Down = true
	w := postForm(f.handler, "/checkout", url.Values{"photo": {"lac"}, "product": {"pr2"}}, nil)
	if w.Header().Get("Location") != "/photos/lac?purchase=unavailable#purchase" {
		t.Errorf("outage: %d %q", w.Code, w.Header().Get("Location"))
	}
	body := get(f.handler, "localhost", "/photos/lac?purchase=unavailable").Body.String()
	if !strings.Contains(body, `<p class="purchase__error" role="alert">Le paiement est momentanément indisponible.`) {
		t.Error("missing outage message")
	}
	if body := get(f.handler, "localhost", "/photos/lac?purchase=%3Cscript%3E").Body.String(); strings.Contains(body, "purchase__error") {
		t.Error("arbitrary message shown")
	}
}

func TestCheckoutRefusesOtherSites(t *testing.T) {
	f, pay := salesFixture(t)
	form := url.Values{"photo": {"lac"}, "product": {"pr2"}}
	for name, h := range map[string]map[string]string{
		"Sec-Fetch-Site": {"Sec-Fetch-Site": "cross-site"},
		"Origin":         {"Origin": "https://pirate.exemple"},
	} {
		if w := postForm(f.handler, "/checkout", form, h); w.Code != http.StatusForbidden {
			t.Errorf("%s: %d", name, w.Code)
		}
	}
	if _, ok := pay.Session("pay_1"); ok {
		t.Error("payment page opened for another site")
	}
}

func TestCheckoutCSPAndThanks(t *testing.T) {
	f, _ := salesFixture(t)
	w := get(f.handler, "localhost", "/photos/lac")
	if csp := w.Header().Get("Content-Security-Policy"); !strings.Contains(csp, "form-action 'self' https://checkout.stripe.com;") {
		t.Errorf("CSP: %s", csp)
	}
	if csp := get(galleryFixture(t).handler, "localhost", "/").Header().Get("Content-Security-Policy"); !strings.Contains(csp, "form-action 'self';") {
		t.Errorf("CSP without sales: %s", csp)
	}
	w = get(f.handler, "localhost", "/thanks?order=cs_test_1")
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "Merci.") || w.Header().Get("Cache-Control") != "no-store" {
		t.Errorf("thanks: %d %q", w.Code, w.Header().Get("Cache-Control"))
	}
}

func deliver(h http.Handler, payload []byte, sig string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(http.MethodPost, "/webhooks/test", strings.NewReader(string(payload)))
	r.Host = "unrelated-gallery.example"
	r.Header.Set("Test-Signature", sig)
	// A notification comes from another site: CSRF protection must not block it.
	r.Header.Set("Origin", "https://stripe.com")
	r.Header.Set("Sec-Fetch-Site", "cross-site")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

func TestPaymentWebhookCreatesOrderOnce(t *testing.T) {
	f, pay := salesFixture(t)
	postForm(f.handler, "/checkout", url.Values{"photo": {"lac"}, "product": {"pr2"}, "quantity": {"2"}}, nil)
	addr := domain.Address{Name: "Camille", Line1: "12 rue des Lilas", PostalCode: "35000", City: "Rennes", Country: "FR"}
	payload, sig := pay.Notify("paid", "pay_1", "Camille", "camille@example.com", addr)

	// Before the notification, the “Thank you” page announces a confirmation in progress.
	body := get(f.handler, "localhost", "/thanks?order=pay_1").Body.String()
	if !strings.Contains(body, "en cours de confirmation") || strings.Contains(body, "Commande n°") {
		t.Errorf("thanks before the notification:\n%s", body)
	}
	for i := range 3 {
		if w := deliver(f.handler, payload, sig); w.Code != http.StatusOK || w.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("delivery %d: %d %s", i+1, w.Code, w.Body)
		}
	}
	orders, _ := f.gallery.Orders.List(context.Background(), "p1")
	if len(orders) != 1 || orders[0].AmountCents != 13100 || orders[0].Pieces() != 2 || orders[0].Shipping != addr {
		t.Fatalf("orders: %+v", orders)
	}
	w := get(f.handler, "localhost", "/thanks?order=pay_1")
	body = w.Body.String()
	for _, want := range []string{"Merci.", "Lac", "Tirage 30 × 40 · 2 exemplaires", "Commande n° 2026-0001", "131\u00a0€", `href="/photos/lac"`} {
		if !strings.Contains(body, want) {
			t.Errorf("thanks: missing %q", want)
		}
	}
	if strings.Contains(body, "Camille") || strings.Contains(body, "Lilas") || w.Header().Get("Cache-Control") != "no-store" {
		t.Errorf("thanks: personal data or cache (%q)", w.Header().Get("Cache-Control"))
	}
	// An unknown reference or one of another portfolio shows nothing.
	if body := get(f.handler, "localhost", "/thanks?order=pay_9").Body.String(); strings.Contains(body, "Commande n°") {
		t.Error("unknown order shown")
	}
}

func TestPaymentWebhookRefusals(t *testing.T) {
	f, pay := salesFixture(t)
	postForm(f.handler, "/checkout", url.Values{"photo": {"lac"}, "product": {"pr2"}}, nil)
	payload, sig := pay.Notify("paid", "pay_1", "C", "c@example.com", domain.Address{})
	if w := deliver(f.handler, payload, ""); w.Code != http.StatusBadRequest {
		t.Errorf("without signature: %d", w.Code)
	}
	if w := deliver(f.handler, []byte(strings.Replace(string(payload), "c@example", "x@example", 1)), sig); w.Code != http.StatusBadRequest {
		t.Errorf("altered content: %d", w.Code)
	}
	big := make([]byte, maxWebhookBody+1)
	if w := deliver(f.handler, big, memory.Sign(big)); w.Code != http.StatusBadRequest {
		t.Errorf("notification too long: %d", w.Code)
	}
	pending, psig := pay.Notify("pending", "pay_1", "C", "c@example.com", domain.Address{})
	if w := deliver(f.handler, pending, psig); w.Code != http.StatusOK {
		t.Errorf("pending payment: %d", w.Code)
	}
	if orders, _ := f.gallery.Orders.List(context.Background(), "p1"); len(orders) != 0 {
		t.Errorf("orders created: %+v", orders)
	}
	// Photo deleted between the payment and the notification: 500, the provider will retry.
	_ = f.gallery.Photos.Delete(context.Background(), "p1", "b")
	if w := deliver(f.handler, payload, sig); w.Code != http.StatusInternalServerError {
		t.Errorf("photo deleted: %d", w.Code)
	}
	if w := get(f.handler, "localhost", "/webhooks/test"); w.Code == http.StatusOK {
		t.Errorf("GET of the webhook: %d", w.Code)
	}
}

func TestPaymentWebhookUnexpectedContent(t *testing.T) {
	// Notification properly signed but unreadable: not “signature refused” (QA J4, B4).
	f, _ := salesFixture(t)
	bad := []byte("not JSON")
	w := deliver(f.handler, bad, memory.Sign(bad))
	if w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), "unexpected content") {
		t.Errorf("%d %s", w.Code, w.Body)
	}
}

func TestCheckoutRateLimit(t *testing.T) {
	// A script cannot open thousands of payments (QA J4, B7).
	f, _ := salesFixture(t)
	form := url.Values{"photo": {"lac"}, "product": {"pr2"}}
	for i := range checkoutRateLimit {
		if w := postForm(f.handler, "/checkout", form, nil); !strings.HasPrefix(w.Header().Get("Location"), "https://paiement.exemple/") {
			t.Fatalf("payment %d refused: %s", i+1, w.Header().Get("Location"))
		}
	}
	w := postForm(f.handler, "/checkout", form, nil)
	if w.Header().Get("Location") != "/photos/lac?purchase=too-many#purchase" {
		t.Errorf("above the limit: %s", w.Header().Get("Location"))
	}
	if body := get(f.handler, "localhost", "/photos/lac?purchase=too-many").Body.String(); !strings.Contains(body, "Trop de paiements ouverts") {
		t.Error("missing limit message")
	}
}

func TestRateLimiter(t *testing.T) {
	now := time.Date(2026, 12, 21, 10, 0, 0, 0, time.UTC)
	l := newRateLimiter(2, time.Minute)
	l.now = func() time.Time { return now }
	got := []bool{l.allow("a"), l.allow("a"), l.allow("a"), l.allow("b")}
	if !slices.Equal(got, []bool{true, true, false, true}) {
		t.Fatalf("limit per client: %v", got)
	}
	now = now.Add(time.Minute)
	if !l.allow("a") {
		t.Error("new window")
	}
	if rateKey("2001:db8::1") != rateKey("2001:db8::ffff") || rateKey("192.0.2.1") == rateKey("192.0.2.2") {
		t.Error("IPv6 /64 grouping")
	}
}

// A portfolio without a payment account shows its prices, without anything to buy (F-47).
func TestPortfolioWithoutPaymentAccount(t *testing.T) {
	f, _ := salesFixture(t)
	f2 := newFixtureWith(t, func(o *Options, g memory.Gallery) {
		repo := o.Portfolios.Portfolios
		pay := app.SitePayments{Accounts: &memory.PaymentAccountRepository{Portfolios: repo}, Portfolios: repo, Box: &memory.SecretBox{}}
		o.Checkout = &app.StartCheckout{Photos: g.Photos, Payments: pay}
		o.Cart = &app.ShowCart{Photos: g.Photos}
		o.PaymentWebhook = &PaymentWebhook{Path: "/webhooks/test", SignatureHeader: "Test-Signature", Record: app.RecordPayment{Payments: pay}}
	}, portfolio(t, "p1", "alex", "Photos d'Alex"))
	seedGallery(t, f2)
	if body := get(f.handler, "localhost", "/photos/lac").Body.String(); !strings.Contains(body, "site-cart") {
		t.Error("no cart on a portfolio that sells")
	}
	body := get(f2.handler, "localhost", "/photos/lac").Body.String()
	if strings.Contains(body, "purchase__form") || strings.Contains(body, "site-cart") {
		t.Error("something to buy without a payment account")
	}
	if w := get(f2.handler, "localhost", "/cart"); w.Code != http.StatusNotFound {
		t.Errorf("cart: %d", w.Code)
	}
	for _, target := range []string{"/checkout", "/cart/add"} {
		if w := postForm(f2.handler, target, url.Values{"photo": {"lac"}, "product": {"pr1"}, "quantity": {"1"}}, nil); w.Code != http.StatusNotFound {
			t.Errorf("%s: %d", target, w.Code)
		}
	}
	for _, target := range []string{"/webhooks/test", "/webhooks/test/p1/unknown"} {
		if w := postForm(f2.handler, target, nil, nil); w.Code != http.StatusNotFound {
			t.Errorf("%s: %d", target, w.Code)
		}
	}
}
