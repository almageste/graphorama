package domain

import (
	"errors"
	"slices"
	"strings"
	"testing"
)

func TestShippingOf(t *testing.T) {
	groups := []ShippingGroup{
		{ID: "lab", Rate: ShippingRate{500, 100}},
		{ID: "signed", Rate: ShippingRate{1500, 500}},
		{ID: "books", Rate: ShippingRate{300, 0}, FromCents: 3500, FromPriceCents: 1},
		{ID: "gift", Rate: ShippingRate{}},
	}
	in := func(id string, group ShippingGroupID, price int) Product {
		return Product{ID: ProductID(id), ShippingGroup: group, PriceCents: price}
	}
	own := func(p Product, first, extra int) Product {
		p.OwnShipping, p.Shipping = true, ShippingRate{first, extra}
		return p
	}
	a4, a3, art := in("a4", "lab", 2000), own(in("a3", "lab", 4000), 900, 400), in("art", "signed", 9000)
	book := in("book", "books", 1750)
	for name, c := range map[string]struct {
		items []ShippedItem
		want  ShippingCost
	}{
		"empty cart":                      {nil, ShippingCost{}},
		"no rule, nothing said":           {[]ShippedItem{{in("x", "", 100), 2}}, ShippingCost{}},
		"group without cost":              {[]ShippedItem{{in("x", "gift", 100), 2}}, ShippingCost{0, true}},
		"one copy":                        {[]ShippedItem{{a4, 1}}, ShippingCost{500, true}},
		"extra copies":                    {[]ShippedItem{{a4, 3}}, ShippingCost{700, true}},
		"groups add up":                   {[]ShippedItem{{a4, 2}, {art, 1}}, ShippingCost{2100, true}},
		"own rate":                        {[]ShippedItem{{a3, 2}}, ShippingCost{1300, true}},
		"own rate inside its group":       {[]ShippedItem{{a4, 2}, {a3, 1}}, ShippingCost{1100, true}},
		"own rate without a group":        {[]ShippedItem{{own(in("y", "", 100), 700, 200), 2}, {a4, 1}}, ShippingCost{1400, true}},
		"two products without a group":    {[]ShippedItem{{own(in("y", "", 100), 700, 200), 1}, {own(in("z", "", 100), 300, 0), 1}}, ShippingCost{1000, true}},
		"below the threshold":             {[]ShippedItem{{book, 1}}, ShippingCost{300, true}},
		"at the threshold":                {[]ShippedItem{{book, 2}}, ShippingCost{1, true}},
		"prints do not count for books":   {[]ShippedItem{{book, 1}, {art, 1}}, ShippingCost{1800, true}},
		"same first rate, lowest extras":  {[]ShippedItem{{own(a4, 500, 400), 1}, {a4, 1}}, ShippingCost{600, true}},
		"group of another site, no group": {[]ShippedItem{{in("x", "elsewhere", 100), 1}}, ShippingCost{}},
	} {
		if got := ShippingOf(c.items, groups); got != c.want {
			t.Errorf("%s: %+v, want %+v", name, got, c.want)
		}
		back := slices.Clone(c.items)
		slices.Reverse(back)
		if got := ShippingOf(back, groups); got != c.want {
			t.Errorf("%s, in the other order: %+v, want %+v", name, got, c.want)
		}
	}
}

func TestNewShippingGroup(t *testing.T) {
	g, err := NewShippingGroup(ShippingGroup{Name: "  Lab   of Dijon ", Rate: ShippingRate{500, 0}, FromPriceCents: 12})
	if err != nil || g.Name != "Lab of Dijon" || g.FromPriceCents != 0 {
		t.Errorf("valid group: %+v, %v", g, err)
	}
	for name, c := range map[string]struct {
		g    ShippingGroup
		want error
	}{
		"no name":            {ShippingGroup{Name: " "}, ErrInvalidShippingGroupName},
		"long name":          {ShippingGroup{Name: strings.Repeat("é", MaxShippingGroupName+1)}, ErrInvalidShippingGroupName},
		"negative rate":      {ShippingGroup{Name: "x", Rate: ShippingRate{-1, 0}}, ErrInvalidPrice},
		"huge extra":         {ShippingGroup{Name: "x", Rate: ShippingRate{0, MaxPriceCents + 1}}, ErrInvalidPrice},
		"negative threshold": {ShippingGroup{Name: "x", FromCents: -1}, ErrInvalidPrice},
	} {
		if _, err := NewShippingGroup(c.g); !errors.Is(err, c.want) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := NewProduct(Product{Label: "x", Kind: ProductPrint, OwnShipping: true, Shipping: ShippingRate{-1, 0}}); !errors.Is(err, ErrInvalidPrice) {
		t.Errorf("own rate of a product: %v", err)
	}
	if p, err := NewProduct(Product{Label: "x", Kind: ProductPrint, Shipping: ShippingRate{5, 5}}); err != nil || p.Shipping != (ShippingRate{}) {
		t.Errorf("rate without the choice: %+v, %v", p, err)
	}
}
