// Package themes embeds the themes shipped with Graphorama (F-60). A theme contains html/template
// templates (templates/) and static files (static/).
package themes

import (
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

//go:embed default
var embedded embed.FS

// Default returns the default theme.
func Default() fs.FS {
	sub, err := fs.Sub(embedded, "default")
	if err != nil {
		panic(err) // impossible: the folder is embedded at compile time
	}
	return sub
}

// Overlay returns a theme in which the files of the folder dir replace those of base one by one
// (F-63): a custom theme only declares what it changes, for example static/tokens.css. Static files
// are read again on each request: a CSS change shows without a restart. Templates are read and
// checked at startup.
func Overlay(dir string, base fs.FS) (fs.FS, error) {
	info, err := os.Stat(dir)
	if err != nil {
		return nil, fmt.Errorf("theme folder: %w", err)
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("theme folder: %s is not a folder", dir)
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, fmt.Errorf("theme folder: %w", err)
	}
	return overlay{top: root.FS(), base: base}, nil
}

type overlay struct{ top, base fs.FS }

func (o overlay) Open(name string) (fs.File, error) {
	f, err := o.top.Open(name)
	if err == nil {
		// A folder of the custom theme would hide those of the base theme: only files are taken.
		if info, statErr := f.Stat(); statErr == nil && !info.IsDir() {
			return f, nil
		}
		f.Close()
	} else if !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	return o.base.Open(name)
}

// Dir loads the themes of the folder dir (THEMES_DIR variable): each subfolder themes/<name> is a
// theme that the portfolio can choose (F-62, F-63). As with Overlay, a theme only contains the
// files it replaces: the others come from base. The name “default” is reserved for the base theme;
// invalid names are reported.
func Dir(dir string, base fs.FS) (map[string]fs.FS, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, fmt.Errorf("themes folder: %w", err)
	}
	out := map[string]fs.FS{}
	for _, e := range entries {
		name := e.Name()
		if !e.IsDir() || strings.HasPrefix(name, ".") {
			continue
		}
		if name == "default" || !validName(name) {
			return nil, fmt.Errorf("themes folder: invalid name %q (lowercase letters, digits and hyphens, except “default”)", name)
		}
		t, err := Overlay(filepath.Join(dir, name), base)
		if err != nil {
			return nil, err
		}
		out[name] = t
	}
	return out, nil
}

func validName(s string) bool {
	if s == "" || len(s) > 40 || s[0] == '-' || s[len(s)-1] == '-' {
		return false
	}
	for _, r := range s {
		if !(r >= 'a' && r <= 'z') && !(r >= '0' && r <= '9') && r != '-' {
			return false
		}
	}
	return true
}
