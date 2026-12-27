package app

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/almageste/graphorama/internal/domain"
)

// Automatic printing of a paid order (F-43).

// PrintRecord is what became of an order at a print provider.
type PrintRecord struct {
	PortfolioID domain.PortfolioID
	OrderID     domain.OrderID
	Provider    string
	// Ref is the identifier at the provider, empty until it has accepted the order.
	Ref           string
	State         domain.PrintState
	ProviderState string
	Shipments     []domain.Shipment
	// Problem says why the order could not be sent; empty if all is well.
	Problem  PrintProblem
	Attempts int
	// ClaimedAt: a sending is in progress since then.
	ClaimedAt *time.Time
	UpdatedAt time.Time
	// KeyHint is the end of the key it was sent with (PrintAccount.KeyHint): another account does not
	// know the order, which does not mean that it is cancelled. Without a Ref, an order whose reply was
	// lost may exist in that account; empty: nothing was created.
	KeyHint string
}

// PrintProblem is a cause of failure: “address:city,line1”, “file”, “product”, “key”, “refused”,
// “unavailable” (the order may exist nevertheless), “account” (the same, at another account) or
// “unstopped” (cancelled here, perhaps not at the provider).
type PrintProblem string

// Kind is the cause without its details.
func (p PrintProblem) Kind() string {
	kind, _, _ := strings.Cut(string(p), ":")
	return kind
}

// definitive tells whether nothing was created at the provider.
func (p PrintProblem) definitive() bool {
	switch p.Kind() {
	case "address", "file", "product", "key", "refused":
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
	// Claim atomically takes the sending of an order: true if the provider has not accepted it yet,
	// it is not cancelled, and no other sending is in progress (or its claim dates from before staleBefore). It creates
	// the record the first time. ErrOrderNotFound if the order is missing.
	Claim(ctx context.Context, portfolio domain.PortfolioID, order domain.OrderID, provider string, at, staleBefore time.Time) (PrintRecord, bool, error)
	// Sending notes, just before the call to the provider, that the order may exist in the account
	// r.KeyHint: known even if the server stops before Save. It clears the problem of the previous
	// try. ErrOrderChanged if r no longer holds the claim.
	Sending(ctx context.Context, r PrintRecord) error
	// Save updates a record and releases its claim.
	Save(ctx context.Context, r PrintRecord) error
	// Follow updates a record if its reference, its states and its parcels are still those of seen;
	// false otherwise: another notification came first.
	Follow(ctx context.Context, r, seen PrintRecord) (bool, error)
	// Find returns the record of an order; ErrNoPrintRecord if there is none.
	Find(ctx context.Context, portfolio domain.PortfolioID, order domain.OrderID, provider string) (PrintRecord, error)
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
	PrintFiles PrivateFileStore
	Clock      Clock
}

// PrintView is the automatic printing of an order for the admin.
type PrintView struct {
	// Items is the number of items the provider prints; 0: the order is printed by hand.
	Items int
	// Connected: the portfolio has an account at the provider.
	Connected bool
	// Record is nil if the order was never sent.
	Record *PrintRecord
	// Sending: a sending is in progress.
	Sending bool
}

func (uc PrintOrder) View(ctx context.Context, v OrderView) (PrintView, error) {
	out := PrintView{}
	for _, it := range v.Items {
		if it.Product.Provider == uc.Printing.Lab && it.Edition == nil {
			out.Items++
		}
	}
	rec, err := uc.Records.Find(ctx, v.Order.PortfolioID, v.Order.ID, uc.Printing.Lab)
	if err == nil {
		out.Record = &rec
		out.Sending = rec.ClaimedAt != nil && uc.Clock.Now().Sub(*rec.ClaimedAt) < printClaimTTL
	} else if !errors.Is(err, ErrNoPrintRecord) {
		return out, err
	}
	_, err = uc.Printing.Accounts.Find(ctx, v.Order.PortfolioID, uc.Printing.Lab)
	if err != nil && !errors.Is(err, ErrNoPrintAccount) {
		return out, err
	}
	out.Connected = err == nil
	return out, nil
}

// labItem is an item for the provider. Its reference is its position in the order.
type labItem struct {
	OrderItemView
	ref string
}

// items are the items of the order that the provider prints; all tells whether it prints them all. A
// photo or a product that cannot be read is an error: an order is never sent in part.
func (uc PrintOrder) items(ctx context.Context, o domain.Order) (items []labItem, all bool, err error) {
	for i, it := range o.Items {
		product, err := uc.Products.FindByID(ctx, o.PortfolioID, it.ProductID)
		if err != nil {
			return nil, false, fmt.Errorf("product %s: %w", it.ProductID, err)
		}
		// A limited print is not sent straight to the buyer: the artist numbers and signs it (F-74).
		if product.Provider != uc.Printing.Lab || it.Edition != nil {
			continue
		}
		photo, err := uc.Photos.FindByID(ctx, o.PortfolioID, it.PhotoID)
		if err != nil {
			return nil, false, fmt.Errorf("photo %s: %w", it.PhotoID, err)
		}
		items = append(items, labItem{OrderItemView{OrderItem: it, Photo: photo, Product: product}, strconv.Itoa(i + 1)})
	}
	return items, len(items) == len(o.Items), nil
}

// file returns an absolute signed link to the print file of an item (S-01).
func (uc PrintOrder) file(ctx context.Context, it labItem, base string) (string, error) {
	if it.Photo.PrintKey == "" || uc.PrintFiles == nil {
		return "", fmt.Errorf("photo %s: %w", it.PhotoID, ErrNoPrintFile)
	}
	u, err := uc.PrintFiles.SignedGetURL(ctx, it.Photo.PrintKey, MaxSignedURLTTL)
	if err != nil {
		return "", err
	}
	return AbsoluteURL(base, u), nil // local storage: the link only holds a path
}

// Execute sends the order if its portfolio has an account, unless it is already sent. It returns
// the record, nil if there is nothing to send; failed is true if this attempt met a new problem,
// which the photographer must know about. baseURL gives the public address of a portfolio.
func (uc PrintOrder) Execute(ctx context.Context, pid domain.PortfolioID, id domain.OrderID, baseURL func(domain.Portfolio) string) (rec *PrintRecord, failed bool, err error) {
	o, err := uc.Orders.FindByID(ctx, pid, id)
	if err != nil || o.Status != domain.OrderPaid {
		return nil, false, err
	}
	if items, _, err := uc.items(ctx, o); err != nil || len(items) == 0 {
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
	now := uc.Clock.Now()
	r, claimed, err := uc.Records.Claim(ctx, pid, id, uc.Printing.Lab, now, now.Add(-printClaimTTL))
	if err != nil || !claimed {
		return nil, false, err
	}
	// From here on, the claim must be released whatever happens to the request.
	saveCtx := context.WithoutCancel(ctx)
	job, sendErr := uc.send(ctx, o, &r, baseURL(p))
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
	}
	if err := uc.Records.Save(saveCtx, r); err != nil {
		return nil, false, errors.Join(sendErr, err)
	}
	if sendErr != nil {
		return &r, r.Problem != before, sendErr
	}
	return &r, false, uc.advance(saveCtx, o, r)
}

// follow copies the state of the provider into the record.
func (r *PrintRecord) follow(j PrintJob) {
	r.Ref, r.State, r.ProviderState, r.Shipments = j.Ref, j.State, clip(j.ProviderState, 60), j.Shipments
}

func (uc PrintOrder) send(ctx context.Context, before domain.Order, r *PrintRecord, base string) (PrintJob, error) {
	// Read again now that the claim holds: the order may have been cancelled, its address corrected.
	o, err := uc.Orders.FindByID(ctx, before.PortfolioID, before.ID)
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
	if r.Attempts > 1 {
		// The previous reply may have been lost: never print twice.
		job, err := provider.FindByReference(ctx, string(o.ID))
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
	req := PrintRequest{Reference: string(o.ID), Draft: account.Draft || o.Test, Currency: o.Currency, Shipping: o.Shipping, Email: o.CustomerEmail}
	if req.Shipping.Name == "" {
		req.Shipping.Name = o.CustomerName
	}
	items, _, err := uc.items(ctx, o)
	if err != nil {
		return PrintJob{}, err
	}
	for _, it := range items {
		if it.Product.ProviderRef == "" {
			return PrintJob{}, fmt.Errorf("product %s: %w", it.ProductID, ErrPrintProduct)
		}
		file, err := uc.file(ctx, it, base)
		if err != nil {
			return PrintJob{}, err
		}
		req.Items = append(req.Items, PrintItem{Reference: it.ref, Product: it.Product.ProviderRef, Quantity: it.Quantity, FileURL: file})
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
// care of all its items. An item printed by hand keeps the order in the hands of the photographer.
func (uc PrintOrder) advance(ctx context.Context, o domain.Order, r PrintRecord) error {
	if !r.State.Underway() {
		return nil
	}
	if _, all, err := uc.items(ctx, o); err != nil || !all {
		return err
	}
	steps := []domain.OrderStatus{domain.OrderSentToLab}
	if r.State.Left() {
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

// Confirm starts the printing of a draft, with fresh links to its files. The order may already be marked
// as sent to the lab, for its items printed elsewhere.
func (uc PrintOrder) Confirm(ctx context.Context, pid domain.PortfolioID, id domain.OrderID, baseURL func(domain.Portfolio) string) error {
	o, err := uc.Orders.FindByID(ctx, pid, id)
	if err != nil {
		return err
	}
	r, err := uc.Records.Find(ctx, pid, id, uc.Printing.Lab)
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
	items, _, err := uc.items(ctx, o)
	if err != nil {
		return err
	}
	for _, it := range items {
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
	r.UpdatedAt = uc.Clock.Now().UTC()
	done, err := uc.Records.Follow(ctx, r, seen)
	if err != nil {
		return err
	}
	if !done {
		// Cancelled or notified at the same time: what the provider says now decides.
		_, err := uc.follow(ctx, pid, id, func() (PrintJob, error) { return provider.Get(ctx, r.Ref) })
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
	r, err := uc.Records.Find(ctx, pid, id, uc.Printing.Lab)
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
	r, err := uc.Records.Find(ctx, pid, id, uc.Printing.Lab)
	if err != nil && !errors.Is(err, ErrNoPrintRecord) {
		return err
	}
	if r.State == domain.PrintDraft {
		return ErrPrintDraftWaiting
	}
	return nil
}

// Cancel stops the printing of an order that is about to be cancelled, and prevents any later sending.
// ErrPrintTooLate if it is already printed, ErrPrintUnavailable if the provider cannot tell or if a
// sending is in progress. With ErrPrintNotStopped the order can be cancelled, but the provider may
// still print it: the photographer must stop it there.
func (uc PrintOrder) Cancel(ctx context.Context, pid domain.PortfolioID, id domain.OrderID) (err error) {
	known, err := uc.concerned(ctx, pid, id)
	if err != nil || !known {
		return err
	}
	// The same claim as a sending: none can start until the order is cancelled.
	now := uc.Clock.Now()
	r, claimed, err := uc.Records.Claim(ctx, pid, id, uc.Printing.Lab, now, now.Add(-printClaimTTL))
	if err != nil {
		return err
	}
	saveCtx := context.WithoutCancel(ctx)
	if !claimed {
		if r, err = uc.Records.Find(ctx, pid, id, uc.Printing.Lab); err != nil {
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

// concerned tells whether the provider has, or could receive, something of the order.
func (uc PrintOrder) concerned(ctx context.Context, pid domain.PortfolioID, id domain.OrderID) (bool, error) {
	if _, err := uc.Records.Find(ctx, pid, id, uc.Printing.Lab); !errors.Is(err, ErrNoPrintRecord) {
		return err == nil, err
	}
	if _, err := uc.Printing.Accounts.Find(ctx, pid, uc.Printing.Lab); err != nil {
		if errors.Is(err, ErrNoPrintAccount) {
			return false, nil
		}
		return false, err
	}
	o, err := uc.Orders.FindByID(ctx, pid, id)
	if err != nil {
		return false, err
	}
	items, _, err := uc.items(ctx, o)
	return len(items) > 0, err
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
		job, err := provider.FindByReference(ctx, string(r.OrderID))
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
