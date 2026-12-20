package memory

import (
	"cmp"
	"context"
	"fmt"
	"slices"

	"github.com/almageste/graphorama/internal/app"
	"github.com/almageste/graphorama/internal/domain"
)

// OrderRepository keeps orders in memory, along with the gallery data: an ordered product can no
// longer be deleted, as in the database.
type OrderRepository struct {
	d *galleryData
}

var _ app.OrderRepository = (*OrderRepository)(nil)

func (r *OrderRepository) Create(_ context.Context, o domain.Order) (domain.Order, error) {
	r.d.mu.Lock()
	defer r.d.mu.Unlock()
	if p, ok := r.d.photos[o.PhotoID]; !ok || p.PortfolioID != o.PortfolioID {
		return o, fmt.Errorf("order: %w", app.ErrPhotoNotFound)
	}
	if p, ok := r.d.products[o.ProductID]; !ok || p.PortfolioID != o.PortfolioID {
		return o, fmt.Errorf("order: %w", app.ErrPhotoNotFound)
	}
	n := 0
	for _, x := range r.d.orders {
		if x.PaymentProvider == o.PaymentProvider && x.PaymentRef == o.PaymentRef {
			return o, fmt.Errorf("%s %s: %w", o.PaymentProvider, o.PaymentRef, app.ErrDuplicateOrder)
		}
		if x.PortfolioID == o.PortfolioID {
			n = max(n, x.Number)
		}
	}
	o.Number = n + 1
	r.d.orders = append(r.d.orders, o)
	return o, nil
}

func (r *OrderRepository) List(_ context.Context, pid domain.PortfolioID) ([]domain.Order, error) {
	r.d.mu.Lock()
	defer r.d.mu.Unlock()
	var out []domain.Order
	for _, o := range r.d.orders {
		if o.PortfolioID == pid {
			out = append(out, o)
		}
	}
	slices.SortFunc(out, func(a, b domain.Order) int {
		return cmp.Or(b.CreatedAt.Compare(a.CreatedAt), cmp.Compare(b.Number, a.Number))
	})
	return out, nil
}

func (r *OrderRepository) FindByID(_ context.Context, pid domain.PortfolioID, id domain.OrderID) (domain.Order, error) {
	r.d.mu.Lock()
	defer r.d.mu.Unlock()
	for _, o := range r.d.orders {
		if o.PortfolioID == pid && o.ID == id {
			return o, nil
		}
	}
	return domain.Order{}, app.ErrOrderNotFound
}

func (r *OrderRepository) UpdateStatus(_ context.Context, o domain.Order, from domain.OrderStatus) error {
	r.d.mu.Lock()
	defer r.d.mu.Unlock()
	for i, x := range r.d.orders {
		if x.PortfolioID == o.PortfolioID && x.ID == o.ID {
			if x.Status != from {
				return app.ErrOrderChanged
			}
			r.d.orders[i].Status, r.d.orders[i].SentToLabAt, r.d.orders[i].ShippedAt, r.d.orders[i].CancelledAt = o.Status, o.SentToLabAt, o.ShippedAt, o.CancelledAt
			return nil
		}
	}
	return app.ErrOrderNotFound
}
