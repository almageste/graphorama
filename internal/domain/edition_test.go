package domain

import (
	"errors"
	"strings"
	"testing"
	"time"
)

var editionDay = time.Date(2026, 12, 28, 9, 0, 0, 0, time.UTC)

func register(t *testing.T, size int) *EditionRegister {
	t.Helper()
	e, err := NewEdition(Edition{ID: "e", Size: size, CreatedAt: editionDay})
	if err != nil {
		t.Fatal(err)
	}
	return &EditionRegister{Edition: e}
}

func sell(t *testing.T, r *EditionRegister, order string, test bool) EditionCopy {
	t.Helper()
	c, err := r.Sell(CopyID("c-"+order), OrderID(order), "", test, editionDay)
	if err != nil {
		t.Fatalf("sale %s: %v", order, err)
	}
	return c
}

func TestNewEditionSize(t *testing.T) {
	for size, ok := range map[int]bool{-1: false, 0: false, 1: true, 30: true, MaxEditionSize: true, MaxEditionSize + 1: false} {
		if _, err := NewEdition(Edition{Size: size}); (err == nil) != ok || (!ok && !errors.Is(err, ErrInvalidEditionSize)) {
			t.Errorf("size %d: %v", size, err)
		}
	}
}

func TestEditionSell(t *testing.T) {
	r := register(t, 2)
	first := sell(t, r, "o1", false)
	if first.Number != 1 || r.Left(false) != 1 {
		t.Errorf("first sale: %+v, %d left", first, r.Left(false))
	}
	if again := sell(t, r, "o1", false); again.ID != first.ID || len(r.Copies) != 1 {
		t.Errorf("notification received twice: %+v", r.Copies)
	}
	r.Close(editionDay)
	if c := sell(t, r, "o2", false); c.Number != 2 {
		t.Errorf("payment opened before the closing: %+v", c)
	}
	if _, err := r.Sell("c3", "o3", "", false, editionDay); !errors.Is(err, ErrEditionSoldOut) || r.Left(false) != 0 {
		t.Errorf("third sale of an edition of 2: %v", err)
	}
	// A cancelled order gives its number back, and does not get another one if its payment
	// notification comes back.
	if err := r.Release(first.ID, editionDay); err != nil {
		t.Fatal(err)
	}
	if c := sell(t, r, "o1", false); c.Status != CopyReleased || r.Left(false) != 1 {
		t.Errorf("cancelled order: %+v, %d left", c, r.Left(false))
	}
	if c := sell(t, r, "o4", false); c.Number != 1 {
		t.Errorf("released number: %+v", c)
	}
}

func TestEditionTestSalesTakeNoRealNumber(t *testing.T) {
	r := register(t, 2)
	sell(t, r, "test1", true)
	if r.Left(true) != 1 || r.Left(false) != 2 || r.Started() {
		t.Errorf("after a test sale: %d left in test mode, %d for real, started %v", r.Left(true), r.Left(false), r.Started())
	}
	if c := sell(t, r, "real1", false); c.Number != 1 || !r.Started() {
		t.Errorf("real sale after a test: %+v", c)
	}
	if c := sell(t, r, "test2", true); c.Number != 2 {
		t.Errorf("a test sale skips the real numbers: %+v", c)
	}
}

func TestEditionAnnounceSigned(t *testing.T) {
	r := register(t, 5)
	for _, signed := range []bool{true, false, true} {
		if err := r.AnnounceSigned(signed); err != nil || r.Signed != signed {
			t.Errorf("before the first print, %v: %v", signed, err)
		}
	}
	sell(t, r, "real", false)
	if err := r.AnnounceSigned(false); !errors.Is(err, ErrEditionSigned) || !r.Signed {
		t.Errorf("announcement withdrawn after a sale: %v", err)
	}
}

func TestEditionResize(t *testing.T) {
	r := register(t, 5)
	if err := r.Resize(10, editionDay); err != nil {
		t.Errorf("growing before the first print: %v", err)
	}
	sell(t, r, "test", true)
	if err := r.Resize(12, editionDay); err != nil {
		t.Errorf("growing after a test sale: %v", err)
	}
	if _, err := r.Record("c1", 4, "", "", editionDay); err != nil {
		t.Fatal(err)
	}
	for size, want := range map[int]error{13: ErrEditionGrows, 3: ErrEditionTooSmall, 0: ErrInvalidEditionSize} {
		if err := r.Resize(size, editionDay); !errors.Is(err, want) || r.Size != 12 {
			t.Errorf("size %d: %v (size %d), want %v", size, err, r.Size, want)
		}
	}
	if err := r.Resize(4, editionDay); err != nil || r.Size != 4 {
		t.Errorf("reducing: %v", err)
	}
	// The promise holds even if the only print was cancelled.
	if err := r.Release("c1", editionDay); err != nil {
		t.Fatal(err)
	}
	if err := r.Resize(5, editionDay); !errors.Is(err, ErrEditionGrows) {
		t.Errorf("growing after a cancelled print: %v", err)
	}
}

func TestEditionRecord(t *testing.T) {
	r := register(t, 3)
	if c, err := r.Record("a", 2, "  Gallery ", " fair ", editionDay); err != nil || c.Number != 2 || c.Holder != "Gallery" || c.Note != "fair" {
		t.Errorf("chosen number: %+v, %v", c, err)
	}
	for _, n := range []int{2, 4, -1} {
		if _, err := r.Record("b", n, "", "", editionDay); !errors.Is(err, ErrNumberTaken) {
			t.Errorf("number %d: %v", n, err)
		}
	}
	for _, s := range []string{strings.Repeat("a", MaxCopyText+1), "a\nb"} {
		if _, err := r.Record("b", 0, s, "", editionDay); !errors.Is(err, ErrInvalidCopyText) {
			t.Errorf("holder %.10q: %v", s, err)
		}
		if _, err := r.RecordProof("b", "", s, editionDay); !errors.Is(err, ErrInvalidCopyText) {
			t.Errorf("note %.10q: %v", s, err)
		}
	}
	for i, want := range []int{1, 2} {
		if c, err := r.RecordProof(CopyID("p"+string(rune('1'+i))), "", "", editionDay); err != nil || c.Number != want || !c.Proof {
			t.Errorf("proof: %+v, %v", c, err)
		}
	}
	if r.Left(false) != 2 {
		t.Errorf("proofs do not count in the edition: %d left", r.Left(false))
	}
	for _, want := range []int{1, 3} {
		if c, err := r.Record(CopyID("n"+string(rune('0'+want))), 0, "", "", editionDay); err != nil || c.Number != want {
			t.Errorf("next free number: %+v, %v, want %d", c, err, want)
		}
	}
	if _, err := r.Record("z", 0, "", "", editionDay); !errors.Is(err, ErrEditionSoldOut) {
		t.Errorf("full edition: %v", err)
	}
}

func TestEditionLifeOfACopy(t *testing.T) {
	r := register(t, 3)
	a, b := sell(t, r, "a", false), sell(t, r, "b", false)
	day := editionDay.Add(24 * time.Hour)
	if err := r.Sign(a.ID, &day); err != nil {
		t.Fatal(err)
	}
	if err := r.Release(a.ID, day); !errors.Is(err, ErrCopyState) {
		t.Errorf("release of a signed print: %v", err)
	}
	next, err := r.Replace(a.ID, "a2", day)
	if err != nil || next.Number != 1 || next.OrderID != "a" || next.SignedAt != nil {
		t.Errorf("replacement: %+v, %v", next, err)
	}
	if c := sell(t, r, "a", false); c.ID != "a2" {
		t.Errorf("copy of the order after a replacement: %+v", c)
	}
	if err := r.Destroy(b.ID, day); err != nil {
		t.Fatal(err)
	}
	if c := sell(t, r, "c", false); c.Number != 3 || r.Left(false) != 0 {
		t.Errorf("the number of a destroyed print is withdrawn: %+v", c)
	}
	for name, err := range map[string]error{"sign": r.Sign(b.ID, &day), "destroy": r.Destroy(b.ID, day), "release": r.Release(b.ID, day)} {
		if !errors.Is(err, ErrCopyState) {
			t.Errorf("%s a destroyed print: %v", name, err)
		}
	}
	if err := r.Sign("x", nil); !errors.Is(err, ErrCopyNotFound) {
		t.Errorf("unknown copy: %v", err)
	}
	if err := r.Sign("a2", &day); err != nil {
		t.Fatal(err)
	}
	if err := r.Sign("a2", nil); err != nil || r.Copies[len(r.Copies)-2].SignedAt != nil {
		t.Errorf("signature entered by mistake: %v, %+v", err, r.Copies)
	}
	SortCopies(r.Copies)
	if ids := []CopyID{r.Copies[0].ID, r.Copies[1].ID, r.Copies[2].ID, r.Copies[3].ID}; ids[0] != a.ID || ids[1] != "a2" || ids[2] != b.ID || ids[3] != "c-c" {
		t.Errorf("order of the register: %v", ids)
	}
}

func TestEditionReservations(t *testing.T) {
	r := register(t, 2)
	later := editionDay.Add(40 * time.Minute)
	reserve := func(id ReservationID, buyer string, test bool, at time.Time) error {
		return r.Reserve(EditionReservation{ID: id, Buyer: buyer, Test: test, ExpiresAt: at.Add(40 * time.Minute)}, at)
	}
	for _, id := range []ReservationID{"a", "b"} {
		if err := reserve(id, string(id), false, editionDay); err != nil {
			t.Fatal(err)
		}
	}
	if err := reserve("c", "c", false, editionDay); !errors.Is(err, ErrEditionReserved) || r.Left(false) != 2 || r.Available(false, editionDay) != 0 {
		t.Errorf("third payment page for two prints: %v", err)
	}
	// The same visitor opens the payment page again: their pages hold one print together.
	if err := reserve("a2", "a", false, editionDay); err != nil || len(r.Reservations) != 3 || r.reserved(false, editionDay) != 2 {
		t.Errorf("second page of the same visitor: %v, %+v", err, r.Reservations)
	}
	// Nothing else takes a print that is being paid for.
	if err := r.Resize(1, editionDay); !errors.Is(err, ErrEditionReserved) {
		t.Errorf("reducing below the open payments: %v", err)
	}
	if _, err := r.Record("m", 0, "", "", editionDay); !errors.Is(err, ErrEditionReserved) {
		t.Errorf("print entered by hand: %v", err)
	}
	// A payment without a reservation takes nobody's print.
	if _, err := r.Sell("x", "ox", "", false, editionDay); !errors.Is(err, ErrEditionSoldOut) {
		t.Errorf("payment without a reservation: %v", err)
	}
	if c, err := r.Sell("cb", "ob", "b", false, editionDay); err != nil || c.Number != 1 || len(r.Reservations) != 2 {
		t.Errorf("reserved print: %+v, %v", c, err)
	}
	// Once expired, the reservation frees the print; a late payment still gets it if nobody else does.
	if r.Available(false, later) != 1 {
		t.Errorf("expired reservation: %d available", r.Available(false, later))
	}
	if err := reserve("d", "d", false, later); err != nil {
		t.Fatal(err)
	}
	if _, err := r.Sell("ca", "oa", "a2", false, later); !errors.Is(err, ErrEditionSoldOut) {
		t.Errorf("late payment while someone else pays: %v", err)
	}
	r.CancelReservation("d")
	if c, err := r.Sell("ca", "oa", "a2", false, later); err != nil || c.Number != 2 {
		t.Errorf("late payment of a free print: %+v, %v", c, err)
	}
	if err := reserve("e", "e", false, later); !errors.Is(err, ErrEditionSoldOut) {
		t.Errorf("sold out: %v", err)
	}
}

func TestEditionReservationsTestModeAndClosing(t *testing.T) {
	r := register(t, 1)
	x := EditionReservation{ID: "t", Buyer: "t", Test: true, ExpiresAt: editionDay.Add(time.Hour)}
	if err := r.Reserve(x, editionDay); err != nil {
		t.Fatal(err)
	}
	if r.Available(true, editionDay) != 0 || r.Available(false, editionDay) != 1 {
		t.Error("a test payment page holds no real print")
	}
	x.ID, x.Buyer, x.Test = "r", "r", false
	if err := r.Reserve(x, editionDay); err != nil {
		t.Errorf("real payment: %v", err)
	}
	r.Close(editionDay)
	x.ID, x.Buyer = "z", "z"
	if err := r.Reserve(x, editionDay); !errors.Is(err, ErrEditionClosed) {
		t.Errorf("closed edition: %v", err)
	}
	if c, err := r.Sell("c", "o", "r", false, editionDay); err != nil || c.Number != 1 {
		t.Errorf("page opened before the closing: %+v, %v", c, err)
	}
}
