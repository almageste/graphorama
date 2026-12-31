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
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/almageste/graphorama/internal/domain"
)

// Themes chosen per portfolio (F-62, F-63) and appearance settings (F-38).

// defaultTheme is the name of the base theme (Options.Theme).
const defaultTheme = "default"

// themeDesc describes what a theme lets the admin adjust (theme.json file): colors and fonts that
// can be overridden, the fonts offered, and ready-made sets of values. The styles stay in the theme:
// the code writes none of its own.
type themeDesc struct {
	Name     string      `json:"name"`
	Colors   []colorDesc `json:"colors"`
	Contrast [][2]string `json:"contrast"`
	// Derived are the secondary colors, mixed from the text and the background as soon as one of
	// the two is changed: a dark background needs light rules and captions.
	Derived []derivedColor `json:"derived"`
	Fonts   []fontDesc     `json:"fonts"`
	Choices []fontChoice   `json:"font_choices"`
	// Pairs are fonts that go well together; Styles set colors, fonts and layouts at once (F-66).
	Pairs  []tokenSet `json:"font_pairs"`
	Styles []tokenSet `json:"styles"`
}

type colorDesc struct {
	Token    string   `json:"token"`
	Label    string   `json:"label"`
	Hint     string   `json:"hint"`
	Default  string   `json:"default"`
	Swatches []swatch `json:"swatches"`
}

type swatch struct {
	Label string `json:"label"`
	Value string `json:"value"`
}

// derivedColor mixes Mix percent of the text color into the background, or more until MinContrast
// is reached.
type derivedColor struct {
	Token       string  `json:"token"`
	Mix         int     `json:"mix"`
	MinContrast float64 `json:"min_contrast"`
}

// fontDesc is an adjustable font. Variants, optional, is the prefix of the variables of a title
// that can also be in italics, bold or small capitals: <prefix>-style, -weight and -caps.
type fontDesc struct {
	Token    string `json:"token"`
	Label    string `json:"label"`
	Default  string `json:"default"`
	Variants string `json:"variants"`
	Italic   bool   `json:"italic"`
}

type fontChoice struct {
	Key string `json:"key"`
	// Label is the name of the font: it is not translated.
	Label string `json:"label"`
	Stack string `json:"stack"`
	// Scale evens out the apparent size of the titles from one font to another.
	Scale float64 `json:"scale"`
	// File is the file of static/fonts to load early; NoBold and NoItalic: the browser imitates
	// this variant, less finely.
	File     string `json:"file"`
	NoBold   bool   `json:"no_bold"`
	NoItalic bool   `json:"no_italic"`
}

// tokenSet is a ready-made set of values. The tokens it does not name take their default value.
type tokenSet struct {
	Key           string            `json:"key"`
	Label         string            `json:"label"`
	Tokens        map[string]string `json:"tokens"`
	GalleryLayout string            `json:"gallery_layout"`
	PhotoLayout   string            `json:"photo_layout"`
}

// variantDesc is a yes/no setting of a title: the value of the token when it is on or off, and the
// CSS of these values.
type variantDesc struct {
	Suffix, On, Off string
	CSS             map[string]string
}

var fontVariants = []variantDesc{
	{"-style", "italic", "normal", map[string]string{"italic": "italic", "normal": "normal"}},
	{"-weight", "bold", "regular", map[string]string{"bold": "700", "regular": "400"}},
	{"-caps", "small-caps", "normal", map[string]string{"small-caps": "small-caps", "normal": "normal"}},
}

// defaultVariant returns the default value of a variant of the title.
func (f fontDesc) defaultVariant(v variantDesc) string {
	if v.Suffix == "-style" && f.Italic {
		return v.On
	}
	return v.Off
}

func (d themeDesc) choice(key string) (fontChoice, bool) {
	for _, c := range d.Choices {
		if c.Key == key {
			return c, true
		}
	}
	return fontChoice{}, false
}

// tokens returns the value of every adjustable token: those of set when they are valid, otherwise
// the default ones.
func (d themeDesc) tokens(set map[string]string) map[string]string {
	out := map[string]string{}
	for _, c := range d.Colors {
		out[c.Token] = c.Default
		if v := set[c.Token]; domain.IsHexColor(v) {
			out[c.Token] = strings.ToLower(v)
		}
	}
	for _, f := range d.Fonts {
		out[f.Token] = f.Default
		if _, ok := d.choice(set[f.Token]); ok {
			out[f.Token] = set[f.Token]
		}
		if f.Variants == "" {
			continue
		}
		for _, v := range fontVariants {
			out[f.Variants+v.Suffix] = f.defaultVariant(v)
			if x := set[f.Variants+v.Suffix]; x == v.On || x == v.Off {
				out[f.Variants+v.Suffix] = x
			}
		}
	}
	return out
}

// overrides only keeps the values that differ from the default ones: these are saved.
func (d themeDesc) overrides(values map[string]string) map[string]string {
	defaults, out := d.tokens(nil), map[string]string{}
	for token, v := range d.tokens(values) {
		if v != defaults[token] {
			out[token] = v
		}
	}
	return out
}

// lowContrast returns the first pair of colors too close to be read, and the corrected value of the
// first of the two (F-68).
func (d themeDesc) lowContrast(values map[string]string) (pair [2]string, ratio float64, fixed string, low bool) {
	for _, p := range d.Contrast {
		if r := contrastRatio(values[p[0]], values[p[1]]); r < minContrast {
			return p, r, readableOn(values[p[0]], values[p[1]]), true
		}
	}
	return pair, 0, "", false
}

// check refuses an inconsistent descriptor at startup rather than on saving.
func (d themeDesc) check() error {
	for _, c := range d.Colors {
		if !domain.IsValidTokenOverride(c.Token, c.Default) || !domain.IsHexColor(c.Default) {
			return fmt.Errorf("color %q: invalid token or default value", c.Token)
		}
		for _, sw := range c.Swatches {
			if !domain.IsHexColor(sw.Value) {
				return fmt.Errorf("color %q: invalid suggestion %q", c.Token, sw.Value)
			}
		}
	}
	for _, c := range d.Choices {
		if !domain.IsValidSlug(c.Key) || c.Stack == "" || strings.ContainsAny(c.Stack, ";{}<>\\") || c.Scale < 0 || c.Scale > 2 || (c.File != "" && !fs.ValidPath(c.File)) {
			return fmt.Errorf("invalid font %q", c.Key)
		}
	}
	for _, f := range d.Fonts {
		if _, ok := d.choice(f.Default); !ok || !domain.IsValidTokenOverride(f.Token, f.Default) {
			return fmt.Errorf("font %q: invalid token or default value", f.Token)
		}
		if f.Variants != "" && !domain.IsValidTokenOverride(f.Variants+"-style", "normal") {
			return fmt.Errorf("font %q: invalid variants %q", f.Token, f.Variants)
		}
	}
	known := d.tokens(nil)
	for _, pair := range d.Contrast {
		if !domain.IsHexColor(known[pair[0]]) || !domain.IsHexColor(known[pair[1]]) {
			return fmt.Errorf("contrast %v: unknown colors", pair)
		}
	}
	if len(d.Derived) > 0 && len(d.Contrast) == 0 {
		return errors.New("derived colors need a contrast pair: text, then background")
	}
	for _, c := range d.Derived {
		if !domain.IsValidTokenOverride(c.Token, "#000000") || c.Mix < 0 || c.Mix > 100 {
			return fmt.Errorf("invalid derived color %q", c.Token)
		}
	}
	for _, set := range slices.Concat(d.Pairs, d.Styles) {
		if !domain.IsValidSlug(set.Key) || set.Label == "" {
			return fmt.Errorf("invalid set of values %q", set.Key)
		}
		all := d.tokens(set.Tokens)
		for token, v := range set.Tokens {
			if all[token] != v {
				return fmt.Errorf("set of values %q: invalid value %q for %s", set.Key, v, token)
			}
		}
		if _, _, _, low := d.lowContrast(all); low {
			return fmt.Errorf("set of values %q: not enough contrast", set.Key)
		}
		if _, err := (domain.PortfolioSettings{GalleryLayout: domain.GalleryLayout(set.GalleryLayout), PhotoLayout: domain.PhotoLayout(set.PhotoLayout)}).Normalize(); err != nil {
			return fmt.Errorf("set of values %q: %w", set.Key, err)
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
	// version is a fingerprint of the static files, part of their address; empty: not versioned.
	version string
	desc    themeDesc
}

// versionFolder is the first segment of a versioned static path: /theme/v-<fingerprint>/style.css.
var versionFolder = regexp.MustCompile(`^v-[0-9a-f]{12}$`)

// staticPath is the folder of the static files in the pages. It changes with their content, so that
// a browser never combines the stylesheets of two releases (P-02): style.css reads the tokens
// declared in tokens.css, and a stale copy of one of them breaks the page. The version is in the
// path rather than in a parameter to cover the relative addresses inside the files (fonts).
func (t *themeSet) staticPath() string {
	if t.version == "" {
		return t.prefix
	}
	return t.prefix + "/v-" + t.version
}

func staticVersion(static fs.FS) (string, error) {
	h := sha256.New()
	err := fs.WalkDir(static, ".", func(name string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		body, err := fs.ReadFile(static, name)
		if err != nil {
			return err
		}
		fmt.Fprintf(h, "%s\x00%d\x00", name, len(body))
		h.Write(body)
		return nil
	})
	if err != nil {
		return "", fmt.Errorf("version of the static files: %w", err)
	}
	return hex.EncodeToString(h.Sum(nil)[:6]), nil
}

// serveStatic serves the static files of the theme. Under the current version, a file never changes:
// it is cached for a year. Under another one (page of another release, during a deployment), the
// current file is served but not kept. Without a version, cacheControl applies.
func (t *themeSet) serveStatic(cacheControl string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		value := cacheControl
		if folder, name, ok := strings.Cut(r.PathValue("name"), "/"); ok && versionFolder.MatchString(folder) {
			r.SetPathValue("name", name)
			value = "no-store"
			if folder == "v-"+t.version {
				value = "public, max-age=31536000, immutable"
			}
		}
		themeFile(w, r, t.static, value)
	})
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
		for _, page := range []string{"home", "series", "photo", "browse", "text", "message", "thanks", "cart", "tracking", "books", "book", "friends"} {
			tpl, err := template.New("").Funcs(templateFuncs(basePath, tr)).ParseFS(fsys, "templates/layout.html", "templates/partials.html", "templates/"+page+".html")
			if err != nil {
				return nil, fmt.Errorf("theme %s: template %s: %w", name, page, err)
			}
			pages[page] = tpl
		}
		// Dry run: an overridden template that reads a missing field fails at startup rather
		// than on the first page of a visitor.
		for page, body := range samplePageBodies() {
			data := pageData{Title: "Test", Portfolio: &PortfolioView{Name: "Test", StyleURL: "/portfolio.css", Tagline: "Test", Intro: "Test", Logo: &LogoView{Size: "medium"}, Icon: &LogoView{}}, Fonts: []string{"x.woff2"}, Heading: "Test", Message: "Test", Body: body, Static: t.prefix}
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
	if decls := t.desc.declarations(st.Tokens); len(decls) > 0 {
		b.WriteString("/* Portfolio appearance settings */\n:root {\n")
		for _, d := range decls {
			fmt.Fprintf(&b, "  %s: %s;\n", d[0], d[1])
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

// declarations returns the CSS variables that differ from those of the theme.
func (d themeDesc) declarations(set map[string]string) (out [][2]string) {
	values, defaults := d.tokens(set), d.tokens(nil)
	for _, c := range d.Colors {
		if values[c.Token] != defaults[c.Token] {
			out = append(out, [2]string{c.Token, values[c.Token]})
		}
	}
	if len(d.Contrast) > 0 {
		text, background := d.Contrast[0][0], d.Contrast[0][1]
		if values[text] != defaults[text] || values[background] != defaults[background] {
			for _, c := range d.Derived {
				out = append(out, [2]string{c.Token, c.color(values[text], values[background])})
			}
		}
	}
	for _, f := range d.Fonts {
		if values[f.Token] != f.Default {
			c, _ := d.choice(values[f.Token])
			out = append(out, [2]string{f.Token, c.Stack})
			if f.Variants != "" && c.Scale > 0 {
				out = append(out, [2]string{f.Variants + "-scale", strconv.FormatFloat(c.Scale, 'f', -1, 64)})
			}
		}
		if f.Variants == "" {
			continue
		}
		for _, v := range fontVariants {
			if x := values[f.Variants+v.Suffix]; x != defaults[f.Variants+v.Suffix] {
				out = append(out, [2]string{f.Variants + v.Suffix, v.CSS[x]})
			}
		}
	}
	return out
}

// preloads returns the font files to load early: those of the texts and of the series titles.
func (d themeDesc) preloads(set map[string]string) (files []string) {
	values := d.tokens(set)
	for _, token := range []string{"--font-headings", "--font-body"} {
		if c, ok := d.choice(values[token]); ok && c.File != "" && !slices.Contains(files, c.File) {
			files = append(files, c.File)
		}
	}
	return files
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

// minContrast is the threshold of WCAG level AA for text (Q-04).
const minContrast = 4.5

// mixColors returns percent of a and the rest of b.
func mixColors(a, b string, percent int) string {
	out := "#"
	for i := 1; i < 7; i += 2 {
		x, _ := strconv.ParseInt(a[i:i+2], 16, 0)
		y, _ := strconv.ParseInt(b[i:i+2], 16, 0)
		out += fmt.Sprintf("%02x", (int(x)*percent+int(y)*(100-percent)+50)/100)
	}
	return out
}

func (c derivedColor) color(text, background string) string {
	for p := c.Mix; p < 100; p++ {
		if v := mixColors(text, background, p); contrastRatio(v, background) >= c.MinContrast {
			return v
		}
	}
	return text
}

// readableOn moves a color towards black or white, whichever stands out most from the background,
// until it reads comfortably (7:1, or the best possible).
func readableOn(color, background string) string {
	target := "#ffffff"
	if contrastRatio("#000000", background) >= contrastRatio(target, background) {
		target = "#000000"
	}
	for p := 0; p <= 100; p += 2 {
		if v := mixColors(target, color, p); contrastRatio(v, background) >= 7 {
			return v
		}
	}
	return target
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
