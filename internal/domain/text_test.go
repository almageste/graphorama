package domain

import (
	"errors"
	"testing"
)

func TestCheckText(t *testing.T) {
	for _, s := range []string{"", "Lac d'automne", "Été à Annecy — 2026", "日本の湖", "שלום", "مرحبا", "👩\u200d🔬", "می\u200cخواهم"} {
		if err := CheckText(s, false); err != nil {
			t.Errorf("%q refused: %v", s, err)
		}
	}
	if err := CheckText("First line\nsecond\tline\r\n", true); err != nil {
		t.Errorf("multi-line caption refused: %v", err)
	}
	for name, s := range map[string]string{
		"terminal escape":       "\x1b[31mLac",
		"null byte":             "Lac\x00",
		"delete character":      "Lac\x7f",
		"C1 control":            "Lac\u0085",
		"direction override":    "Lac\u202egpj.exe",
		"bidirectional isolate": "\u2066Lac\u2069",
		"invalid UTF-8":         "Lac\xff",
		"line break in a title": "Lac\nd'automne",
		"zero-width space":      "a\u200bb",
		"left-to-right mark":    "a\u200fb",
		"byte order mark":       "\ufeffLac",
	} {
		if err := CheckText(s, false); !errors.Is(err, ErrInvalidText) {
			t.Errorf("%s: %v, want ErrInvalidText", name, err)
		}
	}
	if got := StripControls("\x1b[31mLac\u202e\x00 d'automne\xff"); got != "[31mLac d'automne" {
		t.Errorf("StripControls = %q", got)
	}
}

// Titles, captions, series, tags and suggestions refuse control characters.
func TestTextFieldsRefuseControls(t *testing.T) {
	bad := "Lac\x1b[2J"
	p := validPhoto()
	p.Title = bad
	if _, err := NewPhoto(p); !errors.Is(err, ErrInvalidText) {
		t.Errorf("title: %v", err)
	}
	p = validPhoto()
	p.CaptionMD = "Ligne 1\nLigne 2\u202e"
	if _, err := NewPhoto(p); !errors.Is(err, ErrInvalidText) {
		t.Errorf("caption: %v", err)
	}
	p = validPhoto()
	p.Technical.Lens = "Leica\x00"
	if _, err := NewPhoto(p); !errors.Is(err, ErrInvalidText) {
		t.Errorf("lens: %v", err)
	}
	p = validPhoto()
	p.CaptionMD = "Ligne 1\nLigne 2"
	if _, err := NewPhoto(p); err != nil {
		t.Errorf("valid caption refused: %v", err)
	}
	if _, err := NewSeries(Series{Slug: "alpes", Title: bad}); !errors.Is(err, ErrInvalidText) {
		t.Errorf("series: %v", err)
	}
	if _, err := NewTag("t1", "pf", bad); !errors.Is(err, ErrInvalidText) {
		t.Errorf("tag: %v", err)
	}
	if _, err := NewTagSuggestion(TagSuggestion{Label: bad, Confidence: 0.5, Provider: "p", Model: "m"}); !errors.Is(err, ErrInvalidSuggestion) {
		t.Errorf("suggestion: %v", err)
	}
}
