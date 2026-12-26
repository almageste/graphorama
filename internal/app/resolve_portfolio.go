package app

import (
	"context"
	"errors"

	"github.com/almageste/graphorama/internal/domain"
)

// ResolvePortfolio attaches a request to a portfolio by its hostname (F-50). An instance with a
// single portfolio serves it whatever the host, so that it works without domain configuration.
type ResolvePortfolio struct {
	Portfolios PortfolioRepository
}

// Serves tells whether a portfolio has this domain name: the web server in front asks it before it
// requests an HTTPS certificate (F-52).
func (uc ResolvePortfolio) Serves(ctx context.Context, host string) (bool, error) {
	_, err := uc.Portfolios.FindByHostname(ctx, domain.NormalizeHostname(host))
	if errors.Is(err, ErrPortfolioNotFound) {
		return false, nil
	}
	return err == nil, err
}

// Execute returns ErrPortfolioNotFound if no portfolio matches.
func (uc ResolvePortfolio) Execute(ctx context.Context, host string) (domain.Portfolio, error) {
	if hostname := domain.NormalizeHostname(host); hostname != "" {
		p, err := uc.Portfolios.FindByHostname(ctx, hostname)
		if err == nil {
			return p, nil
		}
		if !errors.Is(err, ErrPortfolioNotFound) {
			return domain.Portfolio{}, err
		}
	}
	n, err := uc.Portfolios.Count(ctx)
	if err != nil {
		return domain.Portfolio{}, err
	}
	if n == 1 {
		return uc.Portfolios.First(ctx)
	}
	return domain.Portfolio{}, ErrPortfolioNotFound
}
