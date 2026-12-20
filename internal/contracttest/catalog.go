package contracttest

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/almageste/graphorama/internal/app"
	"github.com/almageste/graphorama/internal/domain"
)

// Catalog checks the contract of the product catalog (F-33): reading, photo counts, deletion, and
// portfolio isolation.
func Catalog(t *testing.T, newRepos func(t *testing.T) GalleryRepos) {
	ctx := context.Background()
	at := time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC)
	const (
		a     = domain.PortfolioID("10000000-0000-4000-8000-0000000000d1")
		b     = domain.PortfolioID("10000000-0000-4000-8000-0000000000d2")
		photo = domain.PhotoID("20000000-0000-4000-8000-0000000000d1")
		a3    = domain.ProductID("50000000-0000-4000-8000-0000000000d1")
		mug   = domain.ProductID("50000000-0000-4000-8000-0000000000d2")
		other = domain.ProductID("50000000-0000-4000-8000-0000000000d3")
	)
	f := newRepos(t)
	for i, pid := range []domain.PortfolioID{a, b} {
		p, _ := domain.NewPortfolio(pid, []string{"cat-a", "cat-b"}[i], "P", nil, at)
		if err := f.Portfolios.Create(ctx, p); err != nil {
			t.Fatal(err)
		}
	}
	if err := f.Photos.Save(ctx, domain.Photo{ID: photo, PortfolioID: a, SourceHash: "h", Slug: "lac", Title: "Lac", Width: 10, Height: 10,
		WebKeyPrefix: "a/1", PrintKey: "a/p.jpg", Status: domain.PhotoPublished, CreatedAt: at, UpdatedAt: at}); err != nil {
		t.Fatal(err)
	}
	for _, p := range []domain.Product{
		{ID: a3, PortfolioID: a, Kind: domain.ProductPrint, Label: "A3 print", Provider: "manual", PriceCents: 6500, Currency: "EUR", Active: true},
		{ID: mug, PortfolioID: a, Kind: domain.ProductObject, Label: "Mug", Provider: "gelato", ProviderRef: "mug-11oz", PriceCents: 1800, Currency: "EUR"},
		{ID: other, PortfolioID: b, Kind: domain.ProductPrint, Label: "Other", Provider: "manual", PriceCents: 100, Currency: "EUR", Active: true},
	} {
		if err := f.Products.Save(ctx, p); err != nil {
			t.Fatal(err)
		}
	}
	if err := f.Photos.SetProducts(ctx, a, photo, []domain.ProductID{a3, mug}); err != nil {
		t.Fatal(err)
	}

	got, err := f.Products.FindByID(ctx, a, mug)
	if err != nil || got.Label != "Mug" || got.Provider != "gelato" || got.ProviderRef != "mug-11oz" || got.Active {
		t.Errorf("FindByID: %+v, %v", got, err)
	}
	for _, c := range []struct {
		pid domain.PortfolioID
		id  domain.ProductID
	}{{b, mug}, {a, other}, {a, "not-a-uuid"}} {
		if _, err := f.Products.FindByID(ctx, c.pid, c.id); !errors.Is(err, app.ErrProductNotFound) {
			t.Errorf("FindByID(%s, %s): %v", c.pid, c.id, err)
		}
	}
	ids, err := f.Photos.ProductIDsOf(ctx, a, photo)
	if err != nil || len(ids) != 2 {
		t.Errorf("ProductIDsOf (inactive product included): %v, %v", ids, err)
	}
	if ids, _ := f.Photos.ProductIDsOf(ctx, b, photo); len(ids) != 0 {
		t.Errorf("ProductIDsOf from another portfolio: %v", ids)
	}
	counts, err := f.Products.PhotoCounts(ctx, a)
	if err != nil || counts[a3] != 1 || counts[mug] != 1 || len(counts) != 2 {
		t.Errorf("PhotoCounts: %v, %v", counts, err)
	}
	if c, _ := f.Products.PhotoCounts(ctx, b); len(c) != 0 {
		t.Errorf("PhotoCounts of another portfolio: %v", c)
	}
	// A product of another portfolio cannot be changed.
	stolen := domain.Product{ID: a3, PortfolioID: b, Kind: domain.ProductPrint, Label: "Stolen", Provider: "manual", Currency: "EUR"}
	if err := f.Products.Save(ctx, stolen); !errors.Is(err, app.ErrProductNotFound) {
		t.Errorf("Save of a product of another portfolio: %v", err)
	}
	if err := f.Products.Delete(ctx, b, a3); !errors.Is(err, app.ErrProductNotFound) {
		t.Errorf("Delete from another portfolio: %v", err)
	}
	if err := f.Products.Delete(ctx, a, a3); err != nil {
		t.Fatal(err)
	}
	if _, err := f.Products.FindByID(ctx, a, a3); !errors.Is(err, app.ErrProductNotFound) {
		t.Errorf("deleted product still present: %v", err)
	}
	if ids, _ := f.Photos.ProductIDsOf(ctx, a, photo); len(ids) != 1 || ids[0] != mug {
		t.Errorf("deleted product still offered: %v", ids)
	}
	if err := f.Products.Delete(ctx, a, a3); !errors.Is(err, app.ErrProductNotFound) {
		t.Errorf("second deletion: %v", err)
	}
}
