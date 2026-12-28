package domain

import (
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"
)

// Artists of a portfolio (F-76): several photographers can share a site, and a series can mix their
// photos.

// MaxArtistField bounds the name of an artist and each line of their address.
const MaxArtistField = 200

var (
	// ErrInvalidArtistName: empty, too long or with control characters.
	ErrInvalidArtistName = errors.New("artist name empty or invalid")
	// ErrInvalidArtistAddress: the address is optional, but not half filled in.
	ErrInvalidArtistAddress = errors.New("incomplete or invalid address")
)

// Artist is the author of photos.
type Artist struct {
	ID          ArtistID
	PortfolioID PortfolioID
	Name        string
	// Address receives the prints to sign (F-74). It is private: never on the public site.
	Address Address
	// Default: author of the photos that name nobody. One at most per portfolio.
	Default bool
}

// NewArtist checks an artist. The address is empty or complete.
func NewArtist(a Artist) (Artist, error) {
	a.Name = strings.Join(strings.Fields(a.Name), " ")
	if a.Name == "" || !validArtistField(a.Name) {
		return a, ErrInvalidArtistName
	}
	d := &a.Address
	d.Country = strings.ToUpper(d.Country)
	for _, f := range []*string{&d.Name, &d.Line1, &d.Line2, &d.PostalCode, &d.City, &d.Country} {
		if *f = strings.TrimSpace(*f); !validArtistField(*f) {
			return a, fmt.Errorf("%.20q: %w", *f, ErrInvalidArtistAddress)
		}
	}
	// A recipient or a country alone, filled in by the browser, is not an address.
	if d.Line1 == "" && d.Line2 == "" && d.PostalCode == "" && d.City == "" {
		*d = Address{}
		return a, nil
	}
	if d.Name == "" {
		d.Name = a.Name
	}
	if d.Line1 == "" || d.City == "" || !validCountry(d.Country) {
		return a, ErrInvalidArtistAddress
	}
	return a, nil
}

func validArtistField(s string) bool {
	return utf8.RuneCountInString(s) <= MaxArtistField && CheckText(s, false) == nil
}

func validCountry(s string) bool {
	return len(s) == 2 && s[0] >= 'A' && s[0] <= 'Z' && s[1] >= 'A' && s[1] <= 'Z'
}

// AuthorOf returns the author of a photo: the one it names, otherwise the default artist of the
// portfolio; nil if there is none.
func AuthorOf(p Photo, artists []Artist) *Artist {
	for i := range artists {
		if a := &artists[i]; a.ID == p.ArtistID || (p.ArtistID == "" && a.Default) {
			return a
		}
	}
	return nil
}
