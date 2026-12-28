package gelato

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"github.com/almageste/graphorama/internal/adapters/gelato/gelatotest"
	"github.com/almageste/graphorama/internal/app"
	"github.com/almageste/graphorama/internal/contracttest"
	"github.com/almageste/graphorama/internal/domain"
)

const testSecret = "signing-secret"

type sim struct{ *gelatotest.Server }

func (s sim) Produce(ref string) { s.Advance(ref, "printed", "", "") }
func (s sim) Ship(ref string, p domain.Shipment) {
	s.Advance(ref, "shipped", p.TrackingCode, p.TrackingURL)
}
func (s sim) Notification(ref string) ([]byte, string) {
	payload := s.Event(ref)
	if ref == "" {
		payload = []byte(`{"event":"catalog_product_stock_availability_updated"}`)
	}
	return payload, s.Signed(payload)
}
func (s sim) Signed(payload []byte) string { return gelatotest.Sign(testSecret, payload) }
func (s sim) SetLoseReplies(lose bool)     { s.LoseReplies = lose }
func (s sim) PrintIn(country string) {
	s.PrintsIn = func(string) string { return country }
}
func (s sim) Files(reference string) map[string]string {
	out := map[string]string{}
	for _, o := range s.Orders() {
		if o.OrderReferenceID == reference {
			for _, it := range o.Items {
				out[it.ItemReferenceID] = it.Files[0].URL
			}
		}
	}
	return out
}

func newFake(t *testing.T) (*Provider, *gelatotest.Server) {
	t.Helper()
	fake := &gelatotest.Server{APIKey: "key-1"}
	srv := httptest.NewServer(fake)
	t.Cleanup(srv.Close)
	p, err := New(Options{APIKey: "key-1", WebhookSecret: testSecret, APIBase: srv.URL})
	if err != nil {
		t.Fatal(err)
	}
	return p, fake
}

func TestContract(t *testing.T) {
	contracttest.PrintProvider(t, func(t *testing.T) (app.PrintProvider, contracttest.PrintSimulator) {
		p, fake := newFake(t)
		return p, sim{fake}
	})
}

// A book (F-44): its number of pages goes with it, and its country comes from a quote (F-77).
func TestBook(t *testing.T) {
	ctx := context.Background()
	p, fake := newFake(t)
	req := app.PrintRequest{Reference: "o-1", Draft: true, Currency: "EUR", Email: "camille@example.com",
		Shipping: domain.Address{Name: "Camille Rivière", Line1: "12 rue des Lilas", PostalCode: "35000", City: "Rennes", Country: "FR"},
		Items: []app.PrintItem{{Reference: "1", Product: "softcover_200x200", Quantity: 1, FileURL: "https://files.example.com/a", Pages: 33},
			{Reference: "2", Product: "hardcover_210x280", Quantity: 1, FileURL: "https://files.example.com/b", Pages: 33},
			{Reference: "3", Product: "poster_a3", Quantity: 1, FileURL: "https://files.example.com/c"}}}
	got, err := p.Countries(ctx, req)
	if err != nil || !reflect.DeepEqual(got, map[string]string{"1": "FR", "2": "DE", "3": "FR"}) {
		t.Errorf("countries: %v, %v", got, err)
	}
	if n := len(fake.Orders()); n != 0 {
		t.Errorf("a quote created %d orders", n)
	}
	if _, err := p.Create(ctx, req); err != nil {
		t.Fatal(err)
	}
	// 30 inner pages: 33 pages in the PDF, 34 for Gelato.
	if o := fake.Orders()[0]; o.Items[0].PageCount != 34 || o.Items[2].PageCount != 0 {
		t.Errorf("page counts: %+v", o.Items)
	}
	req.Items[0].Product = "softcover_undelivered"
	if _, err := p.Countries(ctx, req); !errors.Is(err, app.ErrPrintRefused) {
		t.Errorf("book without a carrier: %v", err)
	}
	req.Shipping.City = ""
	if _, err := p.Countries(ctx, req); !errors.Is(err, app.ErrPrintAddress) {
		t.Errorf("incomplete address: %v", err)
	}
}

func TestRefusedKey(t *testing.T) {
	p, fake := newFake(t)
	fake.APIKey = "key-2"
	if err := p.Check(context.Background()); !errors.Is(err, app.ErrPrintKey) || strings.Contains(err.Error(), "key-1") {
		t.Errorf("refused key: %v", err)
	}
	for _, key := range []string{"", "a b", "clé"} {
		if _, err := New(Options{APIKey: key}); !errors.Is(err, app.ErrPrintKey) {
			t.Errorf("%q: %v", key, err)
		}
	}
	if _, err := New(Options{APIKey: "k", APIBase: "http://gelato.example.com"}); err == nil {
		t.Error("API over http accepted")
	}
}

// The key never follows a redirection to another host.
func TestNoRedirection(t *testing.T) {
	leaked := false
	other := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { leaked = r.Header.Get("X-API-KEY") != "" }))
	defer other.Close()
	srv := httptest.NewServer(http.RedirectHandler(other.URL, http.StatusTemporaryRedirect))
	defer srv.Close()
	p, err := New(Options{APIKey: "k", APIBase: srv.URL})
	if err != nil {
		t.Fatal(err)
	}
	if err := p.Check(context.Background()); !errors.Is(err, app.ErrPrintUnavailable) || leaked {
		t.Errorf("redirection: %v, leaked: %v", err, leaked)
	}
}

// Without a signing secret, an empty one must not validate anything.
func TestNoWebhookSecret(t *testing.T) {
	p, err := New(Options{APIKey: "k"})
	if err != nil {
		t.Fatal(err)
	}
	payload := []byte(`{"event":"order_status_updated","orderId":"1"}`)
	if _, err := p.ParseWebhook(payload, gelatotest.Sign("", payload)); !errors.Is(err, app.ErrInvalidWebhook) {
		t.Errorf("empty secret: %v", err)
	}
}

func TestShippingAddress(t *testing.T) {
	base := domain.Address{Name: "Camille Rivière", Line1: "12 rue des Lilas", PostalCode: "35000", City: "Rennes", Country: "fr"}
	with := func(f func(*domain.Address)) domain.Address { a := base; f(&a); return a }
	for name, c := range map[string]struct {
		in   domain.Address
		want address
		bad  []string
	}{
		"usual": {in: base, want: address{FirstName: "Camille", LastName: "Rivière", AddressLine1: "12 rue des Lilas"}},
		"long name": {in: with(func(a *domain.Address) { a.Name = "Marie Charlotte de La Rochefoucauld" }),
			want: address{FirstName: "Marie Charlotte", LastName: "de La Rochefoucauld", AddressLine1: "12 rue des Lilas"}},
		"line continued": {in: with(func(a *domain.Address) { a.Line1 = "128 bis avenue du Général de Gaulle, bâtiment B" }),
			want: address{FirstName: "Camille", LastName: "Rivière", AddressLine1: "128 bis avenue du Général de", AddressLine2: "Gaulle, bâtiment B"}},
		"single name":        {in: with(func(a *domain.Address) { a.Name = "Camille" }), bad: []string{"name"}},
		"endless name":       {in: with(func(a *domain.Address) { a.Name = "Camille " + strings.Repeat("x", 26) }), bad: []string{"name"}},
		"second line in use": {in: with(func(a *domain.Address) { a.Line1, a.Line2 = strings.Repeat("rue ", 10), "Bâtiment B" }), bad: []string{"line1"}},
		"several": {in: with(func(a *domain.Address) { a.City, a.Country, a.Line2 = "", "France", strings.Repeat("x", 36) }),
			bad: []string{"line2", "city", "country"}},
	} {
		got, err := shippingAddress(c.in, "a@example.com")
		if c.bad != nil {
			var e *app.PrintAddressError
			if !errors.As(err, &e) || !reflect.DeepEqual(e.Fields, c.bad) {
				t.Errorf("%s: %v, want %v", name, err, c.bad)
			}
			continue
		}
		c.want.City, c.want.PostCode, c.want.Country, c.want.Email = "Rennes", "35000", "FR", "a@example.com"
		if err != nil || got != c.want {
			t.Errorf("%s: %+v, %v", name, got, err)
		}
	}
}
