// Package stripe opens Stripe Checkout pages and reads Stripe webhooks (F-40, F-41, S-06). It talks
// to Stripe's HTTP API with the standard library: the official SDK is heavy, and two calls are
// enough (creating a session, checking a signature).
package stripe

import (
	"cmp"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/almageste/graphorama/internal/app"
	"github.com/almageste/graphorama/internal/domain"
)

const (
	// DefaultAPIBase is Stripe's API.
	DefaultAPIBase = "https://api.stripe.com"
	// DefaultTolerance is the maximum gap between the signed timestamp of a webhook and the
	// server's time: beyond it, the notification is treated as replayed (Stripe's value).
	DefaultTolerance = 5 * time.Minute
)

// checkoutAPIVersion freezes the parameters of the payment pages, whatever the default version of the
// account: this one replaces payment_method_types with allowed_payment_method_types.
const checkoutAPIVersion = "2026-09-30.endive"

// Keys of the metadata put on the session: they come back in the webhook. Each item has its key,
// graphorama_item_0, graphorama_item_1…: “photo product quantity unit_price” (Stripe: at most 50
// keys and 500 characters per value). “book” takes the place of the photo for a book.
const (
	metaPortfolio   = "graphorama_portfolio"
	metaReservation = "graphorama_reservation"
	metaItemPrefix  = "graphorama_item_"
	// metaShipping is the amount of the shipping costs, in cents (F-80).
	metaShipping = "graphorama_shipping"
	// metaLimited ends the item of a limited print.
	metaLimited = "limited"
	metaBook    = "book"
	// Sessions opened before the cart existed (a single item): still read when they are paid.
	metaPhoto    = "graphorama_photo"
	metaProduct  = "graphorama_product"
	metaQuantity = "graphorama_quantity"
)

// maxItems bounds the number of items read in a notification.
const maxItems = domain.MaxCartLines

// Options configures the adapter.
type Options struct {
	// SecretKey is the secret key (sk_test_… in test mode, sk_live_… in production) or a restricted
	// key (rk_…) allowed to write Checkout sessions.
	SecretKey string
	// VerifyOnly: the account is retired (F-47). It has no key: it checks its last notifications and
	// opens no payment.
	VerifyOnly bool
	// WebhookSecret is the signing secret of the endpoint (whsec_…).
	WebhookSecret string
	// ShippingCountries are the delivery countries offered (two-letter ISO codes).
	ShippingCountries []string
	// APIBase replaces Stripe's API (fake Stripe of the tests); empty: DefaultAPIBase.
	APIBase    string
	HTTPClient *http.Client
	// Now and Tolerance tune the freshness check of webhooks (tests).
	Now       func() time.Time
	Tolerance time.Duration
}

// Provider is the Stripe payment provider.
type Provider struct {
	o Options
}

var _ app.PaymentProvider = (*Provider)(nil)

// New checks the configuration.
func New(o Options) (*Provider, error) {
	o.SecretKey, o.WebhookSecret = strings.TrimSpace(o.SecretKey), strings.TrimSpace(o.WebhookSecret)
	if !(o.VerifyOnly && o.SecretKey == "") && !hasPrefix(o.SecretKey, "sk_test_", "sk_live_", "rk_test_", "rk_live_") {
		return nil, errors.New("invalid Stripe key: expected sk_test_… (test mode) or sk_live_…")
	}
	if !strings.HasPrefix(o.WebhookSecret, "whsec_") {
		return nil, errors.New("invalid Stripe webhook secret: expected whsec_…")
	}
	if len(o.ShippingCountries) == 0 {
		o.ShippingCountries = []string{"FR"}
	}
	for i, c := range o.ShippingCountries {
		c = strings.ToUpper(strings.TrimSpace(c))
		if len(c) != 2 || c[0] < 'A' || c[0] > 'Z' || c[1] < 'A' || c[1] > 'Z' {
			return nil, fmt.Errorf("invalid delivery country %q: two-letter ISO code expected (FR, BE…)", c)
		}
		o.ShippingCountries[i] = c
	}
	if o.APIBase == "" {
		o.APIBase = DefaultAPIBase
	}
	u, err := url.Parse(strings.TrimRight(o.APIBase, "/"))
	if err != nil || u.Host == "" || (u.Scheme != "https" && !(u.Scheme == "http" && isLocal(u.Hostname()))) {
		return nil, fmt.Errorf("invalid Stripe API address %q (https required outside localhost)", o.APIBase)
	}
	o.APIBase = u.String()
	if o.APIBase != DefaultAPIBase && hasPrefix(o.SecretKey, "sk_live_", "rk_live_") {
		return nil, errors.New("a live Stripe key is never sent to a fake Stripe (STRIPE_API_URL)")
	}
	if o.HTTPClient == nil {
		o.HTTPClient = &http.Client{Timeout: 20 * time.Second}
	}
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.Tolerance <= 0 {
		o.Tolerance = DefaultTolerance
	}
	return &Provider{o: o}, nil
}

// TestMode reports a test key: no real payment is possible.
func (p *Provider) TestMode() bool { return hasPrefix(p.o.SecretKey, "sk_test_", "rk_test_") }

// CheckoutOrigin is the origin of the payment pages, to allow in the CSP (form-action): the “Order”
// form is redirected to it.
func (p *Provider) CheckoutOrigin() string { return CheckoutOrigin(p.o.APIBase) }

// CheckoutOrigin is that origin for an API address, empty for the default one: every account of the
// server shares it.
func CheckoutOrigin(apiBase string) string {
	if apiBase = strings.TrimRight(apiBase, "/"); apiBase != "" && apiBase != DefaultAPIBase {
		return apiBase
	}
	return "https://checkout.stripe.com"
}

func (p *Provider) Name() string { return "stripe" }

func (p *Provider) CreateCheckout(ctx context.Context, req app.CheckoutRequest) (app.CheckoutSession, error) {
	if p.o.SecretKey == "" {
		return app.CheckoutSession{}, fmt.Errorf("%w: retired Stripe account", app.ErrPaymentUnavailable)
	}
	f := url.Values{}
	f.Set("mode", "payment")
	f.Set("locale", string(cmp.Or(req.Locale, domain.DefaultLocale)))
	// The price is paid in the currency displayed on the gallery: automatic conversion (Adaptive
	// Pricing) is turned off here, whatever the setting of the Stripe account.
	f.Set("adaptive_pricing[enabled]", "false")
	// Short expiry: payment is only possible while the photo is protected.
	if !req.ExpiresAt.IsZero() {
		f.Set("expires_at", strconv.FormatInt(req.ExpiresAt.Unix(), 10))
	}
	if req.CardOnly {
		f.Set("allowed_payment_method_types[0]", "card")
	}
	f.Set("success_url", req.SuccessURL)
	f.Set("cancel_url", req.CancelURL)
	f.Set("client_reference_id", string(req.Portfolio))
	if len(req.Items) == 0 || len(req.Items) > maxItems {
		return app.CheckoutSession{}, fmt.Errorf("%d items: expected between 1 and %d", len(req.Items), maxItems)
	}
	meta := map[string]string{metaPortfolio: string(req.Portfolio)}
	if req.Reservation != "" {
		meta[metaReservation] = string(req.Reservation)
	}
	for i, it := range req.Items {
		li := fmt.Sprintf("line_items[%d]", i)
		f.Set(li+"[quantity]", strconv.Itoa(it.Quantity))
		f.Set(li+"[price_data][currency]", strings.ToLower(req.Currency))
		f.Set(li+"[price_data][unit_amount]", strconv.Itoa(it.UnitAmountCents))
		f.Set(li+"[price_data][product_data][name]", it.Label)
		if strings.HasPrefix(it.ImageURL, "https://") {
			f.Set(li+"[price_data][product_data][images][0]", it.ImageURL)
		}
		photo := string(it.Photo)
		if photo == "" {
			photo = metaBook
		}
		v := fmt.Sprintf("%s %s %d %d", photo, it.Product, it.Quantity, it.UnitAmountCents)
		if it.Limited {
			v += " " + metaLimited
		}
		meta[metaItemPrefix+strconv.Itoa(i)] = v
	}
	// The shipping costs are one more line, and not a shipping rate of Stripe: a restricted key would
	// need one more permission to create it.
	if req.ShippingLabel != "" {
		li := fmt.Sprintf("line_items[%d]", len(req.Items))
		f.Set(li+"[quantity]", "1")
		f.Set(li+"[price_data][currency]", strings.ToLower(req.Currency))
		f.Set(li+"[price_data][unit_amount]", strconv.Itoa(req.ShippingCents))
		f.Set(li+"[price_data][product_data][name]", req.ShippingLabel)
		meta[metaShipping] = strconv.Itoa(req.ShippingCents)
	}
	for i, c := range p.o.ShippingCountries {
		f.Set(fmt.Sprintf("shipping_address_collection[allowed_countries][%d]", i), c)
	}
	for k, v := range meta {
		f.Set("metadata["+k+"]", v)
		// Copy on the payment: visible in the Stripe dashboard, on the payments side.
		f.Set("payment_intent_data[metadata]["+k+"]", v)
	}

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, p.o.APIBase+"/v1/checkout/sessions", strings.NewReader(f.Encode()))
	if err != nil {
		return app.CheckoutSession{}, err
	}
	httpReq.Header.Set("Authorization", "Bearer "+p.o.SecretKey)
	httpReq.Header.Set("Stripe-Version", checkoutAPIVersion)
	httpReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := p.o.HTTPClient.Do(httpReq)
	if err != nil {
		return app.CheckoutSession{}, fmt.Errorf("%w: %v", app.ErrPaymentUnavailable, err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return app.CheckoutSession{}, fmt.Errorf("%w: %v", app.ErrPaymentUnavailable, err)
	}
	if resp.StatusCode != http.StatusOK {
		var e struct {
			Error struct{ Message string } `json:"error"`
		}
		_ = json.Unmarshal(body, &e)
		return app.CheckoutSession{}, fmt.Errorf("%w: Stripe replied %s: %s", app.ErrPaymentUnavailable, resp.Status, e.Error.Message)
	}
	var s struct{ ID, URL string }
	if err := json.Unmarshal(body, &s); err != nil || s.ID == "" || !strings.HasPrefix(s.URL, "http") {
		return app.CheckoutSession{}, fmt.Errorf("%w: unreadable reply from Stripe", app.ErrPaymentUnavailable)
	}
	return app.CheckoutSession{Ref: s.ID, URL: s.URL}, nil
}

// ---- Webhooks -----------------------------------------------------------------------------

// VerifySignature checks the Stripe-Signature header (“t=…,v1=…”): HMAC-SHA256 of
// “timestamp.content” with the secret of the endpoint, and a recent timestamp.
func (p *Provider) VerifySignature(payload []byte, header string) error {
	var ts int64
	var sigs [][]byte
	for _, part := range strings.Split(header, ",") {
		k, v, _ := strings.Cut(strings.TrimSpace(part), "=")
		switch k {
		case "t":
			ts, _ = strconv.ParseInt(v, 10, 64)
		case "v1":
			if b, err := hex.DecodeString(v); err == nil {
				sigs = append(sigs, b)
			}
		}
	}
	if ts == 0 || len(sigs) == 0 {
		return fmt.Errorf("%w: missing or unreadable Stripe-Signature header", app.ErrInvalidWebhook)
	}
	m := hmac.New(sha256.New, []byte(p.o.WebhookSecret))
	m.Write([]byte(strconv.FormatInt(ts, 10) + "."))
	m.Write(payload)
	want := m.Sum(nil)
	ok := false
	for _, s := range sigs {
		ok = ok || hmac.Equal(s, want)
	}
	if !ok {
		return fmt.Errorf("%w: wrong signature", app.ErrInvalidWebhook)
	}
	if age := p.o.Now().Sub(time.Unix(ts, 0)); age > p.o.Tolerance || age < -p.o.Tolerance {
		return fmt.Errorf("%w: timestamp too far away (%s)", app.ErrInvalidWebhook, age.Round(time.Second))
	}
	return nil
}

// address is an address in Stripe's format.
type address struct {
	Line1      string `json:"line1"`
	Line2      string `json:"line2"`
	PostalCode string `json:"postal_code"`
	City       string `json:"city"`
	Country    string `json:"country"`
}

type shipping struct {
	Name    string  `json:"name"`
	Address address `json:"address"`
}

// session takes over the useful fields of a Checkout session. The delivery address is in
// collected_information since version 2025-03-31 of the API, in shipping_details before: both are
// read, whichever version was chosen for the endpoint.
type session struct {
	ID              string            `json:"id"`
	Mode            string            `json:"mode"`
	PaymentStatus   string            `json:"payment_status"`
	Livemode        bool              `json:"livemode"`
	AmountTotal     int               `json:"amount_total"`
	Currency        string            `json:"currency"`
	Metadata        map[string]string `json:"metadata"`
	CustomerDetails struct {
		Name    string  `json:"name"`
		Email   string  `json:"email"`
		Address address `json:"address"`
	} `json:"customer_details"`
	CollectedInformation struct {
		ShippingDetails *shipping `json:"shipping_details"`
	} `json:"collected_information"`
	ShippingDetails *shipping `json:"shipping_details"`
}

func (p *Provider) ParseWebhook(payload []byte, signature string) (app.Payment, bool, error) {
	if err := p.VerifySignature(payload, signature); err != nil {
		return app.Payment{}, false, err
	}
	var ev struct {
		Type string `json:"type"`
		Data struct {
			Object json.RawMessage `json:"object"`
		} `json:"data"`
	}
	if err := json.Unmarshal(payload, &ev); err != nil {
		return app.Payment{}, false, fmt.Errorf("%w: %v", app.ErrUnexpectedPayment, err)
	}
	// completed: card payment, collected right away; async_payment_succeeded: delayed method (bank
	// transfer…) collected later. The order is born from the collected payment.
	if ev.Type != "checkout.session.completed" && ev.Type != "checkout.session.async_payment_succeeded" {
		return app.Payment{}, false, nil
	}
	var s session
	if err := json.Unmarshal(ev.Data.Object, &s); err != nil {
		return app.Payment{}, false, fmt.Errorf("%w: unreadable session: %v", app.ErrUnexpectedPayment, err)
	}
	// A session without our metadata comes from elsewhere (other software on the same account).
	if s.Mode != "payment" || s.PaymentStatus != "paid" || s.Metadata[metaPortfolio] == "" {
		return app.Payment{}, false, nil
	}
	items, err := paymentItems(s)
	if err != nil {
		return app.Payment{}, false, fmt.Errorf("%w: %v", app.ErrUnexpectedPayment, err)
	}
	shippingCents := 0
	if v, ok := s.Metadata[metaShipping]; ok {
		if shippingCents, err = strconv.Atoi(v); err != nil || shippingCents < 0 {
			return app.Payment{}, false, fmt.Errorf("%w: unreadable shipping costs %q", app.ErrUnexpectedPayment, v)
		}
	}
	ship := s.CollectedInformation.ShippingDetails
	if ship == nil {
		ship = s.ShippingDetails
	}
	if ship == nil {
		ship = &shipping{Name: s.CustomerDetails.Name, Address: s.CustomerDetails.Address}
	}
	name := ship.Name
	if s.CustomerDetails.Name != "" {
		name = s.CustomerDetails.Name
	}
	return app.Payment{
		Provider: p.Name(), Ref: s.ID, Test: !s.Livemode,
		Portfolio: domain.PortfolioID(s.Metadata[metaPortfolio]), Items: items,
		Reservation: domain.ReservationID(s.Metadata[metaReservation]),
		AmountCents: s.AmountTotal, ShippingCents: shippingCents, Currency: strings.ToUpper(s.Currency),
		CustomerName: name, CustomerEmail: s.CustomerDetails.Email,
		Shipping: domain.Address{Name: ship.Name, Line1: ship.Address.Line1, Line2: ship.Address.Line2,
			PostalCode: ship.Address.PostalCode, City: ship.Address.City, Country: ship.Address.Country},
	}, true, nil
}

// paymentItems reads the items from the metadata of the session.
func paymentItems(s session) ([]app.PaymentItem, error) {
	if q, ok := s.Metadata[metaQuantity]; ok {
		// Session from before the cart: one item, unit price derived from the total.
		qty, err := strconv.Atoi(q)
		if err != nil || qty < 1 {
			return nil, fmt.Errorf("quantity %q", q)
		}
		return []app.PaymentItem{{Photo: domain.PhotoID(s.Metadata[metaPhoto]), Product: domain.ProductID(s.Metadata[metaProduct]),
			Quantity: qty, UnitAmountCents: s.AmountTotal / qty}}, nil
	}
	var items []app.PaymentItem
	for i := 0; ; i++ {
		v, ok := s.Metadata[metaItemPrefix+strconv.Itoa(i)]
		if !ok {
			break
		}
		if i == maxItems {
			return nil, fmt.Errorf("more than %d items", maxItems)
		}
		f := strings.Fields(v)
		limited := len(f) == 5 && f[4] == metaLimited
		if len(f) != 4 && !limited {
			return nil, fmt.Errorf("unreadable item %d: %q", i, v)
		}
		qty, err1 := strconv.Atoi(f[2])
		unit, err2 := strconv.Atoi(f[3])
		if err1 != nil || err2 != nil || qty < 1 || unit < 0 {
			return nil, fmt.Errorf("unreadable item %d: %q", i, v)
		}
		photo := domain.PhotoID(f[0])
		if photo == metaBook {
			photo = ""
		}
		items = append(items, app.PaymentItem{Photo: photo, Product: domain.ProductID(f[1]), Quantity: qty, UnitAmountCents: unit, Limited: limited})
	}
	if len(items) == 0 {
		return nil, errors.New("no item")
	}
	return items, nil
}

func hasPrefix(s string, prefixes ...string) bool {
	for _, p := range prefixes {
		if strings.HasPrefix(s, p) && len(s) > len(p) {
			return true
		}
	}
	return false
}

func isLocal(host string) bool {
	return host == "localhost" || host == "127.0.0.1" || host == "::1" || strings.HasSuffix(host, ".localhost")
}
