package app

import (
	"context"
	"errors"
	"slices"

	"github.com/almageste/graphorama/internal/domain"
)

// ErrFriendNotFound: the friendly site does not exist in this portfolio.
var ErrFriendNotFound = errors.New("friendly site not found")

// Friends manages the friendly sites of a portfolio (F-92), kept in its settings in the order of
// the public page.
type Friends struct {
	Portfolios PortfolioRepository
	IDs        IDGenerator
}

// Add puts a site at the end of the list.
func (uc Friends) Add(ctx context.Context, pid domain.PortfolioID, f domain.Friend) error {
	f, err := domain.NewFriend(f)
	if err != nil {
		return err
	}
	return uc.change(ctx, pid, func(list []domain.Friend) ([]domain.Friend, error) {
		if len(list) >= domain.MaxFriends {
			return nil, domain.ErrTooManyFriends
		}
		f.ID = domain.FriendID(uc.IDs.NewID())
		return append(list, f), nil
	})
}

// Update replaces the site that has the identifier of f.
func (uc Friends) Update(ctx context.Context, pid domain.PortfolioID, f domain.Friend) error {
	return uc.at(ctx, pid, f.ID, func(list []domain.Friend, i int) ([]domain.Friend, error) {
		var err error
		list[i], err = domain.NewFriend(f)
		return list, err
	})
}

func (uc Friends) Delete(ctx context.Context, pid domain.PortfolioID, id domain.FriendID) error {
	return uc.at(ctx, pid, id, func(list []domain.Friend, i int) ([]domain.Friend, error) {
		return slices.Delete(list, i, i+1), nil
	})
}

// Move moves a site by one place (delta -1: up, +1: down); at the end of the list, nothing changes.
func (uc Friends) Move(ctx context.Context, pid domain.PortfolioID, id domain.FriendID, delta int) error {
	return uc.at(ctx, pid, id, func(list []domain.Friend, i int) ([]domain.Friend, error) {
		if j := i + delta; j >= 0 && j < len(list) {
			list[i], list[j] = list[j], list[i]
		}
		return list, nil
	})
}

func (uc Friends) at(ctx context.Context, pid domain.PortfolioID, id domain.FriendID, edit func([]domain.Friend, int) ([]domain.Friend, error)) error {
	return uc.change(ctx, pid, func(list []domain.Friend) ([]domain.Friend, error) {
		i := slices.IndexFunc(list, func(f domain.Friend) bool { return f.ID == id })
		if i < 0 {
			return nil, ErrFriendNotFound
		}
		return edit(list, i)
	})
}

func (uc Friends) change(ctx context.Context, pid domain.PortfolioID, edit func([]domain.Friend) ([]domain.Friend, error)) error {
	p, err := uc.Portfolios.FindByID(ctx, pid)
	if err != nil {
		return err
	}
	s := p.Settings
	if s.Friends, err = edit(slices.Clone(s.Friends)); err != nil {
		return err
	}
	return uc.Portfolios.SaveSettings(ctx, pid, s)
}
