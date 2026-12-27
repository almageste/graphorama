package web

import (
	"net/http"
	"strings"
	"testing"

	"github.com/almageste/graphorama/internal/app/memory"
)

// localFiles gives paths, like the local storage: the site serves the files itself.
type localFiles struct{}

func (localFiles) PublicURL(key string) (string, error) { return "/gallery/media/" + key, nil }

// Each portfolio shows the files under its own domain name (F-50): never that of another portfolio.
func TestLocalFilesFollowThePortfolio(t *testing.T) {
	f := newFixtureWith(t, func(o *Options, _ memory.Gallery) {
		o.Images, o.BasePath = localFiles{}, "/gallery"
	}, portfolio(t, "p1", "alex", "Photos d'Alex", "photos.alex.example"))
	seedGallery(t, f)
	page := get(f.handler, "photos.alex.example", "/gallery/photos/aube").Body.String()
	if !strings.Contains(page, `src="/gallery/media/`) || !strings.Contains(page, `property="og:image" content="https://photos.alex.example/gallery/media/`) {
		t.Errorf("photo page: %s", page)
	}
	if feed := get(f.handler, "photos.alex.example", "/gallery/feed.xml").Body.String(); !strings.Contains(feed, "https://photos.alex.example/gallery/media/") {
		t.Errorf("feed: %s", feed)
	}
}

func TestPortOfTheServerInAbsoluteURLs(t *testing.T) {
	s := &server{opts: Options{PublicBaseURL: "http://localhost:8080", BasePath: "/gallery"}}
	if got := s.baseURL(portfolio(t, "p1", "club", "Club", "club.localhost")); got != "http://club.localhost:8080/gallery" {
		t.Errorf("baseURL = %s", got)
	}
}

func TestDomainCheck(t *testing.T) {
	f := newFixture(t,
		portfolio(t, "p1", "alex", "Photos d'Alex", "photos.example.com"),
		portfolio(t, "p2", "club", "Photo club", "club.example.org"))
	for domain, want := range map[string]int{"club.example.org": 200, "CLUB.example.org": 200, "photos.example.com": 200,
		"example.org": 404, "": 404, "x.club.example.org": 404} {
		if w := get(f.handler, "app:8080", "/domain-check?domain="+domain); w.Code != want || w.Body.Len() > 0 {
			t.Errorf("%q: %d, want %d", domain, w.Code, want)
		}
	}
	// A single portfolio answers on every address, but certificates are only for declared names.
	if w := get(newFixture(t, portfolio(t, "p1", "alex", "Photos d'Alex")).handler, "app:8080", "/domain-check?domain=anything.test"); w.Code != http.StatusNotFound {
		t.Errorf("undeclared name: %d", w.Code)
	}
}
