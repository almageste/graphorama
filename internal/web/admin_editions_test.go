package web

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/almageste/graphorama/internal/domain"
)

func TestAdminEditions(t *testing.T) {
	f := newAdminFixture(t)
	f.seedPhotos(t)
	ctx := context.Background()
	for _, p := range []domain.Product{
		{ID: "pr-small", PortfolioID: f.alpha.ID, Kind: domain.ProductNumbered, Label: "20 × 30", PriceCents: 4000, Currency: "EUR", Active: true},
		{ID: "pr-large", PortfolioID: f.alpha.ID, Kind: domain.ProductNumbered, Label: "40 × 60", PriceCents: 9000, Currency: "EUR", Active: true},
		{ID: "pr-free", PortfolioID: f.alpha.ID, Kind: domain.ProductPrint, Label: "A4", PriceCents: 3000, Currency: "EUR", Active: true},
		{ID: "pr-mug", PortfolioID: f.alpha.ID, Kind: domain.ProductObject, Label: "Mug", PriceCents: 1800, Currency: "EUR", Active: true},
	} {
		if err := f.gallery.Products.Save(ctx, p); err != nil {
			t.Fatal(err)
		}
	}
	b := f.browser(t, "alpha.test")
	csrf := b.signIn()
	page := func(path string) string { return b.do("GET", path, nil).Body.String() }
	post := func(path string, form url.Values) string {
		t.Helper()
		form.Set("csrf", csrf)
		rec := b.do("POST", path, form)
		if rec.Code != http.StatusSeeOther {
			t.Fatalf("%s: %d", path, rec.Code)
		}
		return rec.Header().Get("Location")
	}
	const photo, public = "/admin/photos/ph-lac", "/photos/lac-d-automne"
	if strings.Contains(page(photo), `id="editions"`) {
		t.Error("editions offered for a photo without prints")
	}
	if err := f.gallery.Photos.SetProducts(ctx, f.alpha.ID, "ph-lac", []domain.ProductID{"pr-small", "pr-large", "pr-free", "pr-mug"}); err != nil {
		t.Fatal(err)
	}
	if body := page(photo); !strings.Contains(body, `<option value="pr-small">`) || strings.Contains(body, `<option value="pr-mug">`) || strings.Contains(body, `<option value="pr-free">`) ||
		strings.Count(body, "caché tant que") != 2 {
		t.Error("only the numbered prints are expected in the list, and said to be hidden")
	}
	if body := page(public); strings.Contains(body, "20 × 30") || !strings.Contains(body, "A4") {
		t.Error("a numbered print is shown without an edition")
	}
	for want, form := range map[string]url.Values{
		"edition=size":    {"product": {"pr-small"}, "size": {"many"}},
		"edition=product": {"product": {"pr-mug"}, "size": {"3"}},
	} {
		if loc := post(photo+"/editions", form); !strings.HasSuffix(loc, want) || !strings.Contains(page(loc), "admin-error") {
			t.Errorf("%v: %s", form, loc)
		}
	}
	post(photo+"/editions", url.Values{"product": {"pr-small"}, "size": {"30"}, "signed": {"1"}})
	if strings.Contains(page(photo), "art. 98 A") {
		t.Error("reminder of the 30 prints below the limit")
	}
	if loc := post(photo+"/editions", url.Values{"product": {"pr-small"}, "size": {"5"}}); !strings.HasSuffix(loc, "edition=duplicate") {
		t.Errorf("same size twice: %s", loc)
	}
	post(photo+"/editions", url.Values{"product": {"pr-large"}, "size": {"2"}})
	if !strings.Contains(page(photo), "art. 98 A") {
		t.Error("30 + 2 prints: reminder missing")
	}
	body := page(public)
	for _, want := range []string{"Édition limitée à 30 exemplaires · signés · 30 restants", "Édition limitée à 2 exemplaires · 2 restants"} {
		if !strings.Contains(body, want) {
			t.Errorf("public page: missing %q", want)
		}
	}
	if n := strings.Count(body, "Édition limitée"); n != 2 {
		t.Errorf("%d limited sizes, want 2: A4 and the mug stay free", n)
	}

	list, _ := f.gallery.Editions.ListByPhoto(ctx, f.alpha.ID, "ph-lac")
	small, large := "/admin/editions/"+string(list[0].ID), "/admin/editions/"+string(list[1].ID)
	if loc := post(small, url.Values{"size": {"12"}, "signed": {"1"}}); !strings.HasSuffix(loc, "ok=edition-saved") {
		t.Errorf("before the first print: %s", loc)
	}
	for i, id := range []domain.EditionID{list[0].ID, list[1].ID, list[1].ID} {
		if _, err := f.gallery.Editions.Change(ctx, f.alpha.ID, id, func(r *domain.EditionRegister) error {
			_, err := r.Record(domain.CopyID("c"+string(rune('0'+i))), 0, "", "", f.clock.Now())
			return err
		}); err != nil {
			t.Fatal(err)
		}
	}
	for want, form := range map[string]url.Values{
		"edition=grows":  {"size": {"13"}, "signed": {"1"}},
		"edition=signed": {"size": {"12"}},
	} {
		if loc := post(small, form); !strings.HasSuffix(loc, want) || !strings.Contains(page(loc), "admin-error") {
			t.Errorf("%v: %s", form, loc)
		}
	}
	if loc := post(small+"/delete", url.Values{}); !strings.HasSuffix(loc, "edition=used") {
		t.Errorf("deletion of a used edition: %s", loc)
	}
	if loc := post(small+"/close", url.Values{}); !strings.HasSuffix(loc, "edition=confirm") {
		t.Errorf("closing without confirmation: %s", loc)
	}
	post(small+"/close", url.Values{"confirm": {"1"}})
	body = page(public)
	for _, want := range []string{"Édition limitée à 12 exemplaires · signés · vente terminée", "Édition limitée à 2 exemplaires · épuisée"} {
		if !strings.Contains(body, want) {
			t.Errorf("public page: missing %q", want)
		}
	}
	if !strings.Contains(page(large), "0 exemplaire") {
		t.Error("prints left missing on the page of the edition")
	}

	// Another portfolio (F-51).
	_ = f.gallery.Products.Save(ctx, domain.Product{ID: "pr-beta", PortfolioID: "p-beta", Kind: domain.ProductPrint, Label: "B", PriceCents: 4000, Currency: "EUR", Active: true})
	if err := f.gallery.Editions.Create(ctx, domain.Edition{ID: "ed-beta", PortfolioID: "p-beta", PhotoID: "ph-beta", ProductID: "pr-beta", Size: 3, CreatedAt: f.clock.Now()}); err != nil {
		t.Fatal(err)
	}
	if rec := b.do("GET", "/admin/editions/ed-beta", nil); rec.Code != http.StatusNotFound {
		t.Errorf("edition of another portfolio: %d", rec.Code)
	}
	for _, action := range []string{"", "/close", "/delete"} {
		if rec := b.do("POST", "/admin/editions/ed-beta"+action, url.Values{"csrf": {csrf}, "size": {"1"}, "confirm": {"1"}}); rec.Code != http.StatusNotFound {
			t.Errorf("%s on another portfolio: %d", action, rec.Code)
		}
	}
	if e, err := f.gallery.Editions.Find(ctx, "p-beta", "ed-beta"); err != nil || e.Size != 3 || e.ClosedAt != nil {
		t.Errorf("edition of beta changed: %+v, %v", e, err)
	}
}
