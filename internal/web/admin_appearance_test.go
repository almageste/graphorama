package web

import (
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"io/fs"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/almageste/graphorama/internal/domain"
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
		"--font-site-name": {"instrument-serif"}, "--font-headings": {"eb-garamond"}, "--headings-weight": {"bold"},
		"--font-photo-title": {"instrument-serif"}, "--photo-title-style": {"italic"}, "--font-body": {"instrument-sans"},
		"custom_css": {"@import url(https://evil.example/x.css);\r\n.site-header { letter-spacing: .02em; background: url(https://evil.example/p.png) }\r\n.x { color: red }"}}
	if edit != nil {
		edit(v)
	}
	return v
}

var styleLink = regexp.MustCompile(`<link rel="stylesheet" href="(/portfolio\.css\?v=[0-9a-f]{12})" data-portfolio-style>`)

func TestAdminAppearance(t *testing.T) {
	f := newAdminFixture(t, withExampleThemes(t))
	f.seedPhotos(t)
	b := f.browser(t, "alpha.test")
	csrf := b.signIn()
	ctx := context.Background()
	settings := func() domain.PortfolioSettings {
		t.Helper()
		p, err := f.portfolios.FindByID(ctx, f.alpha.ID)
		if err != nil {
			t.Fatal(err)
		}
		return p.Settings
	}
	draft := func() domain.Appearance {
		t.Helper()
		st, err := f.appearance.State(ctx, f.alpha.ID)
		if err != nil {
			t.Fatal(err)
		}
		return st.Draft.Appearance()
	}

	if home := b.do("GET", "/", nil).Body.String(); styleLink.MatchString(home) {
		t.Error("portfolio stylesheet without settings")
	}
	body := b.do("GET", "/admin/appearance", nil).Body.String()
	for _, want := range []string{`href="/admin/appearance"`, `<option value="default" selected>Par défaut</option>`, `<option value="sepia">Sepia</option>`,
		`name="gallery_layout" value="grid" checked`, `name="--color-accent" type="color" value="#d7372b"`,
		`name="--font-headings" value="instrument-serif" aria-label="Instrument Serif" checked`,
		`<span class="fonts__sample font-caveat" aria-hidden="true">Littoral d&#39;hiver</span>`, `name="--photo-title-style" value="italic" checked`,
		`value="style:light" aria-pressed="true"`, `value="style:darkroom" aria-pressed="false"`, `value="pair:gallery" aria-pressed="true"`, "Tout est en ligne."} {
		if !strings.Contains(body, want) {
			t.Errorf("form: missing %q", want)
		}
	}
	if css := b.do("GET", "/admin/appearance/choices.css", nil).Body.String(); !strings.Contains(css, ".look-darkroom { background: #141416;") || !strings.Contains(css, ".swatch-d7372b {") ||
		!strings.Contains(css, `.font-caveat { font-family: "Caveat",`) {
		t.Errorf("samples: %s", css)
	}

	// The draft: the CSS is sanitized, what is removed is shown, and the site does not change.
	rec := b.do("POST", "/admin/appearance", appearanceForm(csrf, nil))
	body = rec.Body.String()
	if rec.Code != http.StatusOK || !strings.Contains(body, "Retiré du CSS personnalisé") || !strings.Contains(body, "@import retiré") ||
		!strings.Contains(body, "url() externe retirée") {
		t.Fatalf("save: %d\n%s", rec.Code, body)
	}
	if st := settings(); st.GalleryLayout == domain.LayoutMasonry || len(st.Tokens) > 0 || st.CustomCSS != "" {
		t.Errorf("the draft changed the site: %+v", st)
	}
	if home := b.do("GET", "/", nil).Body.String(); styleLink.MatchString(home) || strings.Contains(home, "layout-masonry") {
		t.Error("draft visible on the site")
	}
	a := draft()
	if a.GalleryLayout != "masonry" || a.PhotoLayout != "fullscreen" || a.Tokens["--color-accent"] != "#1f5f8b" || a.Tokens["--font-headings"] != "eb-garamond" ||
		a.Tokens["--headings-weight"] != "bold" || len(a.Tokens) != 3 || strings.Contains(a.CustomCSS, "evil") || !strings.Contains(a.CustomCSS, ".x {\n  color: red;\n}") {
		t.Errorf("draft: %+v", a)
	}

	// The preview shows it, in a frame of the admin only; ?live shows the site as it is.
	rec = b.do("GET", "/admin/preview/home", nil)
	body = rec.Body.String()
	if !strings.Contains(body, "layout-masonry") || !strings.Contains(body, `href="/admin/preview/style.css"`) || !strings.Contains(body, "is-preview") || !strings.Contains(body, `href="/series"`) ||
		rec.Header().Get("X-Frame-Options") != "SAMEORIGIN" || !strings.Contains(rec.Header().Get("Content-Security-Policy"), "frame-ancestors 'self'") ||
		rec.Header().Get("Cache-Control") != "no-store" {
		t.Errorf("preview: %d %v\n%s", rec.Code, rec.Header(), body)
	}
	if css := b.do("GET", "/admin/preview/style.css", nil).Body.String(); !strings.Contains(css, "--color-accent: #1f5f8b;") {
		t.Errorf("stylesheet of the preview: %s", css)
	}
	if css := b.do("GET", "/admin/preview/style.css?live", nil).Body.String(); strings.Contains(css, "#1f5f8b") {
		t.Errorf("stylesheet of the site online: %s", css)
	}
	if strings.Contains(b.do("GET", "/admin/preview/home?live", nil).Body.String(), "layout-masonry") {
		t.Error("the draft shows in the site online")
	}
	for _, page := range []string{"series", "photo"} {
		if rec := b.do("GET", "/admin/preview/"+page, nil); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "is-preview") {
			t.Errorf("preview of %s: %d", page, rec.Code)
		}
	}
	if rec := f.browser(t, "alpha.test").do("GET", "/admin/preview/home", nil); rec.Code == http.StatusOK {
		t.Error("draft visible without signing in")
	}
	if h := b.do("GET", "/", nil).Header(); h.Get("X-Frame-Options") != "DENY" {
		t.Errorf("the site can be framed: %v", h)
	}

	// Publication, after a confirmation that says what changes.
	clean := func(v url.Values) { v.Set("custom_css", a.CustomCSS) }
	rec = b.do("POST", "/admin/appearance", appearanceForm(csrf, func(v url.Values) { clean(v); v.Set("action", "confirm") }))
	if rec.Header().Get("Location") != "/admin/appearance?confirm=1" {
		t.Fatalf("confirmation: %d %s", rec.Code, rec.Header().Get("Location"))
	}
	if body := b.do("GET", "/admin/appearance?confirm=1", nil).Body.String(); !strings.Contains(body, "couleurs, polices, mises en page, CSS") {
		t.Error("confirmation without the list of changes")
	}
	rec = b.do("POST", "/admin/appearance", appearanceForm(csrf, func(v url.Values) { clean(v); v.Set("action", "publish") }))
	if rec.Header().Get("Location") != "/admin/appearance?ok=published" {
		t.Fatalf("publication: %d %s", rec.Code, rec.Header().Get("Location"))
	}
	body = b.do("GET", "/admin/appearance?ok=published", nil).Body.String()
	if !strings.Contains(body, `value="#1f5f8b"`) || !strings.Contains(body, `name="photo_layout" value="fullscreen" checked`) || !strings.Contains(body, "est en ligne. Vos visiteurs") {
		t.Error("read back")
	}

	// P-02: every theme file of the admin is linked with its version.
	if body := b.do("GET", "/admin/appearance", nil).Body.String(); regexp.MustCompile(`"/theme/[^v][^"]*"`).MatchString(body) {
		t.Error("admin file linked without its version")
	}
	// Public site: layout and stylesheet of the portfolio, served after the theme.
	home := b.do("GET", "/", nil).Body.String()
	m := styleLink.FindStringSubmatch(home)
	if m == nil || !strings.Contains(home, "layout-masonry") || strings.Index(home, m[1]) < strings.Index(home, "/style.css") ||
		!strings.Contains(home, strings.TrimSuffix(styleSheetLink.FindString(home), "/style.css")+`/fonts/eb-garamond.woff2`) {
		t.Fatalf("home: stylesheet %v", m)
	}
	css := b.do("GET", m[1], nil)
	for _, want := range []string{"--color-accent: #1f5f8b;", `--font-headings: "EB Garamond", Georgia, "Times New Roman", serif;`, "--headings-weight: 700;", ".x {"} {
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

	// Refusals: contrast, unknown color, font, theme, layout. Nothing is published.
	cases := []struct {
		name, want string
		edit       func(url.Values)
	}{
		{"contrast", "contraste de 1,", func(v url.Values) {
			v.Set("--color-background", "#222222")
			v.Set("--color-text", "#333333")
			v.Set("action", "publish")
		}},
		{"color", "Couleur invalide", func(v url.Values) { v.Set("--color-accent", "red;}body{display:none") }},
		{"font", "Police inconnue", func(v url.Values) { v.Set("--font-body", "comic-sans") }},
		{"theme", "Thème inconnu", func(v url.Values) { v.Set("theme", "../../etc") }},
		{"layout", "Mise en page inconnue", func(v url.Values) { v.Set("gallery_layout", "carousel") }},
		{"style", "invalide", func(v url.Values) { v.Set("apply", "style:nope") }},
		{"pair", "invalide", func(v url.Values) { v.Set("apply", "pair:nope") }},
		{"swatch", "invalide", func(v url.Values) { v.Set("apply", "color:--other:#111111") }},
		{"tagline too long", "Un des textes est trop long", func(v url.Values) { v.Set("tagline", strings.Repeat("a", domain.MaxTagline+1)) }},
		{"css too long", "dépasse", func(v url.Values) { v.Set("custom_css", strings.Repeat("a", 20_001)) }},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			rec := b.do("POST", "/admin/appearance", appearanceForm(csrf, func(v url.Values) { v.Set("photo_layout", "standard"); clean(v); c.edit(v) }))
			if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), c.want) {
				t.Errorf("%d, want message %q", rec.Code, c.want)
			}
			if settings().PhotoLayout != "fullscreen" {
				t.Error("refusal partly applied")
			}
		})
	}
	// The draft that cannot be read is corrected in one click, then discarded.
	b.do("POST", "/admin/appearance", appearanceForm(csrf, func(v url.Values) {
		clean(v)
		v.Set("--color-background", "#222222")
		v.Set("--color-text", "#333333")
		v.Set("apply", "fix")
	}))
	if text := draft().Tokens["--color-text"]; contrastRatio(text, "#222222") < minContrast {
		t.Errorf("corrected text: %s", text)
	}
	b.do("POST", "/admin/appearance", url.Values{"csrf": {csrf}, "action": {"discard"}})
	if !draft().Equal(a) {
		t.Errorf("after the discard: %+v", draft())
	}

	// Back to the previous version, then forward again.
	b.do("POST", "/admin/appearance", url.Values{"csrf": {csrf}, "action": {"rollback"}})
	if st := settings(); st.GalleryLayout == domain.LayoutMasonry || len(st.Tokens) != 0 || st.CustomCSS != "" {
		t.Errorf("previous version: %+v", st)
	}

	// Theme change: the colors entered (those of the old theme) are ignored; files served under
	// /themes/sepia/, the rest comes from the base theme.
	b.do("POST", "/admin/appearance", appearanceForm(csrf, func(v url.Values) {
		v.Set("theme", "sepia")
		v.Set("custom_css", "")
	}))
	if a := draft(); a.Theme != "sepia" || len(a.Tokens) != 0 {
		t.Errorf("after the theme change: %+v", a)
	}
	if body := b.do("GET", "/admin/appearance", nil).Body.String(); !strings.Contains(body, `value="#9c4a1a"`) || !strings.Contains(body, `<option value="sepia" selected>`) {
		t.Error("default colors of the sepia theme")
	}
	b.do("POST", "/admin/appearance", url.Values{"csrf": {csrf}, "theme": {"sepia"}, "gallery_layout": {"grid"}, "photo_layout": {"standard"},
		"--photo-title-style": {"italic"}, "action": {"publish"}})
	home = b.do("GET", "/", nil).Body.String()
	if !regexp.MustCompile(`href="/themes/sepia/v-[0-9a-f]{12}/tokens\.css"`).MatchString(home) || styleLink.MatchString(home) {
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
	if b.do("GET", "/themes/unknown/style.css", nil).Code != http.StatusNotFound {
		t.Error("unknown theme served")
	}
}

// The script of the editor posts the same form and gets the new state back.
func TestAdminAppearanceScript(t *testing.T) {
	f := newAdminFixture(t)
	b := f.browser(t, "alpha.test")
	csrf := b.signIn()
	post := func(edit func(url.Values)) (int, appearanceReply) {
		t.Helper()
		w := b.do("POST", "/admin/appearance", appearanceForm(csrf, edit), "Accept", "application/json")
		var out appearanceReply
		if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
			t.Fatalf("%d %s: %v", w.Code, w.Body, err)
		}
		return w.Code, out
	}
	code, st := post(func(v url.Values) { v.Set("apply", "style:notebook") })
	if code != http.StatusOK || !st.Changed || !st.Readable || st.Values["--font-headings"] != "courier-prime" || st.Values["gallery_layout"] != "masonry" ||
		st.Values["photo_layout"] != "standard" || !slices.Contains(st.Selected, "style:notebook") || st.Summaries["style"] != "Carnet" ||
		!strings.HasPrefix(st.Style, "/admin/preview/style.css?v=") {
		t.Errorf("style: %d %+v", code, st)
	}
	_, st = post(func(v url.Values) { v.Set("apply", "pair:contrast"); v.Set("--color-accent", "#d7372b") })
	if st.Values["--font-headings"] != "instrument-serif" || !slices.Contains(st.Selected, "pair:contrast") || st.Values["--color-text"] != "#16161a" {
		t.Errorf("pair of fonts: %+v", st)
	}
	_, st = post(func(v url.Values) {
		v.Set("--font-headings", "instrument-serif")
		v.Set("--font-photo-title", "space-grotesk")
	})
	if !strings.Contains(st.Notes["note-token-font-headings"], "pas de vrai gras") || !strings.Contains(st.Notes["note-token-font-photo-title"], "pas de vrai italique") {
		t.Errorf("notes: %+v", st.Notes)
	}
	_, st = post(func(v url.Values) { v.Set("--color-text", "#cccccc") })
	if st.Readable || !st.Changed || st.Status != "Corrigez les couleurs pour pouvoir publier." {
		t.Errorf("text too light: %+v", st)
	}
	if code, st = post(func(v url.Values) { v.Set("--color-text", "red") }); code != http.StatusUnprocessableEntity || !strings.Contains(st.Error, "Couleur invalide") {
		t.Errorf("invalid color: %d %+v", code, st)
	}
}

func (b *browser) upload(path, csrf string, file []byte, headers ...string) *httptest.ResponseRecorder {
	b.t.Helper()
	return b.uploadWith(path, map[string]string{"csrf": csrf}, file, headers...)
}

func (b *browser) uploadWith(path string, fields map[string]string, file []byte, headers ...string) *httptest.ResponseRecorder {
	b.t.Helper()
	var body bytes.Buffer
	m := multipart.NewWriter(&body)
	for name, value := range fields {
		_ = m.WriteField(name, value)
	}
	if file != nil {
		f, _ := m.CreateFormFile("file", "file")
		_, _ = f.Write(file)
	}
	_ = m.Close()
	req := httptest.NewRequest(http.MethodPost, "http://"+b.host+path, &body)
	req.RemoteAddr = b.addr
	req.Header.Set("Content-Type", m.FormDataContentType())
	req.Header.Set("Sec-Fetch-Site", "same-origin")
	for i := 0; i+1 < len(headers); i += 2 {
		req.Header.Set(headers[i], headers[i+1])
	}
	req.AddCookie(b.cookie)
	rec := httptest.NewRecorder()
	b.f.handler.ServeHTTP(rec, req)
	return rec
}

// Name, texts and logo of the site (F-67).
func TestAdminAppearanceIdentity(t *testing.T) {
	f := newAdminFixture(t)
	f.seedPhotos(t)
	b := f.browser(t, "alpha.test")
	csrf := b.signIn()
	texts := func(v url.Values) {
		v.Set("custom_css", "")
		v.Set("name", " Lou ")
		v.Set("subtitle", "Ceramics")
		v.Set("tagline", "Bowls\r\nand <b>plates</b>")
		v.Set("intro", "Fired in Brest.\r\nOpen on Sundays.")
		v.Set("action", "publish")
	}
	if rec := b.do("POST", "/admin/appearance", appearanceForm(csrf, texts)); rec.Header().Get("Location") != "/admin/appearance?ok=published" {
		t.Fatalf("texts: %d\n%s", rec.Code, rec.Body)
	}
	home := b.do("GET", "/", nil).Body.String()
	for _, want := range []string{`<span class="site-name__owner">Lou</span><span class="site-name__kind">Ceramics</span>`, "<title>Lou · Ceramics</title>",
		"Bowls and &lt;b&gt;plates&lt;/b&gt;", "Fired in Brest.\nOpen on Sundays."} {
		if !strings.Contains(home, want) {
			t.Errorf("home: missing %q\n%s", want, home)
		}
	}
	if strings.Contains(home, "enrichies au fil") {
		t.Error("automatic presentation beside the one that was written")
	}
	if rec := b.do("POST", "/admin/appearance", appearanceForm(csrf, func(v url.Values) { v.Set("name", " ") })); rec.Code != http.StatusUnprocessableEntity ||
		!strings.Contains(rec.Body.String(), "Le nom du site est obligatoire") {
		t.Errorf("empty name: %d", rec.Code)
	}

	// Logo: into the draft first, then online.
	var file bytes.Buffer
	if err := png.Encode(&file, image.NewNRGBA(image.Rect(0, 0, 300, 100))); err != nil {
		t.Fatal(err)
	}
	rec := b.upload("/admin/appearance/logo", csrf, file.Bytes(), "Accept", "application/json")
	var st appearanceReply
	if err := json.Unmarshal(rec.Body.Bytes(), &st); err != nil || st.Values["header"] != "logo" || st.LogoURL != "/logo/"+st.Values["logo"]+".png" || !st.Changed {
		t.Fatalf("logo: %d %s", rec.Code, rec.Body)
	}
	if strings.Contains(b.do("GET", "/", nil).Body.String(), "site-logo") {
		t.Error("logo online before the publication")
	}
	img := b.do("GET", st.LogoURL, nil)
	if img.Header().Get("Content-Type") != "image/png" || !strings.Contains(img.Header().Get("Cache-Control"), "immutable") || !bytes.HasPrefix(img.Body.Bytes(), []byte("\x89PNG")) {
		t.Errorf("file: %d %v", img.Code, img.Header())
	}
	if rec := f.browser(t, "beta.test").do("GET", st.LogoURL, nil); rec.Code != http.StatusNotFound {
		t.Errorf("logo served by another portfolio: %d", rec.Code)
	}
	for _, path := range []string{"/logo/unknown.png", "/logo/" + st.Values["logo"]} {
		if rec := b.do("GET", path, nil); rec.Code != http.StatusNotFound {
			t.Errorf("%s: %d", path, rec.Code)
		}
	}
	b.do("POST", "/admin/appearance", url.Values{"csrf": {csrf}, "header": {"logo"}, "logo": {st.Values["logo"]}, "logo_size": {"large"}, "action": {"publish"}})
	if home := b.do("GET", "/", nil).Body.String(); !strings.Contains(home, `<img class="site-logo site-logo--large" src="`+st.LogoURL+`" alt="Lou · Ceramics" width="300" height="100">`) {
		t.Errorf("logo missing:\n%s", home)
	}
	if rec := b.upload("/admin/appearance/logo", csrf, []byte("<svg/>")); rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), "pas une image PNG ou JPEG") {
		t.Errorf("SVG: %d", rec.Code)
	}
	if rec := b.upload("/admin/appearance/logo", csrf, make([]byte, maxAdminForm)); rec.Code != http.StatusRequestEntityTooLarge || !strings.Contains(rec.Body.String(), "1 Mo au plus") {
		t.Errorf("logo over the limit: %d %s", rec.Code, rec.Body)
	}
	if rec := b.upload("/admin/appearance/logo", "fake", file.Bytes()); rec.Code != http.StatusForbidden {
		t.Errorf("CSRF: %d", rec.Code)
	}
}

// Icon of the site: public pages and admin, in the draft first (F-67).
func TestAdminAppearanceIcon(t *testing.T) {
	f := newAdminFixture(t)
	f.seedPhotos(t)
	b := f.browser(t, "alpha.test")
	csrf := b.signIn()
	var file bytes.Buffer
	if err := png.Encode(&file, image.NewNRGBA(image.Rect(0, 0, 500, 500))); err != nil {
		t.Fatal(err)
	}
	rec := b.upload("/admin/appearance/icon", csrf, file.Bytes(), "Accept", "application/json")
	var st appearanceReply
	if err := json.Unmarshal(rec.Body.Bytes(), &st); err != nil || st.Values["icon"] == "" || st.IconURL != "/logo/"+st.Values["icon"]+".png" || !st.Changed || st.List != "icône du site" {
		t.Fatalf("icon: %d %s", rec.Code, rec.Body)
	}
	link := `<link rel="icon" href="` + st.IconURL + `" type="image/png" sizes="192x192">`
	pages := []string{"/", "/admin/appearance", "/unknown"}
	check := func(when string, own bool) {
		t.Helper()
		for _, path := range pages {
			page := b.do("GET", path, nil).Body.String()
			if strings.Contains(page, link) != own || strings.Contains(page, `/favicon.ico"`) == own {
				t.Errorf("%s, %s: wrong icon", when, path)
			}
		}
	}
	check("draft", false)
	b.do("POST", "/admin/appearance", appearanceForm(csrf, func(v url.Values) { v.Set("icon", st.Values["icon"]); v.Set("action", "publish") }))
	check("published", true)
	if home := b.do("GET", "/", nil).Body.String(); !strings.Contains(home, `<link rel="apple-touch-icon" href="`+st.IconURL+`">`) {
		t.Error("no icon for the home screen of a phone")
	}
	if page := f.browser(t, "beta.test").do("GET", "/", nil).Body.String(); strings.Contains(page, st.IconURL) {
		t.Error("icon on another portfolio")
	}
	b.do("POST", "/admin/appearance", appearanceForm(csrf, func(v url.Values) { v.Set("icon", st.Values["icon"]); v.Set("apply", "icon:none") }))
	check("removed in the draft", true)
	b.do("POST", "/admin/appearance", appearanceForm(csrf, func(v url.Values) { v.Set("action", "publish") }))
	check("removed", false)
	if rec := b.upload("/admin/appearance/icon", csrf, []byte("<svg/>")); rec.Code != http.StatusUnprocessableEntity {
		t.Errorf("SVG: %d", rec.Code)
	}
	if rec := b.upload("/admin/appearance/icon", "fake", file.Bytes()); rec.Code != http.StatusForbidden {
		t.Errorf("CSRF: %d", rec.Code)
	}
}

// Undoing a style sends the former one back; going back to the previous version keeps the draft.
func TestAppearanceStyleAndRollback(t *testing.T) {
	f := newAdminFixture(t)
	b := f.browser(t, "alpha.test")
	csrf := b.signIn()
	send := func(values url.Values) (st appearanceReply) {
		t.Helper()
		rec := b.do("POST", "/admin/appearance", values, "Accept", "application/json")
		if err := json.Unmarshal(rec.Body.Bytes(), &st); err != nil || rec.Code != http.StatusOK {
			t.Fatalf("%d %s", rec.Code, rec.Body)
		}
		return st
	}
	form := func(st appearanceReply) url.Values {
		v := url.Values{"csrf": {csrf}}
		for name, value := range st.Values {
			v.Set(name, value)
		}
		return v
	}
	first := send(url.Values{"csrf": {csrf}, "gallery_layout": {"grid"}, "photo_layout": {"standard"}, "--photo-title-style": {"italic"}})
	apply := form(first)
	apply.Set("apply", "style:darkroom")
	if st := send(apply); st.Values["style"] != "darkroom" || !st.Changed {
		t.Fatalf("style applied: %+v", st)
	}
	if st := send(form(first)); st.Changed || !slices.Contains(st.Selected, "style:light") {
		t.Errorf("style undone: %+v", st)
	}
	send(apply)
	back := form(first)
	back.Set("apply", "style:light")
	if st := send(back); st.Changed {
		t.Errorf("back to the first style: %+v", st)
	}
	unknown := form(first)
	unknown.Set("style", "unknown")
	if st := send(unknown); st.Changed {
		t.Errorf("unknown style: %+v", st)
	}

	apply.Set("action", "publish")
	b.do("POST", "/admin/appearance", apply)
	send(url.Values{"csrf": {csrf}, "tagline": {"Not published yet"}})
	if loc := b.do("POST", "/admin/appearance", url.Values{"csrf": {csrf}, "action": {"rollback"}}).Header().Get("Location"); loc != "/admin/appearance?ok=rollback" {
		t.Errorf("rollback: %s", loc)
	}
	page := b.do("GET", "/admin/appearance?ok=rollback", nil).Body.String()
	for _, want := range []string{"La version précédente est de nouveau en ligne.", "sont toujours là", "Not published yet"} {
		if !strings.Contains(page, want) {
			t.Errorf("page after the rollback: missing %q", want)
		}
	}
}

func TestLogoLost(t *testing.T) {
	draw := func(ink, paper color.Color) []byte {
		img := image.NewNRGBA(image.Rect(0, 0, 40, 20))
		for y := range 20 {
			for x := range 40 {
				img.Set(x, y, paper)
				if x > 10 && x < 30 {
					img.Set(x, y, ink)
				}
			}
		}
		var out bytes.Buffer
		if err := png.Encode(&out, img); err != nil {
			t.Fatal(err)
		}
		return out.Bytes()
	}
	ink, paper := color.Gray{Y: 0x16}, color.Gray{Y: 0xfa}
	for _, c := range []struct {
		name       string
		file       []byte
		background string
		want       bool
	}{
		{"dark on light", draw(ink, color.Transparent), "#fafaf7", false},
		{"dark on dark", draw(ink, color.Transparent), "#16161a", true},
		{"light on light", draw(paper, color.Transparent), "#fafaf7", true},
		{"own background", draw(ink, paper), "#16161a", false},
		{"nothing drawn", draw(color.Transparent, color.Transparent), "#16161a", false},
		{"damaged", []byte("x"), "#16161a", false},
	} {
		if got := logoLost(c.file, c.background); got != c.want {
			t.Errorf("%s: %v", c.name, got)
		}
	}
}

// The look travels from one site to another, without the texts nor the logo (F-65).
func TestAppearanceArchive(t *testing.T) {
	f := newAdminFixture(t)
	b := f.browser(t, "alpha.test")
	csrf := b.signIn()
	b.do("POST", "/admin/appearance", appearanceForm(csrf, func(v url.Values) { v.Set("tagline", "Private words"); v.Set("custom_css", ".x { color: red }") }))
	rec := b.do("GET", "/admin/appearance/export", nil)
	archive := rec.Body.Bytes()
	if rec.Header().Get("Content-Type") != "application/zip" || !strings.Contains(rec.Header().Get("Content-Disposition"), "alpha-appearance.zip") {
		t.Fatalf("export: %d %v", rec.Code, rec.Header())
	}
	l, css, err := readLook(archive)
	if err != nil || l.Tokens["--color-accent"] != "#1f5f8b" || l.GalleryLayout != "masonry" || !strings.Contains(css, ".x {") {
		t.Errorf("archive: %+v %q %v", l, css, err)
	}
	if raw, _ := json.Marshal(l); strings.Contains(string(raw), "Private") {
		t.Error("texts in the archive")
	}

	b.do("POST", "/admin/appearance", url.Values{"csrf": {csrf}, "action": {"discard"}})
	if rec := b.upload("/admin/appearance/import", csrf, archive); rec.Code != http.StatusSeeOther {
		t.Fatalf("import: %d\n%s", rec.Code, rec.Body)
	}
	st, err := f.appearance.State(context.Background(), f.alpha.ID)
	if err != nil {
		t.Fatal(err)
	}
	if a := st.Draft.Appearance(); !st.Changed || a.Tokens["--color-accent"] != "#1f5f8b" || a.Tokens["--headings-weight"] != "bold" || a.GalleryLayout != "masonry" || a.CustomCSS != css ||
		a.Tagline != st.Published.Settings.Tagline || a.Name != st.Published.Name {
		t.Errorf("draft: %+v", a)
	}

	pack := func(l look, css string) []byte {
		var out bytes.Buffer
		if err := writeLook(&out, l, css); err != nil {
			t.Fatal(err)
		}
		return out.Bytes()
	}
	for _, c := range []struct {
		name, want string
		file       []byte
	}{
		{"not an archive", "apparence enregistrée par Graphorama", []byte("hello")},
		{"no file", "apparence enregistrée par Graphorama", nil},
		{"other version", "apparence enregistrée par Graphorama", pack(look{Format: 2, Theme: "default"}, "")},
		{"oversized", "apparence enregistrée par Graphorama", pack(look{Format: 1, Theme: "default", Style: strings.Repeat("a", maxLookEntry)}, "")},
		{"theme not installed", "besoin du thème « sepia »", pack(look{Format: 1, Theme: "sepia"}, "")},
		{"bad color", "invalide", pack(look{Format: 1, Theme: "default", Tokens: map[string]string{"--color-text": "red;}"}}, "")},
		{"unknown token", "invalide", pack(look{Format: 1, Theme: "default", Tokens: map[string]string{"--other": "#111111"}}, "")},
		{"bad font", "invalide", pack(look{Format: 1, Theme: "default", Tokens: map[string]string{"--font-body": "comic-sans"}}, "")},
		{"bad layout", "Mise en page inconnue", pack(look{Format: 1, Theme: "default", GalleryLayout: "carousel"}, "")},
	} {
		if rec := b.upload("/admin/appearance/import", csrf, c.file); rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), c.want) {
			t.Errorf("%s: %d, want %q", c.name, rec.Code, c.want)
		}
	}
	// The CSS of an archive goes through the sanitizer like any other (S-10).
	rec = b.upload("/admin/appearance/import", csrf, pack(look{Format: 1, Theme: "default"}, "@import url(https://evil.example/x.css);"))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "@import retiré") {
		t.Errorf("CSS to sanitize: %d", rec.Code)
	}
}

// Without another installed theme, the theme choice does not appear.
func TestAdminAppearanceSingleTheme(t *testing.T) {
	f := newAdminFixture(t)
	b := f.browser(t, "alpha.test")
	b.signIn()
	body := b.do("GET", "/admin/appearance", nil).Body.String()
	if strings.Contains(body, `<select id="theme"`) {
		t.Error("theme choice with a single theme")
	}
	if strings.Contains(body, "/admin/preview/series") {
		t.Error("preview of a series offered without any series")
	}
}

// The ready-made styles and pairs of the default theme are complete and readable, down to the
// softer shades derived from their colors, and every font offered is served by the site (F-66).
func TestDefaultThemeSets(t *testing.T) {
	th, err := loadTheme(defaultTheme, themes.Default(), "", nil)
	if err != nil {
		t.Fatal(err)
	}
	d := th.desc
	if len(d.Styles) != 6 || len(d.Choices) != 19 || len(d.Pairs) != 7 {
		t.Errorf("%d styles, %d fonts, %d pairs", len(d.Styles), len(d.Choices), len(d.Pairs))
	}
	for _, x := range d.Styles {
		values := d.tokens(x.Tokens)
		if _, ratio, _, low := d.lowContrast(values); low {
			t.Errorf("%s: contrast %.1f", x.Key, ratio)
		}
		css := portfolioStyle(th, domain.PortfolioSettings{Tokens: d.overrides(values)})
		if m := regexp.MustCompile(`--color-muted: (#[0-9a-f]{6});`).FindStringSubmatch(css); m != nil && contrastRatio(m[1], values["--color-background"]) < minContrast {
			t.Errorf("%s: muted text %s hard to read", x.Key, m[1])
		}
	}
	fonts, err := fs.ReadFile(themes.Default(), "static/fonts.css")
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range d.Choices {
		if _, err := fs.Stat(themes.Default(), "static/fonts/"+c.File); err != nil || !strings.Contains(string(fonts), c.File) {
			t.Errorf("font %s not served: %v", c.Label, err)
		}
	}
}
