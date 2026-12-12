package web

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/almageste/graphorama/internal/app"
	"github.com/almageste/graphorama/internal/app/memory"
	"github.com/almageste/graphorama/internal/domain"
	"github.com/almageste/graphorama/themes"
)

type signedFiles struct {
	*memory.PrivateFileStore
}

func (signedFiles) Verify(key, expires, signature string) bool {
	return key == "order/print.jpg" && expires == "1" && signature == "good"
}

type fixture struct {
	handler    http.Handler
	portfolios *memory.PortfolioRepository
	healthy    *bool
}

func newFixture(t *testing.T, portfolios ...domain.Portfolio) fixture {
	return newFixtureWith(t, nil, portfolios...)
}

// newFixtureWith completes the options before the server is created.
func newFixtureWith(t *testing.T, configure func(*Options), portfolios ...domain.Portfolio) fixture {
	t.Helper()
	ctx := context.Background()
	repo := &memory.PortfolioRepository{}
	for _, p := range portfolios {
		if err := repo.Create(ctx, p); err != nil {
			t.Fatal(err)
		}
	}
	public := &memory.PublicFileStore{}
	private := &memory.PrivateFileStore{}
	if err := public.Put(ctx, "p1/photo.jpg", []byte("jpeg"), app.PutOptions{}); err != nil {
		t.Fatal(err)
	}
	// Files that should never have got there (compromised signing secret): never served.
	for _, key := range []string{"p1/page.html", "p1/x.js", "p1/image.svg"} {
		if err := public.Put(ctx, key, []byte("<script>alert(1)</script>"), app.PutOptions{}); err != nil {
			t.Fatal(err)
		}
	}
	if err := private.Put(ctx, "order/print.jpg", []byte("print"), app.PutOptions{}); err != nil {
		t.Fatal(err)
	}
	healthy := true
	opts := Options{
		Theme:        themes.Default(),
		Health:       app.CheckHealth{Probes: []app.HealthProbe{probe{&healthy}}},
		Portfolios:   app.ResolvePortfolio{Portfolios: repo},
		PublicFiles:  public,
		PrivateFiles: signedFiles{private},
		HTTPS:        true,
	}
	if configure != nil {
		configure(&opts)
	}
	h, err := NewHandler(opts)
	if err != nil {
		t.Fatal(err)
	}
	return fixture{handler: h, portfolios: repo, healthy: &healthy}
}

type probe struct{ healthy *bool }

func (probe) Name() string { return "database" }
func (p probe) Check(context.Context) error {
	if *p.healthy {
		return nil
	}
	return errors.New("outage")
}

func portfolio(t *testing.T, id, slug, name string, hosts ...string) domain.Portfolio {
	t.Helper()
	p, err := domain.NewPortfolio(domain.PortfolioID(id), slug, name, hosts, time.Date(2026, 12, 12, 0, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func get(h http.Handler, host, target string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(http.MethodGet, target, nil)
	r.Host = host
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

func TestHealthz(t *testing.T) {
	f := newFixture(t)
	w := get(f.handler, "localhost", "/healthz")
	if w.Code != http.StatusOK || w.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("code %d, cache %q", w.Code, w.Header().Get("Cache-Control"))
	}
	var report app.HealthReport
	if err := json.Unmarshal(w.Body.Bytes(), &report); err != nil || !report.OK || report.Checks["database"] != "ok" {
		t.Fatalf("unexpected report: %s", w.Body)
	}

	*f.healthy = false
	w = get(f.handler, "localhost", "/healthz")
	if w.Code != http.StatusServiceUnavailable || !strings.Contains(w.Body.String(), `"database":"error"`) {
		t.Fatalf("code %d, body %s", w.Code, w.Body)
	}
	if strings.Contains(w.Body.String(), "outage") {
		t.Error("the error details must not be exposed")
	}
}

func TestSingletonPortfolioServedOnAnyHost(t *testing.T) {
	f := newFixture(t, portfolio(t, "p1", "alex", "Photos d'Alex"))
	w := get(f.handler, "any.thing:8080", "/")
	if w.Code != http.StatusOK {
		t.Fatalf("code %d", w.Code)
	}
	body := w.Body.String()
	if !strings.HasPrefix(body, "<!doctype html>") || !strings.Contains(body, "<h1>Photos d&#39;Alex</h1>") {
		t.Fatalf("unexpected home page: %s", body)
	}
	if strings.Contains(body, "style=") {
		t.Error("no inline style (CSP style-src 'self')")
	}
}

func TestPortfolioResolvedByHostname(t *testing.T) {
	f := newFixture(t,
		portfolio(t, "p1", "alex", "Photos d'Alex", "photos.example.com"),
		portfolio(t, "p2", "club", "Photo club", "club.example.org"),
	)
	if w := get(f.handler, "CLUB.example.org:443", "/"); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "Photo club") {
		t.Fatalf("code %d, body %s", w.Code, w.Body)
	}
	w := get(f.handler, "inconnu.fr", "/")
	if w.Code != http.StatusNotFound || !strings.Contains(w.Body.String(), "Portfolio introuvable") {
		t.Fatalf("code %d, body %s", w.Code, w.Body)
	}
	if w.Header().Get("Cache-Control") != "no-store" {
		t.Error("an error must not be cached")
	}
}

func TestUnknownPage(t *testing.T) {
	f := newFixture(t, portfolio(t, "p1", "alex", "Photos d'Alex"))
	w := get(f.handler, "localhost", "/does/not/exist")
	if w.Code != http.StatusNotFound || !strings.Contains(w.Body.String(), "Page introuvable") {
		t.Fatalf("code %d, body %s", w.Code, w.Body)
	}
}

func TestSecurityHeaders(t *testing.T) {
	f := newFixture(t, portfolio(t, "p1", "alex", "Photos d'Alex"))
	w := get(f.handler, "localhost", "/")
	for name, want := range map[string]string{
		"X-Content-Type-Options":    "nosniff",
		"X-Frame-Options":           "DENY",
		"Referrer-Policy":           "strict-origin-when-cross-origin",
		"Strict-Transport-Security": "max-age=31536000; includeSubDomains",
	} {
		if got := w.Header().Get(name); got != want {
			t.Errorf("%s = %q, want %q", name, got, want)
		}
	}
	if csp := w.Header().Get("Content-Security-Policy"); !strings.Contains(csp, "frame-ancestors 'none'") || strings.Contains(csp, "unsafe") {
		t.Errorf("unexpected CSP: %q", csp)
	}
}

func TestThemeStylesheet(t *testing.T) {
	f := newFixture(t)
	w := get(f.handler, "localhost", "/theme/style.css")
	if w.Code != http.StatusOK || !strings.HasPrefix(w.Header().Get("Content-Type"), "text/css") {
		t.Fatalf("code %d, type %q", w.Code, w.Header().Get("Content-Type"))
	}
}

func TestMedia(t *testing.T) {
	f := newFixture(t)
	w := get(f.handler, "localhost", "/media/p1/photo.jpg")
	if w.Code != http.StatusOK || w.Body.String() != "jpeg" || w.Header().Get("Content-Type") != "image/jpeg" {
		t.Fatalf("code %d, type %q", w.Code, w.Header().Get("Content-Type"))
	}
	if !strings.Contains(w.Header().Get("Cache-Control"), "immutable") {
		t.Errorf("cache: %q", w.Header().Get("Cache-Control"))
	}
	for _, target := range []string{"/media/p1/missing.jpg", "/media/p1/../secret", "/media/%2e%2e/secret",
		"/media/p1/page.html", "/media/p1/x.js", "/media/p1/image.svg"} {
		// The router cleans the paths (redirect); what matters is that no file is served.
		if w := get(f.handler, "localhost", target); w.Code == http.StatusOK {
			t.Errorf("%s: file served", target)
		}
	}
}

func TestSignedFiles(t *testing.T) {
	f := newFixture(t)
	w := get(f.handler, "localhost", "/files/order/print.jpg?expires=1&signature=good")
	if w.Code != http.StatusOK || w.Body.String() != "print" || w.Header().Get("Cache-Control") != "private, no-store" {
		t.Fatalf("code %d, cache %q", w.Code, w.Header().Get("Cache-Control"))
	}
	for _, target := range []string{
		"/files/order/print.jpg",
		"/files/order/print.jpg?expires=1&signature=bad",
		"/files/order/print.jpg?expires=2&signature=good",
	} {
		if w := get(f.handler, "localhost", target); w.Code != http.StatusForbidden {
			t.Errorf("%s: code %d", target, w.Code)
		}
	}
	if w := get(f.handler, "localhost", "/files/order/page.html?expires=1&signature=good"); w.Code != http.StatusNotFound {
		t.Errorf("anything other than a JPEG: code %d", w.Code)
	}
}

func TestFileRoutesAbsentWithoutLocalStorage(t *testing.T) {
	h, err := NewHandler(Options{
		Theme:      themes.Default(),
		Portfolios: app.ResolvePortfolio{Portfolios: &memory.PortfolioRepository{}},
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, target := range []string{"/media/p1/photo.jpg", "/files/order/print.jpg"} {
		if w := get(h, "localhost", target); w.Code != http.StatusNotFound {
			t.Errorf("%s: code %d", target, w.Code)
		}
	}
}
