package app

import (
	"context"

	"github.com/almageste/graphorama/internal/domain"
)

// Artists manages the artists of a portfolio (F-76).
type Artists struct {
	Artists ArtistRepository
	IDs     IDGenerator
}

// ArtistInput is what was entered for an artist.
type ArtistInput struct {
	Name    string
	Address domain.Address
	// Default makes them the author of the photos that name nobody. The current default artist
	// stays the default until another one takes over.
	Default bool
}

func (uc Artists) List(ctx context.Context, pid domain.PortfolioID) ([]ArtistUsage, error) {
	return uc.Artists.List(ctx, pid)
}

func (uc Artists) Find(ctx context.Context, pid domain.PortfolioID, id domain.ArtistID) (ArtistUsage, error) {
	list, err := uc.Artists.List(ctx, pid)
	if err != nil {
		return ArtistUsage{}, err
	}
	for _, a := range list {
		if a.Artist.ID == id {
			return a, nil
		}
	}
	return ArtistUsage{}, ErrArtistNotFound
}

// Create adds an artist; the first one of a portfolio is the default.
func (uc Artists) Create(ctx context.Context, pid domain.PortfolioID, in ArtistInput) (domain.Artist, error) {
	list, err := uc.Artists.List(ctx, pid)
	if err != nil {
		return domain.Artist{}, err
	}
	return uc.save(ctx, domain.Artist{ID: domain.ArtistID(uc.IDs.NewID()), PortfolioID: pid, Default: len(list) == 0}, in)
}

func (uc Artists) Update(ctx context.Context, pid domain.PortfolioID, id domain.ArtistID, in ArtistInput) (domain.Artist, error) {
	a, err := uc.Find(ctx, pid, id)
	if err != nil {
		return domain.Artist{}, err
	}
	return uc.save(ctx, a.Artist, in)
}

func (uc Artists) save(ctx context.Context, a domain.Artist, in ArtistInput) (domain.Artist, error) {
	a.Name, a.Address, a.Default = in.Name, in.Address, a.Default || in.Default
	a, err := domain.NewArtist(a)
	if err != nil {
		return domain.Artist{}, err
	}
	return a, uc.Artists.Save(ctx, a)
}

// Delete removes an artist without photos. The default artist goes last: the photos that name
// nobody are theirs.
func (uc Artists) Delete(ctx context.Context, pid domain.PortfolioID, id domain.ArtistID) error {
	a, err := uc.Find(ctx, pid, id)
	if err != nil {
		return err
	}
	if a.Artist.Default {
		list, err := uc.Artists.List(ctx, pid)
		if err != nil {
			return err
		}
		if len(list) > 1 {
			return ErrDefaultArtist
		}
	}
	return uc.Artists.Delete(ctx, pid, id)
}

// author returns the author of a photo (domain.AuthorOf); nil if the portfolio has no artist.
func (g Gallery) author(ctx context.Context, p domain.Photo) (*domain.Artist, error) {
	return authorOf(ctx, g.Artists, p)
}

func authorOf(ctx context.Context, repo ArtistRepository, p domain.Photo) (*domain.Artist, error) {
	artists, err := listArtists(ctx, repo, p.PortfolioID)
	return domain.AuthorOf(p, artists), err
}

func listArtists(ctx context.Context, repo ArtistRepository, pid domain.PortfolioID) ([]domain.Artist, error) {
	if repo == nil {
		return nil, nil
	}
	list, err := repo.List(ctx, pid)
	if err != nil {
		return nil, err
	}
	artists := make([]domain.Artist, len(list))
	for i, a := range list {
		artists[i] = a.Artist
	}
	return artists, nil
}
