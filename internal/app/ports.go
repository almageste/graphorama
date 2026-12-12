// Package app holds the use cases of Graphorama and the ports (interfaces) that the adapters
// implement. It only knows the domain (SPEC §6).
package app

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/almageste/graphorama/internal/domain"
)

// ---- File storage ----
//
// The application uses two logical locations:
//   - “web”: public, compressed, watermarked files without metadata;
//   - “print”: private, only read through a short-lived signed URL (S-01). The cold archive (F-25)
//     is never read by the application, so it has no port here.

// PutOptions describes a file to write.
type PutOptions struct {
	ContentType  string
	CacheControl string
}

// FileStore is the contract common to both locations.
type FileStore interface {
	Put(ctx context.Context, key string, body []byte, opts PutOptions) error
	// Get returns ErrFileNotFound if the file does not exist.
	Get(ctx context.Context, key string) ([]byte, error)
	Exists(ctx context.Context, key string) (bool, error)
	// Delete does nothing if the file does not exist.
	Delete(ctx context.Context, key string) error
}

// PublicFileStore serves the web files, with a public and stable URL (P-02).
type PublicFileStore interface {
	FileStore
	PublicURL(key string) (string, error)
}

// PrivateFileStore keeps the print files; they are only read through a signed URL.
type PrivateFileStore interface {
	FileStore
	// SignedGetURL refuses a duration above MaxSignedURLTTL (S-01).
	SignedGetURL(ctx context.Context, key string, ttl time.Duration) (string, error)
}

// MaxSignedURLTTL is the maximum lifetime of a signed URL to a private file (S-01).
const MaxSignedURLTTL = 15 * time.Minute

var (
	ErrFileNotFound   = errors.New("file not found")
	ErrInvalidFileKey = errors.New("invalid file key")
	ErrSignedURLTTL   = errors.New("signed URL lifetime refused (maximum 15 minutes, S-01)")
)

// CheckSignedURLTTL validates the lifetime requested for a signed URL.
func CheckSignedURLTTL(ttl time.Duration) error {
	if ttl <= 0 || ttl > MaxSignedURLTTL {
		return fmt.Errorf("%s: %w", ttl, ErrSignedURLTTL)
	}
	return nil
}

// CheckFileKey checks that a key is a simple relative path: no “..”, no leading “/”, only letters,
// digits, “.”, “_”, “-” and “/”.
func CheckFileKey(key string) error {
	if key == "" || len(key) > 512 {
		return fmt.Errorf("%q: %w", key, ErrInvalidFileKey)
	}
	for _, r := range key {
		ok := (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') ||
			r == '.' || r == '_' || r == '-' || r == '/'
		if !ok {
			return fmt.Errorf("%q: %w", key, ErrInvalidFileKey)
		}
	}
	for _, part := range strings.Split(key, "/") {
		if part == "" || part == "." || part == ".." {
			return fmt.Errorf("%q: %w", key, ErrInvalidFileKey)
		}
	}
	return nil
}

// ---- Repositories ----

// PortfolioRepository stores the portfolios. It is the table of “tenants”, so it is not filtered by
// portfolio.
type PortfolioRepository interface {
	FindByID(ctx context.Context, id domain.PortfolioID) (domain.Portfolio, error)
	// FindByHostname expects an already normalized hostname (domain.NormalizeHostname).
	FindByHostname(ctx context.Context, hostname string) (domain.Portfolio, error)
	FindBySlug(ctx context.Context, slug string) (domain.Portfolio, error)
	Count(ctx context.Context) (int, error)
	// First returns the oldest portfolio, served by a single-portfolio instance (F-50).
	First(ctx context.Context) (domain.Portfolio, error)
	// Create returns ErrDuplicatePortfolio if the slug or a hostname is already taken.
	Create(ctx context.Context, p domain.Portfolio) error
	// SaveSettings replaces the settings of the portfolio (texts, appearance).
	SaveSettings(ctx context.Context, id domain.PortfolioID, s domain.PortfolioSettings) error
}

var (
	ErrPortfolioNotFound  = errors.New("portfolio not found")
	ErrDuplicatePortfolio = errors.New("portfolio already exists (slug or hostname)")
)

// ---- System ----

type Clock interface {
	Now() time.Time
}

type IDGenerator interface {
	// NewID returns a unique identifier (UUID).
	NewID() string
}

// HealthProbe checks a dependency (database, storage…) for /healthz.
type HealthProbe interface {
	Name() string
	Check(ctx context.Context) error
}
