package app_test

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"testing"
	"time"

	"github.com/almageste/graphorama/internal/app"
	"github.com/almageste/graphorama/internal/app/memory"
	"github.com/almageste/graphorama/internal/domain"
)

func TestStartCheckout(t *testing.T) {
	ctx := context.Background()
	f := newGalleryFixture()
	lac := f.photo(t, "lac", func(p *domain.Photo) { p.Title = "Lac d'hiver" })
	hidden := f.photo(t, "cachee", func(p *domain.Photo) { p.Status = domain.PhotoHidden })
	products := map[string]domain.Product{
		"a3":        {ID: "a3", PortfolioID: f.pid, Kind: domain.ProductPrint, Label: "Tirage A3", PriceCents: 6500, Currency: "EUR", Active: true},
		"withdrawn": {ID: "withdrawn", PortfolioID: f.pid, Kind: domain.ProductPrint, Label: "Old", PriceCents: 9000, Currency: "EUR", Active: false},
		"free":      {ID: "free", PortfolioID: f.pid, Kind: domain.ProductObject, Label: "Card", PriceCents: 0, Currency: "EUR", Active: true},
		"elsewhere": {ID: "elsewhere", PortfolioID: f.pid, Kind: domain.ProductPrint, Label: "A2", PriceCents: 12000, Currency: "EUR", Active: true},
	}
	for _, p := range products {
		if err := f.mem.Products.Save(ctx, p); err != nil {
			t.Fatal(err)
		}
	}
	for _, ph := range []domain.Photo{lac, hidden} {
		if err := f.mem.Photos.SetProducts(ctx, f.pid, ph.ID, []domain.ProductID{"a3", "withdrawn", "free"}); err != nil {
			t.Fatal(err)
		}
	}
	pay := &memory.PaymentProvider{}
	images := &memory.PublicFileStore{}
	uc := app.StartCheckout{Photos: f.mem.Photos, Images: images, Payments: memory.Payments{Provider: pay}}
	in := app.CheckoutInput{Lines: []app.CartLine{{PhotoSlug: "lac", Product: "a3", Quantity: 2}}, BaseURL: "https://photos.example.com",
		CancelPath: "/photos/lac#purchase"}

	s, err := uc.Execute(ctx, f.pid, in)
	if err != nil {
		t.Fatal(err)
	}
	req, _ := pay.Session(s.Ref)
	img, _ := images.PublicURL(domain.WebKey(lac.WebKeyPrefix, 480))
	want := app.CheckoutRequest{Portfolio: f.pid, Items: []app.CheckoutItem{{Photo: lac.ID, Product: "a3", Label: "Lac d'hiver · Tirage A3", ImageURL: img,
		Quantity: 2, UnitAmountCents: 6500}}, Currency: "EUR", SuccessURL: "https://photos.example.com/thanks?order={CHECKOUT_SESSION_ID}",
		CancelURL: "https://photos.example.com/photos/lac#purchase"}
	if !reflect.DeepEqual(req, want) {
		t.Errorf("request :\n%+v\nattendu :\n%+v", req, want)
	}

	for name, c := range map[string]struct {
		mutate func(*app.CartLine)
		err    error
	}{
		"zero quantity":           {func(l *app.CartLine) { l.Quantity = 0 }, domain.ErrInvalidQuantity},
		"quantity too large":      {func(l *app.CartLine) { l.Quantity = 11 }, domain.ErrInvalidQuantity},
		"hidden photo":            {func(l *app.CartLine) { l.PhotoSlug = "cachee" }, app.ErrPhotoNotFound},
		"unknown photo":           {func(l *app.CartLine) { l.PhotoSlug = "nowhere" }, app.ErrPhotoNotFound},
		"withdrawn product":       {func(l *app.CartLine) { l.Product = "withdrawn" }, app.ErrProductNotOffered},
		"product at €0":           {func(l *app.CartLine) { l.Product = "free" }, app.ErrProductNotOffered},
		"product of other photos": {func(l *app.CartLine) { l.Product = "elsewhere" }, app.ErrProductNotOffered},
	} {
		i := in
		l := in.Lines[0]
		c.mutate(&l)
		i.Lines = []app.CartLine{l}
		if _, err := uc.Execute(ctx, f.pid, i); !errors.Is(err, c.err) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := uc.Execute(ctx, "other-portfolio", in); !errors.Is(err, app.ErrPhotoNotFound) {
		t.Errorf("other portfolio: %v", err)
	}
	if _, err := (app.StartCheckout{Photos: f.mem.Photos}).Execute(ctx, f.pid, in); !errors.Is(err, app.ErrSalesClosed) {
		t.Errorf("without payment: %v", err)
	}
	pay.Down = true
	if _, err := uc.Execute(ctx, f.pid, in); !errors.Is(err, app.ErrPaymentUnavailable) {
		t.Errorf("outage: %v", err)
	}
}

func TestStartCheckoutCart(t *testing.T) {
	ctx := context.Background()
	f := newPaymentFixture(t)
	dune := f.photo(t, "dune", func(p *domain.Photo) { p.Title = "Dune" })
	_ = f.mem.Photos.SetProducts(ctx, f.pid, dune.ID, []domain.ProductID{"a3"})
	f.checkout.Holds, f.checkout.Clock = f.mem.Orders, memory.NewClock(time.Now())
	s, err := f.checkout.Execute(ctx, f.pid, app.CheckoutInput{Lines: []app.CartLine{
		{PhotoSlug: "lac", Product: "a3", Quantity: 2}, {PhotoSlug: "dune", Product: "a3", Quantity: 1},
		{PhotoSlug: "lac", Product: "a3", Quantity: 3}, // same item: grouped
	}, BaseURL: "https://g.fr", CancelPath: "/cart", FromCart: true})
	if err != nil {
		t.Fatal(err)
	}
	req, _ := f.pay.Session(s.Ref)
	if len(req.Items) != 2 || req.Items[0].Quantity != 5 || req.Items[1].Label != "Dune · Tirage A3" ||
		req.SuccessURL != "https://g.fr/thanks?order={CHECKOUT_SESSION_ID}&cart=empty" || req.CancelURL != "https://g.fr/cart" {
		t.Errorf("request: %+v", req)
	}
	// Each photo of the cart is protected during the payment.
	if err := f.mem.Photos.Delete(ctx, f.pid, dune.ID); !errors.Is(err, app.ErrCheckoutOpen) {
		t.Errorf("deletion during the payment: %v", err)
	}

	for name, c := range map[string]struct {
		lines []app.CartLine
		err   error
	}{
		"empty cart":                 {nil, app.ErrEmptyCart},
		"grouped quantity too large": {[]app.CartLine{{PhotoSlug: "lac", Product: "a3", Quantity: 6}, {PhotoSlug: "lac", Product: "a3", Quantity: 5}}, domain.ErrInvalidQuantity},
		"too many items":             {manyLines(domain.MaxCartLines + 1), app.ErrCartTooLarge},
	} {
		if _, err := f.checkout.Execute(ctx, f.pid, app.CheckoutInput{Lines: c.lines, BaseURL: "https://g.fr"}); !errors.Is(err, c.err) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func manyLines(n int) []app.CartLine {
	lines := make([]app.CartLine, n)
	for i := range lines {
		lines[i] = app.CartLine{PhotoSlug: fmt.Sprintf("photo-%d", i), Product: "a3", Quantity: 1}
	}
	return lines
}

func TestShowCart(t *testing.T) {
	ctx := context.Background()
	f := newPaymentFixture(t)
	dune := f.photo(t, "dune", func(p *domain.Photo) { p.Title = "Dune" })
	_ = f.mem.Photos.SetProducts(ctx, f.pid, dune.ID, []domain.ProductID{"a3"})
	f.photo(t, "cachee", func(p *domain.Photo) { p.Status = domain.PhotoHidden })
	v, err := app.ShowCart{Photos: f.mem.Photos}.Execute(ctx, f.pid, []app.CartLine{
		{PhotoSlug: "lac", Product: "a3", Quantity: 8},
		{PhotoSlug: "cachee", Product: "a3", Quantity: 1}, // hidden photo: removed
		{PhotoSlug: "dune", Product: "a2", Quantity: 1},   // size not offered: removed
		{PhotoSlug: "dune", Product: "a3", Quantity: 1},
		{PhotoSlug: "lac", Product: "a3", Quantity: 4}, // grouped, capped at 10
	})
	if err != nil {
		t.Fatal(err)
	}
	wantLines := []app.CartLine{{PhotoSlug: "lac", Product: "a3", Quantity: 10}, {PhotoSlug: "dune", Product: "a3", Quantity: 1}}
	if !reflect.DeepEqual(v.Lines, wantLines) || v.Dropped != 2 || len(v.Items) != 2 || v.TotalCents != 11*6500 || v.Currency != "EUR" ||
		v.Items[1].Photo.Title != "Dune" || v.Items[0].AmountCents() != 65000 {
		t.Errorf("cart: %+v", v)
	}
	// Beyond MaxCartLines items, the next ones are removed.
	lines := manyLines(domain.MaxCartLines + 1)
	for _, l := range lines {
		ph := f.photo(t, l.PhotoSlug)
		_ = f.mem.Photos.SetProducts(ctx, f.pid, ph.ID, []domain.ProductID{"a3"})
	}
	v, _ = app.ShowCart{Photos: f.mem.Photos}.Execute(ctx, f.pid, lines)
	if v.Dropped != 1 || len(v.Items) != domain.MaxCartLines {
		t.Errorf("cart too long: %d items, %d removed", len(v.Items), v.Dropped)
	}
	// One refused item makes the whole cart payment refused.
	if _, err := f.checkout.Execute(ctx, f.pid, app.CheckoutInput{Lines: []app.CartLine{{PhotoSlug: "lac", Product: "a3", Quantity: 1},
		{PhotoSlug: "cachee", Product: "a3", Quantity: 1}}, BaseURL: "https://g.fr"}); !errors.Is(err, app.ErrPhotoNotFound) {
		t.Errorf("cart with a hidden photo: %v", err)
	}
}

func TestStartCheckoutHoldsPhoto(t *testing.T) {
	// An open payment expires quickly and protects its photo and its product (J4 QA, M2).
	ctx := context.Background()
	f := newPaymentFixture(t)
	now := time.Now()
	f.checkout.Holds, f.checkout.Clock = f.mem.Orders, memory.NewClock(now)
	ref := f.open(t, 1)
	req, _ := f.pay.Session(ref)
	if !req.ExpiresAt.Equal(now.Add(app.CheckoutLifetime)) {
		t.Errorf("expiry: %v", req.ExpiresAt)
	}
	lac, _ := f.mem.Photos.FindBySlug(ctx, f.pid, "lac")
	if err := f.mem.Photos.Delete(ctx, f.pid, lac.ID); !errors.Is(err, app.ErrCheckoutOpen) {
		t.Errorf("deletion during the payment: %v", err)
	}
	if err := f.mem.Products.Delete(ctx, f.pid, "a3"); !errors.Is(err, app.ErrCheckoutOpen) {
		t.Errorf("deletion of the product during the payment: %v", err)
	}
}
