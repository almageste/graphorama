package web

import (
	"context"
	"encoding/xml"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/almageste/graphorama/internal/domain"
)

func TestAboutAndContact(t *testing.T) {
	f := galleryFixture(t)
	for _, target := range []string{"/about", "/contact"} {
		if w := get(f.handler, "localhost", target); w.Code != http.StatusNotFound {
			t.Errorf("%s without text: code %d", target, w.Code)
		}
	}
	if body := get(f.handler, "localhost", "/").Body.String(); strings.Contains(body, `href="/about"`) {
		t.Error("“About” link shown without text")
	}
	_ = f.portfolios.SaveSettings(context.Background(), "p1", domain.PortfolioSettings{AboutMD: "Je photographie la *montagne*.", ContactMD: "Écrivez-moi."})
	w := get(f.handler, "localhost", "/about")
	body := w.Body.String()
	if w.Code != http.StatusOK || !strings.Contains(body, `<h1 class="display display--text">À propos</h1>`) || !strings.Contains(body, "<p>Je photographie la *montagne*.</p>") {
		t.Errorf("about: code %d\n%s", w.Code, body)
	}
	if !strings.Contains(body, `href="/about"`) || !strings.Contains(body, `href="/contact"`) {
		t.Error("missing menu links")
	}
	if w := get(f.handler, "localhost", "/contact"); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "Écrivez-moi.") {
		t.Errorf("contact: code %d", w.Code)
	}
}

func TestOpenGraph(t *testing.T) {
	f := galleryFixture(t)
	body := get(f.handler, "photos.alex.example", "/photos/aube").Body.String()
	for _, want := range []string{
		`<meta property="og:type" content="article">`,
		`<meta property="og:title" content="Aube · Photos d&#39;Alex">`,
		`<meta property="og:url" content="https://photos.alex.example/photos/aube">`,
		`<meta property="og:image" content="https://cdn.test/p1/a/1200.jpg">`,
		`<meta property="og:image:width" content="1200">`,
		`<meta property="og:image:alt" content="Aube">`,
		`<link rel="canonical" href="https://photos.alex.example/photos/aube">`,
		`<meta name="twitter:card" content="summary_large_image">`,
		`<link rel="alternate" type="application/atom+xml"`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("missing: %s", want)
		}
	}
	home := get(f.handler, "photos.alex.example", "/").Body.String()
	if !strings.Contains(home, `<meta property="og:type" content="website">`) || !strings.Contains(home, `og:image" content="https://cdn.test/p1/a/1200.jpg"`) {
		t.Error("incomplete preview of the home page")
	}
	// Canonical URL of a filter: sorted form, whatever the order of the request.
	f2 := browseFixture(t)
	b := get(f2.handler, "photos.alex.example", "/photos?tag=ville&tag=montagne").Body.String()
	if !strings.Contains(b, `<link rel="canonical" href="https://photos.alex.example/photos?tag=montagne&amp;tag=ville">`) {
		t.Errorf("missing canonical URL of the filter")
	}
}

func TestAtomFeed(t *testing.T) {
	f := galleryFixture(t)
	w := get(f.handler, "photos.alex.example", "/feed.xml")
	if w.Code != http.StatusOK || w.Header().Get("Content-Type") != "application/atom+xml; charset=utf-8" {
		t.Fatalf("code %d, type %q", w.Code, w.Header().Get("Content-Type"))
	}
	var feed atomFeed
	if err := xml.Unmarshal(w.Body.Bytes(), &feed); err != nil {
		t.Fatalf("invalid XML: %v\n%s", err, w.Body)
	}
	if feed.Title != "Photos d'Alex" || len(feed.Entries) != 4 {
		t.Fatalf("feed: %q, %d entries", feed.Title, len(feed.Entries))
	}
	e := feed.Entries[0]
	if !strings.HasPrefix(e.ID, "https://photos.alex.example/photos/") || !strings.Contains(e.Content.Body, `<img src="https://cdn.test/`) || e.Content.Type != "html" {
		t.Errorf("entry: %+v", e)
	}
	if strings.Contains(w.Body.String(), "draft") {
		t.Error("a draft appears in the feed")
	}
}

func TestSitemapAndRobots(t *testing.T) {
	f := browseFixture(t)
	w := get(f.handler, "photos.alex.example", "/sitemap.xml")
	var set sitemapURLSet
	if err := xml.Unmarshal(w.Body.Bytes(), &set); err != nil {
		t.Fatalf("invalid XML: %v", err)
	}
	var locs []string
	for _, u := range set.URLs {
		locs = append(locs, strings.TrimPrefix(u.Loc, "https://photos.alex.example"))
	}
	got := strings.Join(locs, " ")
	for _, want := range []string{"/ ", "/photos ", "/series/alpes", "/tags/montagne", "/tags/ville", "/photos/aube", "/photos/dune"} {
		if !strings.Contains(got+" ", want) {
			t.Errorf("sitemap without %s: %s", want, got)
		}
	}
	if strings.Contains(got, "draft") || strings.Contains(got, "/about") {
		t.Errorf("sitemap: %s", got)
	}
	robots := get(f.handler, "photos.alex.example", "/robots.txt").Body.String()
	if !strings.Contains(robots, "Sitemap: https://photos.alex.example/sitemap.xml") || !strings.Contains(robots, "Disallow: /files/") {
		t.Errorf("robots.txt: %s", robots)
	}
}

// Absolute URLs never depend on the Host header sent by the visitor (M1).
func TestAbsoluteURLsIgnoreHostHeader(t *testing.T) {
	f := galleryFixture(t)
	for _, target := range []string{"/robots.txt", "/sitemap.xml", "/feed.xml", "/photos/aube"} {
		body := get(f.handler, "evil.example", target).Body.String()
		if strings.Contains(body, "evil.example") || !strings.Contains(body, "https://photos.alex.example/") {
			t.Errorf("%s: URL taken from the Host header\n%s", target, body)
		}
	}
	// A portfolio with host names uses the first one, whatever alias is requested.
	g := newFixture(t,
		portfolio(t, "p1", "alex", "Photos d'Alex", "photos.example.com", "www.photos.example.com"),
		portfolio(t, "p2", "club", "Photo club", "club.example.org"))
	robots := get(g.handler, "www.photos.example.com", "/robots.txt").Body.String()
	if !strings.Contains(robots, "Sitemap: https://photos.example.com/sitemap.xml") {
		t.Errorf("robots.txt: %s", robots)
	}
}

// <updated> of the feed is the latest change of its entries (B9).
func TestAtomFeedUpdated(t *testing.T) {
	f := galleryFixture(t)
	ctx := context.Background()
	p, err := f.gallery.Photos.FindPublishedBySlug(ctx, "p1", "lac")
	if err != nil {
		t.Fatal(err)
	}
	p.UpdatedAt = time.Date(2027, 1, 5, 10, 0, 0, 0, time.UTC)
	if err := f.gallery.Photos.Save(ctx, p); err != nil {
		t.Fatal(err)
	}
	var feed atomFeed
	_ = xml.Unmarshal(get(f.handler, "localhost", "/feed.xml").Body.Bytes(), &feed)
	if feed.Updated != "2027-01-05T10:00:00Z" {
		t.Errorf("updated = %q", feed.Updated)
	}
}
