package domain

import (
	"errors"
	"strings"
	"testing"
)

func TestParsePrice(t *testing.T) {
	for in, want := range map[string]int{"65": 6500, "65,5": 6550, "65.50": 6550, "1 250 €": 125000, "0": 0, " 40 € ": 4000, "1\u202f000,00": 100000} {
		if got, err := ParsePrice(in); err != nil || got != want {
			t.Errorf("%q: %d, %v", in, got, err)
		}
	}
	for _, in := range []string{"", "abc", "-5", "1,234", "12,", ",5", "1e3", "100001", "65 euros"} {
		if _, err := ParsePrice(in); !errors.Is(err, ErrInvalidPrice) {
			t.Errorf("%q accepted", in)
		}
	}
}

func TestNewProduct(t *testing.T) {
	p, err := NewProduct(Product{Kind: ProductPrint, Label: "  A3   print, matte paper ", PriceCents: 6500})
	if err != nil || p.Label != "A3 print, matte paper" || p.Currency != "EUR" || p.Provider != "manual" {
		t.Fatalf("%+v, %v", p, err)
	}
	for name, c := range map[string]struct {
		p    Product
		want error
	}{
		"empty label":    {Product{Kind: ProductPrint, Label: " "}, ErrInvalidProductLabel},
		"long label":     {Product{Kind: ProductPrint, Label: strings.Repeat("a", 121)}, ErrInvalidProductLabel},
		"negative price": {Product{Kind: ProductPrint, Label: "x", PriceCents: -1}, ErrInvalidPrice},
		"unknown type":   {Product{Kind: "poster", Label: "x"}, ErrInvalidProductKind},
		"unknown lab":    {Product{Kind: ProductPrint, Label: "x", Provider: "prodigi"}, ErrInvalidPrintLab},
		"bidi character": {Product{Kind: ProductPrint, Label: "x\u202e"}, ErrInvalidProductLabel},
	} {
		if _, err := NewProduct(c.p); !errors.Is(err, c.want) {
			t.Errorf("%s: %v", name, err)
		}
	}
}
