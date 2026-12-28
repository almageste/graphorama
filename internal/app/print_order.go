package app

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/almageste/graphorama/internal/domain"
)

// Automatic printing of a paid order (F-43).

// PrintRecord is what became of an order at a print provider. An order with limited prints has one
// record per recipient (F-74).
type PrintRecord struct {
	PortfolioID domain.PortfolioID
	OrderID     domain.OrderID
	// ArtistID is the author who receives the prints to sign; empty: the buyer.
	ArtistID domain.ArtistID
	Provider string
	// Ref is the identifier at the provider, empty until it has accepted the order.
	Ref           string
	State         domain.PrintState
	ProviderState string
	Shipments     []domain.Shipment
	// Problem says why the order could not be sent; empty if all is well.
	Problem PrintProblem
	// Country is where the provider said it would print the books of the order, two letters (F-77); the
	// first one abroad if there are several. Empty: no book, or not asked yet.
	Country  string
	Attempts int
	// ClaimedAt: a sending is in progress since then.
	ClaimedAt *time.Time
	UpdatedAt time.Time
	// KeyHint is the end of the key it was sent with (PrintAccount.KeyHint): another account does not
	// know the order, which does not mean that it is cancelled. Without a Ref, an order whose reply was
	// lost may exist in that account; empty: nothing was created.
	KeyHint string
}

// PrintProblem is a cause of failure: “address:city,line1”, “author” (no address), “file”, “product”, “key”, “refused”,
// “unavailable” (the order may exist nevertheless), “account” (the same, at another account),
// “unstopped” (cancelled here, perhaps not at the provider) or “country:DE” (accepted as a draft, but a
// book would be printed there and not in France: the photographer decides, F-77).
type PrintProblem string

// Kind is the cause without its details.
func (p PrintProblem) Kind() string {
	kind, _, _ := strings.Cut(string(p), ":")
	return kind
}

// definitive tells whether nothing was created at the provider.
func (p PrintProblem) definitive() bool {
	switch p.Kind() {
	case "address", "author", "file", "product", "key", "refused":
		return true
	}
	return false
}

// Fields are the parts of the address to correct.
func (p PrintProblem) Fields() []string {
	if _, f, ok := strings.Cut(string(p), ":"); ok {
		return strings.Split(f, ",")
	}
	return nil
}

func printProblem(err error) PrintProblem {
	var address *PrintAddressError
	switch {
	case errors.Is(err, errOtherAccount):
		return "account"
	case errors.As(err, &address):
		return PrintProblem("address:" + strings.Join(address.Fields, ","))
	case errors.Is(err, errNoAuthorAddress):
		return "author"
	case errors.Is(err, ErrNoPrintFile):
		return "file"
	case errors.Is(err, ErrPrintProduct):
		return "product"
	case errors.Is(err, ErrPrintKey):
		return "key"
	case errors.Is(err, ErrPrintRefused):
		return "refused"
	}
	return "unavailable"
}

// StateProblem is a state of the provider that needs the photographer (“state:on_hold”); empty for
// the others.
func StateProblem(s domain.PrintState) PrintProblem {
	switch s {
	case domain.PrintOnHold, domain.PrintFailed, domain.PrintReturned, domain.PrintCancelled:
		return PrintProblem("state:" + string(s))
	}
	return ""
}

// PrintRecordRepository stores the print records.
type PrintRecordRepository interface {
	// Claim atomically takes the sending of an order to a recipient (PrintRecord.ArtistID): true if the provider has not accepted it yet,
	// it is not cancelled, and no other sending is in progress (or its claim dates from before staleBefore). It creates
	// the record the first time. ErrOrderNotFound if the order is missing.
	Claim(ctx context.Context, portfolio domain.PortfolioID, order domain.OrderID, artist domain.ArtistID, provider string, at, staleBefore time.Time) (PrintRecord, bool, error)
	// Sending notes, just before the call to the provider, that the order may exist in the account
	// r.KeyHint, printed in r.Country: known even if the server stops before Save. It clears the problem of the previous
	// try. ErrOrderChanged if r no longer holds the claim.
	Sending(ctx context.Context, r PrintRecord) error
	// Save updates a record and releases its claim.
	Save(ctx context.Context, r PrintRecord) error
	// Follow updates a record if its reference, its states and its parcels are still those of seen;
	// false otherwise: another notification came first.
	Follow(ctx context.Context, r, seen PrintRecord) (bool, error)
	// Find returns the record of an order; ErrNoPrintRecord if there is none.
	Find(ctx context.Context, portfolio domain.PortfolioID, order domain.OrderID, artist domain.ArtistID, provider string) (PrintRecord, error)
	// List returns the records of an order, one per recipient, the buyer first.
	List(ctx context.Context, portfolio domain.PortfolioID, order domain.OrderID, provider string) ([]PrintRecord, error)
}

// ErrNoPrintRecord: the order was never sent to this print provider.
var ErrNoPrintRecord = errors.New("order never sent to the print provider")

var (
	// ErrPrintNotStopped comes with a cancelled order that the provider may still print: its account
	// is no longer the connected one.
	ErrPrintNotStopped = errors.New("order cancelled here only: the print provider may still print it")
	// ErrPrintOtherAccount: the connected account does not know an order sent with another key.
	ErrPrintOtherAccount = errors.New("order unknown to the connected print account")
	// ErrPrintDraftWaiting: a draft of the order waits for its confirmation at the provider.
	ErrPrintDraftWaiting = errors.New("a draft waits at the print provider")
	// errOtherAccount: a sending left without a reply was made with another key.
	errOtherAccount = errors.New("earlier sending unanswered at another print account")
	// errNoAuthorAddress: nowhere to send a print to sign.
	errNoAuthorAddress = errors.New("the author of the photo has no delivery address")
)

// printClaimTTL: past it, a sending is considered interrupted (server stopped) and can be resumed.
const printClaimTTL = 5 * time.Minute

// PrintOrder sends the paid orders to the print provider of their portfolio.
type PrintOrder struct {
	Printing   SitePrinting
	Records    PrintRecordRepository
	Orders     OrderRepository
	Portfolios PortfolioRepository
	Photos     PhotoRepository
	Products   ProductRepository
	Books      BookRepository // nil: no book
	// Artists and Users give the address and the email of the author of a limited print (F-74).
	Artists    ArtistRepository
	Users      UserRepository
	PrintFiles PrivateFileStore
	Clock      Clock
}

// PrintView is the automatic printing of an order for the admin.
type PrintView struct {
	Parts []PrintPart
	// ByHand is the number of items the provider does not print. NoAuthor counts, among them, the
	// limited prints it would have printed if the portfolio had an artist.
	ByHand, NoAuthor int
	// Connected: the portfolio has an account at the provider.
	Connected bool
}

// PrintPart is what the provider prints for one recipient.
type PrintPart struct {
	// Artist receives prints to sign; nil: the buyer.
	Artist *domain.Artist
	// Items is the number of items the provider prints; 0: the products have changed since.
	Items int
	// Record is nil if this part was never sent.
	Record *PrintRecord
	// Sending: a sending is in progress.
	Sending bool
}

func (uc PrintOrder) View(ctx context.Context, v OrderView) (PrintView, error) {
	var (
		out   PrintView
		count = map[domain.ArtistID]int{}
		to    []domain.ArtistID
	)
	for _, it := range v.Items {
		artist, printed := uc.recipient(it.OrderItem, it.Product)
		if !printed {
			out.ByHand++
			if it.Product.Provider == uc.Printing.Lab && it.Edition.Number > 0 {
				out.NoAuthor++
			}
			continue
		}
		count[artist]++
		to = append(to, artist)
	}
	records, err := uc.Records.List(ctx, v.Order.PortfolioID, v.Order.ID, uc.Printing.Lab)
	if err != nil {
		return out, err
	}
	found := map[domain.ArtistID]*PrintRecord{}
	for i, r := range records {
		found[r.ArtistID] = &records[i]
		to = append(to, r.ArtistID)
	}
	slices.Sort(to)
	artists, err := listArtists(ctx, uc.Artists, v.Order.PortfolioID)
	if err != nil {
		return out, err
	}
	for _, id := range slices.Compact(to) {
		p := PrintPart{Items: count[id], Record: found[id]}
		if id != "" {
			p.Artist = &domain.Artist{ID: id}
			if i := slices.IndexFunc(artists, func(a domain.Artist) bool { return a.ID == id }); i >= 0 {
				p.Artist = &artists[i]
			}
		}
		p.Sending = p.Record != nil && p.Record.ClaimedAt != nil && uc.Clock.Now().Sub(*p.Record.ClaimedAt) < printClaimTTL
		out.Parts = append(out.Parts, p)
	}
	_, err = uc.Printing.Accounts.Find(ctx, v.Order.PortfolioID, uc.Printing.Lab)
	if err != nil && !errors.Is(err, ErrNoPrintAccount) {
		return out, err
	}
	out.Connected = err == nil
	return out, nil
}

// recipient tells who the provider ships an item to: the author of a limited print, who signs it
// (F-74), otherwise the buyer. printed is false for an item handled by hand.
func (uc PrintOrder) recipient(it domain.OrderItem, p domain.Product) (artist domain.ArtistID, printed bool) {
	switch {
	case p.Provider != uc.Printing.Lab:
		return "", false
	case it.Edition == nil:
		return "", true
	}
	// Without a number, the item is to be refunded; without an artist, nobody can receive it.
	return it.Edition.ArtistID, it.Edition.Number > 0 && it.Edition.ArtistID != ""
}

// labItem is an item for the provider. Its reference is its position in the order.
type labItem struct {
	OrderItemView
	ref string
}

// labParts are the items of an order that the provider prints, by recipient.
type labParts struct {
	items map[domain.ArtistID][]labItem
	// to lists the recipients, the buyer first.
	to []domain.ArtistID
	// all: the provider prints the whole order.
	all bool
}

// parts reads the items of the order. A photo, a book or a product that cannot be read is an error: an order
// is never sent in part.
func (uc PrintOrder) parts(ctx context.Context, o domain.Order) (labParts, error) {
	out := labParts{items: map[domain.ArtistID][]labItem{}, all: true}
	for i, it := range o.Items {
		product, err := uc.Products.FindByID(ctx, o.PortfolioID, it.ProductID)
		if err != nil {
			return out, fmt.Errorf("product %s: %w", it.ProductID, err)
		}
		artist, printed := uc.recipient(it, product)
		if !printed {
			out.all = false
			continue
		}
		item := labItem{OrderItemView{OrderItem: it, Product: product}, strconv.Itoa(i + 1)}
		if it.PhotoID != "" {
			if item.Photo, err = uc.Photos.FindByID(ctx, o.PortfolioID, it.PhotoID); err != nil {
				return out, fmt.Errorf("photo %s: %w", it.PhotoID, err)
			}
		} else {
			if uc.Books == nil {
				return out, fmt.Errorf("product %s: %w", it.ProductID, ErrBookNotFound)
			}
			b, err := uc.Books.FindByProduct(ctx, o.PortfolioID, it.ProductID)
			if err != nil {
				return out, fmt.Errorf("book of product %s: %w", it.ProductID, err)
			}
			item.Book = &b
		}
		out.items[artist] = append(out.items[artist], item)
	}
	out.to = slices.Sorted(maps.Keys(out.items))
	return out, nil
}

// printReference identifies an order at the provider: ours, completed for the author who receives a
// part of it. It stays short, and a UUID holds no dot.
func printReference(order domain.OrderID, artist domain.ArtistID) string {
	if artist == "" {
		return string(order)
	}
	mark := string(artist)
	return string(order) + "." + mark[max(0, len(mark)-12):]
}

// file returns an absolute signed link to the print file of an item (S-01).
func (uc PrintOrder) file(ctx context.Context, it labItem, base string) (string, error) {
	key := it.PrintKey()
	if key == "" || uc.PrintFiles == nil {
		return "", fmt.Errorf("“%s”: %w", it.PhotoTitle, ErrNoPrintFile)
	}
	u, err := uc.PrintFiles.SignedGetURL(ctx, key, MaxSignedURLTTL)
	if err != nil {
		return "", err
	}
	return AbsoluteURL(base, u), nil // local storage: the link only holds a path
}

// Execute sends the order if its portfolio has an account, except the parts already sent. It returns
// the record of a part, a failed one first, nil if there is nothing to send; failed is true if this
// attempt met a new problem, which the photographer must know about. baseURL gives the public address
// of a portfolio.
func (uc PrintOrder) Execute(ctx context.Context, pid domain.PortfolioID, id domain.OrderID, baseURL func(domain.Portfolio) string) (rec *PrintRecord, failed bool, err error) {
	o, err := uc.Orders.FindByID(ctx, pid, id)
	if err != nil || o.Status != domain.OrderPaid {
		return nil, false, err
	}
	parts, err := uc.parts(ctx, o)
	if err != nil || len(parts.to) == 0 {
		return nil, false, err
	}
	if _, err := uc.Printing.Accounts.Find(ctx, pid, uc.Printing.Lab); err != nil {
		if errors.Is(err, ErrNoPrintAccount) {
			return nil, false, nil // printed by hand
		}
		return nil, false, err
	}
	p, err := uc.Portfolios.FindByID(ctx, pid)
	if err != nil {
		return nil, false, err
	}
	var errs []error
	for _, artist := range parts.to {
		r, isNew, err := uc.sendPart(ctx, o, artist, p, baseURL(p))
		if r != nil && (rec == nil || (isNew && !failed) || (err != nil && len(errs) == 0)) {
			rec = r
		}
		failed = failed || isNew
		if err != nil {
			errs = append(errs, err)
		}
	}
	return rec, failed, errors.Join(errs...)
}

// sendPart sends the items of one recipient; failed as in Execute.
func (uc PrintOrder) sendPart(ctx context.Context, o domain.Order, artist domain.ArtistID, p domain.Portfolio, base string) (rec *PrintRecord, failed bool, err error) {
	now := uc.Clock.Now()
	r, claimed, err := uc.Records.Claim(ctx, o.PortfolioID, o.ID, artist, uc.Printing.Lab, now, now.Add(-printClaimTTL))
	if err != nil || !claimed {
		return nil, false, err
	}
	// From here on, the claim must be released whatever happens to the request.
	saveCtx := context.WithoutCancel(ctx)
	job, sendErr := uc.send(ctx, p, &r, base)
	before := r.Problem
	r.UpdatedAt = uc.Clock.Now().UTC()
	if errors.Is(sendErr, ErrOrderChanged) {
		// Cancelled or handled by hand in the meantime: nothing was sent.
		return nil, false, uc.Records.Save(saveCtx, r)
	}
	r.Problem = ""
	if sendErr != nil {
		r.Problem = printProblem(sendErr)
	} else {
		r.follow(job)
		if job.State == domain.PrintDraft && r.abroad() {
			r.Problem = PrintProblem("country:" + r.Country)
		}
	}
	if err := uc.Records.Save(saveCtx, r); err != nil {
		return nil, false, errors.Join(sendErr, err)
	}
	if sendErr != nil {
		return &r, r.Problem != before, sendErr
	}
	return &r, r.Problem != "" && r.Problem != before, uc.advance(saveCtx, o, r)
}

// address gives the recipient of a part and an email for the carrier: never the one of the buyer for a
// parcel that goes to the author.
func (uc PrintOrder) address(ctx context.Context, o domain.Order, artist domain.ArtistID, p domain.Portfolio) (to domain.Address, email string, err error) {
	if artist == "" {
		to = o.Shipping
		if to.Name == "" {
			to.Name = o.CustomerName
		}
		return to, o.CustomerEmail, nil
	}
	artists, err := listArtists(ctx, uc.Artists, o.PortfolioID)
	if err != nil {
		return to, "", err
	}
	for _, a := range artists {
		if a.ID == artist {
			to = a.Address
		}
	}
	if to.Line1 == "" {
		return to, "", errNoAuthorAddress
	}
	emails, err := adminAddresses(ctx, uc.Users, p)
	if err != nil {
		return to, "", err
	}
	return to, emails[0], nil
}

// abroad tells whether a book of the order would not be printed in France.
func (r PrintRecord) abroad() bool { return r.Country != "" && r.Country != domain.BooksPrintedIn }

// follow copies the state of the provider into the record.
func (r *PrintRecord) follow(j PrintJob) {
	r.Ref, r.State, r.ProviderState, r.Shipments = j.Ref, j.State, clip(j.ProviderState, 60), j.Shipments
}

func (uc PrintOrder) send(ctx context.Context, p domain.Portfolio, r *PrintRecord, base string) (PrintJob, error) {
	// Read again now that the claim holds: the order may have been cancelled, its address corrected.
	o, err := uc.Orders.FindByID(ctx, r.PortfolioID, r.OrderID)
	if err != nil {
		return PrintJob{}, err
	}
	if o.Status != domain.OrderPaid {
		return PrintJob{}, ErrOrderChanged
	}
	provider, account, err := uc.Printing.For(ctx, o.PortfolioID)
	if err != nil {
		return PrintJob{}, err
	}
	reference := printReference(r.OrderID, r.ArtistID)
	if r.Attempts > 1 {
		// The previous reply may have been lost: never print twice.
		job, err := provider.FindByReference(ctx, reference)
		switch {
		case err == nil:
			r.KeyHint = account.KeyHint
			return job, nil
		case !errors.Is(err, ErrPrintJobNotFound):
			if r.KeyHint == "" && !r.Problem.definitive() {
				r.KeyHint = account.KeyHint // server stopped while sending: still unknown
			}
			return PrintJob{}, err
		case r.KeyHint != "" && r.KeyHint != account.KeyHint && r.Problem.Kind() != "account":
			// Only the photographer can look for it there: they are told to, then to try again.
			return PrintJob{}, errOtherAccount
		}
	}
	r.KeyHint = "" // nothing exists at the provider
	// A test payment is a draft whatever the setting: otherwise anyone could have prints made with a
	// test card, at the expense of the photographer.
	req := PrintRequest{Reference: reference, Draft: account.Draft || o.Test, Currency: o.Currency}
	if req.Shipping, req.Email, err = uc.address(ctx, o, r.ArtistID, p); err != nil {
		return PrintJob{}, err
	}
	parts, err := uc.parts(ctx, o)
	if err != nil {
		return PrintJob{}, err
	}
	var books []string
	for _, it := range parts.items[r.ArtistID] {
		if it.Product.ProviderRef == "" {
			return PrintJob{}, fmt.Errorf("product %s: %w", it.ProductID, ErrPrintProduct)
		}
		file, err := uc.file(ctx, it, base)
		if err != nil {
			return PrintJob{}, err
		}
		item := PrintItem{Reference: it.ref, Product: it.Product.ProviderRef, Quantity: it.Quantity, FileURL: file}
		if it.Book != nil {
			item.Pages = it.Book.File.Pages
			books = append(books, it.ref)
		}
		req.Items = append(req.Items, item)
	}
	if len(books) > 0 {
		// The country can change from one order to the next: it is asked just before each sending (F-77).
		countries, err := provider.Countries(ctx, req)
		if err != nil {
			return PrintJob{}, err
		}
		r.Country = domain.BooksPrintedIn
		for _, ref := range books {
			if c := countries[ref]; c != domain.BooksPrintedIn {
				r.Country = c
				break
			}
		}
		req.Draft = req.Draft || r.abroad()
	}
	r.KeyHint = account.KeyHint
	if err := uc.Records.Sending(ctx, *r); err != nil {
		r.KeyHint = ""
		return PrintJob{}, err
	}
	job, err := provider.Create(ctx, req)
	if err != nil && printProblem(err).definitive() {
		r.KeyHint = ""
	}
	return job, err
}

// advance moves the order to “sent to the lab”, then “shipped”, with the provider, as long as it takes
// care of all its items. An item printed by hand keeps the order in the hands of the photographer, and
// a print to sign only leaves for the buyer once its author ships it.
func (uc PrintOrder) advance(ctx context.Context, o domain.Order, r PrintRecord) error {
	if !r.State.Underway() {
		return nil
	}
	parts, err := uc.parts(ctx, o)
	if err != nil || !parts.all {
		return err
	}
	records, err := uc.Records.List(ctx, o.PortfolioID, o.ID, uc.Printing.Lab)
	if err != nil {
		return err
	}
	for _, artist := range parts.to {
		if artist == r.ArtistID {
			continue
		}
		if !slices.ContainsFunc(records, func(x PrintRecord) bool { return x.ArtistID == artist && x.State.Underway() }) {
			return nil
		}
	}
	steps := []domain.OrderStatus{domain.OrderSentToLab}
	if r.State.Left() && len(parts.to) == 1 && parts.to[0] == "" {
		steps = append(steps, domain.OrderShipped)
	}
	for _, to := range steps {
		moved, err := o.MoveTo(to, uc.Clock.Now())
		if err != nil {
			continue // already further, or cancelled
		}
		if err := uc.Orders.UpdateStatus(ctx, moved, o.Status); err != nil {
			if errors.Is(err, ErrOrderChanged) {
				return nil // moved by hand, or by another notification
			}
			return err
		}
		o = moved
	}
	return nil
}

// Confirm starts the printing of the draft of a recipient, with fresh links to its files. The order may already be marked
// as sent to the lab, for its items printed elsewhere.
func (uc PrintOrder) Confirm(ctx context.Context, pid domain.PortfolioID, id domain.OrderID, artist domain.ArtistID, baseURL func(domain.Portfolio) string) error {
	o, err := uc.Orders.FindByID(ctx, pid, id)
	if err != nil {
		return err
	}
	r, err := uc.Records.Find(ctx, pid, id, artist, uc.Printing.Lab)
	if err != nil {
		return err
	}
	if (o.Status != domain.OrderPaid && o.Status != domain.OrderSentToLab) || r.Ref == "" || r.State != domain.PrintDraft {
		return ErrOrderChanged
	}
	provider, _, err := uc.Printing.For(ctx, pid)
	if err != nil {
		return err
	}
	p, err := uc.Portfolios.FindByID(ctx, pid)
	if err != nil {
		return err
	}
	files := map[string]string{}
	parts, err := uc.parts(ctx, o)
	if err != nil {
		return err
	}
	for _, it := range parts.items[artist] {
		if files[it.ref], err = uc.file(ctx, it, baseURL(p)); err != nil {
			return err
		}
	}
	job, err := provider.Confirm(ctx, r.Ref, files)
	if errors.Is(err, ErrPrintTooLate) {
		job, err = provider.Get(ctx, r.Ref) // confirmed at the provider, or by another tab
	}
	if err != nil {
		return err
	}
	ctx = context.WithoutCancel(ctx)
	seen := r
	r.follow(job)
	r.Problem = "" // the photographer has decided
	r.UpdatedAt = uc.Clock.Now().UTC()
	done, err := uc.Records.Follow(ctx, r, seen)
	if err != nil {
		return err
	}
	if !done {
		// Cancelled or notified at the same time: what the provider says now decides.
		_, err := uc.follow(ctx, pid, id, artist, func() (PrintJob, error) { return provider.Get(ctx, r.Ref) })
		return err
	}
	return uc.advance(ctx, o, r)
}

// CorrectAddress changes the delivery address of an order that is not sent yet.
func (uc PrintOrder) CorrectAddress(ctx context.Context, pid domain.PortfolioID, id domain.OrderID, a domain.Address) error {
	a.Name, a.Line1, a.Line2 = customerText(a.Name), customerText(a.Line1), customerText(a.Line2)
	a.PostalCode, a.City, a.Country = customerText(a.PostalCode), customerText(a.City), customerText(a.Country)
	// Checked first: a refusal must not lose the address given by the buyer.
	var bad []string
	for _, f := range [][2]string{{"name", a.Name}, {"line1", a.Line1}, {"city", a.City}, {"country", a.Country}} {
		if f[1] == "" || (f[0] == "country" && !countryCode(f[1])) {
			bad = append(bad, f[0])
		}
	}
	if len(bad) > 0 {
		return &PrintAddressError{Fields: bad}
	}
	a.Country = strings.ToUpper(a.Country)
	r, err := uc.Records.Find(ctx, pid, id, "", uc.Printing.Lab)
	if err != nil && !errors.Is(err, ErrNoPrintRecord) {
		return err
	}
	if r.Ref != "" {
		return ErrOrderChanged // the provider already has the previous address
	}
	return uc.Orders.UpdateShipping(ctx, pid, id, a)
}

func countryCode(s string) bool {
	return len(s) == 2 && !strings.ContainsFunc(s, func(r rune) bool { return (r|0x20) < 'a' || (r|0x20) > 'z' })
}

// DraftWaiting returns ErrPrintDraftWaiting if a draft of the order waits at the provider: marked as
// sent to the lab, the order would never be printed.
func (uc PrintOrder) DraftWaiting(ctx context.Context, pid domain.PortfolioID, id domain.OrderID) error {
	records, err := uc.Records.List(ctx, pid, id, uc.Printing.Lab)
	if err != nil {
		return err
	}
	if slices.ContainsFunc(records, func(r PrintRecord) bool { return r.State == domain.PrintDraft }) {
		return ErrPrintDraftWaiting
	}
	return nil
}

// Cancel stops the printing of an order that is about to be cancelled, and prevents any later sending.
// ErrPrintTooLate if it is already printed, ErrPrintUnavailable if the provider cannot tell or if a
// sending is in progress. With ErrPrintNotStopped the order can be cancelled, but the provider may
// still print it: the photographer must stop it there.
func (uc PrintOrder) Cancel(ctx context.Context, pid domain.PortfolioID, id domain.OrderID) error {
	to, err := uc.concerned(ctx, pid, id)
	if err != nil {
		return err
	}
	var notStopped error
	for _, artist := range to {
		if err := uc.cancelPart(ctx, pid, id, artist); errors.Is(err, ErrPrintNotStopped) {
			notStopped = err
		} else if err != nil {
			return err
		}
	}
	return notStopped
}

func (uc PrintOrder) cancelPart(ctx context.Context, pid domain.PortfolioID, id domain.OrderID, artist domain.ArtistID) (err error) {
	// The same claim as a sending: none can start until the order is cancelled.
	now := uc.Clock.Now()
	r, claimed, err := uc.Records.Claim(ctx, pid, id, artist, uc.Printing.Lab, now, now.Add(-printClaimTTL))
	if err != nil {
		return err
	}
	saveCtx := context.WithoutCancel(ctx)
	if !claimed {
		if r, err = uc.Records.Find(ctx, pid, id, artist, uc.Printing.Lab); err != nil {
			return err
		}
		switch {
		case r.State == domain.PrintCancelled:
			return nil
		case r.Ref == "":
			return fmt.Errorf("%w: sending in progress", ErrPrintUnavailable)
		}
	}
	stopErr := uc.stop(ctx, &r)
	switch {
	case stopErr == nil:
		r.State, r.Problem = domain.PrintCancelled, ""
	case errors.Is(stopErr, ErrPrintNotStopped):
		r.Problem = "unstopped"
		if r.Ref == "" {
			r.State = domain.PrintCancelled // nothing more is sent from here
		}
	case !claimed:
		return stopErr // the record has not changed
	}
	r.UpdatedAt = uc.Clock.Now().UTC()
	if err := uc.Records.Save(saveCtx, r); err != nil {
		return errors.Join(stopErr, err)
	}
	return stopErr
}

// concerned lists the recipients for whom the provider has, or could receive, something of the order.
// With several, a part already printed stops everything: the others must not be cancelled alone.
func (uc PrintOrder) concerned(ctx context.Context, pid domain.PortfolioID, id domain.OrderID) ([]domain.ArtistID, error) {
	records, err := uc.Records.List(ctx, pid, id, uc.Printing.Lab)
	if err != nil {
		return nil, err
	}
	var to []domain.ArtistID
	for _, r := range records {
		to = append(to, r.ArtistID)
	}
	provider, _, err := uc.Printing.For(ctx, pid)
	if errors.Is(err, ErrNoPrintAccount) {
		return to, nil
	}
	if err == nil && len(records) > 1 {
		for _, r := range records {
			if r.Ref == "" {
				continue
			}
			// An error here comes back when the part is cancelled.
			if job, err := provider.Get(ctx, r.Ref); err == nil && (job.State == domain.PrintInProduction || job.State.Left()) {
				return nil, ErrPrintTooLate
			}
		}
	}
	o, err := uc.Orders.FindByID(ctx, pid, id)
	if err != nil {
		return nil, err
	}
	parts, err := uc.parts(ctx, o)
	if err != nil {
		if len(records) > 0 {
			return to, nil // what was sent can be stopped all the same
		}
		return nil, err
	}
	to = append(to, parts.to...)
	slices.Sort(to)
	return slices.Compact(to), nil
}

// stop cancels the order at the provider. It completes the record with an order found there.
func (uc PrintOrder) stop(ctx context.Context, r *PrintRecord) error {
	// The claim that Cancel holds counts as an attempt.
	if r.Ref == "" && (r.Attempts <= 1 || (r.Attempts == 2 && r.Problem.definitive())) {
		return nil // nothing was ever created
	}
	provider, account, err := uc.Printing.For(ctx, r.PortfolioID)
	if errors.Is(err, ErrNoPrintAccount) {
		return fmt.Errorf("%w (%v)", ErrPrintNotStopped, err)
	}
	if err != nil {
		return err
	}
	sameAccount := r.KeyHint == "" || r.KeyHint == account.KeyHint
	if r.Ref == "" {
		job, err := provider.FindByReference(ctx, printReference(r.OrderID, r.ArtistID))
		if errors.Is(err, ErrPrintJobNotFound) {
			if sameAccount {
				return nil
			}
			return fmt.Errorf("%w (%v)", ErrPrintNotStopped, err)
		}
		if err != nil {
			return err
		}
		r.follow(job)
	}
	err = provider.Cancel(ctx, r.Ref)
	if errors.Is(err, ErrPrintJobNotFound) {
		if sameAccount && r.State == domain.PrintDraft {
			return nil // deleted there
		}
		return fmt.Errorf("%w (%v)", ErrPrintNotStopped, err)
	}
	return err
}
