package contracttest

import (
	"context"
	"errors"
	"reflect"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/almageste/graphorama/internal/app"
	"github.com/almageste/graphorama/internal/domain"
)

// Printing checks the contracts of app.PrintAccountRepository and app.PrintRecordRepository, and the
// correction of the address of an order (F-43).
func Printing(t *testing.T, newRepos func(t *testing.T) (GalleryRepos, app.OrderRepository, app.PrintAccountRepository, app.PrintRecordRepository)) {
	ctx := context.Background()
	at := time.Date(2026, 12, 26, 12, 0, 0, 0, time.UTC)
	const (
		a       = domain.PortfolioID("10000000-0000-4000-8000-0000000000b1")
		b       = domain.PortfolioID("10000000-0000-4000-8000-0000000000b2")
		photo   = domain.PhotoID("20000000-0000-4000-8000-0000000000b1")
		product = domain.ProductID("50000000-0000-4000-8000-0000000000b1")
		order   = domain.OrderID("60000000-0000-4000-8000-0000000000b1")
		absent  = domain.OrderID("60000000-0000-4000-8000-0000000000b9")
	)
	g, orders, accounts, records := newRepos(t)
	for pid, slug := range map[domain.PortfolioID]string{a: "print-a", b: "print-b"} {
		p, _ := domain.NewPortfolio(pid, slug, "P", nil, at)
		if err := g.Portfolios.Create(ctx, p); err != nil {
			t.Fatal(err)
		}
	}
	if err := g.Photos.Save(ctx, domain.Photo{ID: photo, PortfolioID: a, SourceHash: "h", Slug: "lac", Title: "Lac", Width: 10, Height: 10,
		WebKeyPrefix: "w/1", PrintKey: "p.jpg", Status: domain.PhotoPublished, CreatedAt: at, UpdatedAt: at}); err != nil {
		t.Fatal(err)
	}
	if err := g.Products.Save(ctx, domain.Product{ID: product, PortfolioID: a, Kind: domain.ProductPrint, Label: "A3", Provider: "gelato",
		ProviderRef: "poster", PriceCents: 6500, Currency: "EUR", Active: true}); err != nil {
		t.Fatal(err)
	}
	created, err := orders.Create(ctx, domain.Order{ID: order, PortfolioID: a, AmountCents: 6500, Currency: "EUR", Status: domain.OrderPaid,
		Items:           []domain.OrderItem{{PhotoID: photo, ProductID: product, Quantity: 1, UnitAmountCents: 6500, PhotoTitle: "Lac", ProductLabel: "A3"}},
		PaymentProvider: "stripe", PaymentRef: "cs_print", Test: true, CustomerName: "C", CustomerEmail: "c@example.com", CreatedAt: at})
	if err != nil {
		t.Fatal(err)
	}
	is := func(what string, err, want error) {
		t.Helper()
		if !errors.Is(err, want) {
			t.Errorf("%s: %v, want %v", what, err, want)
		}
	}

	// Tracking page (F-46): a token of its own, which only opens the order in its portfolio.
	if o, err := orders.FindByTracking(ctx, a, created.TrackingToken); err != nil || o.ID != order || len(created.TrackingToken) < 26 || !o.Test || len(o.Items) != 1 {
		t.Errorf("tracking %q: %+v, %v", created.TrackingToken, o, err)
	}
	for _, x := range []struct {
		pid   domain.PortfolioID
		token string
	}{{b, created.TrackingToken}, {a, ""}, {a, string(order)}, {"unknown", created.TrackingToken}} {
		_, err := orders.FindByTracking(ctx, x.pid, x.token)
		is("tracking with another token", err, app.ErrOrderNotFound)
	}

	// Accounts.
	account := app.PrintAccount{PortfolioID: a, Provider: "gelato", APIKey: "v1:k", WebhookSecret: "v1:s", KeyHint: "1234", Draft: true, CreatedAt: at}
	_, err = accounts.Find(ctx, a, "gelato")
	is("no account", err, app.ErrNoPrintAccount)
	for _, hint := range []string{"1234", "5678"} {
		account.KeyHint, account.Draft = hint, hint == "1234"
		if err := accounts.Save(ctx, account); err != nil {
			t.Fatal(err)
		}
		if got, err := accounts.Find(ctx, a, "gelato"); err != nil || got != account {
			t.Errorf("account: %+v, %v", got, err)
		}
	}
	_, err = accounts.Find(ctx, b, "gelato")
	is("account of another portfolio", err, app.ErrNoPrintAccount)
	_, err = accounts.Find(ctx, a, "lulu")
	is("account of another provider", err, app.ErrNoPrintAccount)
	account.PortfolioID = "10000000-0000-4000-8000-0000000000b9"
	is("unknown portfolio", accounts.Save(ctx, account), app.ErrPortfolioNotFound)
	for range 2 {
		if err := accounts.Delete(ctx, a, "gelato"); err != nil {
			t.Error(err)
		}
	}
	_, err = accounts.Find(ctx, a, "gelato")
	is("deleted account", err, app.ErrNoPrintAccount)

	// Records: a single one of several simultaneous sendings gets the order.
	_, err = records.Find(ctx, a, order, "", "gelato")
	is("no record", err, app.ErrNoPrintRecord)
	_, _, err = records.Claim(ctx, a, absent, "", "gelato", at, at)
	is("claim of a missing order", err, app.ErrOrderNotFound)
	_, _, err = records.Claim(ctx, b, order, "", "gelato", at, at)
	is("claim of the order of another portfolio", err, app.ErrOrderNotFound)
	var won atomic.Int32
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			_, ok, err := records.Claim(ctx, a, order, "", "gelato", at, at.Add(-time.Minute))
			if err != nil {
				t.Error(err)
			}
			if ok {
				won.Add(1)
			}
		})
	}
	wg.Wait()
	if won.Load() != 1 {
		t.Errorf("%d claims for the same order", won.Load())
	}
	r, err := records.Find(ctx, a, order, "", "gelato")
	if err != nil || r.State != domain.PrintPending || r.Attempts != 1 || r.ClaimedAt == nil || !r.ClaimedAt.Equal(at) {
		t.Fatalf("claimed: %+v, %v", r, err)
	}
	// An interrupted sending can be resumed.
	later := at.Add(time.Hour)
	if r, ok, err := records.Claim(ctx, a, order, "", "gelato", later, later.Add(-time.Minute)); err != nil || !ok || r.Attempts != 2 {
		t.Errorf("resumed: %+v, %v, %v", r, ok, err)
	}
	// A failure releases the claim.
	r.Problem, r.Attempts, r.UpdatedAt = "address:city", 2, later
	if err := records.Save(ctx, r); err != nil {
		t.Fatal(err)
	}
	if got, err := records.Find(ctx, a, order, "", "gelato"); err != nil || got.Problem != "address:city" || got.ClaimedAt != nil || !got.UpdatedAt.Equal(later) {
		t.Errorf("failure: %+v, %v", got, err)
	}
	r, ok, err := records.Claim(ctx, a, order, "", "gelato", later, later.Add(-time.Minute))
	if err != nil || !ok || r.Attempts != 3 || r.Problem != "address:city" {
		t.Fatalf("new try: %+v, %v, %v", r, ok, err)
	}
	// About to be sent: the account is known at once, without releasing the claim.
	sending := r
	sending.KeyHint, sending.Country = "5678", "DE"
	if err := records.Sending(ctx, sending); err != nil {
		t.Fatal(err)
	}
	if got, err := records.Find(ctx, a, order, "", "gelato"); err != nil || got.KeyHint != "5678" || got.Country != "DE" || got.Problem != "" || got.ClaimedAt == nil {
		t.Errorf("sending: %+v, %v", got, err)
	}
	stale := at.Add(-time.Hour)
	sending.ClaimedAt = &stale
	is("sending without the claim", records.Sending(ctx, sending), app.ErrOrderChanged)
	// Cancelled before it was sent: never sent afterwards.
	stopped := r
	stopped.State = domain.PrintCancelled
	if err := records.Save(ctx, stopped); err != nil {
		t.Fatal(err)
	}
	if _, ok, err := records.Claim(ctx, a, order, "", "gelato", later, later); err != nil || ok {
		t.Errorf("claim of a cancelled order: %v, %v", ok, err)
	}
	r.KeyHint, r.Ref, r.State, r.ProviderState, r.Problem = "1234", "g-1", domain.PrintShipped, "shipped", ""
	r.Country = "FR"
	r.Shipments = []domain.Shipment{{Carrier: "Colissimo", TrackingCode: "6A1", TrackingURL: "https://track.example.com/6A1"}}
	if err := records.Save(ctx, r); err != nil {
		t.Fatal(err)
	}
	r.ClaimedAt = nil
	if got, err := records.Find(ctx, a, order, "", "gelato"); err != nil || !reflect.DeepEqual(got, r) {
		t.Errorf("sent: %+v, %v, want %+v", got, err, r)
	}
	// Once accepted by the provider, an order is never sent again.
	if _, ok, err := records.Claim(ctx, a, order, "", "gelato", later.Add(time.Hour), later.Add(time.Hour)); err != nil || ok {
		t.Errorf("claim of an accepted order: %v, %v", ok, err)
	}
	_, err = records.Find(ctx, b, order, "", "gelato")
	is("record from another portfolio", err, app.ErrNoPrintRecord)
	// Two notifications at the same time: the second one must read the order again.
	delivered, late := r, r
	delivered.State, delivered.ProviderState, delivered.UpdatedAt = domain.PrintDelivered, "delivered", later.Add(time.Hour)
	late.ProviderState = "in_transit"
	if ok, err := records.Follow(ctx, delivered, r); err != nil || !ok {
		t.Errorf("follow: %v, %v", ok, err)
	}
	if ok, err := records.Follow(ctx, late, r); err != nil || ok {
		t.Errorf("follow from an outdated state: %v, %v", ok, err)
	}
	if got, err := records.Find(ctx, a, order, "", "gelato"); err != nil || !reflect.DeepEqual(got, delivered) {
		t.Errorf("followed: %+v, %v, want %+v", got, err, delivered)
	}
	other := delivered
	other.PortfolioID = b
	if ok, err := records.Follow(ctx, other, other); err != nil || ok {
		t.Errorf("follow from another portfolio: %v, %v", ok, err)
	}
	r.OrderID = absent
	is("record of a missing order", records.Save(ctx, r), app.ErrNoPrintRecord)

	// Another recipient of the same order (F-74): a record of its own.
	const author = domain.ArtistID("70000000-0000-4000-8000-0000000000b1")
	if err := g.Artists.Save(ctx, domain.Artist{ID: author, PortfolioID: a, Name: "Alex", Default: true}); err != nil {
		t.Fatal(err)
	}
	mine, ok, err := records.Claim(ctx, a, order, author, "gelato", later, later)
	if err != nil || !ok || mine.ArtistID != author || mine.Attempts != 1 {
		t.Fatalf("claim for the author: %+v, %v, %v", mine, ok, err)
	}
	if _, ok, err := records.Claim(ctx, a, order, author, "gelato", later, later.Add(-time.Minute)); err != nil || ok {
		t.Errorf("second claim for the author: %v, %v", ok, err)
	}
	if err := records.Sending(ctx, mine); err != nil {
		t.Error(err)
	}
	mine.Ref, mine.State = "g-2", domain.PrintReceived
	if err := records.Save(ctx, mine); err != nil {
		t.Fatal(err)
	}
	mine.ClaimedAt = nil
	next := mine
	next.State = domain.PrintShipped
	if ok, err := records.Follow(ctx, next, mine); err != nil || !ok {
		t.Errorf("follow for the author: %v, %v", ok, err)
	}
	if got, err := records.List(ctx, a, order, "gelato"); err != nil || !reflect.DeepEqual(got, []app.PrintRecord{delivered, next}) {
		t.Errorf("records of the order: %+v, %v", got, err)
	}
	if got, err := records.List(ctx, b, order, "gelato"); err != nil || len(got) != 0 {
		t.Errorf("records from another portfolio: %+v, %v", got, err)
	}

	// Correction of the address, as long as the order is not at the lab.
	to := domain.Address{Name: "Camille Rivière", Line1: "1 rue Neuve", PostalCode: "35000", City: "Rennes", Country: "FR"}
	if err := orders.UpdateShipping(ctx, a, order, to); err != nil {
		t.Fatal(err)
	}
	o, err := orders.FindByID(ctx, a, order)
	if err != nil || o.Shipping != to {
		t.Errorf("corrected address: %+v, %v", o.Shipping, err)
	}
	is("address of an order of another portfolio", orders.UpdateShipping(ctx, b, order, to), app.ErrOrderNotFound)
	is("address of a missing order", orders.UpdateShipping(ctx, a, absent, to), app.ErrOrderNotFound)
	moved, _ := o.MoveTo(domain.OrderSentToLab, later)
	if err := orders.UpdateStatus(ctx, moved, domain.OrderPaid); err != nil {
		t.Fatal(err)
	}
	is("address of an order at the lab", orders.UpdateShipping(ctx, a, order, to), app.ErrOrderChanged)
}
