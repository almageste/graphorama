package memory

import (
	"context"
	"slices"
	"time"

	"github.com/almageste/graphorama/internal/app"
	"github.com/almageste/graphorama/internal/domain"
)

// EditionRepository keeps the limited editions in memory, along with the gallery data.
type EditionRepository struct{ d *galleryData }

var _ app.EditionRepository = (*EditionRepository)(nil)

func (r *EditionRepository) Create(_ context.Context, e domain.Edition) error {
	r.d.mu.Lock()
	defer r.d.mu.Unlock()
	if p, ok := r.d.photos[e.PhotoID]; !ok || p.PortfolioID != e.PortfolioID {
		return app.ErrPhotoNotFound
	}
	if p, ok := r.d.products[e.ProductID]; !ok || p.PortfolioID != e.PortfolioID {
		return app.ErrProductNotFound
	}
	if slices.ContainsFunc(r.d.editions, func(x domain.EditionRegister) bool {
		return x.PhotoID == e.PhotoID && x.ProductID == e.ProductID
	}) {
		return app.ErrDuplicateEdition
	}
	r.d.editions = append(r.d.editions, domain.EditionRegister{Edition: e})
	return nil
}

func (r *EditionRepository) index(pid domain.PortfolioID, id domain.EditionID) int {
	return slices.IndexFunc(r.d.editions, func(x domain.EditionRegister) bool { return x.PortfolioID == pid && x.ID == id })
}

func (r *EditionRepository) Find(_ context.Context, pid domain.PortfolioID, id domain.EditionID) (domain.EditionRegister, error) {
	r.d.mu.Lock()
	defer r.d.mu.Unlock()
	i := r.index(pid, id)
	if i < 0 {
		return domain.EditionRegister{}, app.ErrEditionNotFound
	}
	return cloneRegister(r.d.editions[i]), nil
}

func (r *EditionRepository) ListByPhoto(_ context.Context, pid domain.PortfolioID, photo domain.PhotoID) ([]domain.EditionRegister, error) {
	r.d.mu.Lock()
	defer r.d.mu.Unlock()
	var out []domain.EditionRegister
	for _, x := range r.d.editions {
		if x.PortfolioID == pid && x.PhotoID == photo {
			out = append(out, cloneRegister(x))
		}
	}
	slices.SortStableFunc(out, func(a, b domain.EditionRegister) int { return a.CreatedAt.Compare(b.CreatedAt) })
	return out, nil
}

func (r *EditionRepository) Change(_ context.Context, pid domain.PortfolioID, id domain.EditionID, fn func(*domain.EditionRegister) error) (domain.EditionRegister, error) {
	r.d.mu.Lock()
	defer r.d.mu.Unlock()
	i := r.index(pid, id)
	if i < 0 {
		return domain.EditionRegister{}, app.ErrEditionNotFound
	}
	x := cloneRegister(r.d.editions[i])
	if err := fn(&x); err != nil {
		return domain.EditionRegister{}, err
	}
	domain.SortCopies(x.Copies)
	r.d.editions[i] = x
	return cloneRegister(x), nil
}

func (r *EditionRepository) Numbered(_ context.Context, pid domain.PortfolioID, product domain.ProductID, at time.Time) (bool, error) {
	r.d.mu.Lock()
	defer r.d.mu.Unlock()
	return slices.ContainsFunc(r.d.editions, func(x domain.EditionRegister) bool {
		return x.PortfolioID == pid && x.ProductID == product &&
			(slices.ContainsFunc(x.Copies, func(c domain.EditionCopy) bool { return !c.Test }) ||
				slices.ContainsFunc(x.Reservations, func(r domain.EditionReservation) bool { return !r.Test && r.ExpiresAt.After(at) }))
	}), nil
}

func (r *EditionRepository) HasProduct(_ context.Context, pid domain.PortfolioID, product domain.ProductID) (bool, error) {
	r.d.mu.Lock()
	defer r.d.mu.Unlock()
	return slices.ContainsFunc(r.d.editions, func(x domain.EditionRegister) bool {
		return x.PortfolioID == pid && x.ProductID == product
	}), nil
}

func (r *EditionRepository) Delete(_ context.Context, pid domain.PortfolioID, id domain.EditionID) error {
	r.d.mu.Lock()
	defer r.d.mu.Unlock()
	i := r.index(pid, id)
	switch {
	case i < 0:
		return app.ErrEditionNotFound
	case len(r.d.editions[i].Copies) > 0 || slices.ContainsFunc(r.d.orders, func(o domain.Order) bool {
		return slices.ContainsFunc(o.Items, func(it domain.OrderItem) bool { return it.Edition != nil && it.Edition.ID == id })
	}):
		return app.ErrEditionInUse
	}
	r.d.editions = slices.Delete(r.d.editions, i, i+1)
	return nil
}

func cloneRegister(x domain.EditionRegister) domain.EditionRegister {
	x.Copies, x.Reservations = slices.Clone(x.Copies), slices.Clone(x.Reservations)
	return x
}

// registered tells whether a matching edition has copies (call with the lock held).
func (d *galleryData) registered(match func(domain.Edition) bool) bool {
	return slices.ContainsFunc(d.editions, func(x domain.EditionRegister) bool { return match(x.Edition) && len(x.Copies) > 0 })
}

// dropEditions removes the matching editions (call with the lock held).
func (d *galleryData) dropEditions(match func(domain.Edition) bool) {
	d.editions = slices.DeleteFunc(d.editions, func(x domain.EditionRegister) bool { return match(x.Edition) })
}
