package app

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/almageste/graphorama/internal/domain"
)

// Ordering prints (F-40): direct purchase from the photo page, or cart (Q-03).

var (
	// ErrSalesClosed: no payment method is configured.
	ErrSalesClosed = errors.New("online sales are not open")
	// ErrProductNotOffered: the product is not (or no longer) offered for this photo.
	ErrProductNotOffered = errors.New("this size is not offered for this photo")
	// ErrEmptyCart: the cart is empty.
	ErrEmptyCart = errors.New("the cart is empty")
	// ErrCartTooLarge: the cart exceeds domain.MaxCartLines items.
	ErrCartTooLarge = errors.New("the cart holds too many items")
	// ErrOneCopy: an order holds one print of an edition at most (F-72).
	ErrOneCopy = errors.New("an order holds one print of a limited edition at most")
	// ErrTooManyReservations: the visitor already holds too many prints of the edition (F-72).
	ErrTooManyReservations = errors.New("too many prints of this edition held by the same visitor")
)

// CheckoutSuccessPath is the return page after payment; {CHECKOUT_SESSION_ID} is replaced with the
// payment reference (Stripe's convention, followed by the others).
const CheckoutSuccessPath = "/thanks?order={CHECKOUT_SESSION_ID}"

// CartLine is an item requested by the visitor: a photo, a size, a quantity. Without a photo, the
// product is the one of a book. The price is not part of it: it always comes from the catalog.
type CartLine struct {
	PhotoSlug string
	Product   domain.ProductID
	Quantity  int
}

// CartItem is a checked item: published photo, size sold online for it; or published book.
type CartItem struct {
	Photo domain.Photo
	// Book is nil for a photo.
	Book     *domain.Book
	Product  domain.Product
	Quantity int
	// Edition is nil for a free size (F-70).
	Edition *domain.EditionRegister
}

// Title is the title of the photo or of the book.
func (i CartItem) Title() string {
	if i.Book != nil {
		return i.Book.Title
	}
	return i.Photo.Title
}

// AmountCents is the price of the item (unit price × quantity).
func (i CartItem) AmountCents() int { return i.Product.PriceCents * i.Quantity }

// MergeCartLines groups the lines of the same photo in the same size, in the order they first
// appear. Quantities add up without a bound: the check comes later.
func MergeCartLines(lines []CartLine) []CartLine {
	out := make([]CartLine, 0, len(lines))
	at := map[CartLine]int{}
	for _, l := range lines {
		key := CartLine{PhotoSlug: l.PhotoSlug, Product: l.Product}
		if i, ok := at[key]; ok {
			out[i].Quantity += l.Quantity
			continue
		}
		at[key] = len(out)
		out = append(out, l)
	}
	return out
}

// resolveCartLine checks an item: ErrPhotoNotFound or ErrBookNotFound (missing or not published),
// ErrProductNotOffered or domain.ErrInvalidQuantity.
func resolveCartLine(ctx context.Context, photos PhotoRepository, editions EditionRepository, books BookRepository, pid domain.PortfolioID, l CartLine) (CartItem, error) {
	if l.Quantity < 1 || l.Quantity > domain.MaxOrderQuantity {
		return CartItem{}, fmt.Errorf("%d: %w", l.Quantity, domain.ErrInvalidQuantity)
	}
	if l.PhotoSlug == "" {
		if books == nil {
			return CartItem{}, ErrBookNotFound
		}
		b, err := books.FindByProduct(ctx, pid, l.Product)
		switch {
		case err != nil:
			return CartItem{}, err
		case !b.Published:
			return CartItem{}, ErrBookNotFound
		case !b.SoldOnline():
			return CartItem{}, ErrProductNotOffered
		}
		return CartItem{Book: &b, Product: b.Product, Quantity: l.Quantity}, nil
	}
	photo, err := photos.FindPublishedBySlug(ctx, pid, l.PhotoSlug)
	if err != nil {
		return CartItem{}, err
	}
	products, err := photos.ActiveProductsOf(ctx, pid, photo.ID)
	if err != nil {
		return CartItem{}, err
	}
	for _, p := range products {
		if p.ID == l.Product && p.SoldOnline() {
			e, err := editionOf(ctx, editions, pid, photo.ID, p.ID)
			if err == nil && e == nil && p.Kind == domain.ProductNumbered {
				return CartItem{}, ErrProductNotOffered
			}
			return CartItem{Photo: photo, Product: p, Quantity: l.Quantity, Edition: e}, err
		}
	}
	return CartItem{}, ErrProductNotOffered
}

// unavailable reports an item that can no longer (or never could) be ordered, without a failure.
func unavailable(err error) bool {
	return errors.Is(err, ErrPhotoNotFound) || errors.Is(err, ErrBookNotFound) || errors.Is(err, ErrProductNotOffered) || errors.Is(err, domain.ErrInvalidQuantity)
}

// CartView is the checked content of a cart.
type CartView struct {
	Items []CartItem
	// Lines are the lines kept, to write back to the visitor's cart.
	Lines []CartLine
	// Dropped counts the items removed: hidden photo, withdrawn size, cart too long.
	Dropped int
	// TotalCents is the price of the items, without Shipping (F-80).
	TotalCents int
	Shipping   domain.ShippingCost
	Currency   string
}

// ShowCart checks a visitor's cart: duplicate lines are grouped (bounded quantity), items that can
// no longer be ordered are removed and counted.
type ShowCart struct {
	Photos PhotoRepository
	// Editions gives the limited sizes; nil: every size is free.
	Editions EditionRepository
	// Books are the photo books; nil: none is sold.
	Books BookRepository
	// Payments tells whether the sales are in test mode; nil: real sales.
	Payments Payments
	// Shipping gives the shipping costs (F-80); nil: none.
	Shipping ShippingGroupRepository
}

// salesInTest tells whether the payments of the portfolio move no real money: the test sales have
// their own numbers. An account that cannot be read is not a test account.
func salesInTest(ctx context.Context, payments Payments, pid domain.PortfolioID) bool {
	if payments == nil {
		return false
	}
	p, err := payments.For(ctx, pid)
	return err == nil && p.TestMode()
}

func (uc ShowCart) Execute(ctx context.Context, pid domain.PortfolioID, lines []CartLine) (CartView, error) {
	var v CartView
	for _, l := range MergeCartLines(lines) {
		l.Quantity = min(l.Quantity, domain.MaxOrderQuantity)
		if len(v.Items) == domain.MaxCartLines {
			v.Dropped++
			continue
		}
		item, err := resolveCartLine(ctx, uc.Photos, uc.Editions, uc.Books, pid, l)
		if unavailable(err) || (err == nil && v.Currency != "" && item.Product.Currency != v.Currency) {
			v.Dropped++
			continue
		}
		if err != nil {
			return CartView{}, err
		}
		if e := item.Edition; e != nil {
			// The last print may be held by the payment page that this visitor just left: it stays in
			// the cart, the payment will tell.
			if e.ClosedAt != nil || e.Left(salesInTest(ctx, uc.Payments, pid)) == 0 {
				v.Dropped++
				continue
			}
			item.Quantity, l.Quantity = 1, 1
		}
		v.Currency = item.Product.Currency
		v.Items = append(v.Items, item)
		v.Lines = append(v.Lines, l)
		v.TotalCents += item.AmountCents()
	}
	shipping, err := shippingOf(ctx, uc.Shipping, pid)
	if err != nil {
		return CartView{}, err
	}
	v.Shipping = shipping(shippedItems(v.Items)...)
	return v, nil
}

// CheckoutInput is the visitor's request: one item (direct purchase) or their cart.
type CheckoutInput struct {
	Lines []CartLine
	// BaseURL is the public address of the portfolio, without a final “/”.
	BaseURL string
	// CancelPath is the return page if the visitor gives up the payment (“/cart”).
	CancelPath string
	// FromCart: the “Thanks” page will empty the cart (“cart” parameter of the address).
	FromCart bool
	// Locale is the language of the portfolio (F-55).
	Locale domain.Locale
	// ShippingLabel names the shipping costs on the payment page.
	ShippingLabel string
	// Buyer is a random identifier of the browser: all its payment pages
	// together hold one copy of a limited print.
	Buyer string
	// MayReserve tells whether this visitor can hold one more print of an edition; nil: no bound.
	MayReserve func(domain.EditionID) bool
}

// StartCheckout opens the payment page for items offered for published photos, and for books.
type StartCheckout struct {
	Photos PhotoRepository
	// Editions gives the limited sizes; nil: every size is free.
	Editions EditionRepository
	// Books are the photo books; nil: none is sold.
	Books    BookRepository
	Images   PublicFileStore
	Payments Payments
	// Holds prevents photos and products from being deleted while the payment is open.
	Holds OrderRepository
	Clock Clock
	// IDs names the reservations of the limited prints; without it, they are not sold.
	IDs IDGenerator
	// Shipping gives the shipping costs (F-80); nil: none.
	Shipping ShippingGroupRepository
}

// ShippingRates returns the shipping costs of the portfolio, for a page that shows them.
func (uc StartCheckout) ShippingRates(ctx context.Context, pid domain.PortfolioID) (Shipping, error) {
	return shippingOf(ctx, uc.Shipping, pid)
}

// Stock describes the prints of an edition for a visitor (F-71).
type Stock struct {
	// Left has no owner yet; Available is what remains once the open payment pages are counted.
	Left, Available int
}

// Stock returns a function that counts the prints left in the editions of a portfolio.
func (uc StartCheckout) Stock(ctx context.Context, pid domain.PortfolioID) func(domain.EditionRegister) Stock {
	test := salesInTest(ctx, uc.Payments, pid)
	return func(e domain.EditionRegister) Stock {
		s := Stock{Left: e.Left(test)}
		if s.Available = s.Left; uc.Clock != nil {
			s.Available = e.Available(test, uc.Clock.Now())
		}
		return s
	}
}

// CheckoutLifetime: how long the payment page can be paid (Stripe requires at least 30 minutes; one
// more minute absorbs a clock difference).
const CheckoutLifetime = 31 * time.Minute

// checkoutHoldMargin: the photo stays protected a little after expiry, until the payment
// notification arrives.
const checkoutHoldMargin = 10 * time.Minute

// ReservationTime is how long an unpaid payment page holds a limited print (F-72).
const ReservationTime = CheckoutLifetime + checkoutHoldMargin

// Execute returns ErrEmptyCart, ErrCartTooLarge, or the error of the first refused item
// (ErrPhotoNotFound, ErrBookNotFound, ErrProductNotOffered, domain.ErrInvalidQuantity, ErrOneCopy, and for a limited
// edition domain.ErrEditionSoldOut, ErrEditionReserved, ErrEditionClosed or
// ErrTooManyReservations).
func (uc StartCheckout) Execute(ctx context.Context, pid domain.PortfolioID, in CheckoutInput) (CheckoutSession, error) {
	if uc.Payments == nil {
		return CheckoutSession{}, ErrSalesClosed
	}
	provider, err := uc.Payments.For(ctx, pid)
	if err != nil {
		return CheckoutSession{}, err
	}
	lines := MergeCartLines(in.Lines)
	switch {
	case len(lines) == 0:
		return CheckoutSession{}, ErrEmptyCart
	case len(lines) > domain.MaxCartLines:
		return CheckoutSession{}, ErrCartTooLarge
	}
	success := in.BaseURL + CheckoutSuccessPath
	if in.FromCart {
		success += "&cart=empty"
	}
	req := CheckoutRequest{Portfolio: pid, SuccessURL: success, CancelURL: in.BaseURL + in.CancelPath, Locale: in.Locale}
	var editions []domain.EditionID
	var shipped []domain.ShippedItem
	for _, l := range lines {
		item, err := resolveCartLine(ctx, uc.Photos, uc.Editions, uc.Books, pid, l)
		if err != nil {
			return CheckoutSession{}, err
		}
		if item.Edition != nil {
			switch {
			case uc.Clock == nil || uc.IDs == nil:
				return CheckoutSession{}, ErrProductNotOffered
			case item.Quantity > 1:
				return CheckoutSession{}, ErrOneCopy
			}
			editions = append(editions, item.Edition.ID)
		}
		// A payment page has a single currency.
		if req.Currency != "" && item.Product.Currency != req.Currency {
			return CheckoutSession{}, fmt.Errorf("%s: currency %s: %w", item.Product.Label, item.Product.Currency, ErrProductNotOffered)
		}
		req.Currency = item.Product.Currency
		ci := CheckoutItem{Photo: item.Photo.ID, Product: item.Product.ID, Label: item.Title() + " · " + item.Product.Label,
			Quantity: item.Quantity, UnitAmountCents: item.Product.PriceCents, Limited: item.Edition != nil}
		picture := item.Photo
		if item.Book != nil {
			cover, _ := item.Book.Cover()
			picture = cover.Photo()
		}
		if sizes := picture.WebSizes(); uc.Images != nil && len(sizes) > 0 {
			if u, err := uc.Images.PublicURL(domain.WebKey(picture.WebKeyPrefix, sizes[0])); err == nil {
				ci.ImageURL = AbsoluteURL(in.BaseURL, u)
			}
		}
		req.Items = append(req.Items, ci)
		shipped = append(shipped, domain.ShippedItem{Product: item.Product, Quantity: item.Quantity})
	}
	shipping, err := uc.ShippingRates(ctx, pid)
	if err != nil {
		return CheckoutSession{}, err
	}
	if cost := shipping(shipped...); cost.Charged {
		req.ShippingCents, req.ShippingLabel = cost.Cents, in.ShippingLabel
	}
	if uc.Clock != nil {
		req.ExpiresAt = uc.Clock.Now().Add(CheckoutLifetime)
	}
	if len(editions) == 0 {
		if err := uc.hold(ctx, req); err != nil {
			return CheckoutSession{}, err
		}
		return provider.CreateCheckout(ctx, req)
	}
	// A delayed payment could be confirmed long after the reservation: card only (F-72).
	req.CardOnly, req.Reservation = true, domain.ReservationID(uc.IDs.NewID())
	x := domain.EditionReservation{ID: req.Reservation, Buyer: in.Buyer, Test: provider.TestMode(), ExpiresAt: req.ExpiresAt.Add(checkoutHoldMargin)}
	for i, id := range editions {
		if _, err := uc.Editions.Change(ctx, pid, id, func(r *domain.EditionRegister) error {
			now := uc.Clock.Now()
			again := slices.ContainsFunc(r.Reservations, func(o domain.EditionReservation) bool {
				return o.Buyer != "" && o.Buyer == x.Buyer && o.ExpiresAt.After(now)
			})
			if err := r.Reserve(x, now); err != nil {
				return err
			}
			if !again && in.MayReserve != nil && !in.MayReserve(id) {
				return ErrTooManyReservations
			}
			return nil
		}); err != nil {
			return CheckoutSession{}, errors.Join(err, uc.cancelReservation(ctx, pid, editions[:i], x.ID))
		}
	}
	if err := uc.hold(ctx, req); err != nil {
		return CheckoutSession{}, errors.Join(err, uc.cancelReservation(ctx, pid, editions, x.ID))
	}
	session, err := provider.CreateCheckout(ctx, req)
	if err != nil {
		return CheckoutSession{}, errors.Join(err, uc.cancelReservation(ctx, pid, editions, x.ID))
	}
	session.Reserved = true
	return session, nil
}

// hold protects the photos and the products before the payment opens: a photo deleted during the
// payment would leave money collected with no possible order. A refused purchase holds nothing.
func (uc StartCheckout) hold(ctx context.Context, req CheckoutRequest) error {
	if uc.Holds == nil || req.ExpiresAt.IsZero() {
		return nil
	}
	for _, it := range req.Items {
		if err := uc.Holds.HoldForCheckout(ctx, req.Portfolio, it.Photo, it.Product, req.ExpiresAt.Add(checkoutHoldMargin)); err != nil {
			return err
		}
	}
	return nil
}

// cancelReservation frees the prints of a payment page that did not open, even if the visitor left.
func (uc StartCheckout) cancelReservation(ctx context.Context, pid domain.PortfolioID, editions []domain.EditionID, id domain.ReservationID) error {
	var errs []error
	for _, e := range editions {
		_, err := uc.Editions.Change(context.WithoutCancel(ctx), pid, e, func(r *domain.EditionRegister) error {
			r.CancelReservation(id)
			return nil
		})
		errs = append(errs, err)
	}
	return errors.Join(errs...)
}
