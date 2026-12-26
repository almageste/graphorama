package app

import (
	"context"
	"errors"

	"github.com/almageste/graphorama/internal/domain"
)

// InitInstance prepares a new instance (F-53): first portfolio, then first account. Each step is
// skipped if it was already done, so that a second run changes nothing and leaks nothing.
type InitInstance struct {
	Portfolios PortfolioRepository
	Users      UserRepository
	Hasher     PasswordHasher
	IDs        IDGenerator
	Clock      Clock
}

type InitInput struct {
	Slug, Name string
	Hostnames  []string
	Locale     domain.Locale
	Email      string
}

type InitResult struct {
	Portfolio        domain.Portfolio
	PortfolioCreated bool
	// Admin holds the secrets of the account, only if AdminCreated.
	Admin        NewAdmin
	AdminCreated bool
}

// Execute validates the whole input before writing anything. The account is an instance admin.
func (uc InitInstance) Execute(ctx context.Context, in InitInput) (InitResult, error) {
	var res InitResult
	email, err := domain.NormalizeEmail(in.Email)
	if err != nil {
		return res, err
	}
	p, err := uc.Portfolios.First(ctx)
	switch {
	case errors.Is(err, ErrPortfolioNotFound):
		if p, err = domain.NewPortfolio(domain.PortfolioID(uc.IDs.NewID()), in.Slug, in.Name, in.Hostnames, uc.Clock.Now()); err != nil {
			return res, err
		}
		p.Settings.Locale = in.Locale
		if p.Settings, err = p.Settings.Normalize(); err != nil {
			return res, err
		}
		if err := uc.Portfolios.Create(ctx, p); err != nil {
			return res, err
		}
		res.PortfolioCreated = true
	case err != nil:
		return res, err
	}
	res.Portfolio = p
	members, err := uc.Users.ListMembers(ctx, p.ID)
	if err != nil || len(members) > 0 {
		return res, err
	}
	res.Admin, res.AdminCreated, err = CreateAdmin(uc).
		Execute(ctx, p.ID, email, "", domain.RoleInstanceAdmin)
	return res, err
}
