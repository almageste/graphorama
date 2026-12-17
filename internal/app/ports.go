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

// ---- Gallery ----
//
// Every method takes the portfolio as its first argument and only reads or writes its data (F-51).

// PhotoSort is the order of a list of photos.
type PhotoSort int

const (
	// SortManual: order chosen by the photographer (position), then publication date.
	SortManual PhotoSort = iota
	// SortRecent: most recently published first.
	SortRecent
)

// PhotoFilter selects published photos. Tags are combined with AND (F-03).
type PhotoFilter struct {
	SeriesID     *domain.SeriesID
	TagIDs       []domain.TagID
	FeaturedOnly bool
	Sort         PhotoSort
	Limit        int // 0: no limit
}

type PhotoRepository interface {
	// Save creates or replaces a photo (identity: ID), with its series.
	Save(ctx context.Context, p domain.Photo) error
	// FindByID, FindBySlug and FindBySourceHash find a photo whatever its status, or return
	// ErrPhotoNotFound. Only for the administration.
	FindByID(ctx context.Context, portfolio domain.PortfolioID, id domain.PhotoID) (domain.Photo, error)
	FindBySlug(ctx context.Context, portfolio domain.PortfolioID, slug string) (domain.Photo, error)
	FindBySourceHash(ctx context.Context, portfolio domain.PortfolioID, hash string) (domain.Photo, error)
	// ListAll returns every photo, whatever its status, most recent first.
	ListAll(ctx context.Context, portfolio domain.PortfolioID) ([]domain.Photo, error)
	// Delete deletes the photo, its tags, series and products; ErrPhotoNotFound if
	// missing.
	Delete(ctx context.Context, portfolio domain.PortfolioID, id domain.PhotoID) error
	// NextSeriesPosition returns the rank that places a photo at the end of a series (0 if the
	// series is empty).
	NextSeriesPosition(ctx context.Context, portfolio domain.PortfolioID, series domain.SeriesID) (int, error)
	// FindPublishedBySlug returns ErrPhotoNotFound if the photo does not exist or is not published.
	FindPublishedBySlug(ctx context.Context, portfolio domain.PortfolioID, slug string) (domain.Photo, error)
	ListPublished(ctx context.Context, portfolio domain.PortfolioID, f PhotoFilter) ([]domain.Photo, error)
	// SetTags replaces the tags of a photo.
	SetTags(ctx context.Context, portfolio domain.PortfolioID, photo domain.PhotoID, tags []domain.TagID) error
	// TagsOf returns the tags of each photo, in alphabetical order without accents (slug).
	TagsOf(ctx context.Context, portfolio domain.PortfolioID, photos []domain.PhotoID) (map[domain.PhotoID][]domain.Tag, error)
	// SetProducts replaces the products offered for a photo.
	SetProducts(ctx context.Context, portfolio domain.PortfolioID, photo domain.PhotoID, products []domain.ProductID) error
	// ActiveProductsOf returns the active products offered for a photo, by ascending price.
	ActiveProductsOf(ctx context.Context, portfolio domain.PortfolioID, photo domain.PhotoID) ([]domain.Product, error)
}

type SeriesRepository interface {
	Save(ctx context.Context, s domain.Series) error
	FindBySlug(ctx context.Context, portfolio domain.PortfolioID, slug string) (domain.Series, error)
	FindByID(ctx context.Context, portfolio domain.PortfolioID, id domain.SeriesID) (domain.Series, error)
	// List returns the series by position, then title.
	List(ctx context.Context, portfolio domain.PortfolioID) ([]domain.Series, error)
}

// TagUsage is a tag with the number of published photos that carry it.
type TagUsage struct {
	Tag   domain.Tag
	Count int
}

type TagRepository interface {
	Save(ctx context.Context, t domain.Tag) error
	// FindBySlugs returns the tags found, in any order.
	FindBySlugs(ctx context.Context, portfolio domain.PortfolioID, slugs []string) ([]domain.Tag, error)
	// List returns the whole vocabulary of the portfolio, by slug.
	List(ctx context.Context, portfolio domain.PortfolioID) ([]domain.Tag, error)
	// ListUsed returns the tags carried by at least one published photo, in alphabetical order
	// without accents (slug): “Été” comes before “Hiver”.
	ListUsed(ctx context.Context, portfolio domain.PortfolioID) ([]TagUsage, error)
}

type ProductRepository interface {
	Save(ctx context.Context, p domain.Product) error
	// List returns the catalog of the portfolio, by ascending price then label.
	List(ctx context.Context, portfolio domain.PortfolioID) ([]domain.Product, error)
}

var (
	ErrPhotoNotFound   = errors.New("photo not found")
	ErrSeriesNotFound  = errors.New("series not found")
	ErrTagNotFound     = errors.New("tag not found")
	ErrProductNotFound = errors.New("product not found")
	ErrDuplicateSlug   = errors.New("identifier already used in this portfolio")
	// ErrFileKeyInUse: the given files already belong to another photo (S-01).
	ErrFileKeyInUse   = errors.New("file already used by another photo")
	ErrPhotoHasOrders = errors.New("photo tied to orders: hide it instead of deleting it")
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
