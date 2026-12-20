package demo

import (
	"context"
	"testing"
	"time"

	"github.com/almageste/graphorama/internal/app/memory"
	"github.com/almageste/graphorama/internal/domain"
)

// A demo installed before print files and orders existed is completed; a real photo never is, and a
// second run adds nothing.
func TestComplete(t *testing.T) {
	ctx := context.Background()
	g := memory.NewGallery()
	portfolios := &memory.PortfolioRepository{}
	files := &memory.PublicFileStore{}
	p, _ := domain.NewPortfolio("pf", "demo", "Demo", nil, time.Now())
	_ = portfolios.Create(ctx, p)
	clock := memory.NewClock(time.Date(2026, 12, 12, 10, 0, 0, 0, time.UTC))
	// Old demo: neither print files nor orders.
	old := Deps{portfolios, g.Photos, g.Series, g.Tags, g.Products, files, &memory.IDGenerator{}, clock, nil, nil}
	if seeded, err := Seed(ctx, old, p); err != nil || !seeded {
		t.Fatal(err)
	}
	all, _ := g.Photos.ListAll(ctx, p.ID)
	real := all[0]
	real.SourceHash = "real-photo"
	_ = g.Photos.Save(ctx, real)

	prints := &memory.PrivateFileStore{}
	deps := old
	deps.PrintFiles, deps.Orders = prints, g.Orders
	n, err := Complete(ctx, deps, p)
	if err != nil || n == 0 {
		t.Fatalf("Complete: %d, %v", n, err)
	}
	all, _ = g.Photos.ListAll(ctx, p.ID)
	withPrint := 0
	for _, ph := range all {
		ids, _ := g.Photos.ProductIDsOf(ctx, p.ID, ph.ID)
		if ph.ID == real.ID && ph.PrintKey != "" {
			t.Error("a real photo received a dummy print file")
		}
		if ph.PrintKey != "" {
			if ok, _ := prints.Exists(ctx, ph.PrintKey); !ok || len(ids) == 0 {
				t.Errorf("%s: file %q, products %v", ph.Slug, ph.PrintKey, ids)
			}
			withPrint++
		}
	}
	orders, _ := g.Orders.List(ctx, p.ID)
	if withPrint == 0 || len(orders) != len(demoOrders) {
		t.Errorf("files: %d, orders: %d", withPrint, len(orders))
	}
	if n, err := Complete(ctx, deps, p); err != nil || n != 0 {
		t.Errorf("second run: %d, %v", n, err)
	}
}
