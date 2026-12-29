package app

import (
	"context"
	"errors"
	"fmt"

	"github.com/almageste/graphorama/internal/domain"
)

// Recording of a paid order, on receiving the provider's webhook (F-41, S-06).

// ErrPaymentTarget: the payment designates a photo or a product missing from the portfolio. The
// order cannot be recorded; the payment stays with the provider.
var ErrPaymentTarget = errors.New("payment without a matching photo or product")

// RecordPayment checks a payment notification and creates the order. The same notification received
// several times (the provider retries) creates a single order.
type RecordPayment struct {
	Payments Payments
	Orders   OrderRepository
	Photos   PhotoRepository
	Products ProductRepository
	Books    BookRepository // nil: no book
	IDs      IDGenerator
	Clock    Clock
	// Artists gives the author of a limited print (F-74); nil: no artist.
	Artists ArtistRepository
	// Editions gives the limited sizes (F-72); nil: every size is free.
	Editions EditionRepository
}

// PaymentResult describes how a notification was handled.
type PaymentResult struct {
	// Order is the order of the payment, empty for an event with no follow-up.
	Order domain.Order
	// Created is true if the order has just been created, false if it already existed.
	Created bool
}

// Execute handles a notification received at the address e. ErrNoPaymentAccount if this address does
// not exist.
func (uc RecordPayment) Execute(ctx context.Context, e PaymentEndpoint, payload []byte, signature string) (PaymentResult, error) {
	provider, err := uc.Payments.ForEndpoint(ctx, e)
	if err != nil {
		return PaymentResult{}, err
	}
	p, paid, err := provider.ParseWebhook(payload, signature)
	if err != nil || !paid {
		return PaymentResult{}, err
	}
	// The owner of an account can sign whatever they want with it: it only creates orders in their
	// own portfolio (F-51). This is not an error, one account may serve two portfolios: each address
	// then receives the payments of both, and keeps its own.
	if e.Portfolio != "" && p.Portfolio != e.Portfolio {
		return PaymentResult{}, nil
	}
	if existing, err := uc.Orders.FindByPayment(ctx, p.Portfolio, p.Provider, p.Ref); err == nil {
		return PaymentResult{Order: existing}, nil
	} else if !errors.Is(err, ErrOrderNotFound) {
		return PaymentResult{}, err
	}
	if len(p.Items) == 0 || len(p.Items) > domain.MaxCartLines {
		return PaymentResult{}, fmt.Errorf("%s %s: %d items: %w", p.Provider, p.Ref, len(p.Items), ErrUnexpectedPayment)
	}
	items := make([]domain.OrderItem, 0, len(p.Items))
	for _, it := range p.Items {
		if it.Photo == "" {
			item, err := uc.book(ctx, p.Portfolio, it)
			if err != nil {
				return PaymentResult{}, fmt.Errorf("%s %s, book %s: %w (%v)", p.Provider, p.Ref, it.Product, ErrPaymentTarget, err)
			}
			items = append(items, item)
			continue
		}
		// The photo may have been hidden since the purchase: the order is honored anyway.
		photo, err := uc.Photos.FindByID(ctx, p.Portfolio, it.Photo)
		if err != nil {
			return PaymentResult{}, fmt.Errorf("%s %s, photo %s: %w (%v)", p.Provider, p.Ref, it.Photo, ErrPaymentTarget, err)
		}
		product, err := uc.Products.FindByID(ctx, p.Portfolio, it.Product)
		if err != nil {
			return PaymentResult{}, fmt.Errorf("%s %s, product %s: %w (%v)", p.Provider, p.Ref, it.Product, ErrPaymentTarget, err)
		}
		item := domain.OrderItem{PhotoID: it.Photo, ProductID: it.Product, Quantity: it.Quantity,
			UnitAmountCents: it.UnitAmountCents, PhotoTitle: photo.Title, ProductLabel: product.Label}
		// A size that was still free when the payment page opened was not sold as a numbered print, even
		// if it became an edition since, or if the cart holds a limited print too.
		if it.Limited {
			e, err := editionOf(ctx, uc.Editions, p.Portfolio, it.Photo, it.Product)
			if err != nil {
				return PaymentResult{}, err
			}
			if e != nil {
				author, err := authorOf(ctx, uc.Artists, photo)
				if err != nil {
					return PaymentResult{}, err
				}
				item.Edition = &domain.OrderEdition{ID: e.ID, CopyID: domain.CopyID(uc.IDs.NewID()), Size: e.Size}
				if author != nil {
					item.Edition.ArtistID = author.ID
				}
			}
		}
		items = append(items, item)
	}
	// The texts entered by the buyer at the provider are bounded: they come back in the admin and
	// in the photographer's email.
	p.CustomerName, p.CustomerEmail = customerText(p.CustomerName), customerText(p.CustomerEmail)
	a := &p.Shipping
	a.Name, a.Line1, a.Line2 = customerText(a.Name), customerText(a.Line1), customerText(a.Line2)
	a.PostalCode, a.City, a.Country = customerText(a.PostalCode), customerText(a.City), customerText(a.Country)
	o := domain.Order{
		ID: domain.OrderID(uc.IDs.NewID()), PortfolioID: p.Portfolio,
		Items:       items,
		AmountCents: p.AmountCents, ShippingCents: p.ShippingCents, Currency: p.Currency, Status: domain.OrderPaid,
		PaymentProvider: p.Provider, PaymentRef: p.Ref, Test: p.Test, Reservation: p.Reservation,
		CustomerName: p.CustomerName, CustomerEmail: p.CustomerEmail, Shipping: p.Shipping,
		CreatedAt: uc.Clock.Now().UTC(),
	}
	created, err := uc.Orders.Create(ctx, o)
	if errors.Is(err, ErrDuplicateOrder) {
		// Two simultaneous notifications: the other one created the order.
		existing, ferr := uc.Orders.FindByPayment(ctx, p.Portfolio, p.Provider, p.Ref)
		if ferr != nil {
			return PaymentResult{}, err
		}
		return PaymentResult{Order: existing}, nil
	}
	if err != nil {
		return PaymentResult{}, err
	}
	return PaymentResult{Order: created, Created: true}, nil
}

// book reads the item of a book. It may have been hidden since the purchase, like a photo.
func (uc RecordPayment) book(ctx context.Context, pid domain.PortfolioID, it PaymentItem) (domain.OrderItem, error) {
	if uc.Books == nil {
		return domain.OrderItem{}, ErrBookNotFound
	}
	b, err := uc.Books.FindByProduct(ctx, pid, it.Product)
	return domain.OrderItem{ProductID: it.Product, Quantity: it.Quantity, UnitAmountCents: it.UnitAmountCents,
		PhotoTitle: b.Title, ProductLabel: b.Product.Label}, err
}

// ShowThanks prepares the summary of the “Thanks” page from the payment reference. ErrOrderNotFound
// until the webhook has arrived.
type ShowThanks struct {
	Orders   OrderRepository
	Photos   PhotoRepository
	Products ProductRepository
	Books    BookRepository // nil: no book
	// Provider is the name of the provider that gives the references (“stripe”).
	Provider string
}

func (uc ShowThanks) Execute(ctx context.Context, pid domain.PortfolioID, ref string) (OrderView, error) {
	if uc.Provider == "" || ref == "" || len(ref) > 255 {
		return OrderView{}, ErrOrderNotFound
	}
	o, err := uc.Orders.FindByPayment(ctx, pid, uc.Provider, ref)
	if err != nil {
		return OrderView{}, err
	}
	return newOrderReader(uc.Photos, uc.Products, uc.Books).view(ctx, o), nil
}

// MaxCustomerField bounds each text entered by the buyer (name, address line, email).
const MaxCustomerField = 200

// customerText puts a buyer's text on one line and bounds it.
func customerText(s string) string { return clip(s, MaxCustomerField) }
