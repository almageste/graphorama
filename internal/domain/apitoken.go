package domain

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"strings"
	"time"
)

// APITokenID identifies an API token.
type APITokenID string

// APIToken is a token that belongs to one portfolio, used by the CLI (S-04). Only its hash is
// stored: the token itself is shown once, when it is created.
type APIToken struct {
	ID          APITokenID
	PortfolioID PortfolioID
	// UserID is the account that created the token in the admin: the token stops working with its
	// access. Empty for a token created on the server, which only its own revocation stops.
	UserID    UserID
	Hash      string
	Label     string
	CreatedAt time.Time
	RevokedAt *time.Time
	// ExpiresAt, optional: past it, the token is refused (B10 of the J2 audit).
	ExpiresAt *time.Time
	// LastUsedAt: last use, to the minute.
	LastUsedAt *time.Time
}

// APITokenPrefix starts every token, so that it is easy to spot in a file or a log.
const APITokenPrefix = "gra_"

var (
	ErrInvalidToken = errors.New("invalid or revoked API token")
	ErrEmptyLabel   = errors.New("label required")
)

// NewAPITokenSecret draws a random 256-bit token.
func NewAPITokenSecret() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return APITokenPrefix + base64.RawURLEncoding.EncodeToString(b), nil
}

// HashAPIToken returns the stored hash of a token. A random 256-bit token does not need a slow
// hash: SHA-256 is enough and allows direct lookup.
func HashAPIToken(secret string) string {
	sum := sha256.Sum256([]byte(secret))
	return hex.EncodeToString(sum[:])
}

// LooksLikeAPIToken rules out, without a query, a value that cannot be a token.
func LooksLikeAPIToken(s string) bool {
	return strings.HasPrefix(s, APITokenPrefix) && len(s) == len(APITokenPrefix)+43
}

// IsActive tells whether the token has not been revoked.
func (t APIToken) IsActive() bool { return t.RevokedAt == nil }

// IsExpiredAt tells whether the token has expired at time now.
func (t APIToken) IsExpiredAt(now time.Time) bool {
	return t.ExpiresAt != nil && !now.Before(*t.ExpiresAt)
}

// UsableAt tells whether the token is accepted at time now: neither revoked nor expired.
func (t APIToken) UsableAt(now time.Time) bool { return t.IsActive() && !t.IsExpiredAt(now) }
