package contracttest

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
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
		return domain.Order{ID: domain.OrderID(fmt.Sprintf("60000000-0000-4000-8000-%012d", n)), PortfolioID: pid,
			Items:       []domain.OrderItem{{PhotoID: ph, ProductID: pr, Quantity: 1, UnitAmountCents: 6500, PhotoTitle: "Lac", ProductLabel: "A3"}},
			AmountCents: 7090, ShippingCents: 590, Currency: "EUR", Status: domain.OrderPaid, PaymentProvider: "stripe", PaymentRef: ref,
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
	if o, err := repo.Create(ctx, order(b, bPh, bPr, "cs_1", at)); err != nil || o.Number != 2 {
		t.Errorf("reference already used in another portfolio (F-47): %+v, %v", o, err)
	}
	if _, err := repo.Create(ctx, order(a, bPh, a3, "cs_4", at)); err == nil {
		t.Error("order for a photo of another portfolio accepted")
	}
	list, err := repo.List(ctx, a)
	if err != nil || len(list) != 2 || list[0].Number != 2 || list[1].Shipping.City != "Rennes" || list[1].CustomerEmail != "camille@example.com" ||
		!list[1].CreatedAt.Equal(at) || list[1].PaymentRef != "cs_1" || list[1].AmountCents != 7090 || list[1].ShippingCents != 590 {
		t.Errorf("list: %+v, %v", list, err)
	}
	if _, err := repo.FindByID(ctx, b, first.ID); !errors.Is(err, app.ErrOrderNotFound) {
		t.Errorf("order seen from another portfolio: %v", err)
	}
	if got, err := repo.FindByPayment(ctx, a, "stripe", "cs_2"); err != nil || got.ID != second.ID {
		t.Errorf("order of a payment: %+v, %v", got, err)
	}
	for name, find := range map[string]func() (domain.Order, error){
		"other portfolio":   func() (domain.Order, error) { return repo.FindByPayment(ctx, b, "stripe", "cs_2") },
		"other provider":    func() (domain.Order, error) { return repo.FindByPayment(ctx, a, "helloasso", "cs_2") },
		"unknown reference": func() (domain.Order, error) { return repo.FindByPayment(ctx, a, "stripe", "cs_9") },
	} {
		if _, err := find(); !errors.Is(err, app.ErrOrderNotFound) {
			t.Errorf("payment, %s: %v", name, err)
		}
	}
	if _, err := repo.FindByID(ctx, a, "not-a-uuid"); !errors.Is(err, app.ErrOrderNotFound) {
		t.Errorf("invalid identifier: %v", err)
	}
	if first.AdminNotifiedAt != nil || first.CustomerNotifiedAt != nil {
		t.Errorf("emails marked as sent on creation: %+v", first)
	}
	// Claiming the send: only one of the simultaneous requests gets it.
	stale := 5 * time.Minute
	var wg sync.WaitGroup
	var won atomic.Int32
	for range 20 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if ok, err := repo.ClaimNotification(ctx, a, first.ID, domain.RecipientCustomer, at, at.Add(-stale)); err != nil {
				t.Error(err)
			} else if ok {
				won.Add(1)
			}
		}()
	}
	wg.Wait()
	if won.Load() != 1 {
		t.Errorf("simultaneous claims obtained: %d, want 1", won.Load())
	}
	if ok, _ := repo.ClaimNotification(ctx, a, first.ID, domain.RecipientCustomer, at.Add(time.Minute), at.Add(time.Minute-stale)); ok {
		t.Error("claim obtained while a send is in progress")
	}
	if ok, _ := repo.ClaimNotification(ctx, a, first.ID, domain.RecipientCustomer, at.Add(10*time.Minute), at.Add(10*time.Minute-stale)); !ok {
		t.Error("expired claim (interrupted send) not taken over")
	}
	if err := repo.ReleaseNotification(ctx, a, first.ID, domain.RecipientCustomer); err != nil {
		t.Fatal(err)
	}
	if ok, _ := repo.ClaimNotification(ctx, a, first.ID, domain.RecipientCustomer, at.Add(11*time.Minute), at.Add(11*time.Minute-stale)); !ok {
		t.Error("released claim not taken over")
	}
	if ok, err := repo.ClaimNotification(ctx, b, first.ID, domain.RecipientAdmin, at, at); ok || !errors.Is(err, app.ErrOrderNotFound) {
		t.Errorf("claim from another portfolio: %v, %v", ok, err)
	}
	if err := repo.ReleaseNotification(ctx, b, first.ID, domain.RecipientAdmin); !errors.Is(err, app.ErrOrderNotFound) {
		t.Errorf("release from another portfolio: %v", err)
	}
	if err := repo.MarkNotified(ctx, a, first.ID, domain.RecipientCustomer, at.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	if err := repo.MarkNotified(ctx, a, first.ID, domain.RecipientAdmin, at.Add(2*time.Minute)); err != nil {
		t.Fatal(err)
	}
	if got, _ := repo.FindByID(ctx, a, first.ID); got.CustomerNotifiedAt == nil || !got.CustomerNotifiedAt.Equal(at.Add(time.Minute)) ||
		got.AdminNotifiedAt == nil || !got.AdminNotifiedAt.Equal(at.Add(2*time.Minute)) {
		t.Errorf("emails recorded: %+v", got)
	}
	if err := repo.MarkNotified(ctx, b, first.ID, domain.RecipientAdmin, at); !errors.Is(err, app.ErrOrderNotFound) {
		t.Errorf("email recorded from another portfolio: %v", err)
	}
	if ok, _ := repo.ClaimNotification(ctx, a, first.ID, domain.RecipientAdmin, at.Add(time.Hour), at.Add(time.Hour)); ok {
		t.Error("claim of an email already sent")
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

	// Order with several items (cart): read back in order, with the purchase data.
	multi := order(a, photo, a3, "cs_multi", at.Add(3*time.Hour))
	multi.Items = append(multi.Items, domain.OrderItem{PhotoID: photo, ProductID: a3, Quantity: 3, UnitAmountCents: 4000, PhotoTitle: "Lac (A4)", ProductLabel: "A4"})
	multi.AmountCents = 6500 + 12000
	if _, err := repo.Create(ctx, multi); err != nil {
		t.Fatal(err)
	}
	for name, find := range map[string]func() (domain.Order, error){
		"id":      func() (domain.Order, error) { return repo.FindByID(ctx, a, multi.ID) },
		"payment": func() (domain.Order, error) { return repo.FindByPayment(ctx, a, "stripe", "cs_multi") },
		"list": func() (domain.Order, error) {
			list, err := repo.List(ctx, a)
			if err != nil || len(list) == 0 {
				return domain.Order{}, err
			}
			return list[0], nil
		},
	} {
		got, err := find()
		if err != nil || len(got.Items) != 2 || got.Items[0] != multi.Items[0] || got.Items[1] != multi.Items[1] || got.Pieces() != 4 {
			t.Errorf("order with two items (%s): %+v, %v", name, got.Items, err)
		}
	}
	empty := order(a, photo, a3, "cs_vide", at)
	empty.Items = nil
	if _, err := repo.Create(ctx, empty); !errors.Is(err, domain.ErrEmptyOrder) {
		t.Errorf("order without items: %v", err)
	}

	// Open payment: the photo and the product stay until it expires (real clock, the database's).
	now := time.Now()
	fresh := func(n int) (domain.PhotoID, domain.ProductID) {
		ph := domain.PhotoID(fmt.Sprintf("20000000-0000-4000-8000-0000000001%02d", n))
		pr := domain.ProductID(fmt.Sprintf("50000000-0000-4000-8000-0000000001%02d", n))
		if err := g.Photos.Save(ctx, domain.Photo{ID: ph, PortfolioID: b, SourceHash: fmt.Sprintf("h%d", n), Slug: fmt.Sprintf("mer-%d", n),
			Title: "Mer", Width: 10, Height: 10, WebKeyPrefix: fmt.Sprintf("%s/m%d", b, n), PrintKey: fmt.Sprintf("%s/m%d.jpg", b, n),
			Status: domain.PhotoPublished, CreatedAt: at, UpdatedAt: at}); err != nil {
			t.Fatal(err)
		}
		if err := g.Products.Save(ctx, domain.Product{ID: pr, PortfolioID: b, Kind: domain.ProductPrint, Label: fmt.Sprintf("A%d", n),
			Provider: "manual", PriceCents: 3500, Currency: "EUR", Active: true}); err != nil {
			t.Fatal(err)
		}
		return ph, pr
	}
	heldPh, heldPr := fresh(1)
	if err := repo.HoldForCheckout(ctx, a, heldPh, heldPr, now.Add(time.Hour)); !errors.Is(err, app.ErrPhotoNotFound) {
		t.Errorf("hold on a photo of another portfolio: %v", err)
	}
	if err := repo.HoldForCheckout(ctx, b, heldPh, heldPr, now.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if err := repo.HoldForCheckout(ctx, b, heldPh, heldPr, now.Add(time.Minute)); err != nil {
		t.Fatal(err) // second open payment on the same photo: the longest hold wins
	}
	if err := g.Photos.Delete(ctx, b, heldPh); !errors.Is(err, app.ErrCheckoutOpen) {
		t.Errorf("deletion of a photo being paid for: %v", err)
	}
	if err := g.Products.Delete(ctx, b, heldPr); !errors.Is(err, app.ErrCheckoutOpen) {
		t.Errorf("deletion of a product being paid for: %v", err)
	}
	oldPh, oldPr := fresh(2)
	if err := repo.HoldForCheckout(ctx, b, oldPh, oldPr, now.Add(-time.Minute)); err != nil {
		t.Fatal(err)
	}
	if err := g.Photos.Delete(ctx, b, oldPh); err != nil {
		t.Errorf("deletion after the payment expired: %v", err)
	}
	if err := g.Products.Delete(ctx, b, oldPr); err != nil {
		t.Errorf("deletion of the product after the payment expired: %v", err)
	}
}
