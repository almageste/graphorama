package web

import (
	"net/http"
	"strings"
	"testing"

	"github.com/almageste/graphorama/internal/app/memory"
	"github.com/almageste/graphorama/internal/domain"
)

// The band of the demonstration site (F-91) is on every public page, in the language of the gallery,
// and on no other installation.
func TestDemoNotice(t *testing.T) {
	for _, tc := range []struct {
		name   string
		on     bool
		locale domain.Locale
		want   []string
	}{
		{name: "off by default", locale: domain.LocaleFrench},
		{name: "French", on: true, locale: domain.LocaleFrench, want: []string{"Site de d\u00e9monstration", `href="https://graphorama.app/fr/"`, `href="https://graphorama.app/fr/install/"`}},
		{name: "English", on: true, locale: domain.LocaleEnglish, want: []string{"Demo site", `href="https://graphorama.app/"`, `href="https://graphorama.app/install/"`}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := portfolio(t, "p1", "lou", "Lou", "lou.example")
			p.Settings.Locale = tc.locale
			f := newFixtureWith(t, func(o *Options, _ memory.Gallery) { o.DemoNotice = tc.on }, p)
			for path, status := range map[string]int{"/": http.StatusOK, "/photos": http.StatusOK, "/photos/none": http.StatusNotFound} {
				w := get(f.handler, "lou.example", path)
				if w.Code != status {
					t.Fatalf("%s: status %d", path, w.Code)
				}
				if got := strings.Contains(w.Body.String(), "demo-notice"); got != tc.on {
					t.Errorf("%s: band shown = %v", path, got)
				}
				for _, want := range tc.want {
					if !strings.Contains(w.Body.String(), want) {
						t.Errorf("%s: %q is missing", path, want)
					}
				}
			}
		})
	}
}
