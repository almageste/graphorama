package web

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/almageste/graphorama/internal/app"
	"github.com/almageste/graphorama/internal/app/memory"
	"github.com/almageste/graphorama/internal/domain"
)

// F-74: a limited print goes to its author, on the page of the order and on the one of the buyer.
func TestAuthorPrinting(t *testing.T) {
	ctx := context.Background()
	lab, accounts := &memory.PrintProvider{}, &memory.PrintAccountRepository{}
	printing := app.SitePrinting{Accounts: accounts, Box: &memory.SecretBox{}, Lab: "gelato",
		Open: func(string, string) (app.PrintProvider, error) { return lab, nil }}
	f := newAdminFixture(t, func(o *Options) {
		m := o.Admin.Orders
		accounts.Portfolios = o.Portfolios.Portfolios
		records := &memory.PrintRecordRepository{Orders: m.Orders}
		o.PrintOrder = &app.PrintOrder{Records: records, Orders: m.Orders, Portfolios: o.Portfolios.Portfolios, Photos: m.Photos, Products: m.Products,
			Artists: o.Admin.Artists.Artists, Users: o.Admin.Login.Users, PrintFiles: &memory.PrivateFileStore{}, Clock: o.Admin.Login.Clock,
			Printing: printing}
		m.Printing = o.PrintOrder
		o.Track = &app.TrackOrder{Orders: m.Orders, Photos: m.Photos, Records: records, Lab: "gelato"}
	})
	f.seedPhotos(t)
	now := f.clock.Now()
	if err := (app.ManagePrintAccount{Printing: printing, Clock: f.clock}).Connect(ctx, f.alpha.ID, "k-1234"); err != nil {
		t.Fatal(err)
	}
	photo, _ := f.gallery.Photos.FindByID(ctx, f.alpha.ID, "ph-lac")
	photo.PrintKey = "p/lac.jpg"
	for _, err := range []error{
		f.gallery.Photos.Save(ctx, photo),
		f.gallery.Artists.Save(ctx, domain.Artist{ID: "ar-lou", PortfolioID: f.alpha.ID, Name: "Lou Martin", Default: true}),
		f.gallery.Products.Save(ctx, domain.Product{ID: "pr", PortfolioID: f.alpha.ID, Kind: domain.ProductPrint, Label: "A3", Provider: "gelato", ProviderRef: "poster_a3",
			PriceCents: 4000, Currency: "EUR", Active: true}),
		f.gallery.Editions.Create(ctx, domain.Edition{ID: "ed", PortfolioID: f.alpha.ID, PhotoID: "ph-lac", ProductID: "pr", Size: 3, CreatedAt: now}),
	} {
		if err != nil {
			t.Fatal(err)
		}
	}
	o, err := f.gallery.Orders.Create(ctx, domain.Order{ID: "o1", PortfolioID: f.alpha.ID, AmountCents: 4000, Currency: "EUR", Status: domain.OrderPaid,
		Items: []domain.OrderItem{{PhotoID: "ph-lac", ProductID: "pr", Quantity: 1, UnitAmountCents: 4000,
			Edition: &domain.OrderEdition{ID: "ed", CopyID: "c", Size: 3, ArtistID: "ar-lou"}}},
		PaymentProvider: "x", PaymentRef: "1", CustomerName: "Camille", CustomerEmail: "c@example.com", CreatedAt: now})
	if err != nil {
		t.Fatal(err)
	}
	b := f.browser(t, "alpha.test")
	csrf := b.signIn()
	const order = "/admin/orders/o1"
	act := func(form url.Values) {
		t.Helper()
		form.Set("csrf", csrf)
		if rec := b.do("POST", order+"/print", form); rec.Code != http.StatusSeeOther {
			t.Fatalf("%v: %d", form, rec.Code)
		}
	}
	shows := func(path string, want ...string) {
		t.Helper()
		got := b.do("GET", path, nil).Body.String()
		for _, w := range want {
			if !strings.Contains(got, w) {
				t.Errorf("%s: %q missing", path, w)
			}
		}
	}
	act(url.Values{"do": {"send"}})
	shows(order, "Impression par Gelato, pour Lou Martin", "pas d&#39;adresse de livraison", `href="/admin/artists/ar-lou"`)
	if len(lab.Requests()) != 0 {
		t.Fatal("sent without an address")
	}
	lives := func(line string) {
		t.Helper()
		if err := f.gallery.Artists.Save(ctx, domain.Artist{ID: "ar-lou", PortfolioID: f.alpha.ID, Name: "Lou Martin", Default: true,
			Address: domain.Address{Name: "Lou Martin", Line1: line, City: "Brest", Country: "FR"}}); err != nil {
			t.Fatal(err)
		}
	}
	lives(strings.Repeat("long ", 40))
	act(url.Values{"do": {"send"}})
	shows(order, "Gelato ne peut pas", "Corriger l&#39;adresse : Lou Martin", `href="/admin/artists/ar-lou"`)
	lives("2 quai Vert")
	act(url.Values{"do": {"send"}})
	shows(order, "Brouillon à confirmer", `name="artist" value="ar-lou"`)
	act(url.Values{"do": {"confirm"}, "artist": {"ar-lou"}})
	ref := lab.Requests()[0].Reference
	job, err := lab.FindByReference(ctx, ref)
	if err != nil || job.State != domain.PrintReceived || lab.Requests()[0].Shipping.Name != "Lou Martin" {
		t.Fatalf("at the lab: %+v, %v", job, err)
	}
	lab.Advance(job.Ref, domain.PrintShipped, domain.Shipment{Carrier: "Colissimo", TrackingCode: "TO-LOU"})
	act(url.Values{"do": {"refresh"}, "artist": {"ar-lou"}})
	shows(order, "TO-LOU", "Marquer comme expédiée")
	page := b.do("GET", app.TrackingPath(o), nil).Body.String()
	if strings.Contains(page, "TO-LOU") || strings.Contains(page, "Lou Martin") || !strings.Contains(page, "passe par son auteur") {
		t.Error("page of the buyer: parcel of the author shown, or no explanation")
	}
}
