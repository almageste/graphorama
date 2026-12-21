package web

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"io"
	"io/fs"
	"math"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/almageste/graphorama/internal/domain"
)

// Themes chosen per portfolio (F-62, F-63) and appearance settings (F-38).

// defaultTheme is the name of the base theme (Options.Theme).
const defaultTheme = "default"

// themeDesc describes what a theme lets the admin adjust (theme.json file): colors and fonts that
// can be overridden, and the fonts offered. The font stacks stay in the theme: the code writes no
// style.
type themeDesc struct {
	Name     string       `json:"name"`
	Colors   []tokenDesc  `json:"colors"`
	Contrast [][2]string  `json:"contrast"`
	Fonts    []tokenDesc  `json:"fonts"`
	Choices  []fontChoice `json:"font_choices"`
}

type tokenDesc struct {
	Token   string `json:"token"`
	Label   string `json:"label"`
	Default string `json:"default"`
}

type fontChoice struct {
	Key   string `json:"key"`
	Label string `json:"label"`
	Stack string `json:"stack"`
}

func (d themeDesc) stack(key string) (string, bool) {
	for _, c := range d.Choices {
		if c.Key == key {
			return c.Stack, true
		}
	}
	return "", false
}

func (d themeDesc) defaultOf(token string) string {
	for _, t := range slices.Concat(d.Colors, d.Fonts) {
		if t.Token == token {
			return t.Default
		}
	}
	return ""
}

// check refuses an inconsistent descriptor at startup rather than on saving.
func (d themeDesc) check() error {
	for _, c := range d.Colors {
		if !domain.IsValidTokenOverride(c.Token, c.Default) || !domain.IsHexColor(c.Default) {
			return fmt.Errorf("color %q: invalid token or default value", c.Token)
		}
	}
	for _, c := range d.Choices {
		if !domain.IsValidSlug(c.Key) || c.Stack == "" || strings.ContainsAny(c.Stack, ";{}<>\\") {
			return fmt.Errorf("invalid font %q", c.Key)
		}
	}
	for _, f := range d.Fonts {
		if _, ok := d.stack(f.Default); !ok || !domain.IsValidTokenOverride(f.Token, f.Default) {
			return fmt.Errorf("font %q: invalid token or default value", f.Token)
		}
	}
	for _, pair := range d.Contrast {
		if d.defaultOf(pair[0]) == "" || d.defaultOf(pair[1]) == "" {
			return fmt.Errorf("contrast %v: unknown colors", pair)
		}
	}
	return nil
}

// themeSet is a loaded theme: checked public templates, static files, descriptor.
type themeSet struct {
	name  string
	label string
	// pages are the parsed templates, by language then by page.
	pages  map[domain.Locale]map[string]*template.Template
	static fs.FS
	// prefix is the path of its static files: /theme for the base theme, /themes/<name> for the
	// others.
	prefix string
	desc   themeDesc
}

func loadTheme(name string, fsys fs.FS, basePath string, base map[domain.Locale]*translator) (*themeSet, error) {
	t := &themeSet{name: name, label: name, pages: map[domain.Locale]map[string]*template.Template{}, prefix: "/theme"}
	if name != defaultTheme {
		t.prefix = "/themes/" + name
	}
	translators, err := loadTranslators(fsys, base)
	if err != nil {
		return nil, fmt.Errorf("theme %s: %w", name, err)
	}
	for locale, tr := range translators {
		pages := map[string]*template.Template{}
		t.pages[locale] = pages
		for _, page := range []string{"home", "series", "photo", "browse", "text", "message", "thanks", "cart"} {
			tpl, err := template.New("").Funcs(templateFuncs(basePath, tr)).ParseFS(fsys, "templates/layout.html", "templates/partials.html", "templates/"+page+".html")
			if err != nil {
				return nil, fmt.Errorf("theme %s: template %s: %w", name, page, err)
			}
			pages[page] = tpl
		}
		// Dry run: an overridden template that reads a missing field fails at startup rather
		// than on the first page of a visitor.
		for page, body := range samplePageBodies() {
			data := pageData{Title: "Test", Portfolio: &PortfolioView{Name: "Test", StyleURL: "/portfolio.css"}, Heading: "Test", Message: "Test", Body: body, Static: t.prefix}
			if err := pages[page].ExecuteTemplate(io.Discard, "layout", data); err != nil {
				return nil, fmt.Errorf("theme %s: template %s: %w", name, page, err)
			}
		}
	}
	static, err := fs.Sub(fsys, "static")
	if err != nil {
		return nil, fmt.Errorf("theme %s: static folder: %w", name, err)
	}
	t.static = static
	raw, err := fs.ReadFile(fsys, "theme.json")
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, fmt.Errorf("theme %s: theme.json: %w", name, err)
	}
	if err == nil {
		dec := json.NewDecoder(strings.NewReader(string(raw)))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&t.desc); err != nil {
			return nil, fmt.Errorf("theme %s: theme.json: %w", name, err)
		}
		if err := t.desc.check(); err != nil {
			return nil, fmt.Errorf("theme %s: theme.json: %w", name, err)
		}
		if t.desc.Name != "" {
			t.label = t.desc.Name
		}
	}
	return t, nil
}

// theme returns the theme chosen by the portfolio, or the base theme if it no longer exists.
func (s *server) theme(name string) *themeSet {
	if t, ok := s.themes[name]; ok {
		return t
	}
	return s.themes[defaultTheme]
}

// themeNames returns the available themes, the base theme first.
func (s *server) themeNames() []string {
	names := []string{defaultTheme}
	for n := range s.themes {
		if n != defaultTheme {
			names = append(names, n)
		}
	}
	slices.Sort(names[1:])
	return names
}

// portfolioStyle writes the stylesheet of the portfolio: overridden tokens known to the theme, then
// custom CSS already sanitized (S-10). Empty: nothing to serve.
func portfolioStyle(t *themeSet, st domain.PortfolioSettings) string {
	var b strings.Builder
	var decls []string
	for _, c := range t.desc.Colors {
		if v, ok := st.Tokens[c.Token]; ok && domain.IsHexColor(v) && !strings.EqualFold(v, c.Default) {
			decls = append(decls, fmt.Sprintf("  %s: %s;\n", c.Token, strings.ToLower(v)))
		}
	}
	for _, f := range t.desc.Fonts {
		if v, ok := st.Tokens[f.Token]; ok && v != f.Default {
			if stack, ok := t.desc.stack(v); ok {
				decls = append(decls, fmt.Sprintf("  %s: %s;\n", f.Token, stack))
			}
		}
	}
	if len(decls) > 0 {
		b.WriteString("/* Portfolio appearance settings */\n:root {\n")
		for _, d := range decls {
			b.WriteString(d)
		}
		b.WriteString("}\n")
	}
	if css := strings.TrimSpace(st.CustomCSS); css != "" {
		b.WriteString("\n/* Custom CSS */\n")
		b.WriteString(css)
		b.WriteString("\n")
	}
	return b.String()
}

func styleVersion(css string) string {
	sum := sha256.Sum256([]byte(css))
	return hex.EncodeToString(sum[:6])
}

// portfolioCSS serves /portfolio.css. With the right version (?v=), the file never changes: it is cached for a year; otherwise for a minute.
func (s *server) portfolioCSS(w http.ResponseWriter, r *http.Request, p domain.Portfolio) {
	css := portfolioStyle(s.theme(p.Settings.Theme), p.Settings)
	if css == "" {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "text/css; charset=utf-8")
	if r.URL.Query().Get("v") == styleVersion(css) {
		w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	} else {
		w.Header().Set("Cache-Control", "public, max-age=60")
	}
	_, _ = io.WriteString(w, css)
}

// styleURL returns the versioned address of the portfolio stylesheet, or "" if there is none.
func (s *server) styleURL(p domain.Portfolio) string {
	css := portfolioStyle(s.theme(p.Settings.Theme), p.Settings)
	if css == "" {
		return ""
	}
	return "/portfolio.css?v=" + styleVersion(css)
}

// contrastRatio computes the WCAG 2 contrast ratio between two “#rrggbb” colors.
func contrastRatio(a, b string) float64 {
	la, lb := luminance(a), luminance(b)
	if la < lb {
		la, lb = lb, la
	}
	return (la + 0.05) / (lb + 0.05)
}

func luminance(hexColor string) float64 {
	channel := func(i int) float64 {
		v, _ := strconv.ParseUint(hexColor[i:i+2], 16, 8)
		c := float64(v) / 255
		if c <= 0.03928 {
			return c / 12.92
		}
		return math.Pow((c+0.055)/1.055, 2.4)
	}
	return 0.2126*channel(1) + 0.7152*channel(3) + 0.0722*channel(5)
}
