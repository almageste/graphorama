package domain

import (
	"cmp"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"
)

// Limited editions (F-70, F-73): the number of prints of a photo in one size is fixed, each print
// has its number, and a register keeps track of all of them. The other sizes of the photo stay
// free, or have an edition of their own.

// MaxEditionSize bounds the number of prints of an edition.
const MaxEditionSize = 1000

// ArtPrintLimit: in France, a photograph is only a work of art for the tax office within 30 signed
// and numbered prints, all sizes and media together (CGI, annexe III, art. 98 A). A reminder, never
// a refusal.
const ArtPrintLimit = 30

// MaxCopyText bounds the holder and the note of a copy.
const MaxCopyText = 200

var (
	// ErrInvalidEditionSize: size outside 1 to MaxEditionSize.
	ErrInvalidEditionSize = errors.New("invalid number of prints")
	// ErrEditionGrows: the size announced to the first buyer is a promise, it never goes up.
	ErrEditionGrows = errors.New("an edition never grows once a print is numbered")
	// ErrEditionTooSmall: a print already has a number above the requested size.
	ErrEditionTooSmall = errors.New("a print already has a higher number")
	// ErrEditionSigned: prints announced as signed stay so.
	ErrEditionSigned = errors.New("prints already numbered were announced as signed")
	// ErrEditionSoldOut: every number is taken.
	ErrEditionSoldOut = errors.New("no print left in this edition")
	// ErrEditionReserved: the last prints are held by open payment pages.
	ErrEditionReserved = errors.New("the last prints are being paid for")
	// ErrEditionClosed: the sale has ended.
	ErrEditionClosed = errors.New("the sale of this edition has ended")
	// ErrNumberTaken: the requested number is taken, or outside the edition.
	ErrNumberTaken = errors.New("this number is not free")
	// ErrCopyNotFound: no such copy in the edition.
	ErrCopyNotFound = errors.New("copy not found")
	// ErrCopyState: the copy is no longer held by anyone, or its state forbids the operation.
	ErrCopyState = errors.New("impossible change for this copy")
	// ErrInvalidCopyText: holder or note too long, or with control characters.
	ErrInvalidCopyText = errors.New("text of the copy invalid or too long")
)

// Edition limits the prints of a photo in one size.
type Edition struct {
	ID          EditionID
	PortfolioID PortfolioID
	PhotoID     PhotoID
	ProductID   ProductID
	// Size is the number of prints, artist's proofs excluded.
	Size int
	// Signed: the prints are announced as signed by hand.
	Signed    bool
	CreatedAt time.Time
	// ClosedAt: the photographer ended the sale before the last print.
	ClosedAt *time.Time
}

// NewEdition checks a new edition.
func NewEdition(e Edition) (Edition, error) {
	e.CreatedAt = e.CreatedAt.UTC()
	return e, checkEditionSize(e.Size)
}

func checkEditionSize(n int) error {
	if n < 1 || n > MaxEditionSize {
		return fmt.Errorf("%d: %w", n, ErrInvalidEditionSize)
	}
	return nil
}

type CopyStatus string

const (
	// CopyHeld: the number belongs to a buyer, or to a holder entered by hand.
	CopyHeld CopyStatus = "held"
	// CopyReleased: cancelled before printing, the number is free again.
	CopyReleased CopyStatus = "released"
	// CopyDestroyed: the print no longer exists and its number is withdrawn.
	CopyDestroyed CopyStatus = "destroyed"
	// CopyReplaced: the print no longer exists, another one carries its number.
	CopyReplaced CopyStatus = "replaced"
)

// EditionCopy is a line of the register. A line is never erased: its status tells what became of it.
type EditionCopy struct {
	ID CopyID
	// Number starts at 1; the artist's proofs have their own numbers.
	Number int
	Proof  bool
	Status CopyStatus
	// OrderID is empty for a copy entered by hand.
	OrderID OrderID
	// Test: sold in the test mode of the payment provider, it takes no real number.
	Test         bool
	Holder, Note string
	AssignedAt   time.Time
	SignedAt     *time.Time
	// EndedAt: released, destroyed or replaced since then.
	EndedAt *time.Time
}

// takesNumber tells whether the number cannot be given to someone else.
func (c EditionCopy) takesNumber() bool { return c.Status == CopyHeld || c.Status == CopyDestroyed }

// EditionReservation holds a print for an open payment page (F-72). It bears no number: the number
// is given when the payment is confirmed.
type EditionReservation struct {
	ID ReservationID
	// Buyer tells the payment pages of the same visitor: they hold a single print together, and any
	// of them can be paid.
	Buyer     string
	Test      bool
	ExpiresAt time.Time
}

// EditionRegister is an edition with all its copies.
type EditionRegister struct {
	Edition
	Copies       []EditionCopy
	Reservations []EditionReservation
}

// reserved counts the prints held by open payment pages. As for the numbers, a test payment page
// only counts for other test payments.
func (r EditionRegister) reserved(test bool, at time.Time) int {
	n := 0
	type visitor struct {
		buyer string
		test  bool
	}
	seen := map[visitor]bool{}
	for _, x := range r.Reservations {
		who := visitor{x.Buyer, x.Test}
		if !x.ExpiresAt.After(at) || (x.Test && !test) || (x.Buyer != "" && seen[who]) {
			continue
		}
		seen[who] = true
		n++
	}
	return n
}

// Available is the number of prints that a new buyer can still get.
func (r EditionRegister) Available(test bool, at time.Time) int {
	return max(0, r.Left(test)-r.reserved(test, at))
}

// Reserve holds a print until the payment page expires. The earlier pages of the visitor stay valid:
// they can still be paid, and hold the same print.
func (r *EditionRegister) Reserve(x EditionReservation, at time.Time) error {
	if r.ClosedAt != nil {
		return ErrEditionClosed
	}
	if r.Left(x.Test) == 0 {
		return ErrEditionSoldOut
	}
	kept := slices.DeleteFunc(slices.Clone(r.Reservations), func(o EditionReservation) bool {
		return !o.ExpiresAt.After(at)
	})
	x.ExpiresAt = x.ExpiresAt.UTC()
	next := EditionRegister{Edition: r.Edition, Copies: r.Copies, Reservations: append(kept, x)}
	if next.reserved(x.Test, at) > next.Left(x.Test) {
		return ErrEditionReserved
	}
	r.Reservations = next.Reservations
	return nil
}

// CancelReservation gives up a reservation whose payment page did not open.
func (r *EditionRegister) CancelReservation(id ReservationID) {
	r.Reservations = slices.DeleteFunc(slices.Clone(r.Reservations), func(x EditionReservation) bool { return x.ID == id })
}

// taken returns the numbers in use. Test sales only count for other test sales, so that trying a
// purchase never uses up a real print.
func (r EditionRegister) taken(proof, test bool) map[int]bool {
	out := map[int]bool{}
	for _, c := range r.Copies {
		if c.Proof == proof && c.takesNumber() && (test || !c.Test) {
			out[c.Number] = true
		}
	}
	return out
}

// Left is the number of prints without an owner, whether or not the sale is closed. test: as seen
// by a site whose payments are in test mode.
func (r EditionRegister) Left(test bool) int { return max(0, r.Size-len(r.taken(false, test))) }

// Started tells whether a real print was ever numbered: the size can then only go down.
func (r EditionRegister) Started() bool {
	return slices.ContainsFunc(r.Copies, func(c EditionCopy) bool { return !c.Proof && !c.Test })
}

// Resize changes the number of prints.
func (r *EditionRegister) Resize(size int, at time.Time) error {
	if err := checkEditionSize(size); err != nil {
		return err
	}
	if size > r.Size && r.Started() {
		return fmt.Errorf("%d → %d: %w", r.Size, size, ErrEditionGrows)
	}
	for n := range r.taken(false, false) {
		if n > size {
			return fmt.Errorf("number %d: %w", n, ErrEditionTooSmall)
		}
	}
	if size-len(r.taken(false, false)) < r.reserved(false, at) {
		return ErrEditionReserved
	}
	r.Size = size
	return nil
}

// AnnounceSigned tells the buyers whether the prints are signed by hand. Once a print is numbered,
// the announcement is not withdrawn.
func (r *EditionRegister) AnnounceSigned(signed bool) error {
	if r.Signed && !signed && r.Started() {
		return ErrEditionSigned
	}
	r.Signed = signed
	return nil
}

// Close ends the sale for good; closing twice keeps the first date.
func (r *EditionRegister) Close(at time.Time) {
	if r.ClosedAt == nil {
		at = at.UTC()
		r.ClosedAt = &at
	}
}

// firstFree is the lowest free number, 0 if there is none.
func (r EditionRegister) firstFree(test bool) int {
	taken := r.taken(false, test)
	for n := 1; n <= r.Size; n++ {
		if !taken[n] {
			return n
		}
	}
	return 0
}

// Sell gives the lowest free number to a paid order. The same order always gets the same copy: a
// payment notification can come back. The sale may have been closed since the payment page was
// opened: the payment is honored anyway. A payment confirmed after its reservation expired only gets
// a print that nobody else is paying for.
func (r *EditionRegister) Sell(id CopyID, order OrderID, reservation ReservationID, test bool, at time.Time) (EditionCopy, error) {
	for _, c := range slices.Backward(r.Copies) {
		if c.OrderID == order {
			return c, nil
		}
	}
	i := slices.IndexFunc(r.Reservations, func(x EditionReservation) bool {
		return x.ID == reservation && x.Test == test && x.ExpiresAt.After(at)
	})
	n := r.firstFree(test)
	if n == 0 || (i < 0 && r.Available(test, at) == 0) {
		return EditionCopy{}, ErrEditionSoldOut
	}
	buyer := ""
	if i >= 0 {
		buyer = r.Reservations[i].Buyer
	}
	r.CancelReservation(reservation)
	c := r.add(EditionCopy{ID: id, Number: n, OrderID: order, Test: test}, at)
	// The other pages of this buyer would be a second print: they never keep the one of someone else.
	if buyer != "" && r.reserved(test, at) > r.Left(test) {
		r.Reservations = slices.DeleteFunc(r.Reservations, func(x EditionReservation) bool { return x.Buyer == buyer && x.Test == test })
	}
	return c, nil
}

// Record enters by hand a print that exists outside the site: sold elsewhere, given, kept. number 0
// takes the lowest free one. A closed edition accepts it too: the register tells what exists.
func (r *EditionRegister) Record(id CopyID, number int, holder, note string, at time.Time) (EditionCopy, error) {
	holder, note, err := copyTexts(holder, note)
	if err != nil {
		return EditionCopy{}, err
	}
	if r.Left(false) > 0 && r.Available(false, at) == 0 {
		return EditionCopy{}, ErrEditionReserved
	}
	if number == 0 {
		if number = r.firstFree(false); number == 0 {
			return EditionCopy{}, ErrEditionSoldOut
		}
	}
	if number < 1 || number > r.Size || r.taken(false, false)[number] {
		return EditionCopy{}, fmt.Errorf("number %d: %w", number, ErrNumberTaken)
	}
	return r.add(EditionCopy{ID: id, Number: number, Holder: holder, Note: note}, at), nil
}

// RecordProof enters an artist's proof, numbered apart and never sold online.
func (r *EditionRegister) RecordProof(id CopyID, holder, note string, at time.Time) (EditionCopy, error) {
	holder, note, err := copyTexts(holder, note)
	if err != nil {
		return EditionCopy{}, err
	}
	taken := r.taken(true, false)
	n := 1
	for taken[n] {
		n++
	}
	if n > MaxEditionSize {
		return EditionCopy{}, ErrEditionSoldOut
	}
	return r.add(EditionCopy{ID: id, Number: n, Proof: true, Holder: holder, Note: note}, at), nil
}

func (r *EditionRegister) add(c EditionCopy, at time.Time) EditionCopy {
	c.Status, c.AssignedAt = CopyHeld, at.UTC()
	r.Copies = append(r.Copies, c)
	return c
}

func (r *EditionRegister) held(id CopyID) (*EditionCopy, error) {
	for i := range r.Copies {
		if c := &r.Copies[i]; c.ID == id {
			if c.Status != CopyHeld {
				return nil, fmt.Errorf("%s: %w", c.Status, ErrCopyState)
			}
			return c, nil
		}
	}
	return nil, ErrCopyNotFound
}

// Sign dates the signature of a copy; nil erases it (entered by mistake).
func (r *EditionRegister) Sign(id CopyID, at *time.Time) error {
	c, err := r.held(id)
	if err != nil {
		return err
	}
	if at != nil {
		u := at.UTC()
		at = &u
	}
	c.SignedAt = at
	return nil
}

// Release puts a number back on sale: the print was never made. A signed print exists, it can only
// be destroyed.
func (r *EditionRegister) Release(id CopyID, at time.Time) error {
	c, err := r.held(id)
	if err != nil {
		return err
	}
	if c.SignedAt != nil {
		return fmt.Errorf("signed copy: %w", ErrCopyState)
	}
	c.end(CopyReleased, at)
	return nil
}

// Destroy records that a print no longer exists; its number is not given again.
func (r *EditionRegister) Destroy(id CopyID, at time.Time) error {
	c, err := r.held(id)
	if err != nil {
		return err
	}
	c.end(CopyDestroyed, at)
	return nil
}

// Replace records that a print no longer exists and that a new one, still to be signed, carries its
// number for the same holder.
func (r *EditionRegister) Replace(id, newID CopyID, at time.Time) (EditionCopy, error) {
	c, err := r.held(id)
	if err != nil {
		return EditionCopy{}, err
	}
	c.end(CopyReplaced, at)
	return r.add(EditionCopy{ID: newID, Number: c.Number, Proof: c.Proof, OrderID: c.OrderID, Test: c.Test,
		Holder: c.Holder, Note: c.Note}, at), nil
}

func (c *EditionCopy) end(s CopyStatus, at time.Time) {
	at = at.UTC()
	c.Status, c.EndedAt = s, &at
}

func copyTexts(holder, note string) (string, string, error) {
	holder, note = strings.TrimSpace(holder), strings.TrimSpace(note)
	for _, s := range []string{holder, note} {
		if utf8.RuneCountInString(s) > MaxCopyText || CheckText(s, false) != nil {
			return "", "", ErrInvalidCopyText
		}
	}
	return holder, note, nil
}

// SortCopies puts the copies in the order of the register: prints by number, then proofs, and the
// successive lives of a number from the oldest.
func SortCopies(copies []EditionCopy) {
	slices.SortStableFunc(copies, func(a, b EditionCopy) int {
		if a.Proof != b.Proof {
			if b.Proof {
				return -1
			}
			return 1
		}
		return cmp.Or(cmp.Compare(a.Number, b.Number), a.AssignedAt.Compare(b.AssignedAt), endOrder(a)-endOrder(b))
	})
}

// endOrder puts an ended copy before the one that took its number at the same instant.
func endOrder(c EditionCopy) int {
	if c.EndedAt != nil {
		return 0
	}
	return 1
}

// Take gives an item of the order its print, or number 0 if the edition is sold out: the payment is
// already collected, the order is recorded anyway.
func (e *OrderEdition) Take(r *EditionRegister, o Order) error {
	e.Size = r.Size
	c, err := r.Sell(e.CopyID, o.ID, o.Reservation, o.Test, o.CreatedAt)
	if errors.Is(err, ErrEditionSoldOut) {
		e.CopyID, e.Number = "", 0
		return nil
	}
	e.CopyID, e.Number = c.ID, c.Number
	return err
}
