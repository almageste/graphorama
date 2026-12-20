package web

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/almageste/graphorama/internal/domain"
)

// order saves a paid order, as payment will (J4).
func (f *adminFixture) order(t *testing.T, photo domain.PhotoID, product domain.ProductID, ref string) domain.Order {
	t.Helper()
	o, err := f.gallery.Orders.Create(context.Background(), domain.Order{ID: domain.OrderID("o-" + ref), PortfolioID: f.alpha.ID, PhotoID: photo,
		ProductID: product, Quantity: 1, AmountCents: 6500, Currency: "EUR", Status: domain.OrderPaid, PaymentProvider: "stripe", PaymentRef: ref,
		CustomerName: "Camille R.", CustomerEmail: "camille@example.com", CreatedAt: f.clock.Now(),
		Shipping: domain.Address{Name: "Camille R.", Line1: "12 rue des Lilas", PostalCode: "35000", City: "Rennes", Country: "France"}})
	if err != nil {
		t.Fatal(err)
	}
	return o
}

func (f *adminFixture) seedOrders(t *testing.T) (domain.Order, domain.Order) {
	t.Helper()
	f.seedPhotos(t)
	ctx := context.Background()
	_ = f.gallery.Products.Save(ctx, domain.Product{ID: "pr-a3", PortfolioID: f.alpha.ID, Kind: domain.ProductPrint, Label: "A3 print", Provider: "manual", PriceCents: 6500, Currency: "EUR", Active: true})
	first := f.order(t, "ph-lac", "pr-a3", "cs_1")
	f.clock.Advance(time.Hour)
	second := f.order(t, "ph-lac", "pr-a3", "cs_2")
	return first, second
}

func TestAdminOrders(t *testing.T) {
	f := newAdminFixture(t)
	first, second := f.seedOrders(t)
	b := f.browser(t, "alpha.test")
	csrf := b.signIn()

	body := b.do("GET", "/admin/orders", nil).Body.String()
	for _, want := range []string{"2026-0001", "2026-0002", "Lac d&#39;automne", "A3 print", "Camille R.", french.Price(6500, "EUR"), "Payée",
		"2 commandes à transmettre", `<span class="visually-hidden">, en attente : </span>2</span>`, `href="/admin/orders/o-cs_1"`} {
		if !strings.Contains(body, want) {
			t.Errorf("list: missing %q", want)
		}
	}
	if strings.Index(body, "2026-0002") > strings.Index(body, "2026-0001") {
		t.Error("the newest must come first")
	}
	// Page: address, tracking, actions.
	body = b.do("GET", "/admin/orders/"+string(first.ID), nil).Body.String()
	for _, want := range []string{"Commande 2026-0001", "12 rue des Lilas", "35000 Rennes", "camille@example.com", "Marquer comme transmise au labo",
		"Annuler la commande", "Télécharger le fichier d&#39;impression", "19 décembre 2026, 19 h 00", "À venir"} {
		if !strings.Contains(body, want) {
			t.Errorf("page: missing %q", want)
		}
	}
	move := func(o domain.Order, from, to domain.OrderStatus) string {
		rec := b.do("POST", "/admin/orders/"+string(o.ID)+"/status", url.Values{"csrf": {csrf}, "from": {string(from)}, "to": {string(to)}})
		return rec.Header().Get("Location")
	}
	if loc := move(first, domain.OrderPaid, domain.OrderSentToLab); loc != "/admin/orders/o-cs_1?ok=status" {
		t.Fatalf("sending to the lab: %s", loc)
	}
	// Second tab still on “paid”: refused, current status shown.
	if loc := move(first, domain.OrderPaid, domain.OrderCancelled); loc != "/admin/orders/o-cs_1?error=changed" {
		t.Errorf("stale tab: %s", loc)
	}
	if loc := move(first, domain.OrderSentToLab, domain.OrderPaid); loc != "/admin/orders/o-cs_1?error=changed" {
		t.Errorf("step back: %s", loc)
	}
	f.clock.Advance(90 * time.Minute)
	move(first, domain.OrderSentToLab, domain.OrderShipped)
	body = b.do("GET", "/admin/orders/"+string(first.ID)+"?ok=status", nil).Body.String()
	if !strings.Contains(body, "Expédiée") || strings.Contains(body, "Marquer comme") || strings.Contains(body, "Annuler la commande") || !strings.Contains(body, "Statut mis à jour") {
		t.Error("shipped order: no more action expected")
	}
	move(second, domain.OrderPaid, domain.OrderCancelled)
	body = b.do("GET", "/admin/orders?status=cancelled", nil).Body.String()
	if !strings.Contains(body, "2026-0002") || strings.Contains(body, "2026-0001") || !strings.Contains(body, "Rien à transmettre") || strings.Contains(body, "admin-nav__badge") {
		t.Error("“cancelled” filter or badge")
	}
	// Without a CSRF token.
	if rec := b.do("POST", "/admin/orders/o-cs_2/status", url.Values{"to": {"shipped"}}); rec.Code != http.StatusForbidden {
		t.Errorf("without token: %d", rec.Code)
	}
}

func TestAdminOrderPrintFile(t *testing.T) {
	f := newAdminFixture(t)
	first, _ := f.seedOrders(t)
	b := f.browser(t, "alpha.test")
	csrf := b.signIn()
	// The signed link does not exist in the page beforehand.
	if body := b.do("GET", "/admin/orders/"+string(first.ID), nil).Body.String(); strings.Contains(body, "memory://print") || strings.Contains(body, "lac-print") {
		t.Error("print file link present in the page")
	}
	if rec := b.do("GET", "/admin/orders/"+string(first.ID)+"/file", nil); rec.Code == http.StatusSeeOther {
		t.Error("the link is only created by POST")
	}
	rec := b.do("POST", "/admin/orders/"+string(first.ID)+"/file", url.Values{"csrf": {csrf}})
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "memory://print/alpha/lac-print.jpg?expires-in=900" {
		t.Errorf("signed link: %d %s", rec.Code, rec.Header().Get("Location"))
	}
	if rec := b.do("POST", "/admin/orders/"+string(first.ID)+"/file", nil); rec.Code != http.StatusForbidden {
		t.Errorf("without token: %d", rec.Code)
	}
}

func TestAdminOrdersIsolation(t *testing.T) {
	f := newAdminFixture(t)
	first, _ := f.seedOrders(t)
	ctx := context.Background()
	// An order of another portfolio.
	_ = f.gallery.Products.Save(ctx, domain.Product{ID: "pr-b", PortfolioID: "p-beta", Kind: domain.ProductPrint, Label: "B", Provider: "manual", Currency: "EUR", Active: true})
	other, err := f.gallery.Orders.Create(ctx, domain.Order{ID: "o-beta", PortfolioID: "p-beta", PhotoID: "ph-beta", ProductID: "pr-b", Quantity: 1,
		Currency: "EUR", Status: domain.OrderPaid, PaymentProvider: "stripe", PaymentRef: "cs_b", CustomerName: "Secret", CreatedAt: f.clock.Now()})
	if err != nil {
		t.Fatal(err)
	}
	b := f.browser(t, "alpha.test")
	csrf := b.signIn()
	if strings.Contains(b.do("GET", "/admin/orders", nil).Body.String(), "Secret") {
		t.Error("order of beta visible")
	}
	for _, c := range []struct{ m, path string }{{"GET", ""}, {"POST", "/status"}, {"POST", "/file"}} {
		if rec := b.do(c.m, "/admin/orders/"+string(other.ID)+c.path, url.Values{"csrf": {csrf}, "from": {"paid"}, "to": {"cancelled"}}); rec.Code != http.StatusNotFound {
			t.Errorf("%s %s: %d", c.m, c.path, rec.Code)
		}
	}
	if o, _ := f.gallery.Orders.FindByID(ctx, "p-beta", other.ID); o.Status != domain.OrderPaid {
		t.Error("order of beta changed")
	}
	// Ordered photo: deletion refused, clear message.
	rec := b.do("POST", "/admin/photos/"+string(first.PhotoID)+"/delete", url.Values{"csrf": {csrf}})
	if rec.Code == http.StatusSeeOther {
		t.Error("ordered photo deleted")
	}
}
