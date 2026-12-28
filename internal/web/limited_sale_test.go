package web

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/almageste/graphorama/internal/app"
	"github.com/almageste/graphorama/internal/domain"
	"github.com/almageste/graphorama/themes"
)

// Purchase of a limited print from the photo page to the “Thank you” page (F-71, F-72).
func TestLimitedPurchase(t *testing.T) {
	f, pay := salesFixture(t)
	ctx := context.Background()
	if err := f.gallery.Editions.Create(ctx, domain.Edition{ID: "ed", PortfolioID: "p1", PhotoID: "b", ProductID: "pr2", Size: 1, CreatedAt: time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC)}); err != nil {
		t.Fatal(err)
	}
	photo, err := f.gallery.Photos.FindByID(ctx, "p1", "b")
	if err != nil {
		t.Fatal(err)
	}
	get := func(target string) string {
		target, _, _ = strings.Cut(target, "#")
		r := httptest.NewRequest("GET", target, nil)
		r.Host = "localhost"
		w := httptest.NewRecorder()
		f.handler.ServeHTTP(w, r)
		return w.Body.String()
	}
	buy := func(qty string, header map[string]string) *httptest.ResponseRecorder {
		h := map[string]string{"Sec-Fetch-Site": "same-origin"}
		for k, v := range header {
			h[k] = v
		}
		return postForm(f.handler, "/checkout", url.Values{"photo": {photo.Slug}, "product": {"pr2"}, "quantity": {qty}}, h)
	}
	if body := get("/photos/" + photo.Slug); !strings.Contains(body, "Édition limitée à 1 exemplaire · 1 restant") || !strings.Contains(body, "data-limited") {
		t.Error("photo page: edition missing")
	}
	if loc := buy("2", nil).Header().Get("Location"); !strings.Contains(loc, "purchase=one") || !strings.Contains(get(loc), "au plus un exemplaire") {
		t.Errorf("two copies: %s", loc)
	}
	first := buy("1", nil)
	cookies := first.Result().Cookies()
	if !strings.HasPrefix(first.Header().Get("Location"), "https://paiement.exemple/") || len(cookies) != 1 || cookies[0].Name != buyerCookie || !cookies[0].HttpOnly {
		t.Fatalf("payment page: %d %s, cookies %v", first.Code, first.Header().Get("Location"), cookies)
	}
	if loc := buy("1", nil).Header().Get("Location"); !strings.Contains(loc, "purchase=reserved") || !strings.Contains(get(loc), "Réessayez dans 41 minutes") {
		t.Errorf("second visitor: %s", loc)
	}
	if body := get("/photos/" + photo.Slug); !strings.Contains(body, "dernier exemplaire en cours d&#39;achat") {
		t.Error("photo page: the last print is being bought")
	}
	again := buy("1", map[string]string{"Cookie": buyerCookie + "=" + cookies[0].Value})
	if !strings.HasPrefix(again.Header().Get("Location"), "https://paiement.exemple/") {
		t.Errorf("the first visitor starts again: %s", again.Header().Get("Location"))
	}
	pays := func(ref string) string {
		payload, sig := pay.Notify("paid", ref, "Camille", "camille@example.com", domain.Address{})
		r := httptest.NewRequest("POST", "/webhooks/test", strings.NewReader(string(payload)))
		r.Header.Set("Test-Signature", sig)
		w := httptest.NewRecorder()
		f.handler.ServeHTTP(w, r)
		if w.Code != http.StatusOK {
			t.Fatalf("payment %s: %d", ref, w.Code)
		}
		return get("/thanks?order=" + ref)
	}
	if body := pays("pay_2"); !strings.Contains(body, "Édition limitée, n° 1 sur 1") {
		t.Error("number missing on the “Thank you” page")
	}
	// Their first page is paid as well: no print is left.
	if body := pays("pay_1"); !strings.Contains(body, "pour rembourser ce tirage") {
		t.Error("the buyer is not told about the refund")
	}
	body := get("/photos/" + photo.Slug)
	if !strings.Contains(body, "épuisée") || !strings.Contains(body, `value="pr1"`) || strings.Contains(body, `value="pr2" data-price="6550" data-limited required`) {
		t.Error("sold out: the size stays displayed without purchase, the free one is still for sale")
	}
	if loc := buy("1", nil).Header().Get("Location"); !strings.Contains(loc, "purchase=sold-out") {
		t.Errorf("sold out: %s", loc)
	}
}

// Every text of a limited print, for the photographer and the buyer.
func TestLimitedOrderTexts(t *testing.T) {
	m, err := NewMailTemplates(themes.Default())
	if err != nil {
		t.Fatal(err)
	}
	p := portfolio(t, "p1", "alex", "Photos d'Alex")
	for _, c := range []struct {
		number     int
		to         domain.OrderRecipient
		want, free string
	}{
		{3, domain.RecipientAdmin, "Édition   n° 3 sur 30", "À REMBOURSER"},
		{3, domain.RecipientCustomer, "Édition   n° 3 sur 30", "rembourser"},
		{0, domain.RecipientAdmin, "À REMBOURSER", "n° 0"},
		{0, domain.RecipientCustomer, "Édition   épuisée, à rembourser", "n° 0"},
	} {
		_, text, err := m.OrderMail(c.to, app.OrderMail{Portfolio: p, Order: domain.Order{AmountCents: 6500, Currency: "EUR"}, Items: []app.OrderMailItem{{OrderItemView: app.OrderItemView{
			OrderItem: domain.OrderItem{PhotoTitle: "Lac", ProductLabel: "A3", Quantity: 1, Edition: &domain.OrderEdition{ID: "e", Number: c.number, Size: 30}}}}}})
		if err != nil || !strings.Contains(text, c.want) || strings.Contains(text, c.free) {
			t.Errorf("number %d to %s: %v\n%s", c.number, c.to, err, text)
		}
	}
}

// A single client never holds a whole edition.
func TestReservationsPerClient(t *testing.T) {
	f, _ := salesFixture(t)
	if err := f.gallery.Editions.Create(context.Background(), domain.Edition{ID: "ed", PortfolioID: "p1", PhotoID: "b", ProductID: "pr2", Size: 10,
		CreatedAt: time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC)}); err != nil {
		t.Fatal(err)
	}
	photo, err := f.gallery.Photos.FindByID(context.Background(), "p1", "b")
	if err != nil {
		t.Fatal(err)
	}
	buy := func(cookie string) string {
		return postForm(f.handler, "/checkout", url.Values{"photo": {photo.Slug}, "product": {"pr2"}}, map[string]string{"Cookie": cookie}).Header().Get("Location")
	}
	first := postForm(f.handler, "/checkout", url.Values{"photo": {photo.Slug}, "product": {"pr2"}}, nil).Result().Cookies()[0]
	for i := range reservationLimit - 1 {
		if loc := buy(""); !strings.HasPrefix(loc, "https://paiement.exemple/") {
			t.Fatalf("print %d refused: %s", i+2, loc)
		}
	}
	if loc := buy(""); !strings.Contains(loc, "purchase=too-many") {
		t.Errorf("above the limit: %s", loc)
	}
	if loc := buy(buyerCookie + "=" + first.Value); !strings.HasPrefix(loc, "https://paiement.exemple/") {
		t.Errorf("a buyer who starts again holds no other print: %s", loc)
	}
}
