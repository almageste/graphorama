package domain

import (
	"errors"
	"fmt"
	"net/url"
	"strings"
)

// Friendly sites of a portfolio (F-92): links to other galleries, chosen by the photographer. They
// are part of the settings, which the public pages read on every request, hence the bounds.
const (
	MaxFriends    = 100
	MaxFriendName = 120
	MaxFriendURL  = 500
	MaxFriendNote = 300
)

var (
	ErrInvalidFriendName = errors.New("name of the friendly site empty or invalid")
	ErrInvalidFriendURL  = errors.New("invalid address of a friendly site")
	ErrInvalidFriendNote = errors.New("invalid note about a friendly site")
	ErrTooManyFriends    = errors.New("too many friendly sites")
)

// Friend is a link to the site of someone else.
type Friend struct {
	ID   FriendID `json:"id"`
	Name string   `json:"name"`
	// URL is an http or https address.
	URL string `json:"url"`
	// Note is an optional sentence about the site.
	Note string `json:"note,omitempty"`
}

// NewFriend cleans and checks a friendly site. An address typed without “https://” gets it.
func NewFriend(f Friend) (Friend, error) {
	f.Name = strings.Join(strings.Fields(f.Name), " ")
	f.Note = strings.Join(strings.Fields(f.Note), " ")
	f.URL = strings.TrimSpace(f.URL)
	if f.Name == "" {
		return f, ErrInvalidFriendName
	}
	if err := checkField(f.Name, MaxFriendName, false); err != nil {
		return f, fmt.Errorf("%w: %w", ErrInvalidFriendName, err)
	}
	if err := checkField(f.Note, MaxFriendNote, false); err != nil {
		return f, fmt.Errorf("%w: %w", ErrInvalidFriendNote, err)
	}
	address := f.URL
	if !strings.Contains(address, "://") {
		address = "https://" + address
	}
	if err := checkField(address, MaxFriendURL, false); err != nil {
		return f, fmt.Errorf("%w: %w", ErrInvalidFriendURL, err)
	}
	u, err := url.Parse(address)
	// A site has a dot in its name: “lou” alone is a typing mistake. An address with a password would
	// publish it.
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.User != nil ||
		!strings.Contains(strings.Trim(u.Hostname(), "."), ".") || strings.ContainsAny(address, " \"<>\\") {
		return f, fmt.Errorf("%.40q: %w", f.URL, ErrInvalidFriendURL)
	}
	f.URL = address
	return f, nil
}

// Host is the name of the site shown to the visitor, without “www.”.
func (f Friend) Host() string {
	u, err := url.Parse(f.URL)
	if err != nil {
		return ""
	}
	return strings.TrimPrefix(strings.ToLower(u.Hostname()), "www.")
}
