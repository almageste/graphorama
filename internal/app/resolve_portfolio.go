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
