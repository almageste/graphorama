package domain

import (
	"errors"
	"strings"
	"testing"
)

func TestNewFriend(t *testing.T) {
	for _, c := range []struct {
		name, title, url, note string
		wantURL                string
		want                   error
	}{
		{"complete", " Lou  Martin ", "https://www.lou.example/gallery?x=1", "Sea\nand sky", "https://www.lou.example/gallery?x=1", nil},
		{"without a scheme", "Lou", " lou.example ", "", "https://lou.example", nil},
		{"http kept", "Lou", "http://lou.example", "", "http://lou.example", nil},
		{"no name", " ", "lou.example", "", "", ErrInvalidFriendName},
		{"name too long", strings.Repeat("a", MaxFriendName+1), "lou.example", "", "", ErrInvalidFriendName},
		{"disguised name", "Lou\u202e", "lou.example", "", "", ErrInvalidFriendName},
		{"note too long", "Lou", "lou.example", strings.Repeat("a", MaxFriendNote+1), "", ErrInvalidFriendNote},
		{"no address", "Lou", "", "", "", ErrInvalidFriendURL},
		{"script", "Lou", "javascript:alert(1)", "", "", ErrInvalidFriendURL},
		{"script with slashes", "Lou", "javascript://lou.example/%0aalert(1)", "", "", ErrInvalidFriendURL},
		{"password", "Lou", "https://lou:secret@lou.example", "", "", ErrInvalidFriendURL},
		{"single word", "Lou", "lou", "", "", ErrInvalidFriendURL},
		{"space", "Lou", "lou .example", "", "", ErrInvalidFriendURL},
		{"address too long", "Lou", "lou.example/" + strings.Repeat("a", MaxFriendURL), "", "", ErrInvalidFriendURL},
	} {
		t.Run(c.name, func(t *testing.T) {
			f, err := NewFriend(Friend{Name: c.title, URL: c.url, Note: c.note})
			if !errors.Is(err, c.want) {
				t.Fatalf("error %v, want %v", err, c.want)
			}
			if err == nil && f.URL != c.wantURL {
				t.Errorf("URL %q, want %q", f.URL, c.wantURL)
			}
		})
	}
	f, _ := NewFriend(Friend{Name: " Lou  Martin ", URL: "https://WWW.Lou.example/x", Note: "Sea\nand sky"})
	if f.Name != "Lou Martin" || f.Note != "Sea and sky" || f.Host() != "lou.example" {
		t.Errorf("cleaned: %+v, host %q", f, f.Host())
	}
}
