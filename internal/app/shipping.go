package app

import (
	"context"

	"github.com/almageste/graphorama/internal/domain"
)

// ShippingGroups manages the shipping groups of a portfolio (F-80).
type ShippingGroups struct {
	Groups ShippingGroupRepository
	IDs    IDGenerator
}

func (uc ShippingGroups) List(ctx context.Context, pid domain.PortfolioID) ([]ShippingGroupUsage, error) {
	return uc.Groups.List(ctx, pid)
}

func (uc ShippingGroups) Find(ctx context.Context, pid domain.PortfolioID, id domain.ShippingGroupID) (ShippingGroupUsage, error) {
	list, err := uc.Groups.List(ctx, pid)
	if err != nil {
		return ShippingGroupUsage{}, err
	}
	for _, u := range list {
		if u.Group.ID == id {
			return u, nil
		}
	}
	return ShippingGroupUsage{}, ErrShippingGroupNotFound
}

// Create gives the group its identifier.
func (uc ShippingGroups) Create(ctx context.Context, pid domain.PortfolioID, g domain.ShippingGroup) error {
	g.ID, g.PortfolioID = domain.ShippingGroupID(uc.IDs.NewID()), pid
	return uc.save(ctx, g)
}

func (uc ShippingGroups) Update(ctx context.Context, pid domain.PortfolioID, id domain.ShippingGroupID, g domain.ShippingGroup) error {
	if _, err := uc.Find(ctx, pid, id); err != nil {
		return err
	}
	g.ID, g.PortfolioID = id, pid
	return uc.save(ctx, g)
}

func (uc ShippingGroups) save(ctx context.Context, g domain.ShippingGroup) error {
	g, err := domain.NewShippingGroup(g)
	if err != nil {
		return err
	}
	return uc.Groups.Save(ctx, g)
}

// Delete refuses a group that still has products (ErrShippingGroupUsed): they would ship for free.
func (uc ShippingGroups) Delete(ctx context.Context, pid domain.PortfolioID, id domain.ShippingGroupID) error {
	return uc.Groups.Delete(ctx, pid, id)
}

// Shipping gives the shipping cost of the items of a portfolio, from the rates of the moment.
type Shipping func(items ...domain.ShippedItem) domain.ShippingCost

func shippingOf(ctx context.Context, repo ShippingGroupRepository, pid domain.PortfolioID) (Shipping, error) {
	if repo == nil {
		return func(...domain.ShippedItem) domain.ShippingCost { return domain.ShippingCost{} }, nil
	}
	list, err := repo.List(ctx, pid)
	if err != nil {
		return nil, err
	}
	groups := make([]domain.ShippingGroup, len(list))
	for i, u := range list {
		groups[i] = u.Group
	}
	return func(items ...domain.ShippedItem) domain.ShippingCost { return domain.ShippingOf(items, groups) }, nil
}

func shippedItems(items []CartItem) []domain.ShippedItem {
	out := make([]domain.ShippedItem, len(items))
	for i, it := range items {
		out[i] = domain.ShippedItem{Product: it.Product, Quantity: it.Quantity}
	}
	return out
}
