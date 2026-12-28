package app

import (
	"context"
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
