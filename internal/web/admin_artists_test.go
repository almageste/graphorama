package web

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/almageste/graphorama/internal/domain"
)

func TestAdminArtists(t *testing.T) {
	f := newAdminFixture(t)
	f.seedPhotos(t)
	ctx := context.Background()
	_ = f.gallery.Artists.Save(ctx, domain.Artist{ID: "ar-beta", PortfolioID: "p-beta", Name: "Secret", Default: true})
	b := f.browser(t, "alpha.test")
	csrf := b.signIn()
	page := func(path string) string { return b.do("GET", path, nil).Body.String() }

	if body := page("/admin/artists"); strings.Contains(body, "Secret") || !strings.Contains(body, "Aucun artiste") {
		t.Error("empty list expected, without the artist of beta (F-51)")
	}
	if strings.Contains(page("/photos/lac-d-automne"), "Photo : ") {
		t.Error("author shown on a site without artists")
	}
	if strings.Contains(page("/admin/photos/ph-lac"), `name="artist"`) {
		t.Error("choice of the author offered without artists")
	}
	add := func(form url.Values) int {
		form.Set("csrf", csrf)
		return b.do("POST", "/admin/artists", form).Code
	}
	if code := add(url.Values{"name": {"Alex"}, "line1": {"12 rue Cachée"}, "postal_code": {"35000"}, "city": {"Rennes"}, "country": {"fr"}}); code != http.StatusSeeOther {
		t.Fatalf("creation: %d", code)
	}
	if code := add(url.Values{"name": {"Lou <b>"}}); code != http.StatusSeeOther {
		t.Fatalf("second creation: %d", code)
	}
	rec := b.do("POST", "/admin/artists", url.Values{"csrf": {csrf}, "name": {"Zoe"}, "city": {"Brest"}})
	if body := rec.Body.String(); rec.Code != http.StatusUnprocessableEntity || !strings.Contains(body, "Adresse incomplète") || !strings.Contains(body, `value="Brest"`) {
		t.Errorf("half an address: %d", rec.Code)
	}
	list, _ := f.gallery.Artists.List(ctx, f.alpha.ID)
	if len(list) != 2 || !list[0].Artist.Default || list[0].Artist.Name != "Alex" || list[0].Artist.Address.Country != "FR" {
		t.Fatalf("artists: %+v", list)
	}
	alex, lou := string(list[0].Artist.ID), string(list[1].Artist.ID)

	// The default author shows on the page, never the address.
	if body := page("/photos/lac-d-automne"); !strings.Contains(body, "Photo : Alex") || strings.Contains(body, "Cachée") {
		t.Error("public page: the name is expected, not the address")
	}
	p, _ := f.gallery.Photos.FindByID(ctx, f.alpha.ID, "ph-lac")
	save := url.Values{"csrf": {csrf}, "title": {p.Title}, "status": {"published"}, "position": {"0"}, "artist_shown": {"1"}, "artist": {lou}}
	if rec := b.do("POST", "/admin/photos/ph-lac", save); rec.Code != http.StatusSeeOther {
		t.Fatalf("author of a photo: %d %s", rec.Code, rec.Body)
	}
	if !strings.Contains(page("/photos/lac-d-automne"), "Photo : Lou &lt;b&gt;") {
		t.Error("chosen author missing")
	}
	if !strings.Contains(page("/admin/photos/ph-lac"), `<option value="`+lou+`" selected>`) {
		t.Error("author not selected in the form")
	}
	save.Set("artist", "ar-beta")
	if rec := b.do("POST", "/admin/photos/ph-lac", save); rec.Code != http.StatusUnprocessableEntity {
		t.Errorf("author of another portfolio (F-51): %d", rec.Code)
	}
	// A form that did not show the choice leaves the author unchanged.
	save.Del("artist")
	save.Del("artist_shown")
	b.do("POST", "/admin/photos/ph-lac", save)
	if p, _ := f.gallery.Photos.FindByID(ctx, f.alpha.ID, "ph-lac"); string(p.ArtistID) != lou {
		t.Errorf("author lost: %q", p.ArtistID)
	}

	for id, want := range map[string]string{lou: "error=photos", alex: "error=default"} {
		rec := b.do("POST", "/admin/artists/"+id+"/delete", url.Values{"csrf": {csrf}})
		if loc := rec.Header().Get("Location"); !strings.Contains(loc, want) || !strings.Contains(page(loc), "admin-error") {
			t.Errorf("refused deletion: %s, want %s", loc, want)
		}
	}
	for _, path := range []string{"/admin/artists/ar-beta", "/admin/artists/x"} {
		if rec := b.do("GET", path, nil); rec.Code != http.StatusNotFound {
			t.Errorf("%s: %d", path, rec.Code)
		}
	}
	if rec := b.do("POST", "/admin/artists/ar-beta", url.Values{"csrf": {csrf}, "name": {"Stolen"}}); rec.Code != http.StatusNotFound {
		t.Errorf("artist of another portfolio changed: %d", rec.Code)
	}
}
