package domain

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"
)

// Product catalog (F-33).

// MaxProductLabel bounds the label of a product (“Print 30 × 40 cm, matte paper”).
const MaxProductLabel = 120

// MaxPriceCents bounds an entered price: €100,000.
const MaxPriceCents = 10_000_000

var (
	ErrInvalidProductLabel = errors.New("product label empty or too long")
	ErrInvalidPrice        = errors.New("invalid price")
	ErrInvalidProductKind  = errors.New("unknown product type")
	ErrInvalidPrintLab     = errors.New("unknown print provider")
)

// PrintLabs are the known print providers: by hand, or Gelato (J6).
var PrintLabs = []string{"manual", "gelato"}

// NewProduct checks a product of the catalog. The currency is the euro as long as a portfolio
// cannot choose another one.
func NewProduct(p Product) (Product, error) {
	p.Label = strings.Join(strings.Fields(p.Label), " ")
	p.ProviderRef = strings.TrimSpace(p.ProviderRef)
	if p.Currency == "" {
		p.Currency = "EUR"
	}
	if p.Provider == "" {
		p.Provider = "manual"
	}
	if !p.OwnShipping {
		p.Shipping = ShippingRate{}
	}
	switch {
	case p.Label == "" || utf8.RuneCountInString(p.Label) > MaxProductLabel || CheckText(p.Label, false) != nil:
		return p, fmt.Errorf("“%s”: %w", p.Label, ErrInvalidProductLabel)
	case p.PriceCents < 0 || p.PriceCents > MaxPriceCents:
		return p, fmt.Errorf("%d cents: %w", p.PriceCents, ErrInvalidPrice)
	case !slices.Contains(ProductKinds, p.Kind):
		return p, fmt.Errorf("%q: %w", p.Kind, ErrInvalidProductKind)
	case !contains(PrintLabs, p.Provider):
		return p, fmt.Errorf("%q: %w", p.Provider, ErrInvalidPrintLab)
	case utf8.RuneCountInString(p.ProviderRef) > 200 || CheckText(p.ProviderRef, false) != nil:
		return p, fmt.Errorf("lab reference: %w", ErrInvalidProductLabel)
	}
	return p, p.Shipping.check()
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

// ParsePrice reads a price in euros typed by hand: “65”, “65,50”, “65.5”, “1 250 €”. Returns cents.
func ParsePrice(s string) (int, error) {
	s = strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(s), "€"))
	s = strings.Map(func(r rune) rune {
		switch r {
		case ' ', '\u00a0', '\u202f':
			return -1
		case ',':
			return '.'
		}
		return r
	}, s)
	whole, frac, hasFrac := strings.Cut(s, ".")
	if whole == "" || len(whole) > 6 || (hasFrac && (len(frac) == 0 || len(frac) > 2)) {
		return 0, fmt.Errorf("“%s”: %w", s, ErrInvalidPrice)
	}
	cents := 0
	for _, r := range whole + frac {
		if r < '0' || r > '9' {
			return 0, fmt.Errorf("“%s”: %w", s, ErrInvalidPrice)
		}
	}
	for _, r := range whole {
		cents = cents*10 + int(r-'0')
	}
	cents *= 100
	if len(frac) == 1 {
		frac += "0"
	}
	for i, r := range frac {
		cents += int(r-'0') * []int{10, 1}[i]
	}
	if cents > MaxPriceCents {
		return 0, fmt.Errorf("“%s”: %w", s, ErrInvalidPrice)
	}
	return cents, nil
}

// Online sales (F-40).
const (
	// MaxOrderQuantity bounds the quantity of an item (a photo in one size): beyond it, the
	// photographer prefers to be contacted (series of prints, lab delays).
	MaxOrderQuantity = 10
	// MaxCartLines bounds the number of items in a cart, hence in an order (Q-03).
	MaxCartLines = 20
	// MinOnlinePriceCents is the smallest amount a card payment accepts (€0.50 at Stripe): a
	// cheaper product stays displayed, without online purchase.
	MinOnlinePriceCents = 50
)

// ErrInvalidQuantity: quantity outside 1 to MaxOrderQuantity.
var ErrInvalidQuantity = errors.New("invalid quantity")

// SoldOnline tells whether an active product can be paid for online.
func (p Product) SoldOnline() bool { return p.Active && p.PriceCents >= MinOnlinePriceCents }
