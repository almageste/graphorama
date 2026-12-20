package themes

import (
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

func TestDefaultTheme(t *testing.T) {
	for _, name := range []string{"templates/layout.html", "templates/partials.html", "static/tokens.css", "static/style.css", "static/gallery.js"} {
		if _, err := fs.Stat(Default(), name); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// No hard-coded color outside the tokens (F-60).
func TestStyleUsesTokensOnly(t *testing.T) {
	css, _ := fs.ReadFile(Default(), "static/style.css")
	color := regexp.MustCompile(`#[0-9a-fA-F]{3,8}\b|\brgba?\(|\bhsla?\(`)
	for i, line := range strings.Split(string(css), "\n") {
		if color.MatchString(line) {
			t.Errorf("style.css:%d: hard-coded color, use a token of tokens.css: %s", i+1, strings.TrimSpace(line))
		}
	}
}

func TestOverlay(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "static"), 0o755); err != nil {
		t.Fatal(err)
	}
	custom := ":root { --color-background: #ffeedd; }"
	if err := os.WriteFile(filepath.Join(dir, "static", "tokens.css"), []byte(custom), 0o644); err != nil {
		t.Fatal(err)
	}
	theme, err := Overlay(dir, Default())
	if err != nil {
		t.Fatal(err)
	}
	if got, _ := fs.ReadFile(theme, "static/tokens.css"); string(got) != custom {
		t.Errorf("custom tokens.css ignored: %s", got)
	}
	if _, err := fs.ReadFile(theme, "static/style.css"); err != nil {
		t.Errorf("style.css must come from the base theme: %v", err)
	}
	if _, err := fs.ReadFile(theme, "templates/layout.html"); err != nil {
		t.Errorf("base template: %v", err)
	}
	// The file is read again on each opening: a change shows at once.
	_ = os.WriteFile(filepath.Join(dir, "static", "tokens.css"), []byte("changé"), 0o644)
	if got, _ := fs.ReadFile(theme, "static/tokens.css"); string(got) != "changé" {
		t.Error("change not taken into account")
	}
	// No escape from the folder.
	if _, err := theme.Open("../secret"); err == nil {
		t.Error("path outside the theme accepted")
	}
	if _, err := Overlay(filepath.Join(dir, "absent"), Default()); err == nil {
		t.Error("missing folder accepted")
	}
}

// The default values of theme.json are those of tokens.css, for the default theme as for the
// example theme of the documentation.
func TestThemeDescriptorsMatchTokens(t *testing.T) {
	extra, err := Dir(filepath.Join("..", "docs", "examples", "themes"), Default())
	if err != nil || extra["sepia"] == nil {
		t.Fatalf("example themes: %v", err)
	}
	all := map[string]fs.FS{"default": Default(), "sepia": extra["sepia"]}
	for name, theme := range all {
		raw, err := fs.ReadFile(theme, "theme.json")
		if err != nil {
			t.Fatal(err)
		}
		css, _ := fs.ReadFile(theme, "static/tokens.css")
		var d struct {
			Colors []struct{ Token, Default string }
		}
		if err := json.Unmarshal(raw, &d); err != nil {
			t.Fatal(err)
		}
		for _, c := range d.Colors {
			m := regexp.MustCompile(regexp.QuoteMeta(c.Token) + `:\s*(#[0-9a-fA-F]{6})`).FindSubmatch(css)
			if m == nil || !strings.EqualFold(string(m[1]), c.Default) {
				t.Errorf("%s: %s is %s in tokens.css, %s in theme.json", name, c.Token, m, c.Default)
			}
		}
	}
}

func TestDirRejectsBadNames(t *testing.T) {
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "My Theme"), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := Dir(dir, Default()); err == nil {
		t.Error("invalid name accepted")
	}
	dir = t.TempDir()
	_ = os.Mkdir(filepath.Join(dir, "default"), 0o755)
	if _, err := Dir(dir, Default()); err == nil {
		t.Error("“default” accepted")
	}
}
