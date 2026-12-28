package memory

import (
	"cmp"
	"context"
	"slices"

	"github.com/almageste/graphorama/internal/app"
	"github.com/almageste/graphorama/internal/domain"
)

// ArtistRepository keeps the artists in memory, along with the gallery data.
type ArtistRepository struct{ d *galleryData }

var _ app.ArtistRepository = (*ArtistRepository)(nil)

func (r *ArtistRepository) Save(_ context.Context, a domain.Artist) error {
	r.d.mu.Lock()
	defer r.d.mu.Unlock()
	if old, ok := r.d.artists[a.ID]; ok && old.PortfolioID != a.PortfolioID {
		return app.ErrArtistNotFound
	}
	if a.Default {
		for id, x := range r.d.artists {
			if x.PortfolioID == a.PortfolioID {
				x.Default = false
				r.d.artists[id] = x
			}
		}
	}
	r.d.artists[a.ID] = a
	return nil
}

func (r *ArtistRepository) List(_ context.Context, pid domain.PortfolioID) ([]app.ArtistUsage, error) {
	r.d.mu.Lock()
	defer r.d.mu.Unlock()
	var out []app.ArtistUsage
	for _, a := range r.d.artists {
		if a.PortfolioID != pid {
			continue
		}
		u := app.ArtistUsage{Artist: a}
		for _, p := range r.d.photos {
			if p.ArtistID == a.ID {
				u.Photos++
			}
		}
		out = append(out, u)
	}
	slices.SortFunc(out, func(a, b app.ArtistUsage) int {
		if a.Artist.Default != b.Artist.Default {
			if a.Artist.Default {
				return -1
			}
			return 1
		}
		return cmp.Or(cmp.Compare(a.Artist.Name, b.Artist.Name), cmp.Compare(a.Artist.ID, b.Artist.ID))
	})
	return out, nil
}

func (r *ArtistRepository) Delete(_ context.Context, pid domain.PortfolioID, id domain.ArtistID) error {
	r.d.mu.Lock()
	defer r.d.mu.Unlock()
	if a, ok := r.d.artists[id]; !ok || a.PortfolioID != pid {
		return app.ErrArtistNotFound
	}
	for _, p := range r.d.photos {
		if p.ArtistID == id {
			return app.ErrArtistHasPhotos
		}
	}
	for _, o := range r.d.orders {
		for _, it := range o.Items {
			if it.Edition != nil && it.Edition.ArtistID == id {
				return app.ErrArtistHasPhotos
			}
		}
	}
	delete(r.d.artists, id)
	return nil
}
