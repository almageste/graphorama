package web

import (
	"context"
	"net/http"
	"net/url"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/almageste/graphorama/themes"
)

func withExampleThemes(t *testing.T) func(*Options) {
	return func(o *Options) {
		extra, err := themes.Dir(filepath.Join("..", "..", "docs", "examples", "themes"), o.Theme)
		if err != nil {
			t.Fatal(err)
		}
		o.Themes = extra
	}
}

func appearanceForm(csrf string, edit func(url.Values)) url.Values {
	v := url.Values{"csrf": {csrf}, "theme": {"default"}, "gallery_layout": {"masonry"}, "photo_layout": {"fullscreen"},
		"--color-accent": {"#1F5F8B"}, "--color-background": {"#fafaf7"}, "--color-text": {"#16161a"},
		"--font-headings": {"georgia"}, "--font-body": {"instrument-sans"},
		"custom_css": {"@import url(https://evil.example/x.css);\r\n.site-header { letter-spacing: .02em; background: url(https://evil.example/p.png) }\r\n.x { color: red }"}}
	if edit != nil {
		edit(v)
	}
	return v
}

var styleLink = regexp.MustCompile(`<link rel="stylesheet" href="(/portfolio\.css\?v=[0-9a-f]{12})">`)

func TestAdminAppearance(t *testing.T) {
	f := newAdminFixture(t, withExampleThemes(t))
	f.seedPhotos(t)
	b := f.browser(t, "alpha.test")
	csrf := b.signIn()
	ctx := context.Background()

	if home := b.do("GET", "/", nil).Body.String(); styleLink.MatchString(home) {
		t.Error("portfolio stylesheet without settings")
	}
	body := b.do("GET", "/admin/appearance", nil).Body.String()
	for _, want := range []string{`href="/admin/appearance"`, `<option value="default" selected>Galerie claire</option>`, `<option value="sepia">Sepia</option>`,
		`name="gallery_layout" value="grid" checked`, `name="--color-accent" type="color" value="#d7372b"`,
		`<option value="instrument-serif" selected>Instrument Serif (à empattements, fine) · par défaut</option>`} {
		if !strings.Contains(body, want) {
			t.Errorf("form: missing %q", want)
		}
	}

	// Saving: the CSS is sanitized, and what is removed is shown.
	rec := b.do("POST", "/admin/appearance", appearanceForm(csrf, nil))
	body = rec.Body.String()
	if rec.Code != http.StatusOK || !strings.Contains(body, "Retiré du CSS personnalisé") || !strings.Contains(body, "@import retiré") ||
		!strings.Contains(body, "url() externe retirée") {
		t.Fatalf("save: %d\n%s", rec.Code, body)
	}
	p, _ := f.portfolios.FindByID(ctx, f.alpha.ID)
	st := p.Settings
	if st.GalleryLayout != "masonry" || st.PhotoLayout != "fullscreen" || st.Tokens["--color-accent"] != "#1f5f8b" || st.Tokens["--font-headings"] != "georgia" ||
		len(st.Tokens) != 2 || strings.Contains(st.CustomCSS, "evil") || !strings.Contains(st.CustomCSS, ".x {\n  color: red;\n}") {
		t.Errorf("saved: %+v", st)
	}

	// Public site: layout and stylesheet of the portfolio, served after the theme.
	home := b.do("GET", "/", nil).Body.String()
	m := styleLink.FindStringSubmatch(home)
	if m == nil || !strings.Contains(home, "layout-masonry") || strings.Index(home, m[1]) < strings.Index(home, "/theme/style.css") {
		t.Fatalf("home: stylesheet %v", m)
	}
	css := b.do("GET", m[1], nil)
	for _, want := range []string{"--color-accent: #1f5f8b;", `--font-headings: Georgia, "Times New Roman", serif;`, ".x {"} {
		if !strings.Contains(css.Body.String(), want) {
			t.Errorf("portfolio.css: missing %q\n%s", want, css.Body.String())
		}
	}
	if css.Header().Get("Content-Type") != "text/css; charset=utf-8" || !strings.Contains(css.Header().Get("Cache-Control"), "immutable") ||
		strings.Contains(css.Body.String(), "evil") || strings.Contains(css.Body.String(), "--color-background") {
		t.Errorf("portfolio.css: %v\n%s", css.Header(), css.Body.String())
	}
	if old := b.do("GET", "/portfolio.css?v=000000000000", nil); old.Header().Get("Cache-Control") != "public, max-age=60" {
		t.Errorf("old version: %s", old.Header().Get("Cache-Control"))
	}
	// Another portfolio has neither the stylesheet nor the settings.
	beta := f.browser(t, "beta.test")
	if styleLink.MatchString(beta.do("GET", "/", nil).Body.String()) || beta.do("GET", "/portfolio.css", nil).Code != http.StatusNotFound {
		t.Error("appearance settings visible on another portfolio")
	}
	// Nothing removed: redirect, and the form reads the settings again.
	rec = b.do("POST", "/admin/appearance", appearanceForm(csrf, func(v url.Values) { v.Set("custom_css", st.CustomCSS) }))
	if rec.Header().Get("Location") != "/admin/appearance?ok=saved" {
		t.Errorf("nothing removed: %d %s", rec.Code, rec.Header().Get("Location"))
	}
	body = b.do("GET", "/admin/appearance?ok=saved", nil).Body.String()
	if !strings.Contains(body, `value="#1f5f8b"`) || !strings.Contains(body, `name="photo_layout" value="fullscreen" checked`) || !strings.Contains(body, "Apparence enregistrée") {
		t.Error("read back")
	}

	// Refusals: contrast, unknown color, font, theme, layout. Nothing is saved.
	cases := []struct {
		name, want string
		edit       func(url.Values)
	}{
		{"contrast", "contraste de 1,", func(v url.Values) { v.Set("--color-background", "#222222"); v.Set("--color-text", "#333333") }},
		{"couleur", "Couleur invalide", func(v url.Values) { v.Set("--color-accent", "red;}body{display:none") }},
		{"font", "Police inconnue", func(v url.Values) { v.Set("--font-body", "comic-sans") }},
		{"thème", "Thème inconnu", func(v url.Values) { v.Set("theme", "../../etc") }},
		{"layout", "Mise en page inconnue", func(v url.Values) { v.Set("gallery_layout", "carousel") }},
		{"css too long", "dépasse", func(v url.Values) { v.Set("custom_css", strings.Repeat("a", 20_001)) }},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			rec := b.do("POST", "/admin/appearance", appearanceForm(csrf, func(v url.Values) { v.Set("photo_layout", "standard"); c.edit(v) }))
			if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), c.want) {
				t.Errorf("%d, want message %q", rec.Code, c.want)
			}
			if p, _ := f.portfolios.FindByID(ctx, f.alpha.ID); p.Settings.PhotoLayout != "fullscreen" {
				t.Error("refusal partly applied")
			}
		})
	}

	// Theme change: the colors entered (those of the old theme) are ignored; files served under
	// /themes/sepia/, the rest comes from the base theme.
	b.do("POST", "/admin/appearance", appearanceForm(csrf, func(v url.Values) {
		v.Set("theme", "sepia")
		v.Set("custom_css", "")
	}))
	if p, _ := f.portfolios.FindByID(ctx, f.alpha.ID); p.Settings.Theme != "sepia" || len(p.Settings.Tokens) != 0 {
		t.Errorf("after the theme change: %+v", p.Settings)
	}
	home = b.do("GET", "/", nil).Body.String()
	if !strings.Contains(home, `href="/themes/sepia/tokens.css"`) || styleLink.MatchString(home) {
		t.Fatalf("sepia theme not applied")
	}
	if rec := b.do("GET", "/themes/sepia/tokens.css", nil); !strings.Contains(rec.Body.String(), "burnt sienna") {
		t.Error("tokens of the sepia theme")
	}
	for _, path := range []string{"/themes/sepia/style.css", "/themes/sepia/fonts/instrument-serif.woff2"} {
		if rec := b.do("GET", path, nil); rec.Code != http.StatusOK {
			t.Errorf("%s: %d (fallback to the base theme expected)", path, rec.Code)
		}
	}
	if body := b.do("GET", "/admin/appearance", nil).Body.String(); !strings.Contains(body, `value="#9c4a1a"`) || !strings.Contains(body, `<option value="sepia" selected>`) {
		t.Error("default colors of the sepia theme")
	}
	if b.do("GET", "/themes/inconnu/style.css", nil).Code != http.StatusNotFound {
		t.Error("unknown theme served")
	}
}

// Without another installed theme, the theme choice does not appear.
func TestAdminAppearanceSingleTheme(t *testing.T) {
	f := newAdminFixture(t)
	b := f.browser(t, "alpha.test")
	b.signIn()
	body := b.do("GET", "/admin/appearance", nil).Body.String()
	if strings.Contains(body, `<select id="theme"`) || !strings.Contains(body, `<input type="hidden" name="theme" value="default">`) {
		t.Error("theme choice with a single theme")
	}
}
