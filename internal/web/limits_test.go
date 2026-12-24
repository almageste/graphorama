package web

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/almageste/graphorama/internal/app"
)

func TestHealthCache(t *testing.T) {
	now := time.Date(2026, 12, 24, 8, 0, 0, 0, time.UTC)
	c := healthCache{now: func() time.Time { return now }}
	calls := 0
	compute := func() app.HealthReport { calls++; return app.HealthReport{OK: calls == 1} }
	for range 5 {
		if !c.get(compute).OK {
			t.Fatal("the kept report must be the first one")
		}
	}
	if calls != 1 {
		t.Fatalf("%d computations during the lifetime of the report, want 1", calls)
	}
	now = now.Add(healthTTL)
	if c.get(compute).OK || calls != 2 {
		t.Fatalf("report not renewed after %s (%d computations)", healthTTL, calls)
	}
}

func TestRequestRateLimit(t *testing.T) {
	f := newFixture(t)
	from := func(addr string) int {
		r := httptest.NewRequest(http.MethodGet, "/healthz", nil)
		r.Host = "localhost"
		r.RemoteAddr = addr + ":1234"
		w := httptest.NewRecorder()
		f.handler.ServeHTTP(w, r)
		return w.Code
	}
	for i := range requestRateLimit {
		if code := from("192.0.2.1"); code != http.StatusOK {
			t.Fatalf("request %d refused (%d) before the limit", i+1, code)
		}
	}
	r := httptest.NewRequest(http.MethodGet, "/healthz", nil)
	r.Host = "localhost"
	r.RemoteAddr = "192.0.2.1:1234"
	w := httptest.NewRecorder()
	f.handler.ServeHTTP(w, r)
	if w.Code != http.StatusTooManyRequests || w.Header().Get("Retry-After") == "" {
		t.Fatalf("above the limit: code %d, Retry-After %q", w.Code, w.Header().Get("Retry-After"))
	}
	if code := from("192.0.2.2"); code != http.StatusOK {
		t.Errorf("another client is limited too (%d)", code)
	}
}
