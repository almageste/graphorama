package domain

import "maps"

// Appearance is what the appearance editor changes (F-65 to F-67): the part of a portfolio that has
// a draft, can be published, then taken back.
type Appearance struct {
	Name          string            `json:"name,omitempty"`
	Header        Header            `json:"header,omitempty"`
	Logo          Logo              `json:"logo,omitzero"`
	LogoSize      LogoSize          `json:"logo_size,omitempty"`
	Icon          Logo              `json:"icon,omitzero"`
	Tagline       string            `json:"tagline,omitempty"`
	Intro         string            `json:"intro,omitempty"`
	Theme         string            `json:"theme,omitempty"`
	Style         string            `json:"style,omitempty"`
	GalleryLayout GalleryLayout     `json:"gallery_layout,omitempty"`
	PhotoLayout   PhotoLayout       `json:"photo_layout,omitempty"`
	Tokens        map[string]string `json:"tokens,omitempty"`
	CustomCSS     string            `json:"custom_css,omitempty"`
}

// Appearance returns the published appearance of the portfolio.
func (p Portfolio) Appearance() Appearance {
	s := p.Settings
	return Appearance{Name: p.Name, Header: s.Header, Logo: s.Logo, LogoSize: s.LogoSize, Icon: s.Icon, Tagline: s.Tagline, Intro: s.Intro,
		Theme: s.Theme, Style: s.Style, GalleryLayout: s.GalleryLayout, PhotoLayout: s.PhotoLayout, Tokens: maps.Clone(s.Tokens), CustomCSS: s.CustomCSS}
}

// WithAppearance returns the portfolio as it would be with this appearance. The other settings
// (language, domain names, watermark…) do not change.
func (p Portfolio) WithAppearance(a Appearance) Portfolio {
	s := &p.Settings
	s.Theme, s.Style, s.GalleryLayout, s.PhotoLayout, s.CustomCSS = a.Theme, a.Style, a.GalleryLayout, a.PhotoLayout, a.CustomCSS
	s.Header, s.Logo, s.LogoSize, s.Icon, s.Tagline, s.Intro = a.Header, a.Logo, a.LogoSize, a.Icon, a.Tagline, a.Intro
	p.Name = a.Name
	s.Tokens = nil
	if len(a.Tokens) > 0 {
		s.Tokens = maps.Clone(a.Tokens)
	}
	return p
}

// Equal tells whether both appearances give the same site.
func (a Appearance) Equal(b Appearance) bool {
	return a.Name == b.Name && a.Header == b.Header && a.Logo == b.Logo && a.LogoSize == b.LogoSize && a.Icon == b.Icon && a.Tagline == b.Tagline && a.Intro == b.Intro &&
		a.Theme == b.Theme && a.Style == b.Style && a.GalleryLayout == b.GalleryLayout && a.PhotoLayout == b.PhotoLayout &&
		a.CustomCSS == b.CustomCSS && maps.Equal(a.Tokens, b.Tokens)
}

// AppearanceVersions are the versions kept beside the published one; nil: none.
type AppearanceVersions struct {
	// Draft holds the changes not published yet, Previous the version that the last publication
	// replaced.
	Draft, Previous *Appearance
}
