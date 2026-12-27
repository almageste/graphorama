package web

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/almageste/graphorama/internal/app"
	"github.com/almageste/graphorama/internal/app/memory"
	"github.com/almageste/graphorama/internal/domain"
)

// F-46: the page of the buyer shows the progress, and nothing personal.
func TestTrackingPage(t *testing.T) {
	ctx := context.Background()
	track := &app.TrackOrder{}
	f, _ := salesFixture(t, func(o *Options) { o.Track = track })
	records := &memory.PrintRecordRepository{Orders: f.gallery.Orders}
	*track = app.TrackOrder{Orders: f.gallery.Orders, Photos: f.gallery.Photos, Records: records, Lab: "gelato"}
	at := time.Date(2026, 12, 25, 12, 0, 0, 0, time.UTC)
	o, err := f.gallery.Orders.Create(ctx, domain.Order{ID: "o1", PortfolioID: "p1", AmountCents: 6550, Currency: "EUR", Status: domain.OrderPaid,
		Items:           []domain.OrderItem{{PhotoID: "b", ProductID: "pr2", Quantity: 2, UnitAmountCents: 3275, PhotoTitle: "Titre <b>", ProductLabel: "Tirage 30 × 40"}},
		PaymentProvider: "memory", PaymentRef: "cs_secret", CustomerName: "Camille Rivière", CustomerEmail: "camille@example.com",
		Shipping: domain.Address{Name: "Camille Rivière", Line1: "12 rue des Lilas", PostalCode: "35000", City: "Rennes", Country: "FR"}, CreatedAt: at})
	if err != nil {
		t.Fatal(err)
	}
	get := func(path string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("GET", path, nil)
		r.Host = "localhost"
		w := httptest.NewRecorder()
		f.handler.ServeHTTP(w, r)
		return w
	}
	page := func(want ...string) {
		t.Helper()
		w := get(app.TrackingPath(o))
		body := w.Body.String()
		if w.Code != 200 {
			t.Fatalf("page: %d", w.Code)
		}
		for h, v := range map[string]string{"Cache-Control": "no-store", "X-Robots-Tag": "noindex, nofollow", "Referrer-Policy": "no-referrer"} {
			if w.Header().Get(h) != v {
				t.Errorf("%s: %q", h, w.Header().Get(h))
			}
		}
		for _, x := range append(want, o.Reference(), "Titre &lt;b&gt;", "Tirage 30 × 40") {
			if !strings.Contains(body, x) {
				t.Errorf("%q missing", x)
			}
		}
		for _, x := range []string{"Camille", "Rivière", "camille@", "Lilas", "35000", "Rennes", "cs_secret", "/admin", "/files/", string(o.ID) + `"`, "print/"} {
			if strings.Contains(body, x) {
				t.Errorf("%q on the page of the buyer", x)
			}
		}
	}
	page("Commande payée", "À venir")
	if body := get("/thanks?order=cs_secret").Body.String(); !strings.Contains(body, `href="`+app.TrackingPath(o)+`"`) {
		t.Error("no link on the “Thank you” page")
	}
	for _, path := range []string{"/orders/o1", "/orders/unknown", "/orders/" + strings.Repeat("a", 5000), "/orders/%00"} {
		if w := get(path); w.Code != 404 || w.Header().Get("X-Robots-Tag") == "" {
			t.Errorf("%.30s: %d", path, w.Code)
		}
	}

	rec, _, err := records.Claim(ctx, "p1", "o1", "", "gelato", at, at)
	if err != nil {
		t.Fatal(err)
	}
	rec.Ref, rec.State, rec.Shipments = "g-1", domain.PrintDelivered, []domain.Shipment{{Carrier: "Colissimo", TrackingCode: "6A1", TrackingURL: "https://track.example.com/6A1"}}
	if err := records.Save(ctx, rec); err != nil {
		t.Fatal(err)
	}
	for _, to := range []domain.OrderStatus{domain.OrderSentToLab, domain.OrderShipped} {
		moved, _ := o.MoveTo(to, at)
		if err := f.gallery.Orders.UpdateStatus(ctx, moved, o.Status); err != nil {
			t.Fatal(err)
		}
		o = moved
	}
	page("Expédiée", "Livrée", "Colissimo", `href="https://track.example.com/6A1" rel="noopener noreferrer nofollow"`)
}
