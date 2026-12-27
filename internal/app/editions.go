package app

import (
	"context"
	"slices"

	"github.com/almageste/graphorama/internal/domain"
)

// Editions manages the limited editions of the photos (F-70).
type Editions struct {
	Editions EditionRepository
	Photos   PhotoRepository
	// Orders gives the orders of the register (F-73).
	Orders OrderRepository
	// Artists names the author on the certificates (F-75); nil: no artist.
	Artists ArtistRepository
	IDs     IDGenerator
	Clock   Clock
}

func (uc Editions) ListByPhoto(ctx context.Context, pid domain.PortfolioID, photo domain.PhotoID) ([]domain.EditionRegister, error) {
	return uc.Editions.ListByPhoto(ctx, pid, photo)
}

func (uc Editions) Find(ctx context.Context, pid domain.PortfolioID, id domain.EditionID) (domain.EditionRegister, error) {
	return uc.Editions.Find(ctx, pid, id)
}

// Create limits the prints of a photo in one of the sizes it offers; otherwise ErrProductNotOffered.
// An object or a book is not a numbered print.
func (uc Editions) Create(ctx context.Context, pid domain.PortfolioID, photo domain.PhotoID, product domain.ProductID, size int, signed bool) (domain.Edition, error) {
	offered, err := uc.Photos.ActiveProductsOf(ctx, pid, photo)
	if err != nil {
		return domain.Edition{}, err
	}
	if !slices.ContainsFunc(offered, func(p domain.Product) bool { return p.ID == product && p.Kind == domain.ProductPrint }) {
		return domain.Edition{}, ErrProductNotOffered
	}
	e, err := domain.NewEdition(domain.Edition{ID: domain.EditionID(uc.IDs.NewID()), PortfolioID: pid, PhotoID: photo, ProductID: product,
		Size: size, Signed: signed, CreatedAt: uc.Clock.Now()})
	if err != nil {
		return domain.Edition{}, err
	}
	return e, uc.Editions.Create(ctx, e)
}

// Update changes what is announced to the buyers, within the promises already made
// (domain.ErrEditionGrows, ErrEditionTooSmall, ErrEditionSigned).
func (uc Editions) Update(ctx context.Context, pid domain.PortfolioID, id domain.EditionID, size int, signed bool) (domain.EditionRegister, error) {
	return uc.Editions.Change(ctx, pid, id, func(r *domain.EditionRegister) error {
		if err := r.Resize(size, uc.Clock.Now()); err != nil {
			return err
		}
		return r.AnnounceSigned(signed)
	})
}

// Close ends the sale for good; the register stays.
func (uc Editions) Close(ctx context.Context, pid domain.PortfolioID, id domain.EditionID) (domain.EditionRegister, error) {
	return uc.Editions.Change(ctx, pid, id, func(r *domain.EditionRegister) error {
		r.Close(uc.Clock.Now())
		return nil
	})
}

// Delete frees the size, as long as no print was ever numbered (ErrEditionInUse) and nobody is paying
// for one (domain.ErrEditionReserved).
func (uc Editions) Delete(ctx context.Context, pid domain.PortfolioID, id domain.EditionID) error {
	e, err := uc.Editions.Find(ctx, pid, id)
	if err != nil {
		return err
	}
	// Someone is paying for a numbered print.
	if now := uc.Clock.Now(); slices.ContainsFunc(e.Reservations, func(x domain.EditionReservation) bool { return x.ExpiresAt.After(now) }) {
		return domain.ErrEditionReserved
	}
	return uc.Editions.Delete(ctx, pid, id)
}

// editionOf returns the edition of a photo in one size; nil if this size is free, or without
// editions at all.
func editionOf(ctx context.Context, repo EditionRepository, pid domain.PortfolioID, photo domain.PhotoID, product domain.ProductID) (*domain.EditionRegister, error) {
	if repo == nil {
		return nil, nil
	}
	list, err := repo.ListByPhoto(ctx, pid, photo)
	if err != nil {
		return nil, err
	}
	for i := range list {
		if list[i].ProductID == product {
			return &list[i], nil
		}
	}
	return nil, nil
}
