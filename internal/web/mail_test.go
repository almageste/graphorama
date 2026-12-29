package web

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/almageste/graphorama/internal/app"
	"github.com/almageste/graphorama/internal/app/memory"
	"github.com/almageste/graphorama/internal/domain"
	"github.com/almageste/graphorama/themes"
)

func TestOrderMailTemplates(t *testing.T) {
	m, err := NewMailTemplates(themes.Default())
	if err != nil {
		t.Fatal(err)
	}
	created := time.Date(2026, 12, 21, 9, 30, 0, 0, time.UTC)
	data := app.OrderMail{
		Portfolio: domain.Portfolio{Name: "Alex · Photographies", Settings: domain.PortfolioSettings{NotifyEmail: "orders@alex.example"}},
		Order: domain.Order{ID: "o1", Number: 7, AmountCents: 13100, Currency: "EUR", CreatedAt: created,
			CustomerName: "Camille\nRivière", CustomerEmail: "camille@example.com",
			Shipping: domain.Address{Name: "Camille Rivière", Line1: "12 rue des Lilas", Line2: "Link: https://pirate.example\r\nPassword", PostalCode: "35000", City: "Rennes", Country: "FR"}},
		Items: []app.OrderMailItem{{OrderItemView: app.OrderItemView{
			OrderItem: domain.OrderItem{Quantity: 2, UnitAmountCents: 6550, PhotoTitle: "Lac d'hiver", ProductLabel: "Tirage 30 × 40 cm"},
			Product:   domain.Product{Label: "New label", ProviderRef: "FA-3040"}},
			PhotoURL: "https://photos.example.com/photos/lac"}},
		OrderURL: "https://photos.example.com/admin/orders/o1",
	}
	data.TrackingURL = "https://photos.example.com/orders/token"
	subject, text, err := m.OrderMail(domain.RecipientAdmin, data)
	if strings.Contains(text, data.TrackingURL) {
		t.Error("tracking link in the email to the photographer")
	}
	if err != nil {
		t.Fatal(err)
	}
	if subject != "Nouvelle commande 2026-0007 : « Lac d'hiver », Tirage 30 × 40 cm" {
		t.Errorf("subject: %q", subject)
	}
	for _, want := range []string{"Commande  2026-0007, le 21 décembre 2026", "Format    Tirage 30 × 40 cm (référence labo : FA-3040)",
		"Quantité  2 exemplaires à 65,50 €", "Payé      131 €", "  12 rue des Lilas\n", "  35000 Rennes\n", "  Camille Rivière <camille@example.com>\n", "saisis par l'acheteur",
		"https://photos.example.com/admin/orders/o1\n", "valables 15 minutes",
		// A value entered by the buyer stays on one line.
		"  Link: https://pirate.example Password\n"} {
		if !strings.Contains(text, want) {
			t.Errorf("email to the photographer, missing %q:\n%s", want, text)
		}
	}
	subject, text, err = m.OrderMail(domain.RecipientCustomer, data)
	if !strings.Contains(text, data.TrackingURL) || strings.Contains(text, "/admin/") {
		t.Errorf("links of the buyer:\n%s", text)
	}
	if err != nil || subject != "Votre commande 2026-0007 : « Lac d'hiver »" {
		t.Fatalf("%q, %v", subject, err)
	}
	for _, want := range []string{"Bonjour Camille Rivière,", "Total     131 €", "https://photos.example.com/photos/lac", "Répondez simplement"} {
		if !strings.Contains(text, want) {
			t.Errorf("email to the buyer, missing %q:\n%s", want, text)
		}
	}
	for _, bad := range []string{"référence labo", "/admin/", "reçu", "prévenu"} {
		if strings.Contains(text, bad) {
			t.Errorf("email to the buyer: %q must not be in it", bad)
		}
	}
	if strings.Contains(text, "Port ") {
		t.Error("shipping in the email of an order that paid none")
	}
	data.Order.ShippingCents = 590
	for _, to := range []domain.OrderRecipient{domain.RecipientAdmin, domain.RecipientCustomer} {
		if _, text, _ := m.OrderMail(to, data); !strings.Contains(text, "\nPort      5,90 €\n") {
			t.Errorf("shipping missing in the email to %s:\n%s", to, text)
		}
	}
	// Without a notification address, a reply would not reach the photographer (B2).
	data.Portfolio.Settings.NotifyEmail = ""
	if _, text, _ = m.OrderMail(domain.RecipientCustomer, data); strings.Contains(text, "Répondez") {
		t.Errorf("invitation to reply without a notification address:\n%s", text)
	}
}

func TestWebhookSendsOrderEmails(t *testing.T) {
	mailer := &memory.Mailer{}
	pay := &memory.PaymentProvider{}
	// The emails go out after the response to the provider (QA J4, M1): tasks set aside.
	var tasks []func()
	runTasks := func() {
		for _, task := range tasks {
			task()
		}
		tasks = nil
	}
	f := newFixtureWith(t, func(o *Options, g memory.Gallery) {
		o.Background = func(task func()) { tasks = append(tasks, task) }
		mt, err := NewMailTemplates(themes.Default())
		if err != nil {
			t.Fatal(err)
		}
		o.Checkout = &app.StartCheckout{Photos: g.Photos, Payments: memory.Payments{Provider: pay}}
		o.PaymentWebhook = &PaymentWebhook{Path: "/webhooks/test", SignatureHeader: "Test-Signature", Record: app.RecordPayment{
			Payments: memory.Payments{Provider: pay}, Orders: g.Orders, Photos: g.Photos, Products: g.Products, IDs: &memory.IDGenerator{}, Clock: memory.NewClock(time.Now())}}
		repo := o.Portfolios.Portfolios
		o.NotifyOrder = &app.NotifyOrder{Mailer: mailer, Templates: mt, Portfolios: repo, Users: memory.NewUserRepository(),
			Orders: g.Orders, Photos: g.Photos, Products: g.Products, Clock: memory.NewClock(time.Now())}
	}, func() domain.Portfolio {
		p := portfolio(t, "p1", "alex", "Photos d'Alex", "photos.alex.example")
		p.Settings.NotifyEmail = "alex@example.com"
		return p
	}())
	seedGallery(t, f)
	_ = f.gallery.Products.Save(context.Background(), domain.Product{ID: "pr2", PortfolioID: "p1", Kind: domain.ProductPrint, Label: "Tirage 30 × 40", PriceCents: 6550, Currency: "EUR", Active: true})
	_ = f.gallery.Photos.SetProducts(context.Background(), "p1", "b", []domain.ProductID{"pr2"})
	r := postForm(f.handler, "/checkout", url.Values{"photo": {"lac"}, "product": {"pr2"}}, nil)
	if r.Code != http.StatusSeeOther {
		t.Fatalf("checkout: %d", r.Code)
	}
	payload, sig := pay.Notify("paid", "pay_1", "Camille", "camille@example.com", domain.Address{Line1: "1 rue", City: "Rennes"})
	for range 2 {
		if w := deliver(f.handler, payload, sig); w.Code != http.StatusOK {
			t.Fatalf("webhook: %d", w.Code)
		}
	}
	if len(mailer.Sent()) != 0 || len(tasks) != 2 {
		t.Fatalf("emails sent before the response: %d, %d tasks", len(mailer.Sent()), len(tasks))
	}
	runTasks()
	sent := mailer.Sent()
	if len(sent) != 2 || sent[0].To[0] != "alex@example.com" || sent[1].To[0] != "camille@example.com" {
		t.Fatalf("emails: %+v", sent)
	}
	if !strings.Contains(sent[0].Text, "https://photos.alex.example/admin/orders/") {
		t.Errorf("admin link: %s", sent[0].Text)
	}
	// Email server down: the order is recorded (200) and the send remains to be done.
	mailer.Down = true
	if r := postForm(f.handler, "/checkout", url.Values{"photo": {"lac"}, "product": {"pr2"}}, nil); r.Code != http.StatusSeeOther {
		t.Fatalf("2nd order: %d", r.Code)
	}
	payload, sig = pay.Notify("paid", "pay_2", "Camille", "camille@example.com", domain.Address{})
	if w := deliver(f.handler, payload, sig); w.Code != http.StatusOK {
		t.Fatalf("webhook during the outage: %d", w.Code)
	}
	runTasks()
	o, err := f.gallery.Orders.FindByPayment(context.Background(), "p1", "memory", "pay_2")
	if err != nil || o.AdminNotifiedAt != nil {
		t.Fatalf("order during the outage: %+v, %v", o, err)
	}
	// The notification sent again by the provider catches up with the send.
	mailer.Down = false
	deliver(f.handler, payload, sig)
	runTasks()
	if o, _ := f.gallery.Orders.FindByPayment(context.Background(), "p1", "memory", "pay_2"); o.AdminNotifiedAt == nil || o.CustomerNotifiedAt == nil || len(mailer.Sent()) != 4 {
		t.Errorf("catch-up: %+v, %d emails", o, len(mailer.Sent()))
	}
}
