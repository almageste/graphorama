package domain

import (
	"errors"
	"strings"
	"testing"
)

func TestNormalizeHostnames(t *testing.T) {
	got, err := NormalizeHostnames([]string{" Photos.Example.COM ", "", "photos.example.com:443", "https://www.example.com/admin", "www.example.com."})
	if err != nil || strings.Join(got, ",") != "photos.example.com,www.example.com" {
		t.Fatalf("NormalizeHostnames = %v, %v", got, err)
	}
	for _, bad := range []string{"exemple..fr", "-x.fr", "x-.fr", "ex ample.fr", "été.fr", "a/b", "192.168.1.1", "10", strings.Repeat("a", 64) + ".fr", "[::1]"} {
		if _, err := NormalizeHostnames([]string{bad}); !errors.Is(err, ErrInvalidHostname) {
			t.Errorf("%q accepted", bad)
		}
	}
	many := make([]string, MaxHostnames+1)
	for i := range many {
		many[i] = strings.Repeat("a", i+1) + ".fr"
	}
	if _, err := NormalizeHostnames(many); !errors.Is(err, ErrInvalidHostname) {
		t.Error("too many names accepted")
	}
}

func TestSettingsValidate(t *testing.T) {
	s, err := PortfolioSettings{Tagline: " Paysages ", AboutMD: "# Moi\n\nPhotographe.\n", NotifyEmail: " alex@example.com ",
		Watermark: Watermark{Text: " © Alex ", Position: WatermarkCenter, Opacity: 0.3}}.Validate()
	if err != nil || s.Tagline != "Paysages" || s.AboutMD != "# Moi\n\nPhotographe." || s.NotifyEmail != "alex@example.com" ||
		s.Watermark.Text != "© Alex" || s.GalleryLayout != LayoutGrid {
		t.Fatalf("Validate = %+v, %v", s, err)
	}
	cases := []struct {
		s    PortfolioSettings
		want error
	}{
		{PortfolioSettings{Tagline: strings.Repeat("a", MaxTagline+1)}, ErrTextTooLong},
		{PortfolioSettings{Tagline: "two\nlines"}, ErrInvalidText},
		{PortfolioSettings{AboutMD: strings.Repeat("é", MaxPageMarkdown+1)}, ErrTextTooLong},
		{PortfolioSettings{ContactMD: "nul\x00"}, ErrInvalidText},
		{PortfolioSettings{Watermark: Watermark{Opacity: 2}}, ErrInvalidWatermark},
		{PortfolioSettings{Watermark: Watermark{Text: strings.Repeat("a", MaxWatermarkText+1)}}, ErrTextTooLong},
		{PortfolioSettings{NotifyEmail: "not an address"}, ErrInvalidEmail},
		{PortfolioSettings{GalleryLayout: "carousel"}, ErrInvalidLayout},
		{PortfolioSettings{Theme: "../etc"}, ErrInvalidTheme},
		{PortfolioSettings{Tokens: map[string]string{"color": "#ffffff"}}, ErrInvalidDesignToken},
		{PortfolioSettings{Tokens: map[string]string{"--color-background": "red; background: url(x)"}}, ErrInvalidDesignToken},
		{PortfolioSettings{Tokens: map[string]string{"--color-background": "#fffff"}}, ErrInvalidDesignToken},
		{PortfolioSettings{CustomCSS: strings.Repeat("a", MaxStoredCSS+1)}, ErrTextTooLong},
	}
	for _, c := range cases {
		if _, err := c.s.Validate(); !errors.Is(err, c.want) {
			t.Errorf("%+v: %v, want %v", c.s, err, c.want)
		}
	}
}

func TestCheckPortfolioName(t *testing.T) {
	if n, err := CheckPortfolioName("  Alex · Photographies "); err != nil || n != "Alex · Photographies" {
		t.Fatalf("%q, %v", n, err)
	}
	if _, err := CheckPortfolioName(" "); !errors.Is(err, ErrEmptyName) {
		t.Error("empty name accepted")
	}
	if _, err := CheckPortfolioName(strings.Repeat("a", MaxPortfolioName+1)); !errors.Is(err, ErrTextTooLong) {
		t.Error("name too long accepted")
	}
}
