package domain

import (
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"
)

// Photo books (F-44): the photographer lays out the book elsewhere and brings its PDF.

const (
	// MaxBookPictures bounds the pictures of a book: its cover and a few pages.
	MaxBookPictures = 12
	// MaxBookFileBytes bounds the PDF of a book.
	MaxBookFileBytes = 1 << 30
	// BooksPrintedIn is the only country where a book is printed without asking the photographer (F-77).
	BooksPrintedIn = "FR"
	// MaxBookPages bounds the pages of that PDF, beyond what any lab binds.
	MaxBookPages = 1000
)

var (
	ErrTooManyPictures = errors.New("too many pictures")
	// ErrBookWithoutPicture: visitors see the cover first.
	ErrBookWithoutPicture = errors.New("a published book needs a picture")
	// ErrBookWithoutFile: a lab prints the PDF, a photographer may sell copies already printed.
	ErrBookWithoutFile = errors.New("a book printed by a lab needs its PDF")
	ErrInvalidBookFile = errors.New("invalid book file")
)

// BookPicture is a picture shown to visitors, in the same web sizes as a photo (F-22).
type BookPicture struct {
	WebKeyPrefix string `json:"web_key_prefix"`
	Width        int    `json:"width"`
	Height       int    `json:"height"`
}

// Photo lends the picture to the code that shows the web sizes of a photo.
func (p BookPicture) Photo() Photo {
	return Photo{WebKeyPrefix: p.WebKeyPrefix, Width: p.Width, Height: p.Height}
}

// BookFile is the PDF sent to the lab. It is private, like a print file (S-01).
type BookFile struct {
	Key string // empty: no file
	// Name is the one of the file on the computer of the photographer, to recognize it.
	Name  string
	Bytes int64
	// Pages counts the pages of the PDF, cover included if the lab wants it in the same file.
	Pages int
}

// Book is a photo book of a portfolio.
type Book struct {
	ID          BookID
	PortfolioID PortfolioID
	Slug        string
	Title       string
	// DescriptionMD is the text of the page of the book.
	DescriptionMD string
	Published     bool
	// Pictures: the first one is the cover.
	Pictures []BookPicture
	File     BookFile
	// Product carries the sale: its label describes the object (“Hardcover, 21 × 28 cm, 60 pages”),
	// with the price, the lab and its reference. It belongs to this book only.
	Product              Product
	CreatedAt, UpdatedAt time.Time
}

// NewBook validates a book.
func NewBook(b Book) (Book, error) {
	b.Title = strings.TrimSpace(b.Title)
	b.File.Name = strings.TrimSpace(StripControls(b.File.Name))
	fail := func(err error) (Book, error) { return Book{}, fmt.Errorf("book “%s”: %w", b.Slug, err) }
	switch {
	case !IsValidSlug(b.Slug):
		return fail(ErrInvalidSlug)
	case b.Title == "":
		return fail(ErrEmptyTitle)
	case utf8.RuneCountInString(b.Title) > MaxPhotoTitle, utf8.RuneCountInString(b.DescriptionMD) > MaxPhotoCaption:
		return fail(ErrTextTooLong)
	case len(b.Pictures) > MaxBookPictures:
		return fail(ErrTooManyPictures)
	}
	if err := errors.Join(CheckText(b.Title, false), CheckText(b.DescriptionMD, true)); err != nil {
		return fail(err)
	}
	for _, p := range b.Pictures {
		if p.WebKeyPrefix == "" || p.Width <= 0 || p.Height <= 0 {
			return fail(ErrInvalidSize)
		}
	}
	if name := []rune(b.File.Name); len(name) > MaxPhotoTitle {
		b.File.Name = string(name[:MaxPhotoTitle])
	}
	if f := b.File; f.Key == "" {
		b.File = BookFile{}
	} else if f.Pages <= 0 || f.Pages > MaxBookPages || f.Bytes <= 0 || f.Bytes > MaxBookFileBytes {
		return fail(ErrInvalidBookFile)
	}
	b.Product.PortfolioID, b.Product.Kind = b.PortfolioID, ProductBook
	var err error
	if b.Product, err = NewProduct(b.Product); err != nil {
		return fail(err)
	}
	switch {
	case b.Published && len(b.Pictures) == 0:
		return fail(ErrBookWithoutPicture)
	case b.Product.Active && b.Product.Provider != "manual" && b.File.Key == "":
		return fail(ErrBookWithoutFile)
	}
	return b, nil
}

// Cover is the first picture; ok is false without any.
func (b Book) Cover() (p BookPicture, ok bool) {
	if len(b.Pictures) == 0 {
		return p, false
	}
	return b.Pictures[0], true
}

// SoldOnline tells whether visitors can buy the book.
func (b Book) SoldOnline() bool { return b.Published && b.Product.SoldOnline() }
