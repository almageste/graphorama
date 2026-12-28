package app

import (
	"context"
	"errors"

	"github.com/almageste/graphorama/internal/domain"
)

// ---- Automatic printing (F-43, F-45) ----

// PrintRequest is an order for a print provider.
type PrintRequest struct {
	// Reference is the identifier of the order on our side: it finds the order again if the reply
	// of the provider was lost (FindByReference).
	Reference string
	// Draft: nothing is printed nor billed until Confirm.
	Draft    bool
	Currency string
	Items    []PrintItem
	Shipping domain.Address
	// Email of the buyer, for the carrier.
	Email string
}

// PrintItem is an item to print.
type PrintItem struct {
	// Reference is unique within the order.
	Reference string
	// Product is the reference of the product at the provider (Product.ProviderRef).
	Product  string
	Quantity int
	// FileURL is a signed link to the print file (S-01: 15 minutes at most).
	FileURL string
	// Pages counts the pages of the PDF of a book (F-44); 0: a single image.
	Pages int
}

// PrintJob is an order known by the print provider.
type PrintJob struct {
	// Ref is its identifier at the provider, Reference the one on our side.
	Ref, Reference string
	State          domain.PrintState
	// ProviderState is the state in the words of the provider, for the log and the admin.
	ProviderState string
	Shipments     []domain.Shipment
}

// PrintProvider prints and ships orders.
type PrintProvider interface {
	// Name is the one of the products it prints (“gelato”, domain.PrintLabs).
	Name() string
	// Check tells whether the key is accepted.
	Check(ctx context.Context) error
	// CheckProduct tells whether the product exists and prints a file; ErrPrintProduct otherwise.
	CheckProduct(ctx context.Context, product string) error
	// Countries tells, by item reference, in which country (ISO 3166-1, two letters) the order would be
	// printed now (F-77). It creates nothing. ErrPrintRefused if an item cannot be delivered.
	Countries(ctx context.Context, req PrintRequest) (map[string]string, error)
	// Create sends an order. With ErrPrintUnavailable the order may exist nevertheless: look for
	// it with FindByReference before trying again. ErrPrintAddress and ErrPrintRefused never
	// create anything.
	Create(ctx context.Context, req PrintRequest) (PrintJob, error)
	// FindByReference returns the order sent under this reference, except a cancelled one;
	// ErrPrintJobNotFound if there is none.
	FindByReference(ctx context.Context, reference string) (PrintJob, error)
	// Get reads an order; ErrPrintJobNotFound if it is unknown.
	Get(ctx context.Context, ref string) (PrintJob, error)
	// Confirm starts the printing of a draft, with fresh links to its files (by item reference).
	// ErrPrintTooLate if it is no longer a draft.
	Confirm(ctx context.Context, ref string, files map[string]string) (PrintJob, error)
	// Cancel cancels an order or deletes a draft; ErrPrintTooLate once printed.
	Cancel(ctx context.Context, ref string) error
	// ParseWebhook checks the signature of a notification (S-06) and returns the order it is about;
	// empty for an event without follow-up. A notification is only a hint: read the order with Get,
	// since an old one can come back. ErrInvalidWebhook if the signature is wrong,
	// ErrUnexpectedPrint if the content is unreadable.
	ParseWebhook(payload []byte, signature string) (ref string, err error)
}

var (
	// ErrPrintUnavailable: provider unreachable or failing.
	ErrPrintUnavailable = errors.New("print provider unavailable at the moment")
	ErrPrintKey         = errors.New("key refused by the print provider")
	ErrPrintProduct     = errors.New("unknown product at the print provider")
	// ErrPrintRefused: the provider refused the content of the order.
	ErrPrintRefused     = errors.New("order refused by the print provider")
	ErrPrintJobNotFound = errors.New("order unknown to the print provider")
	ErrPrintTooLate     = errors.New("too late for this print order")
	ErrUnexpectedPrint  = errors.New("print notification with unexpected content")
	// ErrPrintAddress is matched by every PrintAddressError.
	ErrPrintAddress = errors.New("delivery address refused by the print provider")
)

// PrintAddressError names the parts of an address that the provider cannot take: they are never cut,
// the photographer corrects them.
type PrintAddressError struct {
	// Fields among “name”, “line1”, “line2”, “postal_code”, “city”, “country”, “email”.
	Fields []string
}

func (e *PrintAddressError) Error() string {
	s := ErrPrintAddress.Error() + ":"
	for _, f := range e.Fields {
		s += " " + f
	}
	return s
}

func (e *PrintAddressError) Is(target error) bool { return target == ErrPrintAddress }
