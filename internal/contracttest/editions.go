package contracttest

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/almageste/graphorama/internal/app"
	"github.com/almageste/graphorama/internal/domain"
)

// Editions checks the contract of app.EditionRepository (F-70, F-73). newRepos returns empty
// repositories that share their data.
func Editions(t *testing.T, newRepos func(t *testing.T) (GalleryRepos, app.OrderRepository, app.EditionRepository)) {
	ctx := context.Background()
	at := time.Date(2026, 12, 28, 9, 0, 0, 0, time.UTC)
	const (
		a = domain.PortfolioID("10000000-0000-4000-8000-0000000000f1")
		b = domain.PortfolioID("10000000-0000-4000-8000-0000000000f2")
	)
	photo := func(n int) domain.PhotoID {
		return domain.PhotoID(fmt.Sprintf("20000000-0000-4000-8000-0000000002%02d", n))
	}
	product := func(n int) domain.ProductID {
		return domain.ProductID(fmt.Sprintf("50000000-0000-4000-8000-0000000002%02d", n))
	}
	copyID := func(n int) domain.CopyID { return domain.CopyID(fmt.Sprintf("80000000-0000-4000-8000-%012d", n)) }
	orderID := func(n int) domain.OrderID { return domain.OrderID(fmt.Sprintf("60000000-0000-4000-8000-%012d", n)) }
	g, orders, repo := newRepos(t)
	// Photos and products 1 to 3 belong to a, 9 to b.
	for i, pid := range []domain.PortfolioID{a, b} {
		p, _ := domain.NewPortfolio(pid, []string{"ed-a", "ed-b"}[i], "P", nil, at)
		if err := g.Portfolios.Create(ctx, p); err != nil {
			t.Fatal(err)
		}
		for _, n := range [][]int{{1, 2, 3}, {9}}[i] {
			if err := g.Photos.Save(ctx, domain.Photo{ID: photo(n), PortfolioID: pid, SourceHash: fmt.Sprint("h", n), Slug: fmt.Sprint("lac-", n), Title: "Lac",
				Width: 10, Height: 10, WebKeyPrefix: fmt.Sprintf("%s/%d", pid, n), PrintKey: fmt.Sprintf("%s/%d.jpg", pid, n),
				Status: domain.PhotoPublished, CreatedAt: at, UpdatedAt: at}); err != nil {
				t.Fatal(err)
			}
			if err := g.Products.Save(ctx, domain.Product{ID: product(n), PortfolioID: pid, Kind: domain.ProductPrint, Label: fmt.Sprint("Size ", n),
				Provider: "manual", PriceCents: 6500, Currency: "EUR", Active: true}); err != nil {
				t.Fatal(err)
			}
		}
	}
	for n := range 30 {
		if _, err := orders.Create(ctx, domain.Order{ID: orderID(n), PortfolioID: a, AmountCents: 6500, Currency: "EUR", Status: domain.OrderPaid,
			Items:           []domain.OrderItem{{PhotoID: photo(1), ProductID: product(1), Quantity: 1, UnitAmountCents: 6500}},
			PaymentProvider: "stripe", PaymentRef: fmt.Sprint("cs_", n), CreatedAt: at}); err != nil {
			t.Fatal(err)
		}
	}
	edition := func(n int, pid domain.PortfolioID, ph domain.PhotoID, pr domain.ProductID, size int) domain.Edition {
		return domain.Edition{ID: domain.EditionID(fmt.Sprintf("70000000-0000-4000-8000-%012d", n)), PortfolioID: pid, PhotoID: ph, ProductID: pr,
			Size: size, Signed: true, CreatedAt: at.Add(time.Duration(n) * time.Minute)}
	}

	small, large := edition(1, a, photo(1), product(1), 20), edition(2, a, photo(1), product(2), 2)
	for _, e := range []domain.Edition{small, large} {
		if err := repo.Create(ctx, e); err != nil {
			t.Fatal(err)
		}
	}
	for name, c := range map[string]struct {
		e    domain.Edition
		want error
	}{
		"same photo and size":        {edition(3, a, photo(1), product(1), 5), app.ErrDuplicateEdition},
		"photo of another portfolio": {edition(3, a, photo(9), product(1), 5), app.ErrPhotoNotFound},
		"size of another portfolio":  {edition(3, a, photo(2), product(9), 5), app.ErrProductNotFound},
		"invalid photo":              {edition(3, a, "x", product(1), 5), app.ErrPhotoNotFound},
	} {
		if err := repo.Create(ctx, c.e); !errors.Is(err, c.want) {
			t.Errorf("%s: %v, want %v", name, err, c.want)
		}
	}
	list, err := repo.ListByPhoto(ctx, a, photo(1))
	if err != nil || len(list) != 2 || list[0].Edition != small || list[1].Edition != large {
		t.Fatalf("editions of the photo: %+v, %v", list, err)
	}
	if list, err := repo.ListByPhoto(ctx, b, photo(1)); err != nil || len(list) != 0 {
		t.Errorf("editions seen from another portfolio (F-51): %+v, %v", list, err)
	}

	// 30 simultaneous buyers for 20 prints: 20 different numbers, 10 refusals.
	var wg sync.WaitGroup
	errs := make([]error, 30)
	for n := range errs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, errs[n] = repo.Change(ctx, a, small.ID, func(r *domain.EditionRegister) error {
				_, err := r.Sell(copyID(n), orderID(n), "", false, at)
				return err
			})
		}()
	}
	wg.Wait()
	refused := 0
	for _, err := range errs {
		if errors.Is(err, domain.ErrEditionSoldOut) {
			refused++
		} else if err != nil {
			t.Error(err)
		}
	}
	sold, err := repo.Find(ctx, a, small.ID)
	if err != nil {
		t.Fatal(err)
	}
	var numbers []int
	for _, c := range sold.Copies {
		numbers = append(numbers, c.Number)
	}
	if refused != 10 || len(numbers) != 20 || !slices.IsSorted(numbers) || len(slices.Compact(numbers)) != 20 || sold.Left(false) != 0 {
		t.Errorf("simultaneous sales: %d refused, numbers %v", refused, numbers)
	}

	// Every field is read back, and a failed change leaves no trace.
	first := sold.Copies[0]
	signed := at.Add(time.Hour)
	got, err := repo.Change(ctx, a, small.ID, func(r *domain.EditionRegister) error {
		if err := r.Sign(first.ID, &signed); err != nil {
			return err
		}
		if _, err := r.Replace(first.ID, copyID(100), at.Add(2*time.Hour)); err != nil {
			return err
		}
		if _, err := r.RecordProof(copyID(101), "Camille", "kept", at); err != nil {
			return err
		}
		// The edition is sold out: only its test sales are still open.
		r.Reservations = append(r.Reservations, domain.EditionReservation{ID: "90000000-0000-4000-8000-000000000001", Buyer: "b", Test: true, ExpiresAt: at.Add(time.Hour)})
		r.Signed = false
		r.Close(at.Add(3 * time.Hour))
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	read, err := repo.Find(ctx, a, small.ID)
	if err != nil || !sameRegister(read, got) {
		t.Errorf("read back:\n%+v\nwant\n%+v (%v)", read, got, err)
	}
	if c := read.Copies; len(c) != 22 || c[0].Status != domain.CopyReplaced || c[0].SignedAt == nil || !c[0].SignedAt.Equal(signed) || c[0].EndedAt == nil ||
		c[1].ID != copyID(100) || c[1].Number != 1 || c[1].OrderID != first.OrderID || !c[21].Proof || c[21].Holder != "Camille" || c[21].Note != "kept" ||
		read.Signed || read.ClosedAt == nil {
		t.Errorf("register after the changes: %+v", read)
	}
	stop := errors.New("stop")
	if _, err := repo.Change(ctx, a, small.ID, func(r *domain.EditionRegister) error { r.Copies[0].Note, r.Size = "lost", 1; return stop }); !errors.Is(err, stop) {
		t.Errorf("error of the change: %v", err)
	}
	if again, _ := repo.Find(ctx, a, small.ID); !sameRegister(again, read) {
		t.Errorf("a failed change left a trace: %+v", again)
	}

	for name, err := range map[string]error{
		"find": func() error { _, err := repo.Find(ctx, b, small.ID); return err }(),
		"change": func() error {
			_, err := repo.Change(ctx, b, small.ID, func(*domain.EditionRegister) error { return nil })
			return err
		}(),
		"delete":         repo.Delete(ctx, b, small.ID),
		"invalid":        repo.Delete(ctx, a, "x"),
		"already absent": repo.Delete(ctx, a, edition(8, a, "", "", 1).ID),
	} {
		if !errors.Is(err, app.ErrEditionNotFound) {
			t.Errorf("%s, edition missing or of another portfolio (F-51): %v", name, err)
		}
	}
	if err := repo.Delete(ctx, a, small.ID); !errors.Is(err, app.ErrEditionInUse) {
		t.Errorf("deletion of an edition with copies: %v", err)
	}
	// 8 simultaneous payment pages for the 2 prints of the large size: 2 reservations. Their payments
	// get numbers 1 and 2; one that comes too late is recorded without a number (F-72).
	reservation := func(n int) domain.ReservationID {
		return domain.ReservationID(fmt.Sprintf("90000000-0000-4000-8000-%012d", n+10))
	}
	errs = make([]error, 8)
	for n := range errs {
		wg.Go(func() {
			_, errs[n] = repo.Change(ctx, a, large.ID, func(r *domain.EditionRegister) error {
				return r.Reserve(domain.EditionReservation{ID: reservation(n), Buyer: fmt.Sprint("buyer", n), ExpiresAt: at.Add(40 * time.Minute)}, at)
			})
		})
	}
	wg.Wait()
	held := []domain.ReservationID{""} // the first order has no reservation
	for n, err := range errs {
		if err == nil {
			held = append(held, reservation(n))
		} else if !errors.Is(err, domain.ErrEditionReserved) {
			t.Error(err)
		}
	}
	if len(held) != 3 {
		t.Fatalf("%d reservations for 2 prints", len(held)-1)
	}
	// The author at the time of the sale stays with the print (F-74).
	const author = domain.ArtistID("70000000-0000-4000-8000-0000000000f1")
	if err := g.Artists.Save(ctx, domain.Artist{ID: author, PortfolioID: a, Name: "Alex", Default: true}); err != nil {
		t.Fatal(err)
	}
	for i, res := range held {
		o, err := orders.Create(ctx, domain.Order{ID: orderID(200 + i), PortfolioID: a, AmountCents: 6500, Currency: "EUR", Status: domain.OrderPaid, Reservation: res,
			Items: []domain.OrderItem{{PhotoID: photo(1), ProductID: product(2), Quantity: 1, UnitAmountCents: 6500,
				Edition: &domain.OrderEdition{ID: large.ID, CopyID: copyID(200 + i), Size: 2, ArtistID: author}}},
			PaymentProvider: "stripe", PaymentRef: fmt.Sprint("cs_large", i), CreatedAt: at})
		if err != nil {
			t.Fatal(err)
		}
		if e := o.Items[0].Edition; e == nil || e.Number != i || e.Size != 2 {
			t.Errorf("sale %d: %+v", i, e)
		}
		if read, err := orders.FindByID(ctx, a, o.ID); err != nil || read.Items[0].Edition == nil || read.Items[0].Edition.Number != i || read.Items[0].Edition.Size != 2 ||
			read.Items[0].Edition.ArtistID != author {
			t.Errorf("sale %d read back: %+v, %v", i, read.Items, err)
		}
	}
	if r, err := repo.Find(ctx, a, large.ID); err != nil || len(r.Copies) != 2 || len(r.Reservations) != 0 || r.Copies[0].OrderID != orderID(201) {
		t.Errorf("register after the sales: %+v, %v", r, err)
	}
	if err := g.Artists.Delete(ctx, a, author); !errors.Is(err, app.ErrArtistHasPhotos) {
		t.Errorf("deletion of the author of sold prints: %v", err)
	}
	if err := repo.Delete(ctx, a, large.ID); !errors.Is(err, app.ErrEditionInUse) {
		t.Errorf("deletion of a sold edition: %v", err)
	}
	unused := edition(6, a, photo(2), product(1), 2)
	if err := repo.Create(ctx, unused); err != nil {
		t.Fatal(err)
	}
	if err := repo.Delete(ctx, a, unused.ID); err != nil {
		t.Errorf("deletion of an edition without copies: %v", err)
	}

	// A register keeps its photo and its size, even without an order; an edition without copies
	// follows them.
	kept, empty := edition(4, a, photo(2), product(2), 5), edition(5, a, photo(3), product(3), 5)
	for _, e := range []domain.Edition{kept, empty} {
		if err := repo.Create(ctx, e); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := repo.Change(ctx, a, kept.ID, func(r *domain.EditionRegister) error {
		_, err := r.Record(copyID(102), 0, "Fair", "", at)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	for name, c := range map[string]struct {
		pid     domain.PortfolioID
		product domain.ProductID
		want    bool
	}{
		"numbered": {a, product(2), true}, "edition without copies": {a, product(3), false},
		"other portfolio (F-51)": {b, product(2), false}, "invalid": {a, "x", false},
	} {
		if got, err := repo.Numbered(ctx, c.pid, c.product, at); err != nil || got != c.want {
			t.Errorf("numbered, %s: %v, %v", name, got, err)
		}
		if got, err := repo.HasProduct(ctx, c.pid, c.product); err != nil || got != (c.pid == a && c.product != "x") {
			t.Errorf("edition in this size, %s: %v, %v", name, got, err)
		}
	}
	// A payment page already states the size: until it expires, a real one counts as a numbered print.
	for _, test := range []bool{true, false} {
		if _, err := repo.Change(ctx, a, empty.ID, func(r *domain.EditionRegister) error {
			return r.Reserve(domain.EditionReservation{ID: domain.ReservationID(copyID(110)), Test: test, ExpiresAt: at.Add(time.Hour)}, at)
		}); err != nil {
			t.Fatal(err)
		}
		for when, want := range map[time.Time]bool{at: !test, at.Add(2 * time.Hour): false} {
			if got, err := repo.Numbered(ctx, a, product(3), when); err != nil || got != want {
				t.Errorf("being paid for, test %v, at %s: %v, %v", test, when, got, err)
			}
		}
		if _, err := repo.Change(ctx, a, empty.ID, func(r *domain.EditionRegister) error {
			r.CancelReservation(domain.ReservationID(copyID(110)))
			return nil
		}); err != nil {
			t.Fatal(err)
		}
	}
	if err := g.Photos.Delete(ctx, a, photo(2)); !errors.Is(err, app.ErrPhotoHasOrders) {
		t.Errorf("deletion of a photo with a register: %v", err)
	}
	if err := g.Products.Delete(ctx, a, product(2)); !errors.Is(err, app.ErrProductHasOrders) {
		t.Errorf("deletion of a size with a register: %v", err)
	}
	if err := g.Photos.Delete(ctx, a, photo(3)); err != nil {
		t.Errorf("deletion of a photo whose edition is empty: %v", err)
	}
	if _, err := repo.Find(ctx, a, empty.ID); !errors.Is(err, app.ErrEditionNotFound) {
		t.Errorf("edition of a deleted photo: %v", err)
	}
}

// sameRegister compares two registers, dates included.
func sameRegister(a, b domain.EditionRegister) bool {
	return fmt.Sprintf("%+v", printable(a)) == fmt.Sprintf("%+v", printable(b))
}

func printable(r domain.EditionRegister) []string {
	date := func(t *time.Time) string {
		if t == nil {
			return "-"
		}
		return t.UTC().String()
	}
	out := []string{fmt.Sprint(r.ID, r.Size, r.Signed, r.CreatedAt.UTC(), date(r.ClosedAt))}
	for _, x := range r.Reservations {
		out = append(out, fmt.Sprint(x.ID, x.Buyer, x.Test, x.ExpiresAt.UTC()))
	}
	for _, c := range r.Copies {
		signed, ended := date(c.SignedAt), date(c.EndedAt)
		c.SignedAt, c.EndedAt = nil, nil
		out = append(out, fmt.Sprintf("%+v %s %s", c, signed, ended))
	}
	return out
}
