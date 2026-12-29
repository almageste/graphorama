package app

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/almageste/graphorama/internal/domain"
)

// TrackOrder prepares the page where the buyer follows their order (F-46). Whoever has the link reads
// it: it holds no name, no address and no file.
type TrackOrder struct {
	Orders OrderRepository
	Photos PhotoRepository
	Books  BookRepository // nil: no book
	// Records gives the parcels of the print provider Lab; nil: every order is printed by hand.
	Records PrintRecordRepository
	Lab     string
}

// TrackedOrder is what the buyer sees. It leaves the order itself out, so that no template can show
// what it holds.
type TrackedOrder struct {
	Reference string
	Status    domain.OrderStatus
	Steps     []TrackedStep
	Items     []TrackedItem
	Shipments []domain.Shipment
}

// TrackedItem is an item; Photo and Book are nil if it is no longer published.
type TrackedItem struct {
	Title, Product string
	Quantity       int
	Photo          *domain.Photo
	Book           *domain.Book
	// Edition is set for a print of a limited edition (F-72).
	Edition *domain.OrderEdition
}

const maxTrackingToken = 100

// TrackingPath is the path of the tracking page of an order.
func TrackingPath(o domain.Order) string { return "/orders/" + o.TrackingToken }

// Execute returns ErrOrderNotFound for an unknown token, of another portfolio included.
func (uc TrackOrder) Execute(ctx context.Context, pid domain.PortfolioID, token string) (TrackedOrder, error) {
	if token == "" || len(token) > maxTrackingToken || strings.ContainsFunc(token, func(r rune) bool { return r <= ' ' || r > '~' }) {
		return TrackedOrder{}, ErrOrderNotFound
	}
	o, err := uc.Orders.FindByTracking(ctx, pid, token)
	if err != nil {
		return TrackedOrder{}, err
	}
	out := TrackedOrder{Reference: o.Reference(), Status: o.Status}
	delivered := false
	if uc.Records != nil && o.Status != domain.OrderCancelled {
		// The parcel of an author is not the one of the buyer (F-74).
		r, err := uc.Records.Find(ctx, pid, o.ID, "", uc.Lab)
		if err != nil && !errors.Is(err, ErrNoPrintRecord) {
			return TrackedOrder{}, err
		}
		out.Shipments = r.Shipments
		delivered = r.State == domain.PrintDelivered && o.Status == domain.OrderShipped &&
			!slices.ContainsFunc(o.Items, func(it domain.OrderItem) bool { return it.Edition != nil })
	}
	out.Steps = trackedSteps(o, delivered)
	for _, it := range o.Items {
		item := TrackedItem{Title: it.PhotoTitle, Product: it.ProductLabel, Quantity: it.Quantity, Edition: it.Edition}
		if it.PhotoID == "" {
			if uc.Books != nil {
				b, err := uc.Books.FindByProduct(ctx, pid, it.ProductID)
				if err != nil && !errors.Is(err, ErrBookNotFound) {
					return TrackedOrder{}, err
				}
				if err == nil && b.Published {
					item.Book = &b
				}
			}
			out.Items = append(out.Items, item)
			continue
		}
		photo, err := uc.Photos.FindByID(ctx, pid, it.PhotoID)
		if err != nil && !errors.Is(err, ErrPhotoNotFound) {
			return TrackedOrder{}, err
		}
		if err == nil && photo.Status == domain.PhotoPublished {
			item.Photo = &photo
		}
		out.Items = append(out.Items, item)
	}
	return out, nil
}

// TrackedStep is a step of an order: paid, sent to the lab, shipped, delivered, or cancelled.
type TrackedStep struct {
	Kind string
	Done bool
	// At is nil for a step to come, and for the delivery, whose date is not known.
	At *time.Time
}

// Kinds of steps.
const (
	StepPaid      = "paid"
	StepLab       = "lab"
	StepShipped   = "shipped"
	StepDelivered = "delivered"
	StepCancelled = "cancelled"
)

func trackedSteps(o domain.Order, delivered bool) []TrackedStep {
	step := func(kind string, at *time.Time) TrackedStep { return TrackedStep{Kind: kind, Done: at != nil, At: at} }
	steps := []TrackedStep{step(StepPaid, &o.CreatedAt)}
	if o.CancelledAt != nil {
		return append(steps, step(StepCancelled, o.CancelledAt))
	}
	steps = append(steps, step(StepLab, o.SentToLabAt), step(StepShipped, o.ShippedAt))
	if delivered {
		steps = append(steps, TrackedStep{Kind: StepDelivered, Done: true})
	}
	return steps
}
