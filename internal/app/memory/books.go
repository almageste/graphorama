package memory

import (
	"cmp"
	"context"
	"fmt"
	"slices"

	"github.com/almageste/graphorama/internal/app"
	"github.com/almageste/graphorama/internal/domain"
)

// BookRepository keeps the books in memory, along with the gallery data.
type BookRepository struct{ d *galleryData }

var _ app.BookRepository = (*BookRepository)(nil)

// isBook tells whether a product is the one of a book (call with the lock held).
func (d *galleryData) isBook(id domain.ProductID) bool {
	for _, b := range d.books {
		if b.Product.ID == id {
			return true
		}
	}
	return false
}

func (r *BookRepository) Save(_ context.Context, b domain.Book) error {
	r.d.mu.Lock()
	defer r.d.mu.Unlock()
	if old, ok := r.d.books[b.ID]; ok && (old.PortfolioID != b.PortfolioID || old.Product.ID != b.Product.ID) {
		return fmt.Errorf("book %s: %w", b.ID, app.ErrBookNotFound)
	}
	if s, ok := r.d.series[b.SeriesID]; b.SeriesID != "" && (!ok || s.PortfolioID != b.PortfolioID) {
		return fmt.Errorf("book %s: %w", b.Slug, app.ErrSeriesNotFound)
	}
	for _, x := range r.d.books {
		if x.ID == b.ID || x.PortfolioID != b.PortfolioID {
			continue
		}
		if x.Slug == b.Slug {
			return fmt.Errorf("book %s: %w", b.Slug, app.ErrDuplicateSlug)
		}
		if b.File.Key != "" && x.File.Key == b.File.Key {
			return fmt.Errorf("book %s: %w", b.Slug, app.ErrFileKeyInUse)
		}
	}
	if err := r.d.checkShipping(b.Product); err != nil {
		return err
	}
	b.Pictures = slices.Clone(b.Pictures)
	r.d.products[b.Product.ID] = b.Product
	r.d.books[b.ID] = b
	return nil
}

func (r *BookRepository) find(pid domain.PortfolioID, match func(domain.Book) bool) (domain.Book, error) {
	r.d.mu.Lock()
	defer r.d.mu.Unlock()
	for _, b := range r.d.books {
		if b.PortfolioID == pid && match(b) {
			b.Pictures = slices.Clone(b.Pictures)
			return b, nil
		}
	}
	return domain.Book{}, app.ErrBookNotFound
}

func (r *BookRepository) FindByID(_ context.Context, pid domain.PortfolioID, id domain.BookID) (domain.Book, error) {
	return r.find(pid, func(b domain.Book) bool { return b.ID == id })
}

func (r *BookRepository) FindBySlug(_ context.Context, pid domain.PortfolioID, slug string) (domain.Book, error) {
	return r.find(pid, func(b domain.Book) bool { return b.Slug == slug })
}

func (r *BookRepository) FindByProduct(_ context.Context, pid domain.PortfolioID, id domain.ProductID) (domain.Book, error) {
	return r.find(pid, func(b domain.Book) bool { return b.Product.ID == id })
}

func (r *BookRepository) List(_ context.Context, pid domain.PortfolioID) ([]domain.Book, error) {
	r.d.mu.Lock()
	defer r.d.mu.Unlock()
	out := []domain.Book{}
	for _, b := range r.d.books {
		if b.PortfolioID == pid {
			b.Pictures = slices.Clone(b.Pictures)
			out = append(out, b)
		}
	}
	slices.SortFunc(out, func(a, b domain.Book) int {
		return cmp.Or(b.CreatedAt.Compare(a.CreatedAt), cmp.Compare(a.ID, b.ID))
	})
	return out, nil
}

func (r *BookRepository) Delete(_ context.Context, pid domain.PortfolioID, id domain.BookID) error {
	r.d.mu.Lock()
	defer r.d.mu.Unlock()
	b, ok := r.d.books[id]
	if !ok || b.PortfolioID != pid {
		return app.ErrBookNotFound
	}
	if slices.ContainsFunc(r.d.orders, func(o domain.Order) bool { return o.HasProduct(b.Product.ID) }) {
		return app.ErrBookHasOrders
	}
	if r.d.held(func(h checkoutHold) bool { return h.product == b.Product.ID }) {
		return app.ErrCheckoutOpen
	}
	delete(r.d.books, id)
	delete(r.d.products, b.Product.ID)
	return nil
}
