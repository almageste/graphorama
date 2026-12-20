package app

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"

	"github.com/almageste/graphorama/internal/domain"
)

// ErrCurrentHostRemoved: the administrator would remove the domain name they are connected through
// and lose access to the admin.
var ErrCurrentHostRemoved = errors.New("the domain name used for this connection cannot be removed")

// SettingsInput is what was entered for the portfolio settings (F-34). The appearance (layout,
// theme) is set separately and not changed here.
type SettingsInput struct {
	Name        string
	Hostnames   []string
	Tagline     string
	AboutMD     string
	ContactMD   string
	Watermark   domain.Watermark
	NotifyEmail string
	// Locale is the language of the gallery, the administration and the emails (F-55).
	Locale domain.Locale
}

// ManageSettings reads and saves the settings of a portfolio (F-34).
type ManageSettings struct {
	Portfolios PortfolioRepository
}

// Save validates the input, then saves it. currentHost is the hostname of the request: if it is one
// of the portfolio's names, it cannot be removed from them (ErrCurrentHostRemoved).
func (uc ManageSettings) Save(ctx context.Context, pid domain.PortfolioID, currentHost string, in SettingsInput) (domain.Portfolio, error) {
	p, err := uc.Portfolios.FindByID(ctx, pid)
	if err != nil {
		return domain.Portfolio{}, err
	}
	name, err := domain.CheckPortfolioName(in.Name)
	if err != nil {
		return domain.Portfolio{}, err
	}
	hosts, err := domain.NormalizeHostnames(in.Hostnames)
	if err != nil {
		return domain.Portfolio{}, err
	}
	if h := domain.NormalizeHostname(currentHost); p.ServesHost(h) && !slices.Contains(hosts, h) {
		return domain.Portfolio{}, fmt.Errorf("%s: %w", h, ErrCurrentHostRemoved)
	}
	s := p.Settings
	s.Tagline, s.AboutMD, s.ContactMD, s.Watermark, s.NotifyEmail, s.Locale = in.Tagline, in.AboutMD, in.ContactMD, in.Watermark, in.NotifyEmail, in.Locale
	if s, err = s.Validate(); err != nil {
		return domain.Portfolio{}, err
	}
	if err := uc.Portfolios.SaveIdentity(ctx, pid, name, hosts); err != nil {
		return domain.Portfolio{}, err
	}
	if err := uc.Portfolios.SaveSettings(ctx, pid, s); err != nil {
		return domain.Portfolio{}, err
	}
	p.Name, p.Hostnames, p.Settings = name, hosts, s
	return p, nil
}

// AppearanceInput is what was entered for the appearance settings (F-38). The theme and the tokens
// have already been checked against the installed themes by the caller, which knows them.
type AppearanceInput struct {
	Theme         string
	GalleryLayout domain.GalleryLayout
	PhotoLayout   domain.PhotoLayout
	Tokens        map[string]string
	CustomCSS     string
}

// SaveAppearance sanitizes the custom CSS (S-10) and saves the appearance. It returns the list of
// what sanitizing removed, to display it.
func (uc ManageSettings) SaveAppearance(ctx context.Context, pid domain.PortfolioID, in AppearanceInput) (domain.Portfolio, []domain.CSSRemoval, error) {
	p, err := uc.Portfolios.FindByID(ctx, pid)
	if err != nil {
		return domain.Portfolio{}, nil, err
	}
	css, removed, err := domain.SanitizeCSS(in.CustomCSS)
	if err != nil {
		return domain.Portfolio{}, nil, err
	}
	s := p.Settings
	s.Theme, s.GalleryLayout, s.PhotoLayout, s.CustomCSS = in.Theme, in.GalleryLayout, in.PhotoLayout, css
	s.Tokens = nil
	if len(in.Tokens) > 0 {
		s.Tokens = maps.Clone(in.Tokens)
	}
	if s, err = s.Validate(); err != nil {
		return domain.Portfolio{}, nil, err
	}
	if err := uc.Portfolios.SaveSettings(ctx, pid, s); err != nil {
		return domain.Portfolio{}, nil, err
	}
	p.Settings = s
	return p, removed, nil
}
