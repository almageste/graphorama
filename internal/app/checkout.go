package app

import (
	"cmp"
	"context"
	"errors"
	"fmt"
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
)

// CheckoutSuccessPath is the return page after payment; {CHECKOUT_SESSION_ID} is replaced with the
// payment reference (Stripe's convention, followed by the others).
const CheckoutSuccessPath = "/thanks?order={CHECKOUT_SESSION_ID}"

// CartLine is an item requested by the visitor: a photo, a size, a quantity. The price is not part
// of it: it always comes from the catalog.
type CartLine struct {
	PhotoSlug string
	Product   domain.ProductID
	Quantity  int
}

// CartItem is a checked item: published photo, size sold online for it.
type CartItem struct {
	Photo    domain.Photo
	Product  domain.Product
	Quantity int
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

// resolveCartLine checks an item: ErrPhotoNotFound (photo missing or not published),
// ErrProductNotOffered or domain.ErrInvalidQuantity.
func resolveCartLine(ctx context.Context, photos PhotoRepository, editions EditionRepository, pid domain.PortfolioID, l CartLine) (CartItem, error) {
	if l.Quantity < 1 || l.Quantity > domain.MaxOrderQuantity {
		return CartItem{}, fmt.Errorf("%d: %w", l.Quantity, domain.ErrInvalidQuantity)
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
			// A limited size is not ordered like a free one (F-70).
			if e, err := editionOf(ctx, editions, pid, photo.ID, p.ID); err != nil || e != nil {
				return CartItem{}, cmp.Or(err, ErrProductNotOffered)
			}
			return CartItem{Photo: photo, Product: p, Quantity: l.Quantity}, nil
		}
	}
	return CartItem{}, ErrProductNotOffered
}

// unavailable reports an item that can no longer (or never could) be ordered, without a failure.
func unavailable(err error) bool {
	return errors.Is(err, ErrPhotoNotFound) || errors.Is(err, ErrProductNotOffered) || errors.Is(err, domain.ErrInvalidQuantity)
}

// CartView is the checked content of a cart.
type CartView struct {
	Items []CartItem
	// Lines are the lines kept, to write back to the visitor's cart.
	Lines []CartLine
	// Dropped counts the items removed: hidden photo, withdrawn size, cart too long.
	Dropped    int
	TotalCents int
	Currency   string
}

// ShowCart checks a visitor's cart: duplicate lines are grouped (bounded quantity), items that can
// no longer be ordered are removed and counted.
type ShowCart struct {
	Photos PhotoRepository
	// Editions gives the limited sizes; nil: every size is free.
	Editions EditionRepository
}

func (uc ShowCart) Execute(ctx context.Context, pid domain.PortfolioID, lines []CartLine) (CartView, error) {
	var v CartView
	for _, l := range MergeCartLines(lines) {
		l.Quantity = min(l.Quantity, domain.MaxOrderQuantity)
		if len(v.Items) == domain.MaxCartLines {
			v.Dropped++
			continue
		}
		item, err := resolveCartLine(ctx, uc.Photos, uc.Editions, pid, l)
		if unavailable(err) || (err == nil && v.Currency != "" && item.Product.Currency != v.Currency) {
			v.Dropped++
			continue
		}
		if err != nil {
			return CartView{}, err
		}
		v.Currency = item.Product.Currency
		v.Items = append(v.Items, item)
		v.Lines = append(v.Lines, l)
		v.TotalCents += item.AmountCents()
	}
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
}

// StartCheckout opens the payment page for items offered for published photos.
type StartCheckout struct {
	Photos PhotoRepository
	// Editions gives the limited sizes; nil: every size is free.
	Editions EditionRepository
	Images   PublicFileStore
	Payments Payments
	// Holds prevents photos and products from being deleted while the payment is open.
	Holds OrderRepository
	Clock Clock
}

// CheckoutLifetime: how long the payment page can be paid (Stripe requires at least 30 minutes; one
// more minute absorbs a clock difference).
const CheckoutLifetime = 31 * time.Minute

// checkoutHoldMargin: the photo stays protected a little after expiry, until the payment
// notification arrives.
const checkoutHoldMargin = 10 * time.Minute

// Execute returns ErrEmptyCart, ErrCartTooLarge, or the error of the first refused item
// (ErrPhotoNotFound, ErrProductNotOffered, domain.ErrInvalidQuantity).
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
	for _, l := range lines {
		item, err := resolveCartLine(ctx, uc.Photos, uc.Editions, pid, l)
		if err != nil {
			return CheckoutSession{}, err
		}
		// A payment page has a single currency.
		if req.Currency != "" && item.Product.Currency != req.Currency {
			return CheckoutSession{}, fmt.Errorf("%s: currency %s: %w", item.Product.Label, item.Product.Currency, ErrProductNotOffered)
		}
		req.Currency = item.Product.Currency
		ci := CheckoutItem{Photo: item.Photo.ID, Product: item.Product.ID, Label: item.Photo.Title + " · " + item.Product.Label,
			Quantity: item.Quantity, UnitAmountCents: item.Product.PriceCents}
		if sizes := item.Photo.WebSizes(); uc.Images != nil && len(sizes) > 0 {
			if u, err := uc.Images.PublicURL(domain.WebKey(item.Photo.WebKeyPrefix, sizes[0])); err == nil {
				ci.ImageURL = AbsoluteURL(in.BaseURL, u)
			}
		}
		req.Items = append(req.Items, ci)
	}
	if uc.Clock != nil {
		req.ExpiresAt = uc.Clock.Now().Add(CheckoutLifetime)
	}
	// Hold before opening the payment: a photo deleted during the payment would leave money
	// collected with no possible order.
	if uc.Holds != nil && !req.ExpiresAt.IsZero() {
		for _, it := range req.Items {
			if err := uc.Holds.HoldForCheckout(ctx, pid, it.Photo, it.Product, req.ExpiresAt.Add(checkoutHoldMargin)); err != nil {
				return CheckoutSession{}, err
			}
		}
	}
	return provider.CreateCheckout(ctx, req)
}
