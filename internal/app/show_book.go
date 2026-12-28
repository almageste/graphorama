package app

import (
	"context"
	"errors"
	"slices"

	"github.com/almageste/graphorama/internal/domain"
)

// PublishedBooks returns the books shown to visitors (F-44), newest first.
func (g Gallery) PublishedBooks(ctx context.Context, pid domain.PortfolioID) ([]domain.Book, error) {
	if g.Books == nil {
		return nil, nil
	}
	list, err := g.Books.List(ctx, pid)
	return slices.DeleteFunc(list, func(b domain.Book) bool { return !b.Published }), err
}

// PublishedBook returns a book by its address; ErrBookNotFound if it is hidden.
func (g Gallery) PublishedBook(ctx context.Context, pid domain.PortfolioID, slug string) (domain.Book, error) {
	if g.Books == nil {
		return domain.Book{}, ErrBookNotFound
	}
	b, err := g.Books.FindBySlug(ctx, pid, slug)
	if err == nil && !b.Published {
		return domain.Book{}, ErrBookNotFound
	}
	return b, err
}

// SeriesOfBook returns the series of a book (F-79); nil without one, or if visitors cannot see it.
func (g Gallery) SeriesOfBook(ctx context.Context, b domain.Book) (*domain.Series, error) {
	if b.SeriesID == "" {
		return nil, nil
	}
	photos, err := g.Photos.ListPublished(ctx, b.PortfolioID, PhotoFilter{SeriesID: &b.SeriesID, Limit: 1})
	if err != nil || len(photos) == 0 {
		return nil, err
	}
	s, err := g.Series.FindByID(ctx, b.PortfolioID, b.SeriesID)
	if errors.Is(err, ErrSeriesNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &s, nil
}
