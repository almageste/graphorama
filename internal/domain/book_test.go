package domain

import (
	"errors"
	"strings"
	"testing"
)

func validBook() Book {
	return Book{ID: "b", PortfolioID: "p", Slug: "shores", Title: " Shores ", Published: true,
		Pictures: []BookPicture{{WebKeyPrefix: "p/1", Width: 2000, Height: 1500}},
		File:     BookFile{Key: "p/2/book.pdf", Name: "shores.pdf", Bytes: 1000, Pages: 33},
		Product:  Product{ID: "x", Kind: ProductPrint, Label: "Hardcover, 21 × 28 cm", Provider: "gelato", PriceCents: 4900, Active: true}}
}

func TestNewBook(t *testing.T) {
	b, err := NewBook(validBook())
	if err != nil || b.Title != "Shores" || b.Product.Kind != ProductBook || b.Product.PortfolioID != "p" || b.Product.Currency != "EUR" || !b.SoldOnline() {
		t.Fatalf("%+v, %v", b, err)
	}
	for name, c := range map[string]struct {
		change func(*Book)
		want   error
	}{
		"slug":                       {func(b *Book) { b.Slug = "A b" }, ErrInvalidSlug},
		"title":                      {func(b *Book) { b.Title = " " }, ErrEmptyTitle},
		"long title":                 {func(b *Book) { b.Title = strings.Repeat("a", 201) }, ErrTextTooLong},
		"hidden characters":          {func(b *Book) { b.DescriptionMD = "a\x00" }, ErrInvalidText},
		"pictures":                   {func(b *Book) { b.Pictures = make([]BookPicture, 13) }, ErrTooManyPictures},
		"picture without a size":     {func(b *Book) { b.Pictures[0].Width = 0 }, ErrInvalidSize},
		"file without pages":         {func(b *Book) { b.File.Pages = 0 }, ErrInvalidBookFile},
		"file too large":             {func(b *Book) { b.File.Bytes = MaxBookFileBytes + 1 }, ErrInvalidBookFile},
		"label":                      {func(b *Book) { b.Product.Label = "" }, ErrInvalidProductLabel},
		"published without picture":  {func(b *Book) { b.Pictures = nil }, ErrBookWithoutPicture},
		"printed by a lab, no file":  {func(b *Book) { b.File = BookFile{} }, ErrBookWithoutFile},
		"draft without picture":      {func(b *Book) { b.Pictures, b.Published = nil, false }, nil},
		"by hand without file":       {func(b *Book) { b.File, b.Product.Provider = BookFile{}, "manual" }, nil},
		"not for sale, without file": {func(b *Book) { b.File, b.Product.Active = BookFile{}, false }, nil},
	} {
		b := validBook()
		c.change(&b)
		if _, err := NewBook(b); !errors.Is(err, c.want) {
			t.Errorf("%s: %v, want %v", name, err, c.want)
		}
	}
}

func TestBookSoldOnline(t *testing.T) {
	for _, c := range []struct{ published, active, want bool }{{true, true, true}, {true, false, false}, {false, true, false}} {
		b := validBook()
		b.Published, b.Product.Active = c.published, c.active
		if b.SoldOnline() != c.want {
			t.Errorf("%+v", c)
		}
	}
}
