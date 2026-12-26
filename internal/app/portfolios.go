package app

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/almageste/graphorama/internal/domain"
)

var (
	// ErrHostnameRequired: on a shared instance, only its domain name tells a portfolio from the
	// others.
	ErrHostnameRequired = errors.New("a domain name is required")
	// ErrPortfolioWithoutHostname: an existing portfolio has no domain name. It answers on every
	// address while it is alone; a second portfolio would make it unreachable.
	ErrPortfolioWithoutHostname = errors.New("this portfolio has no domain name yet")
	// ErrLastPortfolio: an instance without a portfolio serves nothing.
	ErrLastPortfolio = errors.New("this is the only portfolio of the server")
	// ErrStillInstanceAdmin: the role held in another portfolio opens this one too.
	ErrStillInstanceAdmin = errors.New("this account is an instance admin: it opens every site of the server")
	// ErrLastInstanceAdmin: nobody else opens every site.
	ErrLastInstanceAdmin = errors.New("this would leave the server without any instance admin")
)

// AddPortfolio adds a portfolio to an instance that already has one (F-52), with its domain name and
// its first account.
type AddPortfolio struct {
	Portfolios PortfolioRepository
	Users      UserRepository
	Hasher     PasswordHasher
	IDs        IDGenerator
	Clock      Clock
}

type AddPortfolioInput struct {
	// Slug is optional: made from the first hostname if empty.
	Slug, Name string
	Hostnames  []string
	Locale     domain.Locale
	Email      string
}

// Execute validates the whole input before writing anything. The account manages this portfolio only;
// an address that already has an account keeps its secrets, and AdminCreated is false.
func (uc AddPortfolio) Execute(ctx context.Context, in AddPortfolioInput) (InitResult, error) {
	var res InitResult
	email, err := domain.NormalizeEmail(in.Email)
	if err != nil {
		return res, err
	}
	hosts, err := domain.NormalizeHostnames(in.Hostnames)
	if err != nil {
		return res, err
	}
	if len(hosts) == 0 {
		return res, ErrHostnameRequired
	}
	if in.Slug == "" {
		in.Slug = domain.Slugify(hosts[0])
	}
	p, err := domain.NewPortfolio(domain.PortfolioID(uc.IDs.NewID()), in.Slug, in.Name, hosts, uc.Clock.Now())
	if err != nil {
		return res, err
	}
	p.Settings.Locale = in.Locale
	if p.Settings, err = p.Settings.Normalize(); err != nil {
		return res, err
	}
	others, err := uc.Portfolios.List(ctx)
	if err != nil {
		return res, err
	}
	for _, o := range others {
		if len(o.Hostnames) == 0 {
			return res, fmt.Errorf("%s: %w", o.Slug, ErrPortfolioWithoutHostname)
		}
	}
	if err := uc.Portfolios.Create(ctx, p); err != nil {
		return res, err
	}
	res.Portfolio, res.PortfolioCreated = p, true
	res.Admin, res.AdminCreated, err = CreateAdmin(uc).
		Execute(ctx, p.ID, email, "", domain.RolePortfolioAdmin)
	return res, err
}

// SetHostnames replaces the domain names of a portfolio, the first one being its main address. It is
// the way back in when the administration can no longer be reached.
type SetHostnames struct{ Portfolios PortfolioRepository }

func (uc SetHostnames) Execute(ctx context.Context, slug string, hostnames []string) (domain.Portfolio, error) {
	p, err := uc.Portfolios.FindBySlug(ctx, slug)
	if err != nil {
		return p, err
	}
	hosts, err := domain.NormalizeHostnames(hostnames)
	if err != nil {
		return p, err
	}
	if len(hosts) == 0 {
		return p, ErrHostnameRequired
	}
	if err := uc.Portfolios.SaveIdentity(ctx, p.ID, p.Name, hosts); err != nil {
		return p, err
	}
	p.Hostnames = hosts
	return p, nil
}

// DeletePortfolio removes a portfolio created by mistake. One that holds photos or orders is refused:
// the photos are deleted first, by hand, and the orders are kept.
type DeletePortfolio struct {
	Portfolios PortfolioRepository
	Photos     PhotoRepository
	Users      UserRepository
}

func (uc DeletePortfolio) Execute(ctx context.Context, slug string) (domain.Portfolio, error) {
	p, err := uc.Portfolios.FindBySlug(ctx, slug)
	if err != nil {
		return p, err
	}
	if n, err := uc.Portfolios.Count(ctx); err != nil {
		return p, err
	} else if n == 1 {
		return p, ErrLastPortfolio
	}
	photos, err := uc.Photos.ListAll(ctx, p.ID)
	if err != nil {
		return p, err
	}
	if len(photos) > 0 {
		return p, ErrPortfolioInUse
	}
	admins, err := InstanceAdmins(ctx, uc.Portfolios, uc.Users)
	if err != nil {
		return p, err
	}
	// Without any instance admin elsewhere, nobody could open every site any more.
	if len(admins) > 0 && !slices.ContainsFunc(admins, func(a InstanceAdmin) bool { return a.Portfolio.ID != p.ID }) {
		return p, ErrLastInstanceAdmin
	}
	return p, uc.Portfolios.Delete(ctx, p.ID)
}

// InstanceAdmin is an account that opens every portfolio, and the portfolio that gives it this role.
type InstanceAdmin struct {
	User      domain.User
	Portfolio domain.Portfolio
}

// InstanceAdmins lists the instance admins; an account with the role in two portfolios comes twice.
func InstanceAdmins(ctx context.Context, portfolios PortfolioRepository, users UserRepository) ([]InstanceAdmin, error) {
	all, err := portfolios.List(ctx)
	if err != nil {
		return nil, err
	}
	var out []InstanceAdmin
	for _, p := range all {
		members, err := users.ListMembers(ctx, p.ID)
		if err != nil {
			return nil, err
		}
		for _, u := range members {
			m, err := users.MembershipOf(ctx, p.ID, u.ID)
			if err != nil {
				return nil, err
			}
			if m.Role == domain.RoleInstanceAdmin {
				out = append(out, InstanceAdmin{User: u, Portfolio: p})
			}
		}
	}
	return out, nil
}

// RevokeAdmin withdraws the access of an account to one portfolio, closes its sessions and revokes the
// API tokens it created there, or everywhere if it was an instance admin. The account itself, and its
// other portfolios, stay.
type RevokeAdmin struct {
	Portfolios PortfolioRepository
	Users      UserRepository
	Sessions   AdminSessionRepository
	Tokens     APITokenRepository
	Clock      Clock
}

// Execute refuses a withdrawal without effect (ErrStillInstanceAdmin) and the one of the last instance
// admin (ErrLastInstanceAdmin).
func (uc RevokeAdmin) Execute(ctx context.Context, pid domain.PortfolioID, email string) error {
	email, err := domain.NormalizeEmail(email)
	if err != nil {
		return err
	}
	u, err := uc.Users.FindByEmail(ctx, email)
	if err != nil {
		return err
	}
	admins, err := InstanceAdmins(ctx, uc.Portfolios, uc.Users)
	if err != nil {
		return err
	}
	here, others := false, false
	for _, a := range admins {
		switch {
		case a.User.ID != u.ID:
			others = true
		case a.Portfolio.ID == pid:
			here = true
		default:
			return fmt.Errorf("%w (role given by portfolio %s)", ErrStillInstanceAdmin, a.Portfolio.Slug)
		}
	}
	if here && !others {
		return ErrLastInstanceAdmin
	}
	if err := uc.Users.RemoveMembership(ctx, pid, u.ID); err != nil {
		return err
	}
	if err := uc.Sessions.DeleteForUser(ctx, u.ID, ""); err != nil {
		return err
	}
	if here {
		pid = "" // this role opened every portfolio
	}
	return uc.Tokens.RevokeForUser(ctx, u.ID, pid, uc.Clock.Now().UTC())
}

// DeleteAdmin deletes an account, its memberships, its sessions and its API tokens, except the last instance admin.
type DeleteAdmin struct {
	Portfolios PortfolioRepository
	Users      UserRepository
}

func (uc DeleteAdmin) Execute(ctx context.Context, email string) error {
	email, err := domain.NormalizeEmail(email)
	if err != nil {
		return err
	}
	u, err := uc.Users.FindByEmail(ctx, email)
	if err != nil {
		return fmt.Errorf("%s: %w", email, err)
	}
	if err := checkInstanceAdminLeft(ctx, uc.Portfolios, uc.Users, u.ID, ""); err != nil {
		return err
	}
	return uc.Users.Delete(ctx, u.ID)
}

// checkInstanceAdminLeft returns ErrLastInstanceAdmin if no instance admin would be left once this
// account loses the role in a portfolio, or in all of them if pid is empty. An instance that never
// had one is not concerned.
func checkInstanceAdminLeft(ctx context.Context, portfolios PortfolioRepository, users UserRepository, id domain.UserID, pid domain.PortfolioID) error {
	admins, err := InstanceAdmins(ctx, portfolios, users)
	if err != nil {
		return err
	}
	lost := func(a InstanceAdmin) bool { return a.User.ID == id && (pid == "" || a.Portfolio.ID == pid) }
	if left := slices.DeleteFunc(admins, lost); len(left) == 0 && len(admins) > 0 {
		return ErrLastInstanceAdmin
	}
	return nil
}

// adminRole returns the role of an account in a portfolio: its own membership or, failing that, the
// instance admin role held in any portfolio, which opens them all (F-52). ErrUserNotFound otherwise.
func adminRole(ctx context.Context, users UserRepository, pid domain.PortfolioID, id domain.UserID) (domain.Role, error) {
	m, err := users.MembershipOf(ctx, pid, id)
	if err == nil {
		return m.Role, nil
	}
	if !errors.Is(err, ErrUserNotFound) {
		return "", err
	}
	all, err := users.Memberships(ctx, id)
	if err != nil {
		return "", err
	}
	for _, m := range all {
		if m.Role == domain.RoleInstanceAdmin {
			return domain.RoleInstanceAdmin, nil
		}
	}
	return "", ErrUserNotFound
}
