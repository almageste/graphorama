package contracttest

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/almageste/graphorama/internal/app"
	"github.com/almageste/graphorama/internal/domain"
)

// Books checks the contract of app.BookRepository (F-44). newRepos returns empty repositories that
// share their data.
func Books(t *testing.T, newRepos func(t *testing.T) (GalleryRepos, app.BookRepository, app.OrderRepository)) {
	ctx := context.Background()
	at := time.Date(2026, 12, 28, 9, 0, 0, 0, time.UTC)
	const (
		a = domain.PortfolioID("10000000-0000-4000-8000-0000000000b1")
		b = domain.PortfolioID("10000000-0000-4000-8000-0000000000b2")
	)
	g, repo, orders := newRepos(t)
	for i, pid := range []domain.PortfolioID{a, b} {
		p, _ := domain.NewPortfolio(pid, []string{"book-a", "book-b"}[i], "P", nil, at)
		if err := g.Portfolios.Create(ctx, p); err != nil {
			t.Fatal(err)
		}
	}
	book := func(pid domain.PortfolioID, n, slug string, created time.Time) domain.Book {
		x, err := domain.NewBook(domain.Book{ID: domain.BookID("b0000000-0000-4000-8000-00000000000" + n), PortfolioID: pid, Slug: slug, Title: "Shores",
			DescriptionMD: "By the *sea*.", Published: true, Pictures: []domain.BookPicture{{WebKeyPrefix: "k/" + n, Width: 2000, Height: 1500}, {WebKeyPrefix: "l/" + n, Width: 10, Height: 20}},
			File:    domain.BookFile{Key: "k/" + n + "/book.pdf", Name: "shores.pdf", Bytes: 3 << 30 / 4, Pages: 33},
			Product: domain.Product{ID: domain.ProductID("50000000-0000-4000-8000-00000000000" + n), Label: "Hardcover", Provider: "gelato", ProviderRef: "uid", PriceCents: 4900, Active: true}, CreatedAt: created, UpdatedAt: created})
		if err != nil {
			t.Fatal(err)
		}
		return x
	}
	first, second, other := book(a, "1", "shores", at), book(a, "2", "summits", at.Add(time.Hour)), book(b, "3", "shores", at)
	for _, x := range []domain.Book{first, second, other} {
		if err := repo.Save(ctx, x); err != nil {
			t.Fatal(err)
		}
	}
	for name, find := range map[string]func() (domain.Book, error){
		"id":      func() (domain.Book, error) { return repo.FindByID(ctx, a, first.ID) },
		"slug":    func() (domain.Book, error) { return repo.FindBySlug(ctx, a, "shores") },
		"product": func() (domain.Book, error) { return repo.FindByProduct(ctx, a, first.Product.ID) },
	} {
		if got, err := find(); err != nil || !reflect.DeepEqual(got, first) {
			t.Errorf("by %s: %+v, %v, want %+v", name, got, err, first)
		}
	}
	for name, find := range map[string]func() (domain.Book, error){
		"id of another portfolio (F-51)":      func() (domain.Book, error) { return repo.FindByID(ctx, b, first.ID) },
		"slug of another portfolio (F-51)":    func() (domain.Book, error) { return repo.FindBySlug(ctx, b, "summits") },
		"product of another portfolio (F-51)": func() (domain.Book, error) { return repo.FindByProduct(ctx, b, first.Product.ID) },
		"malformed id":                        func() (domain.Book, error) { return repo.FindByID(ctx, a, "x") },
		"malformed product":                   func() (domain.Book, error) { return repo.FindByProduct(ctx, a, "x") },
	} {
		if _, err := find(); !errors.Is(err, app.ErrBookNotFound) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if list, err := repo.List(ctx, a); err != nil || len(list) != 2 || list[0].ID != second.ID || list[1].ID != first.ID {
		t.Errorf("list: %+v, %v", list, err)
	}

	// The book of a series (F-79).
	newSeries := func(n string, pid domain.PortfolioID) domain.SeriesID {
		s := domain.Series{ID: domain.SeriesID("5e000000-0000-4000-8000-00000000000" + n), PortfolioID: pid, Slug: "series-" + n, Title: "Series " + n}
		if err := g.Series.Save(ctx, s); err != nil {
			t.Fatal(err)
		}
		return s.ID
	}
	sea, coast, elsewhere := newSeries("1", a), newSeries("2", a), newSeries("3", b)
	linked := func(want domain.SeriesID) {
		t.Helper()
		if got, err := repo.FindByID(ctx, a, first.ID); err != nil || got.SeriesID != want {
			t.Errorf("series of the book: %q, %v, want %q", got.SeriesID, err, want)
		}
	}
	told := first
	told.SeriesID = sea
	if err := repo.Save(ctx, told); err != nil {
		t.Fatal(err)
	}
	linked(sea)
	for name, id := range map[string]domain.SeriesID{"of another portfolio (F-51)": elsewhere, "missing": "5e000000-0000-4000-8000-000000000009", "malformed": "x"} {
		x := told
		x.SeriesID = id
		if err := repo.Save(ctx, x); !errors.Is(err, app.ErrSeriesNotFound) {
			t.Errorf("series %s: %v", name, err)
		}
	}
	linked(sea)
	if err := g.Series.Merge(ctx, a, sea, coast); err != nil {
		t.Fatal(err)
	}
	linked(coast)
	if err := g.Series.Delete(ctx, a, coast); err != nil {
		t.Fatal(err)
	}
	linked("")

	// The product of a book is sold like the others, but it is not a size to offer for a photo.
	mug := domain.Product{ID: "50000000-0000-4000-8000-000000000009", PortfolioID: a, Kind: domain.ProductObject, Label: "Mug", Provider: "manual", Currency: "EUR"}
	if err := g.Products.Save(ctx, mug); err != nil {
		t.Fatal(err)
	}
	if list, err := g.Products.List(ctx, a); err != nil || len(list) != 1 || list[0].ID != mug.ID {
		t.Errorf("catalog: %+v, %v", list, err)
	}
	if p, err := g.Products.FindByID(ctx, a, first.Product.ID); err != nil || p != first.Product {
		t.Errorf("product of the book: %+v, %v", p, err)
	}

	changed := first
	changed.Title, changed.Published, changed.File, changed.Pictures, changed.Product.PriceCents = "Tides", false, domain.BookFile{}, nil, 5900
	changed.UpdatedAt = at.Add(time.Minute)
	if err := repo.Save(ctx, changed); err != nil {
		t.Fatal(err)
	}
	if got, err := repo.FindByID(ctx, a, first.ID); err != nil || got.Title != "Tides" || got.Published || got.File != (domain.BookFile{}) ||
		len(got.Pictures) != 0 || got.Product.PriceCents != 5900 || !got.UpdatedAt.Equal(changed.UpdatedAt) {
		t.Errorf("after a change: %+v, %v", got, err)
	}
	for name, c := range map[string]struct {
		change func(*domain.Book)
		want   error
	}{
		"slug of another book": {func(x *domain.Book) { x.Slug = "summits" }, app.ErrDuplicateSlug},
		"PDF of another book":  {func(x *domain.Book) { x.File = second.File }, app.ErrFileKeyInUse},
	} {
		x := changed
		c.change(&x)
		x.Product.PriceCents = 1
		if err := repo.Save(ctx, x); !errors.Is(err, c.want) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if p, _ := g.Products.FindByID(ctx, a, first.Product.ID); p.PriceCents != 5900 {
		t.Errorf("a refused change left its price: %d", p.PriceCents)
	}
	thief := book(b, "1", "stolen", at)
	thief.Product.ID = "50000000-0000-4000-8000-000000000008"
	if err := repo.Save(ctx, thief); !errors.Is(err, app.ErrBookNotFound) {
		t.Errorf("book changed from another portfolio (F-51): %v", err)
	}

	// A book is ordered without a photo. An open payment, then an order, keep it.
	now := time.Now()
	if err := orders.HoldForCheckout(ctx, b, "", second.Product.ID, now.Add(time.Hour)); !errors.Is(err, app.ErrProductNotFound) {
		t.Errorf("payment of a book of another portfolio (F-51): %v", err)
	}
	for _, until := range []time.Duration{time.Hour, time.Minute} { // the longest wins
		if err := orders.HoldForCheckout(ctx, a, "", second.Product.ID, now.Add(until)); err != nil {
			t.Fatal(err)
		}
	}
	if err := orders.HoldForCheckout(ctx, a, "", first.Product.ID, now.Add(-time.Minute)); err != nil {
		t.Fatal(err)
	}
	if err := repo.Delete(ctx, a, second.ID); !errors.Is(err, app.ErrCheckoutOpen) {
		t.Errorf("deletion of a book being paid for: %v", err)
	}
	item := domain.OrderItem{ProductID: other.Product.ID, Quantity: 2, UnitAmountCents: 4900, PhotoTitle: "Shores", ProductLabel: "Hardcover"}
	o, err := orders.Create(ctx, domain.Order{ID: "60000000-0000-4000-8000-0000000000b1", PortfolioID: b, Items: []domain.OrderItem{item}, AmountCents: 9800,
		Currency: "EUR", Status: domain.OrderPaid, PaymentProvider: "stripe", PaymentRef: "cs_book", CreatedAt: at})
	if err != nil {
		t.Fatal(err)
	}
	if got, err := orders.FindByID(ctx, b, o.ID); err != nil || len(got.Items) != 1 || got.Items[0] != item {
		t.Errorf("order of a book: %+v, %v", got.Items, err)
	}
	if err := repo.Delete(ctx, b, other.ID); !errors.Is(err, app.ErrBookHasOrders) {
		t.Errorf("deletion of an ordered book: %v", err)
	}
	if _, err := repo.FindByID(ctx, b, other.ID); err != nil {
		t.Errorf("ordered book after a refused deletion: %v", err)
	}

	if err := repo.Delete(ctx, b, first.ID); !errors.Is(err, app.ErrBookNotFound) {
		t.Errorf("deletion from another portfolio (F-51): %v", err)
	}
	if err := repo.Delete(ctx, a, first.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.FindByID(ctx, a, first.ID); !errors.Is(err, app.ErrBookNotFound) {
		t.Errorf("deleted book: %v", err)
	}
	if _, err := g.Products.FindByID(ctx, a, first.Product.ID); !errors.Is(err, app.ErrProductNotFound) {
		t.Errorf("product of a deleted book: %v", err)
	}
	if err := repo.Delete(ctx, a, first.ID); !errors.Is(err, app.ErrBookNotFound) {
		t.Errorf("second deletion: %v", err)
	}
}
