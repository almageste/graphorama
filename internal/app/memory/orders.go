package memory

import (
	"cmp"
	"context"
	"crypto/rand"
	"fmt"
	"slices"
	"time"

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
	if len(o.Items) == 0 {
		return o, domain.ErrEmptyOrder
	}
	for _, it := range o.Items {
		if p, ok := r.d.photos[it.PhotoID]; it.PhotoID != "" && (!ok || p.PortfolioID != o.PortfolioID) {
			return o, fmt.Errorf("order: %w", app.ErrPhotoNotFound)
		}
		if p, ok := r.d.products[it.ProductID]; !ok || p.PortfolioID != o.PortfolioID {
			return o, fmt.Errorf("order: %w", app.ErrPhotoNotFound)
		}
	}
	o.Items = slices.Clone(o.Items)
	n := 0
	for _, x := range r.d.orders {
		if x.PortfolioID == o.PortfolioID && x.PaymentProvider == o.PaymentProvider && x.PaymentRef == o.PaymentRef {
			return o, fmt.Errorf("%s %s: %w", o.PaymentProvider, o.PaymentRef, app.ErrDuplicateOrder)
		}
		if x.PortfolioID == o.PortfolioID {
			n = max(n, x.Number)
		}
	}
	for i := range o.Items {
		it := &o.Items[i]
		if it.Edition == nil {
			continue
		}
		k := (&EditionRepository{r.d}).index(o.PortfolioID, it.Edition.ID)
		if k < 0 {
			return o, app.ErrEditionNotFound
		}
		e, x := *it.Edition, cloneRegister(r.d.editions[k])
		if err := e.Take(&x, o); err != nil {
			return o, err
		}
		domain.SortCopies(x.Copies)
		it.Edition, r.d.editions[k] = &e, x
	}
	o.Number, o.TrackingToken = n+1, rand.Text()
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

func (r *OrderRepository) FindByPayment(_ context.Context, pid domain.PortfolioID, provider, ref string) (domain.Order, error) {
	r.d.mu.Lock()
	defer r.d.mu.Unlock()
	for _, o := range r.d.orders {
		if o.PortfolioID == pid && o.PaymentProvider == provider && o.PaymentRef == ref {
			return o, nil
		}
	}
	return domain.Order{}, app.ErrOrderNotFound
}

func (r *OrderRepository) FindByTracking(_ context.Context, pid domain.PortfolioID, token string) (domain.Order, error) {
	r.d.mu.Lock()
	defer r.d.mu.Unlock()
	for _, o := range r.d.orders {
		if o.PortfolioID == pid && token != "" && o.TrackingToken == token {
			return o, nil
		}
	}
	return domain.Order{}, app.ErrOrderNotFound
}

func (r *OrderRepository) MarkNotified(_ context.Context, pid domain.PortfolioID, id domain.OrderID, to domain.OrderRecipient, at time.Time) error {
	r.d.mu.Lock()
	defer r.d.mu.Unlock()
	for i, o := range r.d.orders {
		if o.PortfolioID == pid && o.ID == id {
			at = at.UTC()
			if to == domain.RecipientAdmin {
				r.d.orders[i].AdminNotifiedAt = &at
			} else {
				r.d.orders[i].CustomerNotifiedAt = &at
			}
			return nil
		}
	}
	return app.ErrOrderNotFound
}

func (r *OrderRepository) ClaimNotification(_ context.Context, pid domain.PortfolioID, id domain.OrderID, to domain.OrderRecipient, at, staleBefore time.Time) (bool, error) {
	r.d.mu.Lock()
	defer r.d.mu.Unlock()
	for _, o := range r.d.orders {
		if o.PortfolioID == pid && o.ID == id {
			if o.NotifiedAt(to) != nil {
				return false, nil
			}
			key := string(id) + "/" + string(to)
			if c, ok := r.d.notifyClaims[key]; ok && !c.Before(staleBefore) {
				return false, nil
			}
			if r.d.notifyClaims == nil {
				r.d.notifyClaims = map[string]time.Time{}
			}
			r.d.notifyClaims[key] = at
			return true, nil
		}
	}
	return false, app.ErrOrderNotFound
}

func (r *OrderRepository) HoldForCheckout(_ context.Context, pid domain.PortfolioID, photo domain.PhotoID, product domain.ProductID, until time.Time) error {
	r.d.mu.Lock()
	defer r.d.mu.Unlock()
	if p, ok := r.d.photos[photo]; photo != "" && (!ok || p.PortfolioID != pid) {
		return app.ErrPhotoNotFound
	}
	if p, ok := r.d.products[product]; !ok || p.PortfolioID != pid {
		return app.ErrProductNotFound
	}
	r.d.holds = append(r.d.holds, checkoutHold{photo: photo, product: product, until: until})
	return nil
}

func (r *OrderRepository) ReleaseNotification(_ context.Context, pid domain.PortfolioID, id domain.OrderID, to domain.OrderRecipient) error {
	r.d.mu.Lock()
	defer r.d.mu.Unlock()
	for _, o := range r.d.orders {
		if o.PortfolioID == pid && o.ID == id {
			delete(r.d.notifyClaims, string(id)+"/"+string(to))
			return nil
		}
	}
	return app.ErrOrderNotFound
}

func (r *OrderRepository) UpdateShipping(_ context.Context, pid domain.PortfolioID, id domain.OrderID, a domain.Address) error {
	r.d.mu.Lock()
	defer r.d.mu.Unlock()
	for i, x := range r.d.orders {
		if x.PortfolioID == pid && x.ID == id {
			if x.Status != domain.OrderPaid {
				return app.ErrOrderChanged
			}
			r.d.orders[i].Shipping = a
			return nil
		}
	}
	return app.ErrOrderNotFound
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
