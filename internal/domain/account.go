package domain

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"net/mail"
	"strings"
	"time"
	"unicode/utf8"
)

// Admin accounts (F-30, S-03). An account is global to the instance; it manages a portfolio through
// a Membership. The session is valid for one portfolio only.

type Role string

const (
	RoleInstanceAdmin  Role = "instance_admin"
	RolePortfolioAdmin Role = "portfolio_admin"
)

// User is an admin account. PasswordHash is a PHC string (Argon2id); TOTPSecret is the secret
// shared with the authenticator app (base32).
type User struct {
	ID           UserID
	Email        string
	PasswordHash string
	TOTPSecret   string
	// TOTPLastStep is the last accepted TOTP time step: a code works only once.
	TOTPLastStep int64
	CreatedAt    time.Time
}

// Membership gives an account a role in a portfolio.
type Membership struct {
	PortfolioID PortfolioID
	UserID      UserID
	Role        Role
}

var (
	ErrInvalidEmail = errors.New("invalid email address")
	ErrWeakPassword = errors.New("password too short (at least 12 characters)")
	ErrInvalidRole  = errors.New("unknown role")
)

// Allowed password lengths: at least 12 characters (a passphrase works well), at most 256 to bound
// the cost of hashing.
const (
	MinPasswordLength = 12
	MaxPasswordLength = 256
)

// NormalizeEmail lowercases an address, strips its spaces and checks it: it is the sign-in
// identifier, compared as is.
func NormalizeEmail(s string) (string, error) {
	s = strings.ToLower(strings.TrimSpace(s))
	if s == "" || len(s) > 254 || CheckText(s, false) != nil {
		return "", fmt.Errorf("%q: %w", s, ErrInvalidEmail)
	}
	a, err := mail.ParseAddress(s)
	if err != nil || a.Address != s || a.Name != "" || !strings.Contains(s[strings.LastIndexByte(s, '@')+1:], ".") {
		return "", fmt.Errorf("%q: %w", s, ErrInvalidEmail)
	}
	return s, nil
}

// CheckPassword applies the length rule (in characters) and refuses control characters.
func CheckPassword(pw string) error {
	n := utf8.RuneCountInString(pw)
	switch {
	case n < MinPasswordLength:
		return ErrWeakPassword
	case n > MaxPasswordLength:
		return fmt.Errorf("password too long (at most %d characters): %w", MaxPasswordLength, ErrWeakPassword)
	case CheckText(pw, false) != nil:
		return fmt.Errorf("control character: %w", ErrWeakPassword)
	}
	return nil
}

// NewPassword draws a random 120-bit password, readable and easy to copy: 24 characters in groups
// of 4 (“abcd-efgh-…”).
func NewPassword() (string, error) {
	const alphabet = "abcdefghijkmnpqrstuvwxyz23456789" // no l, o, 0, 1: no confusion
	b := make([]byte, 24)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	var sb strings.Builder
	for i, c := range b {
		if i > 0 && i%4 == 0 {
			sb.WriteByte('-')
		}
		sb.WriteByte(alphabet[int(c)%len(alphabet)]) // 256 is a multiple of 32: no bias
	}
	return sb.String(), nil
}

// ---- Sessions ---------------------------------------------------------------------------

// SessionState: a session opens the admin only once the TOTP code is verified.
type SessionState string

const (
	// SessionAwaitingTOTP: password verified, TOTP code expected (for a few minutes at most).
	SessionAwaitingTOTP SessionState = "totp"
	SessionActive       SessionState = "active"
	// SessionEnrolling: signed in with a rescue code, or password entered again; it only opens the page
	// that sets up a new authenticator app.
	SessionEnrolling SessionState = "enrolling"
)

// AdminSession is an admin session, tied to an account and a portfolio. Only the hash of its
// identifier is stored: a copy of the database does not let anyone use it.
type AdminSession struct {
	IDHash      string
	PortfolioID PortfolioID
	UserID      UserID
	// CSRFToken goes with every admin form (S-03).
	CSRFToken  string
	State      SessionState
	CreatedAt  time.Time
	LastSeenAt time.Time
	ExpiresAt  time.Time
}

// Session lifetimes: 12 h at most, closed after 2 h of inactivity; 5 min to enter the code; 15 min to
// set up a new authenticator app.
const (
	SessionLifetime       = 12 * time.Hour
	SessionIdleTimeout    = 2 * time.Hour
	SessionTOTPLifetime   = 5 * time.Minute
	SessionEnrollLifetime = 15 * time.Minute
)

// SessionCookiePrefix starts every session identifier, so that it is easy to spot in a log.
const SessionCookiePrefix = "grs_"

// NewSessionSecret draws a 256-bit session identifier and a 256-bit CSRF token.
func NewSessionSecret() (secret, csrf string, err error) {
	b := make([]byte, 64)
	if _, err := rand.Read(b); err != nil {
		return "", "", err
	}
	return SessionCookiePrefix + base64.RawURLEncoding.EncodeToString(b[:32]), base64.RawURLEncoding.EncodeToString(b[32:]), nil
}

// HashSessionSecret returns the stored hash of a session identifier (256 random bits: SHA-256 is
// enough, as for API tokens).
func HashSessionSecret(secret string) string {
	sum := sha256.Sum256([]byte(secret))
	return hex.EncodeToString(sum[:])
}

// LooksLikeSessionSecret rules out, without a query, a value that cannot be a session.
func LooksLikeSessionSecret(s string) bool {
	return strings.HasPrefix(s, SessionCookiePrefix) && len(s) == len(SessionCookiePrefix)+43
}

// IsValidAt tells whether the session can still be used at time now.
func (s AdminSession) IsValidAt(now time.Time) bool {
	if !now.Before(s.ExpiresAt) {
		return false
	}
	if s.State == SessionActive && now.Sub(s.LastSeenAt) >= SessionIdleTimeout {
		return false
	}
	return true
}
