package web

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/almageste/graphorama/internal/domain"
)

func browseFixture(t *testing.T) fixture {
	f := galleryFixture(t)
	ctx := context.Background()
	ville, _ := domain.NewTag("t2", "p1", "Ville")
	_ = f.gallery.Tags.Save(ctx, ville)
	// lac : Montagne ; dune : Montagne + Ville ; refuge : Ville
	_ = f.gallery.Photos.SetTags(ctx, "p1", "d", []domain.TagID{"t1", "t2"})
	_ = f.gallery.Photos.SetTags(ctx, "p1", "c", []domain.TagID{"t2"})
	return f
}

func photoLinks(body string) string {
	var out []string
	for _, part := range strings.Split(body, `class="tile photo-card" href="/photos/`)[1:] {
		out = append(out, part[:strings.Index(part, `"`)])
	}
	return strings.Join(out, ",")
}

func TestBrowse(t *testing.T) {
	f := browseFixture(t)
	cases := []struct {
		target, photos, heading string
	}{
		{"/photos", "refuge,lac,aube,dune", "Toutes les photos"},
		{"/tags/montagne", "lac,dune", "Montagne"},
		{"/photos?tag=montagne", "lac,dune", "Montagne"},
		{"/tags/montagne?tag=ville", "dune", "Montagne &#43; Ville"},
		{"/photos?tag=ville&tag=montagne", "dune", "Montagne &#43; Ville"},
		{"/photos?series=alpes", "aube,lac,refuge", "Alpes"},
		{"/photos?series=alpes&tag=ville", "refuge", "Alpes · Ville"},
	}
	for _, c := range cases {
		w := get(f.handler, "localhost", c.target)
		body := w.Body.String()
		if w.Code != http.StatusOK {
			t.Errorf("%s: code %d", c.target, w.Code)
			continue
		}
		// The exact order depends on the sort; sorted sets are compared.
		if got, want := sortedCSV(photoLinks(body)), sortedCSV(c.photos); got != want {
			t.Errorf("%s: photos %s, want %s", c.target, got, want)
		}
		if !strings.Contains(body, "<title>"+c.heading+" · Photos d&#39;Alex</title>") || !strings.Contains(body, `<h1 class="display page-head__title">Explorer</h1>`) {
			t.Errorf("%s: missing title %q", c.target, c.heading)
		}
	}
}

func sortedCSV(s string) string {
	parts := strings.Split(s, ",")
	for i := range parts {
		for j := i + 1; j < len(parts); j++ {
			if parts[j] < parts[i] {
				parts[i], parts[j] = parts[j], parts[i]
			}
		}
	}
	return strings.Join(parts, ",")
}

func TestBrowseChipsToggle(t *testing.T) {
	f := browseFixture(t)
	body := get(f.handler, "localhost", "/tags/montagne").Body.String()
	for _, want := range []string{
		// Montagne selected: the link removes it and goes back to all photos.
		`class="tag-cloud__item tag-cloud__item--3 is-selected" href="/photos" title="2 photographies" aria-current="true">`,
		// Ville not selected: the link adds it to Montagne.
		`class="tag-cloud__item tag-cloud__item--3" href="/photos?tag=montagne&amp;tag=ville"`,
		// Series: adds the series and keeps the tag.
		`<a class="chip" href="/photos?series=alpes&amp;tag=montagne">`,
		`<a class="link" href="/photos">Tout effacer</a>`,
		// Keyword cloud: Montagne (2 photos) larger than Ville (2 photos too: medium size).
		`class="tag-cloud__item tag-cloud__item--3 is-selected" href="/photos"`,
		`<code class="toolbar__path">/tags/montagne</code>`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("missing: %s", want)
		}
	}
	if strings.Contains(get(f.handler, "localhost", "/photos").Body.String(), "Tout effacer") {
		t.Error("no reset link without a filter")
	}
}

func TestBrowseErrors(t *testing.T) {
	f := browseFixture(t)
	for _, target := range []string{"/tags/inconnu", "/photos?tag=inconnu", "/photos?series=inconnue", "/photos?series=alpes&series=alpes",
		"/photos?tag=a&tag=b&tag=c&tag=d&tag=e&tag=f", "/tags/montagne?tag=brouillon"} {
		if w := get(f.handler, "localhost", target); w.Code != http.StatusNotFound {
			t.Errorf("%s: code %d", target, w.Code)
		}
	}
	for target, want := range map[string]string{
		"/photos?tag=Montagne":        "/tags/montagne",
		"/photos?tag=%C3%A9t%C3%A9":   "/tags/ete",
		"/tags/montagne?tag=Ville%20": "/photos?tag=montagne&tag=ville",
	} {
		if w := get(f.handler, "localhost", target); w.Code != http.StatusMovedPermanently || w.Header().Get("Location") != want {
			t.Errorf("%s: code %d, Location %q", target, w.Code, w.Header().Get("Location"))
		}
	}
	body := get(f.handler, "localhost", "/photos?series=alpes&tag=montagne&tag=ville").Body.String()
	if !strings.Contains(body, "Aucune photographie ne réunit tous ces mots-clés.") {
		t.Error("missing empty result message")
	}
}

func TestTagLinksOnPhoto(t *testing.T) {
	f := browseFixture(t)
	if body := get(f.handler, "localhost", "/photos/lac").Body.String(); !strings.Contains(body, `<a class="chip" href="/tags/montagne">Montagne</a>`) {
		t.Error("tag of the photo page without a link")
	}
}

func TestBrowseURL(t *testing.T) {
	cases := map[string]string{
		browseURL(nil, ""):                "/photos",
		browseURL([]string{"a"}, ""):      "/tags/a",
		browseURL([]string{"b", "a"}, ""): "/photos?tag=a&tag=b",
		browseURL([]string{"a"}, "alpes"): "/photos?series=alpes&tag=a",
		browseURL(nil, "alpes"):           "/photos?series=alpes",
	}
	for got, want := range cases {
		if got != want {
			t.Errorf("%q, want %q", got, want)
		}
	}
}
