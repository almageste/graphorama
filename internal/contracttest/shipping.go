package contracttest

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/almageste/graphorama/internal/app"
	"github.com/almageste/graphorama/internal/domain"
)

// ShippingGroups checks the contract of app.ShippingGroupRepository and the shipping rates of the
// products (F-80). newRepos returns empty repositories that share their data.
func ShippingGroups(t *testing.T, newRepos func(t *testing.T) (GalleryRepos, app.BookRepository, app.ShippingGroupRepository)) {
	ctx := context.Background()
	const (
		a = domain.PortfolioID("10000000-0000-4000-8000-0000000000e1")
		b = domain.PortfolioID("10000000-0000-4000-8000-0000000000e2")
	)
	g, bookRepo, repo := newRepos(t)
	for i, pid := range []domain.PortfolioID{a, b} {
		p, _ := domain.NewPortfolio(pid, []string{"ship-a", "ship-b"}[i], "P", nil, time.Date(2026, 12, 29, 9, 0, 0, 0, time.UTC))
		if err := g.Portfolios.Create(ctx, p); err != nil {
			t.Fatal(err)
		}
	}
	lab := domain.ShippingGroup{ID: "a0000000-0000-4000-8000-000000000001", PortfolioID: a, Name: "Lab", Rate: domain.ShippingRate{FirstCents: 500, ExtraCents: 100}}
	books := domain.ShippingGroup{ID: "a0000000-0000-4000-8000-000000000002", PortfolioID: a, Name: "Books", Rate: domain.ShippingRate{FirstCents: 300}, FromCents: 3500, FromPriceCents: 1}
	other := domain.ShippingGroup{ID: "a0000000-0000-4000-8000-000000000003", PortfolioID: b, Name: "Other"}
	for _, x := range []domain.ShippingGroup{lab, books, other} {
		if err := repo.Save(ctx, x); err != nil {
			t.Fatal(err)
		}
	}
	want := func(step string, list ...app.ShippingGroupUsage) {
		t.Helper()
		got, err := repo.List(ctx, a)
		ok := err == nil && len(got) == len(list)
		for i := 0; ok && i < len(got); i++ {
			ok = got[i] == list[i]
		}
		if !ok {
			t.Errorf("%s: %+v, %v, want %+v", step, got, err, list)
		}
	}
	want("by name", app.ShippingGroupUsage{Group: books}, app.ShippingGroupUsage{Group: lab})

	product := domain.Product{ID: "50000000-0000-4000-8000-0000000000e1", PortfolioID: a, Kind: domain.ProductPrint, Label: "A3", Provider: "manual",
		PriceCents: 6500, Currency: "EUR", Active: true, ShippingGroup: lab.ID, OwnShipping: true, Shipping: domain.ShippingRate{FirstCents: 0, ExtraCents: 250}}
	save := func(p domain.Product) error { return g.Products.Save(ctx, p) }
	if err := save(product); err != nil {
		t.Fatal(err)
	}
	if got, err := g.Products.FindByID(ctx, a, product.ID); err != nil || got != product {
		t.Errorf("product read back: %+v, %v", got, err)
	}
	if list, err := g.Products.List(ctx, a); err != nil || len(list) != 1 || list[0] != product {
		t.Errorf("product in the list: %+v, %v", list, err)
	}
	for _, id := range []domain.ShippingGroupID{other.ID, "a0000000-0000-4000-8000-00000000000f", "x"} {
		p := product
		p.ShippingGroup = id
		if err := save(p); !errors.Is(err, app.ErrShippingGroupNotFound) {
			t.Errorf("group %s, missing or of another portfolio (F-51): %v", id, err)
		}
	}
	lab.Name, lab.Rate.FirstCents = "A lab", 600
	if err := repo.Save(ctx, lab); err != nil {
		t.Fatal(err)
	}
	want("changed", app.ShippingGroupUsage{Group: lab, Products: 1}, app.ShippingGroupUsage{Group: books})

	thief := lab
	thief.PortfolioID = b
	if err := repo.Save(ctx, thief); !errors.Is(err, app.ErrShippingGroupNotFound) {
		t.Errorf("group changed from another portfolio: %v", err)
	}
	for _, id := range []domain.ShippingGroupID{lab.ID, "x"} {
		if err := repo.Delete(ctx, b, id); !errors.Is(err, app.ErrShippingGroupNotFound) {
			t.Errorf("deletion of %s from another portfolio: %v", id, err)
		}
	}
	if err := repo.Delete(ctx, a, lab.ID); !errors.Is(err, app.ErrShippingGroupUsed) {
		t.Errorf("deletion of a group in use: %v", err)
	}
	product.ShippingGroup, product.OwnShipping, product.Shipping = "", false, domain.ShippingRate{}
	if err := save(product); err != nil {
		t.Fatal(err)
	}
	if got, err := g.Products.FindByID(ctx, a, product.ID); err != nil || got != product {
		t.Errorf("product without shipping: %+v, %v", got, err)
	}
	if err := repo.Delete(ctx, a, lab.ID); err != nil {
		t.Fatal(err)
	}
	want("deleted", app.ShippingGroupUsage{Group: books})
	if err := repo.Delete(ctx, a, lab.ID); !errors.Is(err, app.ErrShippingGroupNotFound) {
		t.Errorf("second deletion: %v", err)
	}

	// A book ships like a product, and counts as one.
	at := time.Date(2026, 12, 29, 9, 0, 0, 0, time.UTC)
	book, err := domain.NewBook(domain.Book{ID: "b0000000-0000-4000-8000-0000000000e1", PortfolioID: a, Slug: "north", Title: "North", CreatedAt: at, UpdatedAt: at,
		Product: domain.Product{ID: "50000000-0000-4000-8000-0000000000e2", Label: "Hardcover", PriceCents: 4500, Active: true,
			ShippingGroup: books.ID, OwnShipping: true, Shipping: domain.ShippingRate{FirstCents: 700, ExtraCents: 200}}})
	if err != nil {
		t.Fatal(err)
	}
	if err := bookRepo.Save(ctx, book); err != nil {
		t.Fatal(err)
	}
	if got, err := bookRepo.FindByID(ctx, a, book.ID); err != nil || got.Product != book.Product {
		t.Errorf("book read back: %+v, %v", got.Product, err)
	}
	want("with a book", app.ShippingGroupUsage{Group: books, Products: 1})
	if err := repo.Delete(ctx, a, books.ID); !errors.Is(err, app.ErrShippingGroupUsed) {
		t.Errorf("deletion of the group of a book: %v", err)
	}
	book.Product.ShippingGroup = other.ID
	if err := bookRepo.Save(ctx, book); !errors.Is(err, app.ErrShippingGroupNotFound) {
		t.Errorf("book in a group of another portfolio (F-51): %v", err)
	}
}
