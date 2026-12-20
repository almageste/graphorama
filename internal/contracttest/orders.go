package contracttest

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/almageste/graphorama/internal/app"
	"github.com/almageste/graphorama/internal/domain"
)

// Orders checks the contract of app.OrderRepository (F-35, S-06). newRepos returns empty
// repositories that share their data.
func Orders(t *testing.T, newRepos func(t *testing.T) (GalleryRepos, app.OrderRepository)) {
	ctx := context.Background()
	at := time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC)
	const (
		a     = domain.PortfolioID("10000000-0000-4000-8000-0000000000e1")
		b     = domain.PortfolioID("10000000-0000-4000-8000-0000000000e2")
		photo = domain.PhotoID("20000000-0000-4000-8000-0000000000e1")
		bPh   = domain.PhotoID("20000000-0000-4000-8000-0000000000e2")
		a3    = domain.ProductID("50000000-0000-4000-8000-0000000000e1")
		bPr   = domain.ProductID("50000000-0000-4000-8000-0000000000e2")
	)
	g, repo := newRepos(t)
	for i, pid := range []domain.PortfolioID{a, b} {
		p, _ := domain.NewPortfolio(pid, []string{"ord-a", "ord-b"}[i], "P", nil, at)
		if err := g.Portfolios.Create(ctx, p); err != nil {
			t.Fatal(err)
		}
		ph := []domain.PhotoID{photo, bPh}[i]
		if err := g.Photos.Save(ctx, domain.Photo{ID: ph, PortfolioID: pid, SourceHash: "h", Slug: "lac", Title: "Lac", Width: 10, Height: 10,
			WebKeyPrefix: string(pid) + "/1", PrintKey: string(pid) + "/p.jpg", Status: domain.PhotoPublished, CreatedAt: at, UpdatedAt: at}); err != nil {
			t.Fatal(err)
		}
		if err := g.Products.Save(ctx, domain.Product{ID: []domain.ProductID{a3, bPr}[i], PortfolioID: pid, Kind: domain.ProductPrint, Label: "A3",
			Provider: "manual", PriceCents: 6500, Currency: "EUR", Active: true}); err != nil {
			t.Fatal(err)
		}
	}
	n := 0
	order := func(pid domain.PortfolioID, ph domain.PhotoID, pr domain.ProductID, ref string, created time.Time) domain.Order {
		n++
		return domain.Order{ID: domain.OrderID(fmt.Sprintf("60000000-0000-4000-8000-%012d", n)), PortfolioID: pid, PhotoID: ph, ProductID: pr,
			Quantity: 1, AmountCents: 6500, Currency: "EUR", Status: domain.OrderPaid, PaymentProvider: "stripe", PaymentRef: ref,
			CustomerName: "Camille R.", CustomerEmail: "camille@example.com", CreatedAt: created,
			Shipping: domain.Address{Name: "Camille R.", Line1: "12 rue des Lilas", PostalCode: "35000", City: "Rennes", Country: "FR"}}
	}
	first, err := repo.Create(ctx, order(a, photo, a3, "cs_1", at))
	if err != nil || first.Number != 1 {
		t.Fatalf("first order: %+v, %v", first, err)
	}
	second, err := repo.Create(ctx, order(a, photo, a3, "cs_2", at.Add(time.Hour)))
	if err != nil || second.Number != 2 {
		t.Fatalf("second order: %+v, %v", second, err)
	}
	other, err := repo.Create(ctx, order(b, bPh, bPr, "cs_3", at))
	if err != nil || other.Number != 1 {
		t.Errorf("numbering specific to the portfolio: %+v, %v", other, err)
	}
	if _, err := repo.Create(ctx, order(a, photo, a3, "cs_1", at)); !errors.Is(err, app.ErrDuplicateOrder) {
		t.Errorf("same payment twice (S-06): %v", err)
	}
	if _, err := repo.Create(ctx, order(a, bPh, a3, "cs_4", at)); err == nil {
		t.Error("order for a photo of another portfolio accepted")
	}
	list, err := repo.List(ctx, a)
	if err != nil || len(list) != 2 || list[0].Number != 2 || list[1].Shipping.City != "Rennes" || list[1].CustomerEmail != "camille@example.com" ||
		!list[1].CreatedAt.Equal(at) || list[1].PaymentRef != "cs_1" {
		t.Errorf("list: %+v, %v", list, err)
	}
	if _, err := repo.FindByID(ctx, b, first.ID); !errors.Is(err, app.ErrOrderNotFound) {
		t.Errorf("order seen from another portfolio: %v", err)
	}
	if _, err := repo.FindByID(ctx, a, "not-a-uuid"); !errors.Is(err, app.ErrOrderNotFound) {
		t.Errorf("invalid identifier: %v", err)
	}
	moved, _ := first.MoveTo(domain.OrderSentToLab, at.Add(2*time.Hour))
	if err := repo.UpdateStatus(ctx, moved, domain.OrderPaid); err != nil {
		t.Fatal(err)
	}
	got, _ := repo.FindByID(ctx, a, first.ID)
	if got.Status != domain.OrderSentToLab || got.SentToLabAt == nil || !got.SentToLabAt.Equal(at.Add(2*time.Hour)) {
		t.Errorf("after sending to the lab: %+v", got)
	}
	// A second tab starting from the “paid” status is refused.
	cancelled, _ := first.MoveTo(domain.OrderCancelled, at)
	if err := repo.UpdateStatus(ctx, cancelled, domain.OrderPaid); !errors.Is(err, app.ErrOrderChanged) {
		t.Errorf("concurrent update: %v", err)
	}
	stolen := moved
	stolen.PortfolioID = b
	if err := repo.UpdateStatus(ctx, stolen, domain.OrderSentToLab); !errors.Is(err, app.ErrOrderNotFound) {
		t.Errorf("update from another portfolio: %v", err)
	}
	// The ordered photo and product stay (history).
	if err := g.Products.Delete(ctx, a, a3); !errors.Is(err, app.ErrProductHasOrders) {
		t.Errorf("deletion of an ordered product: %v", err)
	}
	if err := g.Photos.Delete(ctx, a, photo); !errors.Is(err, app.ErrPhotoHasOrders) {
		t.Errorf("deletion of an ordered photo: %v", err)
	}
}
