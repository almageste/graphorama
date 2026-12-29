package web

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/almageste/graphorama/internal/domain"
)

func TestAdminShipping(t *testing.T) {
	f := newAdminFixture(t)
	f.seedPhotos(t)
	ctx := context.Background()
	_ = f.gallery.Shipping.Save(ctx, domain.ShippingGroup{ID: "sg-beta", PortfolioID: "p-beta", Name: "Secret"})
	b := f.browser(t, "alpha.test")
	csrf := b.signIn()
	page := func(path string) string { return b.do("GET", path, nil).Body.String() }
	post := func(path string, form url.Values) (int, string) {
		form.Set("csrf", csrf)
		rec := b.do("POST", path, form)
		return rec.Code, rec.Header().Get("Location") + rec.Body.String()
	}
	if body := page("/admin/shipping"); strings.Contains(body, "Secret") || !strings.Contains(body, "Aucun groupe pour l&#39;instant") {
		t.Error("empty list expected, without the group of beta (F-51)")
	}
	if code, _ := post("/admin/shipping", url.Values{"name": {"Tirages signés"}, "first": {"15"}, "extra": {"5,50"}, "from": {"200"}, "from_price": {"0"}}); code != http.StatusSeeOther {
		t.Fatalf("creation: %d", code)
	}
	list, _ := f.gallery.Shipping.List(ctx, f.alpha.ID)
	if len(list) != 1 || list[0].Group.Rate != (domain.ShippingRate{FirstCents: 1500, ExtraCents: 550}) || list[0].Group.FromCents != 20000 || list[0].Group.FromPriceCents != 0 {
		t.Fatalf("group: %+v", list)
	}
	id := string(list[0].Group.ID)
	if body := page("/admin/shipping"); !strings.Contains(body, "Offert à partir de "+french.Price(20000, "EUR")) || !strings.Contains(body, french.Price(550, "EUR")) {
		t.Error("list: rates missing")
	}
	for name, form := range map[string]url.Values{
		"no name":              {"name": {" "}, "first": {"1"}, "extra": {"1"}},
		"no extra":             {"name": {"X"}, "first": {"1"}, "extra": {""}},
		"amount without price": {"name": {"X"}, "first": {"1"}, "extra": {"1"}, "from": {"35"}},
		"price without amount": {"name": {"X"}, "first": {"1"}, "extra": {"1"}, "from_price": {"3"}},
		"zero amount":          {"name": {"X"}, "first": {"1"}, "extra": {"1"}, "from": {"0"}, "from_price": {"3"}},
	} {
		for _, path := range []string{"/admin/shipping", "/admin/shipping/" + id} {
			if code, body := post(path, form); code != http.StatusUnprocessableEntity || !strings.Contains(body, `role="alert"`) {
				t.Errorf("%s, %s: %d", path, name, code)
			}
		}
	}
	for _, path := range []string{"/admin/shipping/sg-beta", "/admin/shipping/sg-beta/delete"} {
		if code, _ := post(path, url.Values{"name": {"X"}, "first": {"1"}, "extra": {"1"}}); code != http.StatusNotFound {
			t.Errorf("%s, group of another portfolio: %d", path, code)
		}
	}

	// Products: a group, and a rate of their own.
	product := func(group, first, extra string) (int, string) {
		return post("/admin/products", url.Values{"label": {"Tirage signé"}, "kind": {"numbered_print"}, "price": {"90"}, "provider": {"manual"}, "active": {"1"},
			"shipping_group": {group}, "shipping_first": {first}, "shipping_extra": {extra}})
	}
	if code, body := product(id, "12", ""); code != http.StatusUnprocessableEntity || !strings.Contains(body, `value="`+id+`" selected`) || !strings.Contains(body, `name="shipping_first" inputmode="decimal" value="12"`) {
		t.Errorf("half a rate: %d, the input is kept", code)
	}
	if code, body := product("sg-beta", "", ""); code != http.StatusUnprocessableEntity || !strings.Contains(body, "n&#39;existe plus") {
		t.Errorf("group of another portfolio: %d", code)
	}
	if code, _ := product("", "", ""); code != http.StatusSeeOther {
		t.Errorf("product without shipping: %d", code)
	}
	if body := page("/admin/shipping"); !strings.Contains(body, "Produits en vente sans frais de port") {
		t.Error("the product without shipping costs is not pointed out")
	}
	products, _ := f.gallery.Products.List(ctx, f.alpha.ID)
	form := url.Values{"label": {"Tirage signé"}, "kind": {"numbered_print"}, "price": {"90"}, "provider": {"manual"}, "active": {"1"},
		"shipping_group": {id}, "shipping_first": {"12"}, "shipping_extra": {"0"}}
	var signed string
	for _, p := range products {
		if p.Label == "Tirage signé" {
			signed = string(p.ID)
		}
	}
	if code, _ := post("/admin/products/"+signed, form); code != http.StatusSeeOther {
		t.Fatalf("shipping of a product: %d", code)
	}
	if body := page("/admin/products/" + signed); !strings.Contains(body, `value="`+id+`" selected`) || !strings.Contains(body, `name="shipping_first" inputmode="decimal" value="12"`) {
		t.Error("form of the product: shipping missing")
	}
	if body := page("/admin/products"); !strings.Contains(body, "Tirages signés · "+french.Price(1200, "EUR")+", puis Offert") {
		t.Error("list of the products: shipping missing")
	}
	if _, to := post("/admin/shipping/"+id+"/delete", url.Values{}); to != "/admin/shipping/"+id+"?error=products" {
		t.Errorf("deletion of a group in use: %q", to)
	}
	form.Set("shipping_group", "")
	post("/admin/products/"+signed, form)
	if _, to := post("/admin/shipping/"+id+"/delete", url.Values{}); to != "/admin/shipping?ok=deleted" {
		t.Errorf("deletion: %q", to)
	}
}

func TestShippingCostsOfTheBuyer(t *testing.T) {
	f, pay := salesFixture(t)
	ctx := context.Background()
	send := func(r *http.Request, header map[string]string) *httptest.ResponseRecorder {
		r.Host = "localhost"
		for k, v := range header {
			r.Header.Set(k, v)
		}
		w := httptest.NewRecorder()
		f.handler.ServeHTTP(w, r)
		return w
	}
	cartPage := func() string {
		return send(httptest.NewRequest(http.MethodGet, "/cart", nil), withCart("lac:pr2:2")).Body.String()
	}
	if body := get(f.handler, "localhost", "/photos/lac").Body.String(); strings.Contains(body, "de port") {
		t.Error("shipping shown on a site that sets none")
	}
	if body := cartPage(); strings.Contains(body, "Frais de port") {
		t.Error("cart: shipping shown on a site that sets none")
	}
	if err := f.gallery.Shipping.Save(ctx, domain.ShippingGroup{ID: "sg", PortfolioID: "p1", Name: "Labo", Rate: domain.ShippingRate{FirstCents: 590, ExtraCents: 100}}); err != nil {
		t.Fatal(err)
	}
	p, _ := f.gallery.Products.FindByID(ctx, "p1", "pr2")
	p.ShippingGroup = "sg"
	if err := f.gallery.Products.Save(ctx, p); err != nil {
		t.Fatal(err)
	}
	if body := get(f.handler, "localhost", "/photos/lac").Body.String(); !strings.Contains(body, "&#43; "+french.Price(590, "EUR")+" de port") || strings.Count(body, "data-shipping=") != 1 {
		t.Error("photo page: shipping missing")
	}
	if body := cartPage(); !strings.Contains(body, french.Price(690, "EUR")) || !strings.Contains(body, french.Price(13790, "EUR")) || strings.Contains(body, "Labo") {
		t.Error("cart: shipping or total missing, or the name of the group shown")
	}
	w := postForm(f.handler, "/checkout", url.Values{"cart": {"1"}}, withCart("lac:pr2:2"))
	ref := w.Header().Get("Location")[strings.LastIndex(w.Header().Get("Location"), "/")+1:]
	req, ok := pay.Session(ref)
	if !ok || req.ShippingCents != 690 || req.ShippingLabel != "Frais de port" {
		t.Fatalf("payment page: %d, %+v", w.Code, req)
	}
	// The rate can change while the buyer pays: the order keeps what was paid.
	_ = f.gallery.Shipping.Save(ctx, domain.ShippingGroup{ID: "sg", PortfolioID: "p1", Name: "Labo", Rate: domain.ShippingRate{FirstCents: 9000}})
	payload, sig := pay.Notify("paid", ref, "Camille", "c@example.com", domain.Address{Line1: "1 rue", City: "Rennes", Country: "FR"})
	if w := send(httptest.NewRequest(http.MethodPost, "/webhooks/test", strings.NewReader(string(payload))), map[string]string{"Test-Signature": sig}); w.Code != http.StatusOK {
		t.Fatalf("webhook: %d", w.Code)
	}
	orders, _ := f.gallery.Orders.List(ctx, "p1")
	if len(orders) != 1 || orders[0].AmountCents != 13790 || orders[0].ShippingCents != 690 {
		t.Fatalf("order: %+v", orders)
	}
	if body := get(f.handler, "localhost", "/thanks?order="+ref).Body.String(); !strings.Contains(body, "Dont frais de port : "+french.Price(690, "EUR")) {
		t.Error("thank-you page: shipping missing")
	}
}
