package app_test

import (
	"context"
	"strings"
	"testing"

	"github.com/almageste/graphorama/internal/app"
	"github.com/almageste/graphorama/internal/domain"
)

// withBook replaces the order by one of a book, with a print if asked.
func (f *printFixture) withBook(t *testing.T, id domain.OrderID, withPrint, test bool) {
	t.Helper()
	ctx := context.Background()
	f.print.Books = f.mem.Books
	b, err := domain.NewBook(domain.Book{ID: "b1", PortfolioID: f.pid, Slug: "north", Title: "North",
		File:    domain.BookFile{Key: "print/north.pdf", Name: "north.pdf", Bytes: 1000, Pages: 33},
		Product: domain.Product{ID: "north", Label: "Softcover", PriceCents: 4500, Provider: "gelato", ProviderRef: "book_200x200", Active: true}})
	if err != nil {
		t.Fatal(err)
	}
	if err := f.mem.Books.Save(ctx, b); err != nil {
		t.Fatal(err)
	}
	o := f.order
	o.ID, o.PaymentRef, o.Test = id, "pay-"+string(id), test
	book := domain.OrderItem{ProductID: "north", Quantity: 1, UnitAmountCents: 4500, PhotoTitle: "North", ProductLabel: "Softcover"}
	if withPrint {
		o.Items = append(append([]domain.OrderItem(nil), o.Items...), book)
	} else {
		o.Items = []domain.OrderItem{book}
	}
	o.AmountCents = 0
	for _, it := range o.Items {
		o.AmountCents += it.UnitAmountCents * it.Quantity
	}
	if f.order, err = f.mem.Orders.Create(ctx, o); err != nil {
		t.Fatal(err)
	}
}

func (f printFixture) sendBook(t *testing.T) (*app.PrintRecord, bool, error) {
	t.Helper()
	return f.print.Execute(context.Background(), f.pid, f.order.ID, base)
}

// A book follows the setting of the account, like a print (F-44).
func TestPrintBook(t *testing.T) {
	f := newPrintFixture(t)
	f.connect(t, false)
	f.withBook(t, "book", true, false)
	r, failed, err := f.sendBook(t)
	if err != nil || failed || r.State != domain.PrintReceived || r.Problem != "" {
		t.Fatalf("sent: %+v, %v, %v", r, failed, err)
	}
	items := f.lab.Requests()[0].Items
	if len(items) != 2 || items[0].Pages != 0 || items[1].Pages != 33 || items[1].Product != "book_200x200" || !strings.Contains(items[1].FileURL, "north.pdf") {
		t.Errorf("items: %+v", items)
	}
	if got := f.status(t); got != domain.OrderSentToLab {
		t.Errorf("order: %s", got)
	}

	f.withBook(t, "test", false, true)
	if r, _, err := f.sendBook(t); err != nil || r.State != domain.PrintDraft {
		t.Errorf("test payment: %+v, %v", r, err)
	}
}
