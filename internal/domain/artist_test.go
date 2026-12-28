package domain

import (
	"errors"
	"strings"
	"testing"
)

func TestNewArtist(t *testing.T) {
	full := Address{Line1: " 12 rue des Lilas ", PostalCode: "35000", City: "Rennes", Country: "fr"}
	a, err := NewArtist(Artist{Name: "  Camille   R. ", Address: full})
	if err != nil || a.Name != "Camille R." || a.Address != (Address{Name: "Camille R.", Line1: "12 rue des Lilas", PostalCode: "35000", City: "Rennes", Country: "FR"}) {
		t.Errorf("%+v, %v", a, err)
	}
	if a, err := NewArtist(Artist{Name: "Lou", Address: Address{Name: "Lou", Country: "FR"}}); err != nil || a.Address != (Address{}) {
		t.Errorf("a recipient and a country alone are no address: %+v, %v", a, err)
	}
	for name, c := range map[string]struct {
		a    Artist
		want error
	}{
		"no name":         {Artist{Name: " "}, ErrInvalidArtistName},
		"long name":       {Artist{Name: strings.Repeat("a", MaxArtistField+1)}, ErrInvalidArtistName},
		"no street":       {Artist{Name: "A", Address: Address{City: "Rennes", Country: "FR"}}, ErrInvalidArtistAddress},
		"no city":         {Artist{Name: "A", Address: Address{Line1: "1 rue", Country: "FR"}}, ErrInvalidArtistAddress},
		"country in full": {Artist{Name: "A", Address: Address{Line1: "1 rue", City: "Rennes", Country: "France"}}, ErrInvalidArtistAddress},
		"line break":      {Artist{Name: "A", Address: Address{Line1: "1\nrue", City: "Rennes", Country: "FR"}}, ErrInvalidArtistAddress},
	} {
		if _, err := NewArtist(c.a); !errors.Is(err, c.want) {
			t.Errorf("%s: %v, want %v", name, err, c.want)
		}
	}
}

func TestAuthorOf(t *testing.T) {
	list := []Artist{{ID: "a", Name: "A", Default: true}, {ID: "b", Name: "B"}}
	for id, want := range map[ArtistID]string{"": "A", "a": "A", "b": "B"} {
		if got := AuthorOf(Photo{ArtistID: id}, list); got == nil || got.Name != want {
			t.Errorf("photo of %q: %+v, want %s", id, got, want)
		}
	}
	if got := AuthorOf(Photo{}, list[1:]); got != nil {
		t.Errorf("without a default artist: %+v", got)
	}
}
