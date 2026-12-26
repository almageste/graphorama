package domain

import (
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"
)

// Limits of the portfolio settings (F-34). They also protect the public pages, which read these
// settings on every request.
const (
	MaxPortfolioName = 120
	MaxTagline       = 200
	MaxPageMarkdown  = 20_000
	MaxWatermarkText = 80
	MaxHostnames     = 10
)

// MaxTokenOverrides is the maximum number of design tokens overridden by a portfolio.
const MaxTokenOverrides = 20

var (
	ErrInvalidTheme       = errors.New("unknown theme")
	ErrInvalidDesignToken = errors.New("invalid design token")
	ErrInvalidHostname    = errors.New("invalid domain name")
)

// IsValidHostname tells whether h, already normalized (NormalizeHostname), is a usable domain name:
// labels of 1 to 63 letters, digits or hyphens, 253 characters at most. An IP address is not one.
func IsValidHostname(h string) bool {
	if h == "" || len(h) > 253 {
		return false
	}
	for _, label := range strings.Split(h, ".") {
		if label == "" || len(label) > 63 || label[0] == '-' || label[len(label)-1] == '-' {
			return false
		}
		for _, r := range label {
			if !(r >= 'a' && r <= 'z') && !(r >= '0' && r <= '9') && r != '-' {
				return false
			}
		}
	}
	return strings.Trim(h[strings.LastIndex(h, ".")+1:], "0123456789") != ""
}

// NormalizeHostnames normalizes, checks and deduplicates a list of domain names. An address copied
// from a browser (“https://photos.example.com/”) gives its domain name.
func NormalizeHostnames(in []string) ([]string, error) {
	out := []string{}
	for _, raw := range in {
		if strings.TrimSpace(raw) == "" {
			continue
		}
		name := strings.ToLower(strings.TrimSpace(raw))
		if _, address, ok := strings.Cut(name, "://"); ok {
			name, _, _ = strings.Cut(address, "/")
		}
		h := NormalizeHostname(name)
		if !IsValidHostname(h) {
			return nil, fmt.Errorf("%q: %w", strings.TrimSpace(raw), ErrInvalidHostname)
		}
		if !containsString(out, h) {
			out = append(out, h)
		}
	}
	if len(out) > MaxHostnames {
		return nil, fmt.Errorf("%d names (at most %d): %w", len(out), MaxHostnames, ErrInvalidHostname)
	}
	return out, nil
}

func containsString(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}

// CheckPortfolioName checks and cleans the displayed name of the portfolio.
func CheckPortfolioName(name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return "", ErrEmptyName
	}
	if err := checkField(name, MaxPortfolioName, false); err != nil {
		return "", fmt.Errorf("name: %w", err)
	}
	return name, nil
}

func checkField(s string, max int, multiline bool) error {
	if err := CheckText(s, multiline); err != nil {
		return err
	}
	if utf8.RuneCountInString(s) > max {
		return fmt.Errorf("at most %d characters: %w", max, ErrTextTooLong)
	}
	return nil
}

// Validate normalizes the settings and refuses out-of-range values (B6 of the J1 acceptance test:
// malformed settings must never be saved).
func (s PortfolioSettings) Validate() (PortfolioSettings, error) {
	s, err := s.Normalize()
	if err != nil {
		return s, err
	}
	if err := s.checkHeader(); err != nil {
		return s, err
	}
	s.Intro = strings.TrimSpace(s.Intro)
	s.AboutMD = strings.TrimSpace(s.AboutMD)
	s.ContactMD = strings.TrimSpace(s.ContactMD)
	s.NotifyEmail = strings.TrimSpace(s.NotifyEmail)
	s.Watermark.Text = strings.TrimSpace(s.Watermark.Text)
	checks := []struct {
		field     string
		value     string
		max       int
		multiline bool
	}{
		{"tagline", s.Tagline, MaxTagline, false},
		{"presentation", s.Intro, MaxIntro, true},
		{"About page", s.AboutMD, MaxPageMarkdown, true},
		{"Contact page", s.ContactMD, MaxPageMarkdown, true},
		{"watermark text", s.Watermark.Text, MaxWatermarkText, false},
	}
	for _, c := range checks {
		if err := checkField(c.value, c.max, c.multiline); err != nil {
			return s, fmt.Errorf("%s: %w", c.field, err)
		}
	}
	if s.Theme != "" && !IsValidSlug(s.Theme) {
		return s, fmt.Errorf("theme %q: %w", s.Theme, ErrInvalidTheme)
	}
	if len(s.Tokens) > MaxTokenOverrides {
		return s, fmt.Errorf("%d tokens: %w", len(s.Tokens), ErrInvalidDesignToken)
	}
	for name, value := range s.Tokens {
		if !IsValidTokenOverride(name, value) {
			return s, fmt.Errorf("token %s: %w", name, ErrInvalidDesignToken)
		}
	}
	if utf8.RuneCountInString(s.CustomCSS) > MaxStoredCSS {
		return s, fmt.Errorf("custom CSS: %w", ErrTextTooLong)
	}
	if _, err := s.Watermark.Resolve("x"); err != nil {
		return s, err
	}
	if s.NotifyEmail != "" {
		if s.NotifyEmail, err = NormalizeEmail(s.NotifyEmail); err != nil {
			return s, err
		}
	}
	return s, nil
}

// IsValidTokenOverride checks the form of an overridden token: a “--name” CSS variable and a
// “#rrggbb” value or a font key (lowercase letters, digits, hyphens). The theme then decides which
// tokens and fonts it accepts.
func IsValidTokenOverride(name, value string) bool {
	if len(name) < 3 || len(name) > 60 || !strings.HasPrefix(name, "--") {
		return false
	}
	for _, r := range name[2:] {
		if !(r >= 'a' && r <= 'z') && !(r >= '0' && r <= '9') && r != '-' {
			return false
		}
	}
	return IsHexColor(value) || (len(value) <= 40 && IsValidSlug(value))
}

// IsHexColor tells whether s is a “#rrggbb” color.
func IsHexColor(s string) bool {
	if len(s) != 7 || s[0] != '#' {
		return false
	}
	for _, r := range s[1:] {
		if !(r >= '0' && r <= '9') && !(r >= 'a' && r <= 'f') && !(r >= 'A' && r <= 'F') {
			return false
		}
	}
	return true
}
