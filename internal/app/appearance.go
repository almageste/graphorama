package app

import (
	"context"
	"errors"

	"github.com/almageste/graphorama/internal/domain"
)

var (
	// ErrNothingToPublish: no draft, or a draft identical to the site.
	ErrNothingToPublish = errors.New("no change to publish")
	// ErrNoPreviousAppearance: nothing was published from the editor yet.
	ErrNoPreviousAppearance = errors.New("no previous version of the appearance")
)

// EditAppearance changes the look of a portfolio without touching the public site before the
// publication, which can be undone (F-65). The theme and the tokens are checked beforehand by the
// caller, which knows the installed themes.
type EditAppearance struct {
	Portfolios PortfolioRepository
	Versions   AppearanceRepository
	Logos      LogoRepository
	IDs        IDGenerator
	Clock      Clock
}

// AppearanceState is the published site and the work in progress.
type AppearanceState struct {
	Published domain.Portfolio
	// Draft is the site as the draft would make it; identical to Published without a draft.
	Draft       domain.Portfolio
	Changed     bool
	HasPrevious bool
}

func (uc EditAppearance) State(ctx context.Context, pid domain.PortfolioID) (AppearanceState, error) {
	p, err := uc.Portfolios.FindByID(ctx, pid)
	if err != nil {
		return AppearanceState{}, err
	}
	v, err := uc.Versions.Versions(ctx, pid)
	if err != nil {
		return AppearanceState{}, err
	}
	return stateOf(p, v), nil
}

func stateOf(p domain.Portfolio, v domain.AppearanceVersions) AppearanceState {
	st := AppearanceState{Published: p, Draft: p, HasPrevious: v.Previous != nil}
	if v.Draft != nil && !v.Draft.Equal(p.Appearance()) {
		st.Draft, st.Changed = p.WithAppearance(*v.Draft), true
	}
	return st
}

// SaveDraft validates a draft, with its custom CSS sanitized (S-10), and keeps it. It returns what
// sanitizing removed, to display it.
func (uc EditAppearance) SaveDraft(ctx context.Context, pid domain.PortfolioID, a domain.Appearance) (AppearanceState, []domain.CSSRemoval, error) {
	p, err := uc.Portfolios.FindByID(ctx, pid)
	if err != nil {
		return AppearanceState{}, nil, err
	}
	if a.Name, err = domain.CheckPortfolioName(a.Name); err != nil {
		return AppearanceState{}, nil, err
	}
	// Only the identifier of a picture is trusted from the outside, and only within the portfolio.
	for _, l := range []*domain.Logo{&a.Logo, &a.Icon} {
		if l.ID == "" {
			continue
		}
		f, err := uc.Logos.Find(ctx, pid, l.ID)
		if err != nil {
			return AppearanceState{}, nil, err
		}
		*l = f.Logo
	}
	css, removed, err := domain.SanitizeCSS(a.CustomCSS)
	if err != nil {
		return AppearanceState{}, nil, err
	}
	a.CustomCSS = css
	draft := p.WithAppearance(a)
	if draft.Settings, err = draft.Settings.Validate(); err != nil {
		return AppearanceState{}, nil, err
	}
	a = draft.Appearance()
	keep := &a
	if a.Equal(p.Appearance()) {
		keep = nil
	}
	if err := uc.Versions.SaveDraft(ctx, pid, keep); err != nil {
		return AppearanceState{}, nil, err
	}
	v, err := uc.Versions.Versions(ctx, pid)
	if err != nil {
		return AppearanceState{}, nil, err
	}
	return stateOf(p, v), removed, nil
}

// Discard forgets the changes that were not published.
func (uc EditAppearance) Discard(ctx context.Context, pid domain.PortfolioID) error {
	return uc.Versions.SaveDraft(ctx, pid, nil)
}

// Publish puts the draft online and keeps the version it replaces.
func (uc EditAppearance) Publish(ctx context.Context, pid domain.PortfolioID) error {
	st, err := uc.State(ctx, pid)
	if err != nil {
		return err
	}
	if !st.Changed {
		return ErrNothingToPublish
	}
	return uc.Versions.Publish(ctx, st.Draft, st.Published.Appearance(), nil)
}

// Rollback puts the previous version back online. The one it replaces becomes the previous version:
// doing it twice changes nothing. The changes not published yet stay in the draft.
func (uc EditAppearance) Rollback(ctx context.Context, pid domain.PortfolioID) error {
	p, err := uc.Portfolios.FindByID(ctx, pid)
	if err != nil {
		return err
	}
	v, err := uc.Versions.Versions(ctx, pid)
	if err != nil {
		return err
	}
	if v.Previous == nil {
		return ErrNoPreviousAppearance
	}
	draft := v.Draft
	if draft != nil && draft.Equal(*v.Previous) {
		draft = nil
	}
	return uc.Versions.Publish(ctx, p.WithAppearance(*v.Previous), p.Appearance(), draft)
}
