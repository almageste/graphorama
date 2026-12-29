package web

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/almageste/graphorama/internal/app"
	"github.com/almageste/graphorama/internal/app/memory"
	"github.com/almageste/graphorama/internal/domain"
)

// cartCookieOf returns the cart cookie set by a response (nil if there is none).
func cartCookieOf(w *httptest.ResponseRecorder) *http.Cookie {
	for _, c := range w.Result().Cookies() {
		if c.Name == cartCookie {
			return c
		}
	}
	return nil
}

func withCart(value string) map[string]string {
	return map[string]string{"Cookie": cartCookie + "=" + value, "Sec-Fetch-Site": "same-origin"}
}

func TestCartAdd(t *testing.T) {
	f, _ := salesFixture(t)
	w := postForm(f.handler, "/cart/add", url.Values{"photo": {"lac"}, "product": {"pr2"}, "quantity": {"2"}}, nil)
	c := cartCookieOf(w)
	if w.Code != http.StatusSeeOther || w.Header().Get("Location") != "/photos/lac?cart=added#purchase" || c == nil || c.Value != "lac:pr2:2" ||
		c.Path != "/" || c.HttpOnly || c.SameSite != http.SameSiteLaxMode || c.MaxAge != 30*24*3600 {
		t.Fatalf("addition: %d %q %+v", w.Code, w.Header().Get("Location"), c)
	}
	// Same item: quantities added up, capped at 10; other format: new line.
	w = postForm(f.handler, "/cart/add", url.Values{"photo": {"lac"}, "product": {"pr2"}, "quantity": {"8"}}, withCart("lac:pr2:2"))
	if c := cartCookieOf(w); c == nil || c.Value != "lac:pr2:10" || w.Header().Get("Location") != "/photos/lac?cart=added#purchase" {
		t.Errorf("adding the same item, exactly 10: %q %+v", w.Header().Get("Location"), c)
	}
	// Above 10, the quantity is brought down to 10 and the visitor is told (cart QA, B4).
	w = postForm(f.handler, "/cart/add", url.Values{"photo": {"lac"}, "product": {"pr2"}, "quantity": {"9"}}, withCart("lac:pr2:2"))
	if c := cartCookieOf(w); c == nil || c.Value != "lac:pr2:10" || w.Header().Get("Location") != "/photos/lac?cart=capped#purchase" {
		t.Errorf("adding the same item above 10: %q %+v", w.Header().Get("Location"), c)
	}
	if body := get(f.handler, "localhost", "/photos/lac?cart=capped").Body.String(); !strings.Contains(body, "ramenée à 10") {
		t.Error("missing “quantity brought down to 10” message")
	}
	w = postForm(f.handler, "/cart/add", url.Values{"photo": {"lac"}, "product": {"pr1"}}, withCart("lac:pr2:2"))
	if c := cartCookieOf(w); c == nil || c.Value != "lac:pr2:2|lac:pr1:1" {
		t.Errorf("adding another format: %+v", c)
	}
	for name, form := range map[string]url.Values{
		"€0 format":               {"photo": {"lac"}, "product": {"pr0"}},
		"format of another photo": {"photo": {"aube"}, "product": {"pr2"}},
		"draft photo":             {"photo": {"draft"}, "product": {"pr2"}},
		"quantity 11":             {"photo": {"lac"}, "product": {"pr2"}, "quantity": {"11"}},
	} {
		w := postForm(f.handler, "/cart/add", form, nil)
		if !strings.HasSuffix(w.Header().Get("Location"), "?purchase=format#purchase") || cartCookieOf(w) != nil {
			t.Errorf("%s: %d %q", name, w.Code, w.Header().Get("Location"))
		}
	}
	if w := postForm(f.handler, "/cart/add", url.Values{"photo": {"../admin"}, "product": {"pr2"}}, nil); w.Code != http.StatusBadRequest {
		t.Errorf("slug with a path: %d", w.Code)
	}
	// Adding from another site: refused (Sec-Fetch-Site).
	if w := postForm(f.handler, "/cart/add", url.Values{"photo": {"lac"}, "product": {"pr2"}},
		map[string]string{"Sec-Fetch-Site": "cross-site"}); w.Code != http.StatusForbidden || cartCookieOf(w) != nil {
		t.Errorf("adding from another site: %d", w.Code)
	}
	// Full cart: 20 items at most.
	var full []string
	for i := range 20 {
		full = append(full, "lac:pr"+string(rune('a'+i))+":1")
	}
	w = postForm(f.handler, "/cart/add", url.Values{"photo": {"lac"}, "product": {"pr2"}}, withCart(strings.Join(full, "|")))
	if w.Header().Get("Location") != "/photos/lac?purchase=cart-full#purchase" || cartCookieOf(w) != nil {
		t.Errorf("full cart: %q", w.Header().Get("Location"))
	}
	body := get(f.handler, "localhost", "/photos/lac?cart=added").Body.String()
	if !strings.Contains(body, `Le tirage est dans votre panier. <a class="link" href="/cart">Voir le panier</a>`) {
		t.Error("missing confirmation of the addition")
	}
}

func TestCartPage(t *testing.T) {
	f, _ := salesFixture(t)
	r := httptest.NewRequest(http.MethodGet, "/cart", nil)
	r.Host = "localhost"
	r.AddCookie(&http.Cookie{Name: cartCookie, Value: "lac:pr2:2|lac:pr1:1|lac:pr2:1"})
	w := httptest.NewRecorder()
	f.handler.ServeHTTP(w, r)
	body := w.Body.String()
	if w.Code != http.StatusOK || w.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("code %d, cache %q", w.Code, w.Header().Get("Cache-Control"))
	}
	for _, want := range []string{
		`aria-current="page">Panier<span class="site-cart__count" data-cart-count></span></a>`,
		`<a class="cart__photo link" href="/photos/lac">`,
		"Tirage 30 × 40 · 65,50\u00a0€ l&#39;unité", `<option value="3" selected>3</option>`, "196,50\u00a0€",
		`Total · 4 tirages`, "1\u202f446,50\u00a0€",
		`<input type="hidden" name="cart" value="1">`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("missing: %s", want)
		}
	}
	// Duplicates grouped: the cart read again replaces the cookie.
	if c := cartCookieOf(w); c == nil || c.Value != "lac:pr2:3|lac:pr1:1" {
		t.Errorf("cart rewritten: %+v", c)
	}

	// Unavailable or unreadable items: removed, with a message.
	r = httptest.NewRequest(http.MethodGet, "/cart", nil)
	r.Host = "localhost"
	r.AddCookie(&http.Cookie{Name: cartCookie, Value: "draft:pr2:1|lac:pr0:1|any:thing|lac:pr2:99|lac:pr2:1"})
	w = httptest.NewRecorder()
	f.handler.ServeHTTP(w, r)
	if c := cartCookieOf(w); c == nil || c.Value != "lac:pr2:1" || !strings.Contains(w.Body.String(), "ont été retirés du panier") {
		t.Errorf("items removed: %+v", c)
	}

	// Empty cart.
	body = get(f.handler, "localhost", "/cart").Body.String()
	if !strings.Contains(body, "Votre panier est vide.") || strings.Contains(body, `name="cart"`) {
		t.Error("empty cart")
	}
	// Without online sales, neither page nor link.
	closed := galleryFixture(t)
	if w := get(closed.handler, "localhost", "/cart"); w.Code != http.StatusNotFound || strings.Contains(get(closed.handler, "localhost", "/").Body.String(), "/cart") {
		t.Errorf("sales closed: %d", w.Code)
	}
}

func TestCartUpdate(t *testing.T) {
	f, _ := salesFixture(t)
	w := postForm(f.handler, "/cart/update", url.Values{"photo": {"lac"}, "product": {"pr1"}, "quantity": {"4"}}, withCart("lac:pr2:2|lac:pr1:1"))
	if c := cartCookieOf(w); w.Header().Get("Location") != "/cart" || c == nil || c.Value != "lac:pr2:2|lac:pr1:4" {
		t.Errorf("quantity: %q %+v", w.Header().Get("Location"), c)
	}
	w = postForm(f.handler, "/cart/update", url.Values{"photo": {"lac"}, "product": {"pr2"}, "quantity": {"0"}}, withCart("lac:pr2:2|lac:pr1:1"))
	if c := cartCookieOf(w); w.Header().Get("Location") != "/cart?cart=removed" || c == nil || c.Value != "lac:pr1:1" {
		t.Errorf("removal: %q %+v", w.Header().Get("Location"), c)
	}
	w = postForm(f.handler, "/cart/update", url.Values{"photo": {"lac"}, "product": {"pr1"}, "quantity": {"0"}}, withCart("lac:pr1:1"))
	if c := cartCookieOf(w); c == nil || c.MaxAge >= 0 {
		t.Errorf("last item removed: the cookie must be deleted: %+v", c)
	}
	if w := postForm(f.handler, "/cart/update", url.Values{"photo": {"lac"}, "product": {"pr1"}, "quantity": {"11"}}, withCart("lac:pr1:1")); w.Code != http.StatusBadRequest {
		t.Errorf("quantity 11: %d", w.Code)
	}
}

func TestCartCheckout(t *testing.T) {
	f, pay := salesFixture(t)
	w := postForm(f.handler, "/checkout", url.Values{"cart": {"1"}}, withCart("lac:pr2:2|lac:pr1:1"))
	if w.Code != http.StatusSeeOther || w.Header().Get("Location") != "https://paiement.exemple/pay_1" {
		t.Fatalf("code %d, Location %q", w.Code, w.Header().Get("Location"))
	}
	req, _ := pay.Session("pay_1")
	if len(req.Items) != 2 || req.Items[0].Quantity != 2 || req.Items[1].Product != "pr1" || req.Items[1].UnitAmountCents != 125000 ||
		req.SuccessURL != "https://photos.alex.example/thanks?order={CHECKOUT_SESSION_ID}&cart=empty" || req.CancelURL != "https://photos.alex.example/cart" {
		t.Errorf("request: %+v", req)
	}
	for name, c := range map[string]struct{ cart, location string }{
		"empty cart":               {"", "/cart?purchase=empty"},
		"item no longer available": {"lac:pr2:1|brouillon:pr2:1", "/cart?purchase=cart"},
	} {
		w := postForm(f.handler, "/checkout", url.Values{"cart": {"1"}}, withCart(c.cart))
		if w.Code != http.StatusSeeOther || w.Header().Get("Location") != c.location {
			t.Errorf("%s: %d %q", name, w.Code, w.Header().Get("Location"))
		}
	}
	body := get(f.handler, "localhost", "/cart?purchase=cart").Body.String()
	if !strings.Contains(body, "Un article du panier n&#39;est plus disponible") {
		t.Error("missing cart error message")
	}

	// Return from the cart payment: the cart is emptied; after a direct purchase, it stays.
	r := httptest.NewRequest(http.MethodGet, "/thanks?order=pay_1&cart=empty", nil)
	r.Host = "localhost"
	w = httptest.NewRecorder()
	f.handler.ServeHTTP(w, r)
	if c := cartCookieOf(w); c == nil || c.MaxAge >= 0 {
		t.Errorf("cart not emptied: %+v", c)
	}
	r = httptest.NewRequest(http.MethodGet, "/thanks?order=pay_1", nil)
	r.Host = "localhost"
	w = httptest.NewRecorder()
	f.handler.ServeHTTP(w, r)
	if c := cartCookieOf(w); c != nil {
		t.Errorf("cart emptied after a direct purchase: %+v", c)
	}
}

// "Order" on the page of a photo never forgets the items already in the cart (F-40).
func TestOrderWithCart(t *testing.T) {
	f, pay := salesFixture(t)
	order := func(cart, product, qty string) *httptest.ResponseRecorder {
		return postForm(f.handler, "/checkout", url.Values{"photo": {"lac"}, "product": {product}, "quantity": {qty}}, withCart(cart))
	}
	for name, c := range map[string]struct{ cart, product, qty, want string }{
		"other item":                 {"lac:pr1:1", "pr2", "2", "lac:pr1:1|lac:pr2:2"},
		"just added, then ordered":   {"lac:pr2:1", "pr2", "1", "lac:pr2:1"},
		"same item, higher quantity": {"lac:pr2:1", "pr2", "3", "lac:pr2:3"},
		"same item, lower quantity":  {"lac:pr2:3", "pr2", "1", "lac:pr2:3"},
	} {
		w := order(c.cart, c.product, c.qty)
		if got := cartCookieOf(w); w.Code != http.StatusSeeOther || w.Header().Get("Location") != "/cart?cart=together" || got == nil || got.Value != c.want {
			t.Errorf("%s: %d %q %+v", name, w.Code, w.Header().Get("Location"), got)
		}
	}
	if _, ok := pay.Session("pay_1"); ok {
		t.Error("a payment page was opened before the cart was checked")
	}
	var full []string
	for i := range domain.MaxCartLines - 1 {
		full = append(full, "lac:pr"+string(rune('a'+i))+":1")
	}
	for name, c := range map[string]struct{ cart, product, qty, location string }{
		"invalid quantity":    {"lac:pr1:1", "pr2", "11", "/photos/lac?purchase=format#purchase"},
		"format not on offer": {"lac:pr1:1", "pr0", "1", "/photos/lac?purchase=format#purchase"},
		"full cart":           {strings.Join(full, "|") + "|lac:pr1:1", "pr2", "1", "/photos/lac?purchase=cart-full#purchase"},
		"nothing left in it":  {"draft:pr2:1", "pr2", "1", "https://paiement.exemple/pay_1"},
	} {
		if w := order(c.cart, c.product, c.qty); w.Header().Get("Location") != c.location || cartCookieOf(w) != nil {
			t.Errorf("%s: %q", name, w.Header().Get("Location"))
		}
	}
	if body := get(f.handler, "localhost", "/cart?cart=together").Body.String(); !strings.Contains(body, "Votre panier contenait déjà des articles") {
		t.Error("missing message on the cart page")
	}
}

func TestCartCount(t *testing.T) {
	// The menu counter only counts prints that can still be ordered (cart QA, B3).
	f, _ := salesFixture(t)
	r := httptest.NewRequest(http.MethodGet, "/cart/count", nil)
	r.Host = "localhost"
	r.AddCookie(&http.Cookie{Name: cartCookie, Value: "lac:pr2:2|brouillon:pr2:3|lac:pr1:1"})
	w := httptest.NewRecorder()
	f.handler.ServeHTTP(w, r)
	if w.Code != http.StatusOK || w.Body.String() != `{"prints":3}` || w.Header().Get("Cache-Control") != "no-store" ||
		w.Header().Get("Content-Type") != "application/json" {
		t.Errorf("%d %q %q", w.Code, w.Body.String(), w.Header().Get("Cache-Control"))
	}
	if c := cartCookieOf(w); c == nil || c.Value != "lac:pr2:2|lac:pr1:1" {
		t.Errorf("cart read again: %+v", c)
	}
	if body := get(f.handler, "localhost", "/cart/count").Body.String(); body != `{"prints":0}` {
		t.Errorf("without a cart: %s", body)
	}
}

func TestPhotoPageAddToCart(t *testing.T) {
	f, _ := salesFixture(t)
	body := get(f.handler, "localhost", "/photos/lac").Body.String()
	if !strings.Contains(body, `formaction="/cart/add">Ajouter au panier</button>`) || !strings.Contains(body, `href="/cart"`) {
		t.Error("missing “Add to cart” button or menu link")
	}
}

func TestReadCart(t *testing.T) {
	r := httptest.NewRequest(http.MethodGet, "/", nil)
	var entries []string
	for range 50 {
		entries = append(entries, "lac:pr2:1")
	}
	r.AddCookie(&http.Cookie{Name: cartCookie, Value: strings.Join(entries, "|")})
	if n := len(readCart(r)); n != maxCartEntries {
		t.Errorf("%d entries read, %d at most", n, maxCartEntries)
	}
}

// brokenPhotos fails as soon as a photo is looked up.
type brokenPhotos struct{ app.PhotoRepository }

func (brokenPhotos) FindPublishedBySlug(context.Context, domain.PortfolioID, string) (domain.Photo, error) {
	return domain.Photo{}, errors.New("outage")
}

// The payment page and the error page speak the language of the portfolio, not that of the
// browser (F-55).
func TestSalesInPortfolioLanguage(t *testing.T) {
	f, pay := salesFixture(t)
	english := domain.PortfolioSettings{Locale: domain.LocaleEnglish}
	if err := f.portfolios.SaveSettings(context.Background(), "p1", english); err != nil {
		t.Fatal(err)
	}
	postForm(f.handler, "/checkout", url.Values{"cart": {"1"}}, withCart("lac:pr2:1"))
	postForm(f.handler, "/checkout", url.Values{"photo": {"lac"}, "product": {"pr2"}}, nil)
	for _, ref := range []string{"pay_1", "pay_2"} {
		if req, _ := pay.Session(ref); req.Locale != domain.LocaleEnglish {
			t.Errorf("%s: payment page in %q", ref, req.Locale)
		}
	}

	broken := newFixtureWith(t, func(o *Options, g memory.Gallery) {
		o.Checkout = &app.StartCheckout{Photos: g.Photos, Payments: memory.Payments{Provider: pay}}
		o.Cart = &app.ShowCart{Photos: brokenPhotos{g.Photos}}
	}, portfolio(t, "p1", "alex", "Photos d'Alex"))
	if err := broken.portfolios.SaveSettings(context.Background(), "p1", english); err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest(http.MethodGet, "/cart", nil)
	r.Header.Set("Accept-Language", "fr")
	r.Header.Set("Cookie", withCart("lac:pr2:1")["Cookie"])
	w := httptest.NewRecorder()
	broken.handler.ServeHTTP(w, r)
	if w.Code != http.StatusInternalServerError || !strings.Contains(w.Body.String(), "Something went wrong") {
		t.Errorf("error page: %d, not in English", w.Code)
	}
}
