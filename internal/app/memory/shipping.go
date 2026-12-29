package memory

import (
	"cmp"
	"context"
	"fmt"
	"slices"

	"github.com/almageste/graphorama/internal/app"
	"github.com/almageste/graphorama/internal/domain"
)

// ShippingGroupRepository keeps the shipping groups in memory, along with the gallery data.
type ShippingGroupRepository struct{ d *galleryData }

var _ app.ShippingGroupRepository = (*ShippingGroupRepository)(nil)

func (r *ShippingGroupRepository) Save(_ context.Context, g domain.ShippingGroup) error {
	r.d.mu.Lock()
	defer r.d.mu.Unlock()
	if old, ok := r.d.shipping[g.ID]; ok && old.PortfolioID != g.PortfolioID {
		return app.ErrShippingGroupNotFound
	}
	r.d.shipping[g.ID] = g
	return nil
}

func (r *ShippingGroupRepository) List(_ context.Context, pid domain.PortfolioID) ([]app.ShippingGroupUsage, error) {
	r.d.mu.Lock()
	defer r.d.mu.Unlock()
	var out []app.ShippingGroupUsage
	for _, g := range r.d.shipping {
		if g.PortfolioID == pid {
			out = append(out, app.ShippingGroupUsage{Group: g, Products: r.d.shippedIn(g.ID)})
		}
	}
	slices.SortFunc(out, func(a, b app.ShippingGroupUsage) int {
		return cmp.Or(cmp.Compare(a.Group.Name, b.Group.Name), cmp.Compare(a.Group.ID, b.Group.ID))
	})
	return out, nil
}

func (r *ShippingGroupRepository) Delete(_ context.Context, pid domain.PortfolioID, id domain.ShippingGroupID) error {
	r.d.mu.Lock()
	defer r.d.mu.Unlock()
	if g, ok := r.d.shipping[id]; !ok || g.PortfolioID != pid {
		return app.ErrShippingGroupNotFound
	}
	if r.d.shippedIn(id) > 0 {
		return app.ErrShippingGroupUsed
	}
	delete(r.d.shipping, id)
	return nil
}

// shippedIn counts the products of a group.
func (d *galleryData) shippedIn(id domain.ShippingGroupID) (n int) {
	for _, p := range d.products {
		if p.ShippingGroup == id {
			n++
		}
	}
	return n
}

// checkShipping refuses a product in the group of another portfolio, or in none that exists (call with
// the lock held).
func (d *galleryData) checkShipping(p domain.Product) error {
	if g, ok := d.shipping[p.ShippingGroup]; p.ShippingGroup != "" && (!ok || g.PortfolioID != p.PortfolioID) {
		return fmt.Errorf("product %s: %w", p.ID, app.ErrShippingGroupNotFound)
	}
	return nil
}
