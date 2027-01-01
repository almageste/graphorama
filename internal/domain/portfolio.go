package domain

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
)

// Domain validation errors, to be tested with errors.Is.
var (
	ErrInvalidSlug = errors.New("invalid identifier")
	ErrEmptyName   = errors.New("name required")
)

// Portfolio is a publishing space (a photographer or an association), the “tenant”.
type Portfolio struct {
	ID        PortfolioID
	Slug      string
	Name      string
	Hostnames []string
	Settings  PortfolioSettings
	CreatedAt time.Time
}

// GalleryLayout is the layout of the photo grids (F-61).
type GalleryLayout string

const (
	LayoutGrid    GalleryLayout = "grid"    // regular grid
	LayoutMasonry GalleryLayout = "masonry" // masonry, proportions kept
)

// PhotoLayout is the layout of the photo page (F-61).
type PhotoLayout string

const (
	PhotoStandard   PhotoLayout = "standard"
	PhotoFullscreen PhotoLayout = "fullscreen"
)

// PortfolioSettings groups the texts and the appearance of a portfolio (F-08, F-34, F-61, F-62).
type PortfolioSettings struct {
	Tagline string `json:"tagline,omitempty"`
	// Intro presents the site beside the tagline (F-67); empty: a sentence made from the series.
	Intro string `json:"intro,omitempty"`
	// Header, Logo and LogoSize set the top of the site: its name or a logo (F-67).
	Header   Header   `json:"header,omitempty"`
	Logo     Logo     `json:"logo,omitzero"`
	LogoSize LogoSize `json:"logo_size,omitempty"`
	// Icon is the picture of the browser tab and of the home screen of a phone (F-67), stored like
	// a logo; without a file: the icon of the theme.
	Icon Logo `json:"icon,omitzero"`

	AboutMD       string        `json:"about_md,omitempty"`
	ContactMD     string        `json:"contact_md,omitempty"`
	GalleryLayout GalleryLayout `json:"gallery_layout,omitempty"`
	PhotoLayout   PhotoLayout   `json:"photo_layout,omitempty"`
	Watermark     Watermark     `json:"watermark,omitzero"`
	// Theme is the name of the chosen theme (folder themes/<name>); empty: default theme (F-62).
	Theme string `json:"theme,omitempty"`
	// Style is the ready-made style the appearance started from (F-66); empty: none.
	Style string `json:"style,omitempty"`
	// Tokens overrides design tokens of the theme: CSS variable name → value (“#rrggbb” color or
	// font key declared by the theme) (F-62).
	Tokens map[string]string `json:"tokens,omitempty"`
	// CustomCSS is the custom CSS, already sanitized (S-10), served after the theme.
	CustomCSS string `json:"custom_css,omitempty"`
	// NotifyEmail receives the new order notifications (F-34).
	NotifyEmail string `json:"notify_email,omitempty"`
	// Locale is the language of the interface: gallery, administration and emails (F-55).
	Locale Locale `json:"locale,omitempty"`
}

// Watermark describes the watermark the CLI embeds in web files (F-22, F-34).
type Watermark struct {
	// Text is the text of the watermark; empty: “©” followed by the name of the portfolio.
	Text string `json:"text,omitempty"`
	// Position: bottom-right (default), bottom-left, top-right, top-left, center, repeated (all over
	// the image, so that no crop removes it).
	Position WatermarkPosition `json:"position,omitempty"`
	// Opacity, between 0.05 and 1; 0: default value (0.5).
	Opacity float64 `json:"opacity,omitempty"`
	// Size multiplies the normal size of the watermark, between 0.5 and 5; 0: default value (1).
	Size float64 `json:"size,omitempty"`
}

type WatermarkPosition string

const (
	WatermarkBottomRight WatermarkPosition = "bottom-right"
	WatermarkBottomLeft  WatermarkPosition = "bottom-left"
	WatermarkTopRight    WatermarkPosition = "top-right"
	WatermarkTopLeft     WatermarkPosition = "top-left"
	WatermarkCenter      WatermarkPosition = "center"
	WatermarkRepeated    WatermarkPosition = "repeated"
)

// DefaultWatermarkOpacity is the opacity of a watermark with no setting.
const DefaultWatermarkOpacity = 0.5

// Bounds of the size of a watermark, as a multiple of the normal size.
const (
	MinWatermarkSize     = 0.5
	MaxWatermarkSize     = 5
	DefaultWatermarkSize = 1
)

var ErrInvalidWatermark = errors.New("invalid watermark")

// Resolve returns the complete watermark of the portfolio called name, with default values applied.
func (w Watermark) Resolve(name string) (Watermark, error) {
	w.Text = strings.TrimSpace(w.Text)
	if w.Text == "" {
		w.Text = "© " + name
	}
	switch w.Position {
	case "":
		w.Position = WatermarkBottomRight
	case WatermarkBottomRight, WatermarkBottomLeft, WatermarkTopRight, WatermarkTopLeft, WatermarkCenter, WatermarkRepeated:
	default:
		return w, fmt.Errorf("position %q: %w", w.Position, ErrInvalidWatermark)
	}
	switch {
	case w.Opacity == 0:
		w.Opacity = DefaultWatermarkOpacity
	case w.Opacity < 0.05 || w.Opacity > 1:
		return w, fmt.Errorf("opacity %v: %w", w.Opacity, ErrInvalidWatermark)
	}
	switch {
	case w.Size == 0:
		w.Size = DefaultWatermarkSize
	case !(w.Size >= MinWatermarkSize && w.Size <= MaxWatermarkSize):
		return w, fmt.Errorf("size %v: %w", w.Size, ErrInvalidWatermark)
	}
	return w, nil
}

var ErrInvalidLayout = errors.New("unknown layout")

// Normalize applies the default values and refuses an unknown layout.
func (s PortfolioSettings) Normalize() (PortfolioSettings, error) {
	s.Tagline = strings.TrimSpace(s.Tagline)
	if s.Locale == "" {
		s.Locale = DefaultLocale
	}
	if !slices.Contains(Locales, s.Locale) {
		return s, fmt.Errorf("%q: %w", s.Locale, ErrInvalidLocale)
	}
	switch s.GalleryLayout {
	case "":
		s.GalleryLayout = LayoutGrid
	case LayoutGrid, LayoutMasonry:
	default:
		return s, fmt.Errorf("gallery %q: %w", s.GalleryLayout, ErrInvalidLayout)
	}
	switch s.PhotoLayout {
	case "":
		s.PhotoLayout = PhotoStandard
	case PhotoStandard, PhotoFullscreen:
	default:
		return s, fmt.Errorf("photo page %q: %w", s.PhotoLayout, ErrInvalidLayout)
	}
	return s, nil
}

// NewPortfolio validates and normalizes a portfolio: valid slug, non-empty name, normalized and
// deduplicated hostnames.
func NewPortfolio(id PortfolioID, slug, name string, hostnames []string, createdAt time.Time) (Portfolio, error) {
	if !IsValidSlug(slug) {
		return Portfolio{}, fmt.Errorf("portfolio “%s”: %w", slug, ErrInvalidSlug)
	}
	name = strings.TrimSpace(name)
	if name == "" {
		return Portfolio{}, fmt.Errorf("portfolio “%s”: %w", slug, ErrEmptyName)
	}
	hosts := []string{}
	for _, h := range hostnames {
		if n := NormalizeHostname(h); n != "" && !slices.Contains(hosts, n) {
			hosts = append(hosts, n)
		}
	}
	settings, _ := PortfolioSettings{}.Normalize()
	return Portfolio{ID: id, Slug: slug, Name: name, Hostnames: hosts, Settings: settings, CreatedAt: createdAt}, nil
}

// ServesHost tells whether the portfolio answers on this already normalized hostname.
func (p Portfolio) ServesHost(hostname string) bool {
	return slices.Contains(p.Hostnames, hostname)
}
