package app

import (
	"context"
	"errors"

	"github.com/almageste/graphorama/internal/domain"
)

// EnsureDefaultPortfolio creates the default portfolio on first start. It does nothing if the
// instance already has a portfolio.
type EnsureDefaultPortfolio struct {
	Portfolios PortfolioRepository
	IDs        IDGenerator
	Clock      Clock
}

type DefaultPortfolio struct {
	Slug      string
	Name      string
	Hostnames []string
}

// Execute returns the existing or created portfolio, and tells whether it has just been created.
func (uc EnsureDefaultPortfolio) Execute(ctx context.Context, in DefaultPortfolio) (domain.Portfolio, bool, error) {
	existing, err := uc.Portfolios.First(ctx)
	if err == nil {
		return existing, false, nil
	}
	if !errors.Is(err, ErrPortfolioNotFound) {
		return domain.Portfolio{}, false, err
	}
	p, err := domain.NewPortfolio(domain.PortfolioID(uc.IDs.NewID()), in.Slug, in.Name, in.Hostnames, uc.Clock.Now())
	if err != nil {
		return domain.Portfolio{}, false, err
	}
	if err := uc.Portfolios.Create(ctx, p); err != nil {
		return domain.Portfolio{}, false, err
	}
	return p, true, nil
}
