package web

import (
	"context"
	"encoding/json"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"maps"
	"net/url"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/almageste/graphorama/internal/app"
	"github.com/almageste/graphorama/internal/domain"
	"github.com/almageste/graphorama/themes"
)

var (
	french  = &translator{locale: domain.LocaleFrench}
	english = &translator{locale: domain.LocaleEnglish}
)

// messagesInCode lists the message keys written in Go: literals passed to T, N and msg, and to
// the functions that translate their arguments.
func messagesInCode(t *testing.T, dir string, calls ...string) []string {
	t.Helper()
	paths, err := filepath.Glob(filepath.Join(dir, "*.go"))
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, path := range paths {
		if strings.HasSuffix(path, "_test.go") {
			continue
		}
		file, err := parser.ParseFile(token.NewFileSet(), path, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		ast.Inspect(file, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			name := ""
			switch f := call.Fun.(type) {
			case *ast.Ident:
				name = f.Name
			case *ast.SelectorExpr:
				name = f.Sel.Name
			}
			if !slices.Contains(calls, name) {
				return true
			}
			args := call.Args
			if name == "T" || name == "N" || name == "drop" {
				args = args[:1]
			}
			for _, a := range args {
				if lit, ok := a.(*ast.BasicLit); ok && lit.Kind == token.STRING {
					s, _ := strconv.Unquote(lit.Value)
					out = append(out, s)
				}
			}
			return true
		})
	}
	return out
}

var templateMessage = regexp.MustCompile(`[{(]tn? "([^"]+)"`)

// TestCatalogIsComplete: every message of the code and of the theme has a French translation
// that takes the same arguments, and the catalog holds nothing else.
func TestCatalogIsComplete(t *testing.T) {
	theme := themes.Default()
	used := map[string]bool{"%s": false}
	for _, m := range messagesInCode(t, ".", "T", "N", "msg", "message", "adminMessage") {
		used[m] = true
	}
	for _, m := range messagesInCode(t, "../domain", "drop") {
		used[m] = true
	}
	for _, m := range []string{app.FieldTitle, app.FieldCaption, app.FieldVisibility, app.FieldFeatured, app.FieldRank, app.FieldTags, app.FieldSeries,
		app.FieldProducts, app.FieldArtist, "published", "hidden", "draft", "yes", "no"} {
		used[m] = true
	}
	var desc themeDesc
	raw, err := fs.ReadFile(theme, "theme.json")
	if err == nil {
		err = json.Unmarshal(raw, &desc)
	}
	if err != nil {
		t.Fatal(err)
	}
	used[desc.Name] = true
	for _, c := range desc.Colors {
		used[c.Label], used[c.Hint] = true, true
		for _, sw := range c.Swatches {
			used[sw.Label] = true
		}
	}
	for _, f := range desc.Fonts {
		used[f.Label] = true
	}
	for _, set := range slices.Concat(desc.Pairs, desc.Styles) {
		used[set.Label] = true
	}
	err = fs.WalkDir(theme, "templates", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		src, err := fs.ReadFile(theme, path)
		for _, m := range templateMessage.FindAllStringSubmatch(string(src), -1) {
			used[m[1]] = true
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	delete(used, "%s")
	delete(used, "")

	trs, err := loadTranslators(theme, nil)
	if err != nil {
		t.Fatal(err)
	}
	fr := trs[domain.LocaleFrench].catalog
	for m := range used {
		v, ok := fr[m]
		if !ok {
			t.Errorf("no French translation for %q", m)
		}
		if strings.Contains(m, "|") != strings.Contains(v, "|") {
			t.Errorf("%q and its translation %q do not both have a plural", m, v)
		}
	}
	for m := range fr {
		if !used[m] {
			t.Errorf("unused message in fr.json: %q", m)
		}
	}
}

// templateText finds words left in templates outside {{t}}.
func TestTemplatesHaveNoHardCodedText(t *testing.T) {
	theme := themes.Default()
	// Names, commands and symbols that read the same in every language.
	same := regexp.MustCompile(`(?i)GRAPHORAMA_(URL|TOKEN)=|graphorama( push( photo\.jpg)?| suggest)?|/series/|\bpx\b`)
	action, tag := regexp.MustCompile(`(?s)\{\{.*?\}\}`), regexp.MustCompile(`(?s)<[^>]*>`)
	attr := regexp.MustCompile(`(?:aria-label|title|alt)="([^"]*)"`)
	word := regexp.MustCompile(`\p{L}{2,}`)
	err := fs.WalkDir(theme, "templates", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".html") {
			return err
		}
		raw, err := fs.ReadFile(theme, path)
		src := action.ReplaceAllString(string(raw), " ")
		texts := strings.Split(tag.ReplaceAllString(src, "\n"), "\n")
		for _, m := range attr.FindAllStringSubmatch(src, -1) {
			texts = append(texts, m[1])
		}
		for _, line := range texts {
			if w := word.FindString(same.ReplaceAllString(line, " ")); w != "" {
				t.Errorf("%s: %q is not translatable, use {{t}}", path, strings.TrimSpace(line))
			}
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestLoadTranslatorsChecksArguments(t *testing.T) {
	theme := fstest.MapFS{"locales/fr.json": {Data: []byte(`{"%d of %s": "%s sur %d"}`)}}
	if _, err := loadTranslators(theme, nil); err == nil {
		t.Error("a translation that swaps its arguments must be refused")
	}
	for _, catalog := range []string{`{"%d photo|%d photos": "%d photo"}`, `{"%d%%": "%d%"}`} {
		if _, err := loadTranslators(fstest.MapFS{"locales/fr.json": {Data: []byte(catalog)}}, nil); err == nil {
			t.Errorf("%s: incomplete translation accepted", catalog)
		}
	}
	base := map[domain.Locale]*translator{domain.LocaleFrench: {catalog: map[string]string{"Cart": "Panier", "Home": "Accueil"}}}
	theme = fstest.MapFS{"locales/fr.json": {Data: []byte(`{"Cart": "Sélection"}`)}}
	trs, err := loadTranslators(theme, base)
	if err != nil {
		t.Fatal(err)
	}
	fr := trs[domain.LocaleFrench]
	if fr.T("Cart") != "Sélection" || fr.T("Home") != "Accueil" || fr.T("Unknown") != "Unknown" {
		t.Errorf("theme catalog not merged over the base one: %v", fr.catalog)
	}
	if maps.Equal(base[domain.LocaleFrench].catalog, fr.catalog) {
		t.Error("a theme must not change the base catalog")
	}
}

func TestTranslatorFormats(t *testing.T) {
	at := time.Date(2026, 7, 14, 12, 5, 0, 0, time.UTC)
	for _, c := range []struct{ got, want string }{
		{french.Date(at), "14 juillet 2026"}, {english.Date(at), "14 July 2026"},
		{french.Time(at), "14 juillet 2026, 14 h 05"}, {english.Time(at), "14 July 2026, 14:05"},
		{french.Price(125000, "EUR"), "1\u202f250\u00a0€"}, {english.Price(125000, "EUR"), "€1,250"},
		{french.Price(4505, "EUR"), "45,05\u00a0€"}, {english.Price(4505, "EUR"), "€45.05"}, {english.Price(4505, "USD"), "USD\u00a045.05"},
		{french.Number(2.8), "2,8"}, {english.Number(2.8), "2.8"},
		{french.N("%d photo|%d photos", 0), "0 photo"}, {english.N("%d photo|%d photos", 0), "0 photos"},
		{english.N("%d photo|%d photos", 1), "1 photo"}, {french.N("%d photo|%d photos", 2), "2 photos"},
		{english.N("Its photo|Its %d photos", 1), "Its photo"},
	} {
		if c.got != c.want {
			t.Errorf("%q, want %q", c.got, c.want)
		}
	}
}

// frenchWords spots French left in an English page: accents, « guillemets », or a common word.
var frenchWords = regexp.MustCompile(`[àâçèêëîïôùûœ«»]|\b(les?|des?|une?|du|est|aucune?|sur|dans|pour|votre|vos)\b`)

func pageText(html string) string {
	html = regexp.MustCompile(`(?s)<(script|style)[^>]*>.*?</(script|style)>`).ReplaceAllString(html, "")
	return strings.Join(strings.Fields(regexp.MustCompile(`<[^>]*>`).ReplaceAllString(html, " ")), " ")
}

// TestLocaleSwitchesGalleryAndAdmin: changing the language in the settings changes both sides
// of the site (acceptance criterion of F-55), and leaves other portfolios alone.
func TestLocaleSwitchesGalleryAndAdmin(t *testing.T) {
	f := newAdminFixture(t)
	b := f.browser(t, "alpha.test")
	csrf := b.signIn()
	if body := b.do("GET", "/admin/settings", nil).Body.String(); !strings.Contains(body, `<html lang="fr">`) || !strings.Contains(body, "Réglages") {
		t.Fatalf("French by default:\n%s", body)
	}
	form := url.Values{"csrf": {csrf}, "name": {"Alex Photography"}, "hostnames": {"alpha.test"}, "watermark_opacity": {"50"}, "watermark_size": {"100"}, "about_md": {"Hello"}, "locale": {"en"}}
	if w := b.do("POST", "/admin/settings", form); w.Code != 303 {
		t.Fatalf("saving the language: %d %s", w.Code, w.Body)
	}
	p, _ := f.portfolios.FindByID(context.Background(), f.alpha.ID)
	if p.Settings.Locale != domain.LocaleEnglish {
		t.Fatalf("stored language: %q", p.Settings.Locale)
	}
	for _, path := range []string{"/admin/photos", "/admin/series", "/admin/tags", "/admin/suggestions", "/admin/products", "/admin/orders",
		"/admin/settings", "/admin/appearance", "/admin/tokens", "/admin/account", "/admin/nowhere", "/", "/photos", "/about", "/nowhere"} {
		body := b.do("GET", path, nil).Body.String()
		if !strings.Contains(body, `<html lang="en"`) {
			t.Errorf("%s: not in English", path)
		}
		text := strings.ReplaceAll(pageText(body), "Français", "")
		if m := frenchWords.FindString(text); m != "" {
			t.Errorf("%s: French left (%q):\n%s", path, m, text)
		}
	}
	if body := get(f.handler, "beta.test", "/").Body.String(); !strings.Contains(body, `<html lang="fr"`) {
		t.Error("the other portfolio must keep its language")
	}
	form.Set("locale", "de")
	if w := b.do("POST", "/admin/settings", form); w.Code != 422 || !strings.Contains(w.Body.String(), "Unknown language.") {
		t.Errorf("unknown language: %d", w.Code)
	}
}
