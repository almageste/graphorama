package domain

import (
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"
)

// Shipping costs (F-80): the photographer sorts their products into shipping groups, one per lab for
// example. The software sets no amount of its own.

// ShippingGroupID identifies a shipping group.
type ShippingGroupID string

// ShippingRate is what the buyer pays for the first copy of a parcel, then for each one after it.
type ShippingRate struct{ FirstCents, ExtraCents int }

// ShippingGroup is a set of products that travel together.
type ShippingGroup struct {
	ID          ShippingGroupID
	PortfolioID PortfolioID
	Name        string
	Rate        ShippingRate
	// FromCents, if not zero, is the value of the products of the group in the cart from which the
	// buyer pays FromPriceCents in all, instead of the rates.
	FromCents, FromPriceCents int
}

// MaxShippingGroupName bounds the name of a group.
const MaxShippingGroupName = 80

var ErrInvalidShippingGroupName = errors.New("shipping group name empty or too long")

func (r ShippingRate) check() error {
	for _, c := range []int{r.FirstCents, r.ExtraCents} {
		if c < 0 || c > MaxPriceCents {
			return fmt.Errorf("shipping, %d cents: %w", c, ErrInvalidPrice)
		}
	}
	return nil
}

// NewShippingGroup checks a shipping group.
func NewShippingGroup(g ShippingGroup) (ShippingGroup, error) {
	g.Name = strings.Join(strings.Fields(g.Name), " ")
	if g.Name == "" || utf8.RuneCountInString(g.Name) > MaxShippingGroupName || CheckText(g.Name, false) != nil {
		return g, fmt.Errorf("“%s”: %w", g.Name, ErrInvalidShippingGroupName)
	}
	if g.FromCents == 0 {
		g.FromPriceCents = 0
	}
	if err := g.Rate.check(); err != nil {
		return g, err
	}
	return g, ShippingRate{g.FromCents, g.FromPriceCents}.check()
}

// ShippedItem is a product of the cart and its number of copies.
type ShippedItem struct {
	Product  Product
	Quantity int
}

// ShippingCost is the shipping of a cart. Charged is false if no product has a rate: the buyer is
// then told nothing about shipping. A rate of zero is charged, and free.
type ShippingCost struct {
	Cents   int
	Charged bool
}

// ShippingOf adds up the shipping of each group of the cart. A product without a group is a group of
// its own if it has its own rate, and costs nothing to ship otherwise. In a group, one copy pays the
// highest first rate, all the others their extra rate.
func ShippingOf(items []ShippedItem, groups []ShippingGroup) ShippingCost {
	byID := make(map[ShippingGroupID]ShippingGroup, len(groups))
	for _, g := range groups {
		byID[g.ID] = g
	}
	type parcel struct {
		group         ShippingGroup
		value, extras int
		first         ShippingRate
		started       bool
	}
	parcels := map[string]*parcel{}
	for _, it := range items {
		g, grouped := byID[it.Product.ShippingGroup]
		if it.Quantity < 1 || !grouped && !it.Product.OwnShipping {
			continue
		}
		key, rate := "group:"+string(g.ID), g.Rate
		if !grouped {
			key = "product:" + string(it.Product.ID)
		}
		if it.Product.OwnShipping {
			rate = it.Product.Shipping
		}
		p := parcels[key]
		if p == nil {
			p = &parcel{group: g}
			parcels[key] = p
		}
		p.value += it.Product.PriceCents * it.Quantity
		p.extras += rate.ExtraCents * it.Quantity
		// At the same first rate, the one with the highest extra rate goes first, to the benefit of
		// the buyer: the result does not depend on the order of the cart.
		if !p.started || rate.FirstCents > p.first.FirstCents || rate.FirstCents == p.first.FirstCents && rate.ExtraCents > p.first.ExtraCents {
			p.first, p.started = rate, true
		}
	}
	var out ShippingCost
	for _, p := range parcels {
		out.Charged = true
		if p.group.FromCents > 0 && p.value >= p.group.FromCents {
			out.Cents += p.group.FromPriceCents
			continue
		}
		out.Cents += p.extras + p.first.FirstCents - p.first.ExtraCents
	}
	return out
}
