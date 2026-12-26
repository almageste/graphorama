package app

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/almageste/graphorama/internal/domain"
)

// ErrCurrentHostRemoved: the administrator would remove the domain name they are connected through
// and lose access to the admin.
var ErrCurrentHostRemoved = errors.New("the domain name used for this connection cannot be removed")

// ErrHostnameReserved: on a server with several portfolios, a domain name could belong to someone
// else: only the person who runs the server adds one.
var ErrHostnameReserved = errors.New("only an instance admin can add a domain name")

// SettingsInput is what was entered for the portfolio settings (F-34). The name, the texts
// of the home page and the appearance are set separately (EditAppearance) and not changed here.
type SettingsInput struct {
	Hostnames   []string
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
// of the portfolio's names, it cannot be removed from them (ErrCurrentHostRemoved). role is the one of
// the signed-in account: it decides who may add a domain name (ErrHostnameReserved).
func (uc ManageSettings) Save(ctx context.Context, pid domain.PortfolioID, role domain.Role, currentHost string, in SettingsInput) (domain.Portfolio, error) {
	p, err := uc.Portfolios.FindByID(ctx, pid)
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
	if role != domain.RoleInstanceAdmin && slices.ContainsFunc(hosts, func(h string) bool { return !slices.Contains(p.Hostnames, h) }) {
		n, err := uc.Portfolios.Count(ctx)
		if err != nil {
			return domain.Portfolio{}, err
		}
		if n > 1 {
			return domain.Portfolio{}, ErrHostnameReserved
		}
	}
	s := p.Settings
	s.AboutMD, s.ContactMD, s.Watermark, s.NotifyEmail, s.Locale = in.AboutMD, in.ContactMD, in.Watermark, in.NotifyEmail, in.Locale
	if s, err = s.Validate(); err != nil {
		return domain.Portfolio{}, err
	}
	if err := uc.Portfolios.SaveIdentity(ctx, pid, p.Name, hosts); err != nil {
		return domain.Portfolio{}, err
	}
	if err := uc.Portfolios.SaveSettings(ctx, pid, s); err != nil {
		return domain.Portfolio{}, err
	}
	p.Hostnames, p.Settings = hosts, s
	return p, nil
}
