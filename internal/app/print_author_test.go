package app_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/almageste/graphorama/internal/app"
	"github.com/almageste/graphorama/internal/app/memory"
	"github.com/almageste/graphorama/internal/domain"
)

const (
	lou    = domain.ArtistID("artist-lou-000000000001")
	maxime = domain.ArtistID("artist-max-000000000002")
)

// newAuthorFixture has an order with a free print, a limited one by Lou and a limited one by Max.
func newAuthorFixture(t *testing.T, draft bool) printFixture {
	t.Helper()
	ctx := context.Background()
	f := newPrintFixture(t)
	f.connect(t, draft)
	f.print.Artists, f.print.Users = f.mem.Artists, f.notify.Users
	for id, a := range map[domain.ArtistID]domain.Address{lou: {Name: "Lou", Line1: "2 quai Vert", City: "Brest", Country: "FR"}, maxime: {}} {
		if err := f.mem.Artists.Save(ctx, domain.Artist{ID: id, PortfolioID: f.pid, Name: string(id), Address: a, Default: id == lou}); err != nil {
			t.Fatal(err)
		}
	}
	limited := func(product domain.ProductID, artist domain.ArtistID) domain.OrderItem {
		f.product(t, product, "gelato", "poster_"+string(product))
		edition := domain.EditionID("ed-" + string(product))
		if err := f.mem.Editions.Create(ctx, domain.Edition{ID: edition, PortfolioID: f.pid, PhotoID: "p01", ProductID: product, Size: 3, CreatedAt: f.clock.Now()}); err != nil {
			t.Fatal(err)
		}
		return domain.OrderItem{PhotoID: "p01", ProductID: product, Quantity: 1, Edition: &domain.OrderEdition{ID: edition, CopyID: domain.CopyID("c-" + string(product)), Size: 3, ArtistID: artist}}
	}
	o := f.order
	o.ID, o.PaymentRef = "limited", "pay-limited"
	o.Items = append([]domain.OrderItem{}, o.Items...)
	o.Items = append(o.Items, limited("a2", lou), limited("a1", maxime))
	var err error
	if f.order, err = f.mem.Orders.Create(ctx, o); err != nil {
		t.Fatal(err)
	}
	return f
}

func (f printFixture) address(t *testing.T, id domain.ArtistID) {
	t.Helper()
	if err := f.mem.Artists.Save(context.Background(), domain.Artist{ID: id, PortfolioID: f.pid, Name: "Max",
		Address: domain.Address{Name: "Max", Line1: "3 rue Bleue", City: "Lyon", Country: "FR"}}); err != nil {
		t.Fatal(err)
	}
}

func (f printFixture) record(t *testing.T, artist domain.ArtistID) app.PrintRecord {
	t.Helper()
	r, err := f.records.Find(context.Background(), f.pid, f.order.ID, artist, "gelato")
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// F-74: one order per recipient, the limited prints to their authors.
func TestLimitedPrintsGoToTheirAuthors(t *testing.T) {
	ctx := context.Background()
	f := newAuthorFixture(t, false)
	rec, failed, err := f.print.Execute(ctx, f.pid, f.order.ID, base)
	if err == nil || !failed || rec == nil || rec.ArtistID != maxime || rec.Problem != "author" || f.status(t) != domain.OrderPaid {
		t.Fatalf("author without an address: %+v, %v, %v", rec, failed, err)
	}
	f.address(t, maxime)
	if rec, failed, err := f.print.Execute(ctx, f.pid, f.order.ID, base); err != nil || failed || rec.ArtistID != maxime || f.status(t) != domain.OrderSentToLab {
		t.Fatalf("with an address: %+v, %v, %v, %s", rec, failed, err, f.status(t))
	}
	reqs := f.lab.Requests()
	if len(reqs) != 3 {
		t.Fatalf("%d orders at the lab, want 3", len(reqs))
	}
	seen := map[string]bool{}
	for i, want := range []struct{ name, product string }{{camille.Name, "poster_a3"}, {"Lou", "poster_a2"}, {"Max", "poster_a1"}} {
		r := reqs[i]
		if r.Shipping.Name != want.name || len(r.Items) != 1 || r.Items[0].Product != want.product || seen[r.Reference] || !strings.HasPrefix(r.Reference, "limited") {
			t.Errorf("order %d: %+v", i, r)
		}
		seen[r.Reference] = true
		if (r.Email == f.order.CustomerEmail) != (i == 0) || r.Email == "" {
			t.Errorf("order %d: email %q", i, r.Email)
		}
	}
	// The parcels of the authors do not ship the order, nor show on the page of the buyer.
	track := app.TrackOrder{Orders: f.mem.Orders, Photos: f.mem.Photos, Records: f.records, Lab: "gelato"}
	for i, artist := range []domain.ArtistID{lou, maxime, ""} {
		ref := f.record(t, artist).Ref
		f.lab.Advance(ref, domain.PrintDelivered, domain.Shipment{Carrier: "Colissimo", TrackingCode: "for-" + string(artist)})
		payload, sig := f.lab.Notify(ref)
		if res, err := f.print.Notified(ctx, f.pid, payload, sig); err != nil || !res.Changed || res.OrderID != f.order.ID || f.record(t, artist).State != domain.PrintDelivered {
			t.Errorf("notification for %q: %+v, %v", artist, res, err)
		}
		v, err := track.Execute(ctx, f.pid, f.order.TrackingToken)
		if err != nil || len(v.Shipments) != i/2 || f.status(t) != domain.OrderSentToLab {
			t.Errorf("after the parcel for %q: %+v, %v, %s", artist, v.Shipments, err, f.status(t))
		}
	}
	// Someone has to sign: the photographer is told, even once at the lab.
	if o, _ := f.mem.Orders.FindByID(ctx, f.pid, f.order.ID); !app.AdminMailNeeded(domain.Portfolio{}, o) {
		t.Error("no email about prints to sign")
	}
}

// The photo changes author after the sale: its print is not ordered a second time.
func TestAuthorIsTheOneOfTheSale(t *testing.T) {
	ctx := context.Background()
	f := newAuthorFixture(t, false)
	_, _, _ = f.print.Execute(ctx, f.pid, f.order.ID, base)
	photo, _ := f.mem.Photos.FindByID(ctx, f.pid, "p01")
	photo.ArtistID = maxime
	if err := f.mem.Photos.Save(ctx, photo); err != nil {
		t.Fatal(err)
	}
	f.address(t, maxime)
	if _, _, err := f.print.Execute(ctx, f.pid, f.order.ID, base); err != nil || len(f.lab.Requests()) != 3 {
		t.Errorf("%d orders, %v", len(f.lab.Requests()), err)
	}
}

func TestCancelEveryRecipient(t *testing.T) {
	ctx := context.Background()
	f := newAuthorFixture(t, true)
	f.address(t, maxime)
	if _, _, err := f.print.Execute(ctx, f.pid, f.order.ID, base); err != nil || f.status(t) != domain.OrderPaid {
		t.Fatalf("drafts: %v, %s", err, f.status(t))
	}
	if err := f.print.Confirm(ctx, f.pid, f.order.ID, lou, base); err != nil || f.record(t, lou).State != domain.PrintReceived || f.record(t, maxime).State != domain.PrintDraft {
		t.Errorf("only one draft confirmed: %v", err)
	}
	if err := f.print.DraftWaiting(ctx, f.pid, f.order.ID); !errors.Is(err, app.ErrPrintDraftWaiting) {
		t.Errorf("other drafts: %v", err)
	}
	// One part already printed: the others are left alone.
	f.lab.Advance(f.record(t, lou).Ref, domain.PrintInProduction)
	if err := f.cancel(); !errors.Is(err, app.ErrPrintTooLate) || f.record(t, "").State != domain.PrintDraft || f.record(t, maxime).State != domain.PrintDraft {
		t.Errorf("too late: %v", err)
	}
	f.lab.Advance(f.record(t, lou).Ref, domain.PrintReceived)
	if err := f.cancel(); err != nil || f.status(t) != domain.OrderCancelled {
		t.Fatalf("cancellation: %v", err)
	}
	for _, artist := range []domain.ArtistID{"", lou, maxime} {
		if r := f.record(t, artist); r.State != domain.PrintCancelled {
			t.Errorf("%q: %+v", artist, r)
		}
	}
}

// A lost reply is looked for with the reference of the same recipient.
func TestLostReplyOfAnAuthor(t *testing.T) {
	ctx := context.Background()
	f := newAuthorFixture(t, false)
	f.address(t, maxime)
	f.loseReply(t)
	if _, _, err := f.print.Execute(ctx, f.pid, f.order.ID, base); err != nil {
		t.Fatal(err)
	}
	if len(f.lab.Requests()) != 3 || f.status(t) != domain.OrderSentToLab {
		t.Errorf("%d orders, %s", len(f.lab.Requests()), f.status(t))
	}
}

func TestPrintViewByRecipient(t *testing.T) {
	ctx := context.Background()
	f := newAuthorFixture(t, false)
	orders := app.ManageOrders{Orders: f.mem.Orders, Photos: f.mem.Photos, Products: f.mem.Products, Clock: &memory.Clock{}}
	v, err := orders.Find(ctx, f.pid, f.order.ID)
	if err != nil {
		t.Fatal(err)
	}
	v.Items[2].Edition.ArtistID = ""
	got, err := f.print.View(ctx, v)
	if err != nil || len(got.Parts) != 2 || got.Parts[0].Artist != nil || got.Parts[1].Artist.Name != string(lou) || got.ByHand != 1 || got.NoAuthor != 1 || !got.Connected {
		t.Errorf("%+v, %v", got, err)
	}
}
