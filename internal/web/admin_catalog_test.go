package web

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/almageste/graphorama/internal/domain"
)

func TestAdminProducts(t *testing.T) {
	f := newAdminFixture(t)
	f.seedPhotos(t)
	b := f.browser(t, "alpha.test")
	csrf := b.signIn()
	ctx := context.Background()
	other := domain.Product{ID: "pr-beta", PortfolioID: "p-beta", Kind: domain.ProductPrint, Label: "Secret", Provider: "manual", PriceCents: 100, Currency: "EUR", Active: true}
	_ = f.gallery.Products.Save(ctx, other)

	body := b.do("GET", "/admin/products", nil).Body.String()
	if !strings.Contains(body, "Aucun produit") || strings.Contains(body, "Secret") || !strings.Contains(body, `href="/admin/products"`) {
		t.Error("empty catalog expected, without the product of beta")
	}
	rec := b.do("POST", "/admin/products", url.Values{"csrf": {csrf}, "label": {" Tirage  A3, papier mat "}, "kind": {"print"}, "price": {"65,50"},
		"provider": {"gelato"}, "provider_ref": {"flat_a3_mat"}, "active": {"1"}})
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("creation: %d %s", rec.Code, rec.Body)
	}
	list, _ := f.gallery.Products.List(ctx, f.alpha.ID)
	if len(list) != 1 || list[0].Label != "Tirage A3, papier mat" || list[0].PriceCents != 6550 || list[0].Provider != "gelato" || !list[0].Active {
		t.Fatalf("product: %+v", list)
	}
	id := string(list[0].ID)
	body = b.do("GET", "/admin/products?ok=created", nil).Body.String()
	for _, want := range []string{"Tirage A3, papier mat", french.Price(6550, "EUR"), "Gelato", "flat_a3_mat", "En vente", "Produit ajouté"} {
		if !strings.Contains(body, want) {
			t.Errorf("list: missing %q", want)
		}
	}
	// Input errors: what was entered is kept.
	for name, c := range map[string]struct {
		form url.Values
		want string
	}{
		"price":   {url.Values{"label": {"X"}, "kind": {"print"}, "price": {"twelve"}, "provider": {"manual"}}, "Le prix s&#39;écrit en euros"},
		"libellé": {url.Values{"label": {" "}, "kind": {"print"}, "price": {"12"}, "provider": {"manual"}}, "Le libellé est obligatoire"},
		"type":    {url.Values{"label": {"X"}, "kind": {"poster"}, "price": {"12"}, "provider": {"manual"}}, "Type de produit inconnu"},
		"lab":     {url.Values{"label": {"X"}, "kind": {"print"}, "price": {"12"}, "provider": {"prodigi"}}, "Fournisseur d&#39;impression inconnu"},
	} {
		c.form.Set("csrf", csrf)
		rec := b.do("POST", "/admin/products", c.form)
		if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), c.want) {
			t.Errorf("%s: %d", name, rec.Code)
		}
	}
	if rec := b.do("POST", "/admin/products", url.Values{"csrf": {csrf}, "label": {"Mon tirage"}, "kind": {"print"}, "price": {"abc"}, "provider": {"manual"}}); !strings.Contains(rec.Body.String(), `value="Mon tirage"`) || !strings.Contains(rec.Body.String(), `value="abc"`) {
		t.Error("input lost")
	}
	// Changing the price: the public site follows (photo for sale).
	_ = f.gallery.Photos.SetProducts(ctx, f.alpha.ID, "ph-lac", []domain.ProductID{domain.ProductID(id)})
	if body := b.do("GET", "/admin/products/"+id, nil).Body.String(); !strings.Contains(body, `value="65,50"`) || !strings.Contains(body, "Proposé sur 1 photo") {
		t.Error("product page")
	}
	rec = b.do("POST", "/admin/products/"+id, url.Values{"csrf": {csrf}, "label": {"Tirage A3, papier mat"}, "kind": {"print"}, "price": {"70"}, "provider": {"manual"}, "active": {"1"}})
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("change: %d", rec.Code)
	}
	if body := b.do("GET", "/photos/lac-d-automne", nil).Body.String(); !strings.Contains(body, french.Price(7000, "EUR")) || strings.Contains(body, "65,50") {
		t.Error("the public price did not follow")
	}
	// Taking off sale: disappears from the site.
	b.do("POST", "/admin/products/"+id, url.Values{"csrf": {csrf}, "label": {"Tirage A3, papier mat"}, "kind": {"print"}, "price": {"70"}, "provider": {"manual"}})
	if body := b.do("GET", "/photos/lac-d-automne", nil).Body.String(); strings.Contains(body, "A3 print") {
		t.Error("product taken off sale still shown")
	}
	// Other portfolio.
	for _, m := range []string{"GET", "POST"} {
		if rec := b.do(m, "/admin/products/pr-beta", url.Values{"csrf": {csrf}, "label": {"Stolen"}, "kind": {"print"}, "price": {"1"}, "provider": {"manual"}}); rec.Code != http.StatusNotFound {
			t.Errorf("%s product of beta: %d", m, rec.Code)
		}
	}
	if rec := b.do("POST", "/admin/products/pr-beta/delete", url.Values{"csrf": {csrf}}); rec.Code != http.StatusNotFound {
		t.Errorf("deletion of the product of beta: %d", rec.Code)
	}
	if p, _ := f.gallery.Products.FindByID(ctx, "p-beta", "pr-beta"); p.Label != "Secret" {
		t.Error("product of beta changed")
	}
	// Ordered product: deletion refused.
	f.order(t, "ph-lac", domain.ProductID(id), "cs_1")
	rec = b.do("POST", "/admin/products/"+id+"/delete", url.Values{"csrf": {csrf}})
	if rec.Header().Get("Location") != "/admin/products/"+id+"?error=orders" {
		t.Errorf("deletion of an ordered product: %s", rec.Header().Get("Location"))
	}
	if body := b.do("GET", rec.Header().Get("Location"), nil).Body.String(); !strings.Contains(body, "figure dans des commandes") {
		t.Error("missing refusal message")
	}
}

func TestAdminProductDeleteAndPhoto(t *testing.T) {
	f := newAdminFixture(t)
	f.seedPhotos(t)
	b := f.browser(t, "alpha.test")
	csrf := b.signIn()
	ctx := context.Background()
	for _, p := range []domain.Product{
		{ID: "pr-a4", PortfolioID: f.alpha.ID, Kind: domain.ProductPrint, Label: "Tirage A4", Provider: "manual", PriceCents: 4000, Currency: "EUR", Active: true},
		{ID: "pr-a3", PortfolioID: f.alpha.ID, Kind: domain.ProductPrint, Label: "A3 print", Provider: "manual", PriceCents: 6500, Currency: "EUR", Active: true},
	} {
		_ = f.gallery.Products.Save(ctx, p)
	}
	form := func(products ...string) url.Values {
		v := url.Values{"csrf": {csrf}, "title": {"Lac d'automne"}, "status": {"published"}, "position": {"0"}, "products_shown": {"1"}}
		v["products"] = products
		return v
	}
	// Page of a photo for sale: checkboxes.
	body := b.do("GET", "/admin/photos/ph-lac", nil).Body.String()
	if !strings.Contains(body, `name="products" value="pr-a4"`) || !strings.Contains(body, french.Price(4000, "EUR")) {
		t.Fatal("products missing from the page")
	}
	if rec := b.do("POST", "/admin/photos/ph-lac", form("pr-a4", "pr-a3")); rec.Code != http.StatusSeeOther {
		t.Fatalf("save: %d %s", rec.Code, rec.Body)
	}
	pub := b.do("GET", "/photos/lac-d-automne", nil).Body.String()
	if !strings.Contains(pub, "Tirage A4") || !strings.Contains(pub, "A3 print") {
		t.Error("products missing from the public page")
	}
	if body := b.do("GET", "/admin/photos/ph-lac", nil).Body.String(); !strings.Contains(body, `value="pr-a3" checked`) {
		t.Error("box not ticked after saving")
	}
	// Untick everything.
	b.do("POST", "/admin/photos/ph-lac", form())
	if ids, _ := f.gallery.Photos.ProductIDsOf(ctx, f.alpha.ID, "ph-lac"); len(ids) != 0 {
		t.Errorf("remaining products: %v", ids)
	}
	// Photo without a print file: refused.
	if body := b.do("GET", "/admin/photos/ph-givre", nil).Body.String(); !strings.Contains(body, "Pas de fichier d&#39;impression") && !strings.Contains(body, "Pas de fichier d'impression") {
		t.Error("missing warning for a photo without a print file")
	}
	rec := b.do("POST", "/admin/photos/ph-givre", url.Values{"csrf": {csrf}, "title": {"First frost"}, "status": {"hidden"}, "position": {"0"}, "products_shown": {"1"}, "products": {"pr-a4"}})
	if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), "fichier d&#39;impression") {
		t.Errorf("product on a photo without a print file: %d", rec.Code)
	}
	// Product of another portfolio.
	_ = f.gallery.Products.Save(ctx, domain.Product{ID: "pr-beta", PortfolioID: "p-beta", Kind: domain.ProductPrint, Label: "B", Provider: "manual", Currency: "EUR"})
	if rec := b.do("POST", "/admin/photos/ph-lac", form("pr-beta")); rec.Code != http.StatusUnprocessableEntity {
		t.Errorf("product of beta: %d", rec.Code)
	}
	// Deleting a product: it leaves the photos.
	b.do("POST", "/admin/photos/ph-lac", form("pr-a4"))
	if rec := b.do("POST", "/admin/products/pr-a4/delete", url.Values{"csrf": {csrf}}); rec.Header().Get("Location") != "/admin/products?ok=deleted" {
		t.Fatalf("deletion: %s", rec.Header().Get("Location"))
	}
	if strings.Contains(b.do("GET", "/photos/lac-d-automne", nil).Body.String(), "Tirage A4") {
		t.Error("deleted product still for sale")
	}
	// Without the products_shown field (old page), the products do not change.
	b.do("POST", "/admin/photos/ph-lac", form("pr-a3"))
	b.do("POST", "/admin/photos/ph-lac", url.Values{"csrf": {csrf}, "title": {"Lac d'automne"}, "status": {"published"}, "position": {"0"}})
	if ids, _ := f.gallery.Photos.ProductIDsOf(ctx, f.alpha.ID, "ph-lac"); len(ids) != 1 {
		t.Errorf("products cleared without the field: %v", ids)
	}
}
