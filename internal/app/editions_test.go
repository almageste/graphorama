package app_test

import (
	"context"
	"errors"
	"fmt"
	"sync"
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
	for id, kind := range map[domain.ProductID]domain.ProductKind{"small": domain.ProductNumbered, "large": domain.ProductNumbered, "free": domain.ProductPrint, "mug": domain.ProductObject, "other": domain.ProductNumbered} {
		if err := g.Products.Save(ctx, domain.Product{ID: id, PortfolioID: "p1", Kind: kind, Label: string(id), PriceCents: 4000, Currency: "EUR", Active: true}); err != nil {
			t.Fatal(err)
		}
	}
	if err := g.Photos.SetProducts(ctx, "p1", "ph", []domain.ProductID{"small", "large", "free", "mug"}); err != nil {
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
		{"p1", "free", 5, app.ErrProductNotOffered},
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
}

// saleFixture: a photo with a limited size and a free one.
type saleFixture struct {
	g        memory.Gallery
	pay      *memory.PaymentProvider
	clock    *memory.Clock
	editions app.Editions
	checkout app.StartCheckout
	record   app.RecordPayment
	edition  domain.Edition
}

func newSaleFixture(t *testing.T, size int) *saleFixture {
	t.Helper()
	ctx := context.Background()
	f := &saleFixture{g: memory.NewGallery(), pay: &memory.PaymentProvider{Live: true}, clock: memory.NewClock(time.Date(2026, 12, 28, 9, 0, 0, 0, time.UTC))}
	ids, payments := &memory.IDGenerator{}, memory.Payments{Provider: f.pay}
	if err := f.g.Photos.Save(ctx, domain.Photo{ID: "ph", PortfolioID: "p1", SourceHash: "h", Slug: "lac", Title: "Lac", Width: 10, Height: 10,
		WebKeyPrefix: "p1/a", PrintKey: "p1/a.jpg", Status: domain.PhotoPublished}); err != nil {
		t.Fatal(err)
	}
	for id, kind := range map[domain.ProductID]domain.ProductKind{"limited": domain.ProductNumbered, "free": domain.ProductPrint} {
		if err := f.g.Products.Save(ctx, domain.Product{ID: id, PortfolioID: "p1", Kind: kind, Label: string(id), PriceCents: 4000, Currency: "EUR", Active: true}); err != nil {
			t.Fatal(err)
		}
	}
	if err := f.g.Photos.SetProducts(ctx, "p1", "ph", []domain.ProductID{"limited", "free"}); err != nil {
		t.Fatal(err)
	}
	f.editions = app.Editions{Editions: f.g.Editions, Photos: f.g.Photos, Orders: f.g.Orders, IDs: ids, Clock: f.clock}
	f.checkout = app.StartCheckout{Photos: f.g.Photos, Editions: f.g.Editions, Payments: payments, Holds: f.g.Orders, Clock: f.clock, IDs: ids}
	f.record = app.RecordPayment{Payments: payments, Orders: f.g.Orders, Photos: f.g.Photos, Products: f.g.Products, IDs: ids, Clock: f.clock, Editions: f.g.Editions}
	var err error
	if f.edition, err = f.editions.Create(ctx, "p1", "ph", "limited", size, true); err != nil {
		t.Fatal(err)
	}
	return f
}

// limitFree makes a numbered print of the free size, with an edition.
func (f *saleFixture) limitFree(t *testing.T, size int) {
	t.Helper()
	ctx := context.Background()
	if err := f.g.Products.Save(ctx, domain.Product{ID: "free", PortfolioID: "p1", Kind: domain.ProductNumbered, Label: "free", PriceCents: 4000, Currency: "EUR", Active: true}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.editions.Create(ctx, "p1", "ph", "free", size, false); err != nil {
		t.Fatal(err)
	}
}

// open opens a payment page for the sizes.
func (f *saleFixture) open(buyer string, sizes ...domain.ProductID) (app.CheckoutSession, error) {
	in := app.CheckoutInput{Buyer: buyer}
	for _, id := range sizes {
		in.Lines = append(in.Lines, app.CartLine{PhotoSlug: "lac", Product: id, Quantity: 1})
	}
	return f.checkout.Execute(context.Background(), "p1", in)
}

// paid pays a page and returns the numbers of its items: -1 for a free size.
func (f *saleFixture) paid(t *testing.T, ref string) []int {
	t.Helper()
	payload, sig := f.pay.Notify("paid", ref, "C", "c@example.com", domain.Address{})
	res, err := f.record.Execute(context.Background(), app.PaymentEndpoint{}, payload, sig)
	if err != nil {
		t.Fatal(err)
	}
	var out []int
	for _, it := range res.Order.Items {
		if it.Edition == nil {
			out = append(out, -1)
		} else {
			out = append(out, it.Edition.Number)
		}
	}
	return out
}

func TestLimitedSale(t *testing.T) {
	ctx := context.Background()
	f := newSaleFixture(t, 2)
	a, err := f.open("a", "limited", "free")
	if err != nil || !a.Reserved {
		t.Fatalf("payment page: %+v, %v", a, err)
	}
	if req, _ := f.pay.Session(a.Ref); !req.CardOnly || req.Reservation == "" {
		t.Errorf("a cart with a limited print is paid by card, with its reservation: %+v", req)
	}
	free, err := f.open("x", "free")
	if err != nil || free.Reserved {
		t.Fatalf("free size: %+v, %v", free, err)
	}
	if req, _ := f.pay.Session(free.Ref); req.CardOnly || req.Reservation != "" {
		t.Errorf("a free size keeps every payment method: %+v", req)
	}
	b, err := f.open("b", "limited")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.open("c", "limited"); !errors.Is(err, domain.ErrEditionReserved) {
		t.Errorf("third buyer of two prints: %v", err)
	}
	stock := f.checkout.Stock(ctx, "p1")
	reg, _ := f.editions.Find(ctx, "p1", f.edition.ID)
	if s := stock(reg); s != (app.Stock{Left: 2, Available: 0}) {
		t.Errorf("stock: %+v", s)
	}
	if err := f.editions.Delete(ctx, "p1", f.edition.ID); !errors.Is(err, domain.ErrEditionReserved) {
		t.Errorf("deletion during a payment: %v", err)
	}
	// The number follows the order of the payments; a notification received twice changes nothing.
	for range 2 {
		if n := f.paid(t, b.Ref); len(n) != 1 || n[0] != 1 {
			t.Errorf("first payment: %v", n)
		}
	}
	if n := f.paid(t, a.Ref); len(n) != 2 || n[0] != 2 || n[1] != -1 {
		t.Errorf("second payment: %v", n)
	}
	if _, err := f.open("c", "limited"); !errors.Is(err, domain.ErrEditionSoldOut) {
		t.Errorf("sold out: %v", err)
	}
	if n := f.paid(t, free.Ref); n[0] != -1 {
		t.Errorf("free size once the edition is sold out: %v", n)
	}
}

func TestLimitedSaleLatePayment(t *testing.T) {
	f := newSaleFixture(t, 1)
	late, err := f.open("late", "limited")
	if err != nil {
		t.Fatal(err)
	}
	f.clock.Advance(app.ReservationTime + time.Minute)
	quick, err := f.open("quick", "limited")
	if err != nil {
		t.Fatalf("print abandoned by the first buyer: %v", err)
	}
	// The order exists without a number, to be refunded; the second buyer keeps their print.
	if n := f.paid(t, late.Ref); n[0] != 0 {
		t.Errorf("late payment: %v", n)
	}
	if n := f.paid(t, quick.Ref); n[0] != 1 {
		t.Errorf("buyer with a reservation: %v", n)
	}
}

func TestLimitedSaleRefusals(t *testing.T) {
	ctx := context.Background()
	f := newSaleFixture(t, 1)
	if _, err := f.checkout.Execute(ctx, "p1", app.CheckoutInput{Lines: []app.CartLine{{PhotoSlug: "lac", Product: "limited", Quantity: 2}}}); !errors.Is(err, app.ErrOneCopy) {
		t.Errorf("two copies: %v", err)
	}
	// A payment page that did not open holds nothing.
	f.pay.Down = true
	if _, err := f.open("a", "limited"); !errors.Is(err, app.ErrPaymentUnavailable) {
		t.Errorf("provider down: %v", err)
	}
	f.pay.Down = false
	// The same browser starts again without being in its own way.
	for range 2 {
		if _, err := f.open("b", "limited"); err != nil {
			t.Errorf("same buyer: %v", err)
		}
	}
	cart := app.ShowCart{Photos: f.g.Photos, Editions: f.g.Editions}
	lines := []app.CartLine{{PhotoSlug: "lac", Product: "limited", Quantity: 3}, {PhotoSlug: "lac", Product: "free", Quantity: 3}}
	if v, err := cart.Execute(ctx, "p1", lines); err != nil || len(v.Items) != 2 || v.Items[0].Quantity != 1 || v.Items[1].Quantity != 3 || v.TotalCents != 16000 {
		t.Errorf("cart: %+v, %v", v, err)
	}
	if _, err := f.editions.Close(ctx, "p1", f.edition.ID); err != nil {
		t.Fatal(err)
	}
	if v, err := cart.Execute(ctx, "p1", lines); err != nil || len(v.Items) != 1 || v.Dropped != 1 {
		t.Errorf("cart after the end of the sale: %+v, %v", v, err)
	}
	if _, err := f.open("b", "limited"); !errors.Is(err, domain.ErrEditionClosed) {
		t.Errorf("closed edition: %v", err)
	}
}

// Two simultaneous purchases of the last print give a single sale (criterion of J10).
func TestLimitedSaleConcurrent(t *testing.T) {
	f := newSaleFixture(t, 3)
	var wg sync.WaitGroup
	var mu sync.Mutex
	numbers := map[int]int{}
	for i := range 20 {
		wg.Go(func() {
			s, err := f.open(fmt.Sprint("buyer", i), "limited")
			if errors.Is(err, domain.ErrEditionReserved) || errors.Is(err, domain.ErrEditionSoldOut) {
				return
			}
			if err != nil {
				t.Error(err)
				return
			}
			n := f.paid(t, s.Ref)
			mu.Lock()
			defer mu.Unlock()
			numbers[n[0]]++
		})
	}
	wg.Wait()
	if len(numbers) != 3 || numbers[1] != 1 || numbers[2] != 1 || numbers[3] != 1 {
		t.Errorf("numbers sold: %v", numbers)
	}
}

func TestLimitedSaleTestMode(t *testing.T) {
	ctx := context.Background()
	f := newSaleFixture(t, 1)
	f.pay.Live = false
	s, err := f.open("a", "limited")
	if err != nil {
		t.Fatal(err)
	}
	if n := f.paid(t, s.Ref); n[0] != 1 {
		t.Errorf("test sale: %v", n)
	}
	if _, err := f.open("b", "limited"); !errors.Is(err, domain.ErrEditionSoldOut) {
		t.Errorf("second test sale: %v", err)
	}
	f.pay.Live = true
	reg, _ := f.editions.Find(ctx, "p1", f.edition.ID)
	if reg.Left(false) != 1 || reg.Started() {
		t.Error("a test sale used a real number")
	}
	if s, err = f.open("b", "limited"); err != nil {
		t.Fatal(err)
	}
	if n := f.paid(t, s.Ref); n[0] != 1 {
		t.Errorf("first real sale: %v", n)
	}
}

// The same browser opens several payment pages: each can still be paid, and they hold one print.
func TestLimitedSaleSeveralPages(t *testing.T) {
	f := newSaleFixture(t, 1)
	first, err := f.open("a", "limited")
	if err != nil {
		t.Fatal(err)
	}
	second, err := f.open("a", "limited")
	if err != nil {
		t.Fatal(err)
	}
	if n := f.paid(t, first.Ref); n[0] != 1 {
		t.Errorf("first page, paid in time: %v", n)
	}
	if n := f.paid(t, second.Ref); n[0] != 0 {
		t.Errorf("second payment of the last print: %v", n)
	}

	// A second page that does not open leaves the first one alone: provider down, or another print of
	// the cart held by someone else.
	f = newSaleFixture(t, 1)
	f.limitFree(t, 1)
	if first, err = f.open("a", "limited"); err != nil {
		t.Fatal(err)
	}
	f.pay.Down = true
	if _, err := f.open("a", "limited"); !errors.Is(err, app.ErrPaymentUnavailable) {
		t.Errorf("provider down: %v", err)
	}
	f.pay.Down = false
	if _, err := f.open("b", "free"); err != nil {
		t.Fatal(err)
	}
	if _, err := f.open("a", "limited", "free"); !errors.Is(err, domain.ErrEditionReserved) {
		t.Errorf("cart with a print held by someone else: %v", err)
	}
	if _, err := f.open("c", "limited"); !errors.Is(err, domain.ErrEditionReserved) {
		t.Errorf("print of the first page: %v", err)
	}
	if n := f.paid(t, first.Ref); n[0] != 1 {
		t.Errorf("first page, paid in time: %v", n)
	}
}

// A buyer who pays twice never takes the print held by another one.
func TestLimitedSalePaidTwice(t *testing.T) {
	f := newSaleFixture(t, 2)
	var refs []string
	for _, buyer := range []string{"a", "a", "b"} {
		s, err := f.open(buyer, "limited")
		if err != nil {
			t.Fatal(err)
		}
		refs = append(refs, s.Ref)
	}
	for i, want := range []int{1, 0, 2} {
		if n := f.paid(t, refs[i]); n[0] != want {
			t.Errorf("payment %d: %v, want %d", i, n, want)
		}
	}
	// With enough prints, both payments get theirs.
	f = newSaleFixture(t, 2)
	a, _ := f.open("a", "limited")
	b, _ := f.open("a", "limited")
	if x, y := f.paid(t, a.Ref), f.paid(t, b.Ref); x[0] != 1 || y[0] != 2 {
		t.Errorf("two prints for the same buyer: %v, %v", x, y)
	}
}

// A free size of a mixed cart becomes limited while the payment page is open: it was sold as free.
func TestSizeLimitedDuringThePayment(t *testing.T) {
	ctx := context.Background()
	f := newSaleFixture(t, 3)
	s, err := f.checkout.Execute(ctx, "p1", app.CheckoutInput{Buyer: "a", Lines: []app.CartLine{
		{PhotoSlug: "lac", Product: "limited", Quantity: 1}, {PhotoSlug: "lac", Product: "free", Quantity: 3}}})
	if err != nil {
		t.Fatal(err)
	}
	f.limitFree(t, 5)
	if n := f.paid(t, s.Ref); len(n) != 2 || n[0] != 1 || n[1] != -1 {
		t.Errorf("numbers: %v", n)
	}
}

// The size stated by the numbered prints and their certificates does not change afterwards.
func TestNumberedSizeKeepsItsName(t *testing.T) {
	ctx := context.Background()
	g := memory.NewGallery()
	uc := app.Catalog{Products: g.Products, Editions: g.Editions, IDs: &memory.IDGenerator{}, Clock: memory.NewClock(time.Now())}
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

// A refused purchase leaves nothing behind: neither a print nor a photo that cannot be deleted.
func TestLimitedSaleRefusedHoldsNothing(t *testing.T) {
	ctx := context.Background()
	f := newSaleFixture(t, 3)
	in := app.CheckoutInput{Buyer: "a", Lines: []app.CartLine{{PhotoSlug: "lac", Product: "limited", Quantity: 1}},
		MayReserve: func(domain.EditionID) bool { return false }}
	if _, err := f.checkout.Execute(ctx, "p1", in); !errors.Is(err, app.ErrTooManyReservations) {
		t.Errorf("visitor above the bound: %v", err)
	}
	if e, err := f.g.Editions.Find(ctx, "p1", f.edition.ID); err != nil || len(e.Reservations) != 0 {
		t.Errorf("reservations: %+v, %v", e.Reservations, err)
	}
	if err := f.g.Photos.Delete(ctx, "p1", "ph"); err != nil {
		t.Errorf("deletion of the photo after a refusal: %v", err)
	}
}

// The bound counts the visitors, not the payment pages of one of them.
func TestLimitedSaleBoundCountsBuyers(t *testing.T) {
	f := newSaleFixture(t, 3)
	calls := 0
	in := app.CheckoutInput{Buyer: "a", Lines: []app.CartLine{{PhotoSlug: "lac", Product: "limited", Quantity: 1}},
		MayReserve: func(domain.EditionID) bool { calls++; return true }}
	for range 3 {
		if _, err := f.checkout.Execute(context.Background(), "p1", in); err != nil {
			t.Fatal(err)
		}
	}
	if calls != 1 {
		t.Errorf("%d prints counted for one buyer", calls)
	}
}

// The certificate states the number of prints announced to the buyer (F-75).
func TestCertificateKeepsTheSizeSold(t *testing.T) {
	ctx := context.Background()
	f := newSaleFixture(t, 3)
	f.editions.Orders = f.g.Orders
	s, err := f.open("a", "limited")
	if err != nil {
		t.Fatal(err)
	}
	f.paid(t, s.Ref)
	e, err := f.editions.Update(ctx, "p1", f.edition.ID, 1, true)
	if err != nil {
		t.Fatal(err)
	}
	if c, err := f.editions.Certificate(ctx, "p1", f.edition.ID, e.Copies[0].ID); err != nil || c.Copy.Number != 1 || c.Edition.Size != 3 {
		t.Errorf("certificate: %+v, %v", c, err)
	}
}

// A numbered print (F-33, F-70) is neither shown nor sold on a photo without an edition, and its type
// stays as long as a photo has one.
func TestNumberedPrintNeedsAnEdition(t *testing.T) {
	ctx := context.Background()
	f := newSaleFixture(t, 3)
	show := app.ShowPhoto{Gallery: app.Gallery{Photos: f.g.Photos, Series: f.g.Series, Editions: f.g.Editions}}
	cart := app.ShowCart{Photos: f.g.Photos, Editions: f.g.Editions}
	catalog := app.Catalog{Products: f.g.Products, Editions: f.g.Editions, IDs: &memory.IDGenerator{}, Clock: f.clock}
	line := []app.CartLine{{PhotoSlug: "lac", Product: "limited", Quantity: 1}}
	check := func(name string, products, dropped int, sale error) {
		t.Helper()
		if page, err := show.Execute(ctx, "p1", "lac", ""); err != nil || len(page.Products) != products {
			t.Errorf("%s, page: %d sizes, %v", name, len(page.Products), err)
		}
		if v, err := cart.Execute(ctx, "p1", line); err != nil || v.Dropped != dropped {
			t.Errorf("%s, cart: %+v, %v", name, v, err)
		}
		if _, err := f.open("", "limited"); !errors.Is(err, sale) {
			t.Errorf("%s, payment: %v", name, err)
		}
	}
	ordinary := app.ProductInput{Kind: domain.ProductPrint, Label: "limited", PriceCents: 4000, Provider: "manual", Active: true}
	if _, err := catalog.Update(ctx, "p1", "limited", ordinary); !errors.Is(err, app.ErrProductLimited) {
		t.Errorf("type of a size with an edition: %v", err)
	}
	if err := f.editions.Delete(ctx, "p1", f.edition.ID); err != nil {
		t.Fatal(err)
	}
	check("without an edition", 1, 1, app.ErrProductNotOffered)
	if _, err := f.editions.Create(ctx, "p1", "ph", "limited", 2, false); err != nil {
		t.Fatal(err)
	}
	check("with its edition", 2, 0, nil)

	// Without the editions at all, a numbered print is not sold as a free one.
	show.Editions, cart.Editions, f.checkout.Editions = nil, nil, nil
	check("editions disabled", 1, 1, app.ErrProductNotOffered)
}
