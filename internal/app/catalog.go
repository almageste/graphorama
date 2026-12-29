package app

import (
	"context"

	"github.com/almageste/graphorama/internal/domain"
)

// Product catalog of the portfolio (F-33): sizes, materials, prices, lab reference.

// ProductUsage is a product and the number of photos that offer it.
type ProductUsage struct {
	Product domain.Product
	Photos  int
}

// ProductInput is what was entered for a product.
type ProductInput struct {
	Kind        domain.ProductKind
	Label       string
	PriceCents  int
	Provider    string
	ProviderRef string
	Active      bool
	// Shipping costs (F-80): group, and rate of its own.
	ShippingGroup domain.ShippingGroupID
	OwnShipping   bool
	Shipping      domain.ShippingRate
}

// Catalog groups the use cases of the catalog.
type Catalog struct {
	Products ProductRepository
	IDs      IDGenerator
	// Editions keeps the name of the sizes whose prints are numbered (F-73); nil: no edition.
	Editions EditionRepository
	Clock    Clock
	// CheckLab refuses a product that its lab does not know (ErrPrintProduct); nil: no check.
	CheckLab func(ctx context.Context, portfolio domain.PortfolioID, lab, ref string) error
}

func (uc Catalog) List(ctx context.Context, pid domain.PortfolioID) ([]ProductUsage, error) {
	all, err := uc.Products.List(ctx, pid)
	if err != nil {
		return nil, err
	}
	counts, err := uc.Products.PhotoCounts(ctx, pid)
	if err != nil {
		return nil, err
	}
	out := make([]ProductUsage, len(all))
	for i, p := range all {
		out[i] = ProductUsage{Product: p, Photos: counts[p.ID]}
	}
	return out, nil
}

func (uc Catalog) Find(ctx context.Context, pid domain.PortfolioID, id domain.ProductID) (domain.Product, error) {
	return uc.Products.FindByID(ctx, pid, id)
}

func (uc Catalog) Create(ctx context.Context, pid domain.PortfolioID, in ProductInput) (domain.Product, error) {
	return uc.save(ctx, domain.Product{ID: domain.ProductID(uc.IDs.NewID()), PortfolioID: pid}, in, false)
}

// Update returns ErrProductNumbered if it would rename a size whose limited prints are numbered or being paid for,
// and ErrProductLimited if a numbered print that has editions would change type. The price and the lab
// can change.
func (uc Catalog) Update(ctx context.Context, pid domain.PortfolioID, id domain.ProductID, in ProductInput) (domain.Product, error) {
	p, err := uc.Products.FindByID(ctx, pid, id)
	if err != nil {
		return domain.Product{}, err
	}
	numbered := false
	if uc.Editions != nil {
		if p.Kind == domain.ProductNumbered && in.Kind != p.Kind {
			if limited, err := uc.Editions.HasProduct(ctx, pid, id); err != nil {
				return domain.Product{}, err
			} else if limited {
				return domain.Product{}, ErrProductLimited
			}
		}
		if numbered, err = uc.Editions.Numbered(ctx, pid, id, uc.Clock.Now()); err != nil {
			return domain.Product{}, err
		}
	}
	return uc.save(ctx, p, in, numbered)
}

func (uc Catalog) save(ctx context.Context, p domain.Product, in ProductInput, numbered bool) (domain.Product, error) {
	before := p
	p.Kind, p.Label, p.PriceCents, p.Provider, p.ProviderRef, p.Active = in.Kind, in.Label, in.PriceCents, in.Provider, in.ProviderRef, in.Active
	p.ShippingGroup, p.OwnShipping, p.Shipping = in.ShippingGroup, in.OwnShipping, in.Shipping
	p, err := domain.NewProduct(p)
	if err != nil {
		return domain.Product{}, err
	}
	if numbered && (p.Kind != before.Kind || p.Label != before.Label) {
		return domain.Product{}, ErrProductNumbered
	}
	if uc.CheckLab != nil && p.Active {
		if err := uc.CheckLab(ctx, p.PortfolioID, p.Provider, p.ProviderRef); err != nil {
			return domain.Product{}, err
		}
	}
	return p, uc.Products.Save(ctx, p)
}

// Delete removes a product that was never ordered; otherwise ErrProductHasOrders.
func (uc Catalog) Delete(ctx context.Context, pid domain.PortfolioID, id domain.ProductID) error {
	return uc.Products.Delete(ctx, pid, id)
}
