package web

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/almageste/graphorama/internal/app"
	"github.com/almageste/graphorama/internal/app/memory"
	"github.com/almageste/graphorama/internal/domain"
)

// Automatic printing in the admin (F-43): account, failure, correction of the address, draft.
func TestAdminPrinting(t *testing.T) {
	ctx := context.Background()
	lab, files := &memory.PrintProvider{}, &memory.PrivateFileStore{}
	f := newAdminFixture(t, func(o *Options) {
		printing := app.SitePrinting{Accounts: &memory.PrintAccountRepository{Portfolios: o.Portfolios.Portfolios}, Box: &memory.SecretBox{}, Lab: "gelato",
			Open: func(string, string) (app.PrintProvider, error) { return lab, nil }}
		m := o.Admin.Orders
		clock := o.Admin.Login.Clock
		o.PrintOrder = &app.PrintOrder{Printing: printing, Records: &memory.PrintRecordRepository{Orders: m.Orders}, Orders: m.Orders,
			Portfolios: o.Portfolios.Portfolios, Photos: m.Photos, Products: m.Products, Books: m.Books, PrintFiles: files, Clock: clock}
		m.Printing = o.PrintOrder
		o.PrintWebhook = &PrintWebhook{Path: "/webhooks/gelato", SignatureHeader: "X-Test-Signature"}
		o.Admin.Printing = &AdminPrinting{Manage: app.ManagePrintAccount{Printing: printing, Clock: clock},
			Confirm: app.ConfirmPassword{Hasher: o.Admin.Login.Hasher, Throttle: memory.NewLoginThrottle(), Clock: clock}}
	})
	at := time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC)
	if err := f.gallery.Photos.Save(ctx, domain.Photo{ID: "ph", PortfolioID: f.alpha.ID, SourceHash: "h", Slug: "lac", Title: "Lac", Width: 10, Height: 10,
		WebKeyPrefix: "w/1", PrintKey: "p/lac.jpg", Status: domain.PhotoPublished, CreatedAt: at, UpdatedAt: at}); err != nil {
		t.Fatal(err)
	}
	if err := f.gallery.Products.Save(ctx, domain.Product{ID: "a3", PortfolioID: f.alpha.ID, Kind: domain.ProductPrint, Label: "A3", Provider: "gelato",
		ProviderRef: "poster_a3", PriceCents: 6500, Currency: "EUR", Active: true}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.gallery.Orders.Create(ctx, domain.Order{ID: "o1", PortfolioID: f.alpha.ID, AmountCents: 6500, Currency: "EUR", Status: domain.OrderPaid,
		Items:           []domain.OrderItem{{PhotoID: "ph", ProductID: "a3", Quantity: 1, UnitAmountCents: 6500, PhotoTitle: "Lac", ProductLabel: "A3"}},
		PaymentProvider: "memory", PaymentRef: "1", CustomerName: "Camille Rivière", CustomerEmail: "c@example.com", CreatedAt: at,
		Shipping: domain.Address{Name: "Camille Rivière", Line1: "12 rue des Lilas", PostalCode: "35000", Country: "FR"}}); err != nil {
		t.Fatal(err)
	}
	b := f.browser(t, "alpha.test")
	csrf := b.signIn()
	page := func(path string) string { return b.do("GET", path, nil).Body.String() }
	post := func(path string, form url.Values) (int, string) {
		t.Helper()
		form.Set("csrf", csrf)
		rec := b.do("POST", path, form)
		return rec.Code, rec.Header().Get("Location") + rec.Body.String()
	}
	shows := func(what, got string, want ...string) {
		t.Helper()
		for _, w := range want {
			if !strings.Contains(got, w) {
				t.Errorf("%s: %q missing\n%s", what, w, got)
			}
		}
	}
	const order = "/admin/orders/o1"
	if got := page(order); strings.Contains(got, "Gelato") {
		t.Error("automatic printing shown without an account")
	}

	// Account.
	if code, body := post("/admin/printing", url.Values{"key": {"k-1234"}, "password": {"wrong"}}); code != http.StatusUnprocessableEntity {
		t.Errorf("wrong password: %d %s", code, body)
	}
	lab.KeyRefused = true
	code, body := post("/admin/printing", url.Values{"key": {"k-1234"}, "password": {f.admin.Password}})
	if lab.KeyRefused = false; code != http.StatusUnprocessableEntity {
		t.Errorf("refused key: %d", code)
	}
	shows("refused key", body, "accepte pas cette clé")
	if code, to := post("/admin/printing", url.Values{"key": {"k-1234"}, "password": {f.admin.Password}}); code != http.StatusSeeOther || !strings.Contains(to, "ok=connected") {
		t.Fatalf("connection: %d %s", code, to)
	}
	got := page("/admin/printing")
	shows("page", got, "clé finissant par 1234", `value="draft" checked`)
	if strings.Contains(got, "k-1234") {
		t.Error("the key is shown")
	}
	if code, _ := post("/admin/printing/mode", url.Values{"mode": {"order"}}); code != http.StatusUnprocessableEntity {
		t.Errorf("printing without confirmation, without the password: %d", code)
	}

	// Refused address, corrected and sent as a draft, then confirmed.
	shows("order", page(order), "Envoyer à Gelato")
	if _, to := post(order+"/print", url.Values{"do": {"send"}}); !strings.Contains(to, "error=print") {
		t.Errorf("refused address: %s", to)
	}
	shows("refused address", page(order), "la ville (30 caractères)", `name="city"`, `value="12 rue des Lilas"`, "Réessayer")
	if _, to := post(order+"/print", url.Values{"do": {"send"}, "address": {"1"}, "name": {"Camille Rivière"}, "line1": {"12 rue des Lilas"},
		"postal_code": {"35000"}, "city": {"Rennes"}, "country": {"FR"}}); !strings.Contains(to, "ok=print") {
		t.Errorf("corrected address: %s", to)
	}
	got = page(order)
	shows("draft", got, "Brouillon à confirmer", "Imprimer la commande", "35000 Rennes")
	if strings.Contains(got, `name="city"`) {
		t.Error("the address can still be changed")
	}
	if _, to := post(order+"/print", url.Values{"do": {"confirm"}}); !strings.Contains(to, "ok=print") {
		t.Errorf("confirmation: %s", to)
	}
	shows("confirmed", page(order), "Reçue", "Transmise au labo")
	if _, to := post(order+"/print", url.Values{"do": {"send"}}); !strings.Contains(to, "error=changed") {
		t.Errorf("sent twice: %s", to)
	}
	lab.Advance("print-1", domain.PrintInProduction)
	if _, to := post(order+"/status", url.Values{"from": {"sent_to_lab"}, "to": {"cancelled"}}); !strings.Contains(to, "error=print-late") {
		t.Errorf("cancelled once printed: %s", to)
	}
	// Notifications of the provider: signature, state, parcel, reading on request.
	if code, body := post("/admin/printing/secret", url.Values{"password": {"wrong"}}); code != http.StatusUnprocessableEntity || strings.Contains(body, `id="webhook-secret"`) {
		t.Errorf("secret without the password: %d", code)
	}
	if code, body := post("/admin/printing/secret", url.Values{"password": {f.admin.Password}}); code != http.StatusOK ||
		!strings.Contains(body, `id="webhook-secret"`) || !strings.Contains(body, "/webhooks/gelato/"+string(f.alpha.ID)) {
		t.Errorf("secret: %d", code)
	}
	notify := func(pid domain.PortfolioID, break_ string) int {
		payload, sig := lab.Notify("print-1")
		req := httptest.NewRequest("POST", "http://anything.test/webhooks/gelato/"+string(pid), bytes.NewReader(payload))
		req.Header.Set("X-Test-Signature", break_+sig)
		rec := httptest.NewRecorder()
		f.handler.ServeHTTP(rec, req)
		return rec.Code
	}
	lab.Advance("print-1", domain.PrintShipped, domain.Shipment{Carrier: "Colissimo", TrackingCode: "6A1", TrackingURL: "https://track.example.com/6A1"})
	if got := []int{notify(f.alpha.ID, "x"), notify("unknown", ""), notify(f.alpha.ID, ""), notify(f.alpha.ID, "")}; !slices.Equal(got, []int{400, 404, 200, 200}) {
		t.Errorf("notifications: %v", got)
	}
	shows("shipped", page(order), "Colissimo", `href="https://track.example.com/6A1"`, "Expédiée", "Lire l&#39;état chez Gelato")
	lab.Advance("print-1", domain.PrintReturned)
	if _, to := post(order+"/print", url.Values{"do": {"refresh"}}); !strings.Contains(to, "ok=print-state") {
		t.Errorf("reading on request: %s", to)
	}
	shows("returned", page(order), "Retournée à l&#39;expéditeur", "Contactez l&#39;acheteur")
	lab.Down = true
	if code := notify(f.alpha.ID, ""); code != http.StatusInternalServerError {
		t.Errorf("outage: %d, the provider must repeat", code)
	}
	lab.Down = false
	// A book printed abroad waits for the photographer (F-77).
	book := testBook(t, f.alpha.ID, "north", func(b *domain.Book) {
		b.File = domain.BookFile{Key: "p/north.pdf", Bytes: 10, Pages: 33}
		b.Product.Provider, b.Product.ProviderRef = "gelato", "book"
	})
	if err := f.gallery.Books.Save(ctx, book); err != nil {
		t.Fatal(err)
	}
	if _, err := f.gallery.Orders.Create(ctx, domain.Order{ID: "o2", PortfolioID: f.alpha.ID, AmountCents: 4500, Currency: "EUR", Status: domain.OrderPaid,
		Items:           []domain.OrderItem{{ProductID: book.Product.ID, Quantity: 1, UnitAmountCents: 4500, PhotoTitle: "North", ProductLabel: "Hardcover"}},
		PaymentProvider: "memory", PaymentRef: "2", CustomerName: "Camille Rivière", CustomerEmail: "c@example.com", CreatedAt: at,
		Shipping: domain.Address{Name: "Camille Rivière", Line1: "12 rue des Lilas", PostalCode: "35000", City: "Rennes", Country: "FR"}}); err != nil {
		t.Fatal(err)
	}
	lab.PrintsIn = "DE"
	if _, to := post("/admin/orders/o2/print", url.Values{"do": {"send"}}); !strings.Contains(to, "ok=print") {
		t.Errorf("book: %s", to)
	}
	shows("book abroad", page("/admin/orders/o2"), "Brouillon à confirmer", "Pays : Allemagne.", "Pays d&#39;impression du livre : Allemagne", "Imprimer la commande")
	if code, _ := post("/admin/printing/disconnect", url.Values{}); code != http.StatusUnprocessableEntity {
		t.Errorf("disconnection without the password: %d", code)
	}
	if code, to := post("/admin/printing/disconnect", url.Values{"password": {f.admin.Password}}); code != http.StatusSeeOther || !strings.Contains(to, "ok=disconnected") {
		t.Errorf("disconnection: %d %s", code, to)
	}
}
