package app_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/almageste/graphorama/internal/app"
	"github.com/almageste/graphorama/internal/app/memory"
	"github.com/almageste/graphorama/internal/domain"
)

func TestEditions(t *testing.T) {
	ctx := context.Background()
	g := memory.NewGallery()
	clock := memory.NewClock(time.Date(2026, 12, 28, 9, 0, 0, 0, time.UTC))
	uc := app.Editions{Editions: g.Editions, Photos: g.Photos, IDs: &memory.IDGenerator{}, Clock: clock}
	if err := g.Photos.Save(ctx, domain.Photo{ID: "ph", PortfolioID: "p1", SourceHash: "h", Slug: "lac", Title: "Lac", Width: 10, Height: 10,
		WebKeyPrefix: "p1/a", PrintKey: "p1/a.jpg", Status: domain.PhotoPublished}); err != nil {
		t.Fatal(err)
	}
	for id, kind := range map[domain.ProductID]domain.ProductKind{"small": domain.ProductPrint, "large": domain.ProductPrint, "mug": domain.ProductObject, "other": domain.ProductPrint} {
		if err := g.Products.Save(ctx, domain.Product{ID: id, PortfolioID: "p1", Kind: kind, Label: string(id), PriceCents: 4000, Currency: "EUR", Active: true}); err != nil {
			t.Fatal(err)
		}
	}
	if err := g.Photos.SetProducts(ctx, "p1", "ph", []domain.ProductID{"small", "large", "mug"}); err != nil {
		t.Fatal(err)
	}
	small, err := uc.Create(ctx, "p1", "ph", "small", 30, true)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		pid     domain.PortfolioID
		product domain.ProductID
		size    int
		want    error
	}{
		{"p1", "small", 5, app.ErrDuplicateEdition},
		{"p1", "mug", 5, app.ErrProductNotOffered},
		{"p1", "other", 5, app.ErrProductNotOffered},
		{"p2", "large", 5, app.ErrProductNotOffered},
		{"p1", "large", 0, domain.ErrInvalidEditionSize},
	} {
		if _, err := uc.Create(ctx, c.pid, "ph", c.product, c.size, false); !errors.Is(err, c.want) {
			t.Errorf("%s, %s, %d: %v, want %v", c.pid, c.product, c.size, err, c.want)
		}
	}
	// Two sizes, two editions with their own numbers.
	if _, err := uc.Create(ctx, "p1", "ph", "large", 2, false); err != nil {
		t.Errorf("second size: %v", err)
	}
	if e, err := uc.Update(ctx, "p1", small.ID, 40, false); err != nil || e.Size != 40 || e.Signed {
		t.Errorf("before the first print: %+v, %v", e, err)
	}
	if _, err := uc.Update(ctx, "p2", small.ID, 10, false); !errors.Is(err, app.ErrEditionNotFound) {
		t.Errorf("edition of another portfolio (F-51): %v", err)
	}
	if e, err := uc.Close(ctx, "p1", small.ID); err != nil || e.ClosedAt == nil || !e.ClosedAt.Equal(clock.Now()) {
		t.Errorf("closing: %+v, %v", e, err)
	}
	if err := uc.Delete(ctx, "p1", small.ID); err != nil {
		t.Errorf("deletion of an empty edition: %v", err)
	}

	// A limited size is not sold as a free one.
	cart := app.ShowCart{Photos: g.Photos, Editions: g.Editions}
	v, err := cart.Execute(ctx, "p1", []app.CartLine{{PhotoSlug: "lac", Product: "small", Quantity: 1}, {PhotoSlug: "lac", Product: "large", Quantity: 1}})
	if err != nil || len(v.Items) != 1 || v.Items[0].Product.ID != "small" || v.Dropped != 1 {
		t.Errorf("cart: %+v, %v", v, err)
	}
	checkout := app.StartCheckout{Photos: g.Photos, Editions: g.Editions, Payments: memory.Payments{Provider: &memory.PaymentProvider{}}}
	if _, err := checkout.Execute(ctx, "p1", app.CheckoutInput{Lines: []app.CartLine{{PhotoSlug: "lac", Product: "large", Quantity: 1}}}); !errors.Is(err, app.ErrProductNotOffered) {
		t.Errorf("payment of a limited size: %v", err)
	}
}

// The size stated by the numbered prints and their certificates does not change afterwards.
func TestNumberedSizeKeepsItsName(t *testing.T) {
	ctx := context.Background()
	g := memory.NewGallery()
	uc := app.Catalog{Products: g.Products, Editions: g.Editions, IDs: &memory.IDGenerator{}}
	in := app.ProductInput{Kind: domain.ProductPrint, Label: "20 × 30", PriceCents: 4000, Provider: "manual", Active: true}
	p, err := uc.Create(ctx, "p1", in)
	if err != nil {
		t.Fatal(err)
	}
	if err := g.Photos.Save(ctx, domain.Photo{ID: "ph", PortfolioID: "p1", SourceHash: "h", Slug: "lac", Title: "Lac", Width: 10, Height: 10,
		WebKeyPrefix: "p1/a", PrintKey: "p1/a.jpg", Status: domain.PhotoPublished}); err != nil {
		t.Fatal(err)
	}
	if err := g.Editions.Create(ctx, domain.Edition{ID: "ed", PortfolioID: "p1", PhotoID: "ph", ProductID: p.ID, Size: 3}); err != nil {
		t.Fatal(err)
	}
	in.Label = "20 × 30 cm"
	if _, err := uc.Update(ctx, "p1", p.ID, in); err != nil {
		t.Errorf("before the first print: %v", err)
	}
	if _, err := g.Editions.Change(ctx, "p1", "ed", func(r *domain.EditionRegister) error {
		_, err := r.Record("c1", 0, "Fair", "", time.Now())
		return err
	}); err != nil {
		t.Fatal(err)
	}
	renamed, object := in, in
	renamed.Label, object.Kind = "40 × 60 cm", domain.ProductObject
	for _, x := range []app.ProductInput{renamed, object} {
		if _, err := uc.Update(ctx, "p1", p.ID, x); !errors.Is(err, app.ErrProductNumbered) {
			t.Errorf("%+v: %v", x, err)
		}
	}
	in.PriceCents, in.Active = 5000, false
	if got, err := uc.Update(ctx, "p1", p.ID, in); err != nil || got.PriceCents != 5000 || got.Label != "20 × 30 cm" {
		t.Errorf("price: %+v, %v", got, err)
	}
}
