// Package app holds the use cases of Graphorama and the ports (interfaces) that the adapters
// implement. It only knows the domain (SPEC §6).
package app

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/almageste/graphorama/internal/domain"
)

// ---- File storage ----
//
// The application uses two logical locations:
//   - “web”: public, compressed, watermarked files without metadata;
//   - “print”: private, only read through a short-lived signed URL (S-01). The cold archive (F-25)
//     is never read by the server: only the CLI writes to it (ArchiveStore).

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
	// GetFirstBytes returns at most the first n bytes of the file (ErrFileNotFound if it does not
	// exist): enough to read a header without loading the whole file.
	GetFirstBytes(ctx context.Context, key string, n int) ([]byte, error)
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

// SignedUpload is a URL for sending a file directly (PUT), with the headers the client must send as
// they are: the file does not go through the server (SPEC §9).
type SignedUpload struct {
	URL     string            `json:"url"`
	Method  string            `json:"method"`
	Headers map[string]string `json:"headers"`
}

// UploadSigner signs upload URLs to a location (“web” or “print”).
type UploadSigner interface {
	// SignedPutURL refuses a duration above MaxSignedURLTTL.
	SignedPutURL(ctx context.Context, key string, opts PutOptions, ttl time.Duration) (SignedUpload, error)
}

// PublicUploadTarget and PrivateUploadTarget tell the two upload locations apart by type: swapping
// them in the wiring does not compile, and a print file cannot be sent to public storage by mistake
// (S-01).
type PublicUploadTarget interface {
	PublicFileStore
	UploadSigner
}

type PrivateUploadTarget interface {
	PrivateFileStore
	UploadSigner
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
	// ErrPhotoNotFound. Only for the administration (API, CLI).
	FindByID(ctx context.Context, portfolio domain.PortfolioID, id domain.PhotoID) (domain.Photo, error)
	FindBySlug(ctx context.Context, portfolio domain.PortfolioID, slug string) (domain.Photo, error)
	FindBySourceHash(ctx context.Context, portfolio domain.PortfolioID, hash string) (domain.Photo, error)
	// ListAll returns every photo, whatever its status, most recent first.
	ListAll(ctx context.Context, portfolio domain.PortfolioID) ([]domain.Photo, error)
	// Delete deletes the photo, its tags, series, products and suggestions; ErrPhotoNotFound if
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
	// List returns the whole vocabulary of the portfolio, by slug (F-27: sent to the model).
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

// APITokenRepository stores the API tokens (S-04), by their hash only.
type APITokenRepository interface {
	Create(ctx context.Context, t domain.APIToken) error
	// FindByHash returns the token, revoked or not, or ErrAPITokenNotFound. The lookup is global:
	// the token is what designates the portfolio.
	FindByHash(ctx context.Context, hash string) (domain.APIToken, error)
	// List returns the tokens of the portfolio, most recent first.
	List(ctx context.Context, portfolio domain.PortfolioID) ([]domain.APIToken, error)
	// Revoke revokes a token of the portfolio; ErrAPITokenNotFound if it does not exist.
	Revoke(ctx context.Context, portfolio domain.PortfolioID, id domain.APITokenID, at time.Time) error
}

var (
	ErrPhotoNotFound   = errors.New("photo not found")
	ErrSeriesNotFound  = errors.New("series not found")
	ErrTagNotFound     = errors.New("tag not found")
	ErrProductNotFound = errors.New("product not found")
	ErrDuplicateSlug   = errors.New("identifier already used in this portfolio")
	// ErrFileKeyInUse: the given files already belong to another photo (S-01).
	ErrFileKeyInUse     = errors.New("file already used by another photo")
	ErrAPITokenNotFound = errors.New("API token not found")
	ErrPhotoHasOrders   = errors.New("photo tied to orders: hide it instead of deleting it")
)

// TagSuggestionRepository keeps the AI tag suggestions (F-27, F-36, F-37).
type TagSuggestionRepository interface {
	// Record records suggestions. A label already reviewed (accepted or rejected) for the photo is
	// not changed: a rejected suggestion is no longer offered (F-37). Returns the suggestions
	// created or updated.
	Record(ctx context.Context, portfolio domain.PortfolioID, s []domain.TagSuggestion) ([]domain.TagSuggestion, error)
	// ListByPhoto returns the suggestions of a photo, by descending confidence.
	ListByPhoto(ctx context.Context, portfolio domain.PortfolioID, photo domain.PhotoID) ([]domain.TagSuggestion, error)
}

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

// ---- Image processing (CLI) ----
//
// The CLI prepares the files on the photographer's computer (F-22): the server processes no image.
// Both ports are in pure Go, without any system library.

// PhotoMetadata groups the useful metadata of a source file (F-21).
type PhotoMetadata struct {
	TakenAt   *time.Time
	Technical domain.TechnicalData
	// Orientation is the EXIF value (1 to 8); 0 or 1: upright image.
	Orientation int
	// HasGPS reports coordinates in the source file. They are never read nor published (F-21): this
	// only serves to warn the user.
	HasGPS bool
}

// ExifReader reads the metadata of a JPEG or TIFF file. A file without EXIF gives empty metadata,
// not an error.
type ExifReader interface {
	Read(source []byte) (PhotoMetadata, error)
}

// ProcessOptions describes the files to produce from a source.
type ProcessOptions struct {
	// Widths are the web widths (domain.WebWidths); a narrower source is never enlarged.
	Widths []int
	// EXIF orientation of the source, applied to the pixels (the files produced no longer have
	// EXIF).
	Orientation int
	// Watermark is the watermark embedded in the web files (already resolved).
	Watermark domain.Watermark
	// WatermarkPNG, optional, replaces the text with an image (logo): PNG with transparency.
	WatermarkPNG []byte
	// Print requests the full-resolution print file, without a watermark.
	Print bool
	// AIWidth requests a copy without watermark or metadata for the AI (F-27, S-09); 0: none.
	AIWidth int
}

// Renditions are the files produced, all sRGB JPEGs without any metadata (S-02).
type Renditions struct {
	// Width and Height are the dimensions of the source, with the orientation applied.
	Width, Height int
	Web           map[int][]byte
	Print         []byte
	AICopy        []byte
}

// ImageProcessor produces the web files, the print file and the copy for the AI (F-22).
type ImageProcessor interface {
	Process(source []byte, opts ProcessOptions) (Renditions, error)
}

var ErrUnsupportedImage = errors.New("unsupported image format (JPEG, TIFF or PNG expected)")

// ErrColorProfile reports a source in a color space other than sRGB (Adobe RGB, ProPhoto, CMYK…):
// without conversion, its colors would be wrong on the site and at the lab (F-22).
var ErrColorProfile = errors.New("unsupported color profile")

// ---- Gallery client (CLI) ----
//
// The CLI talks to the server through the admin API (SPEC §9): it prepares the files, sends them
// directly to storage through a presigned URL, then creates or updates the photo.

// RemotePortfolio describes the portfolio the token gives access to.
type RemotePortfolio struct {
	Slug, Name, URL string
	WebWidths       []int
	// Watermark is the watermark of the portfolio, with default values applied.
	Watermark domain.Watermark
	// Locale is the language of the portfolio (F-55): that of the suggested tags.
	Locale domain.Locale
}

// RemotePhoto is a photo as the admin API describes it.
type RemotePhoto struct {
	ID, Slug, Title string
	Status          domain.PhotoStatus
	Featured        bool
	ForSale         bool
	SourceHash      string
	Tags, Series    []string
	URL             string
	// ImageURL is the 1,200 px web size (watermarked), used to run the suggestions again.
	ImageURL  string
	UpdatedAt time.Time
	// ImageReplaced is only set by Publish: the photo existed and its image changed.
	ImageReplaced bool
}

// GalleryClient is the CLI's access to an online gallery, on behalf of an API token.
type GalleryClient interface {
	Portfolio(ctx context.Context) (RemotePortfolio, error)
	Presign(ctx context.Context, req UploadRequest) (UploadPlan, error)
	// Upload sends a file to a URL obtained from Presign.
	Upload(ctx context.Context, to SignedUpload, body []byte) error
	// Publish creates the photo or updates it (same SourceHash); created is true on creation.
	Publish(ctx context.Context, in PhotoInput) (photo RemotePhoto, created bool, err error)
	ListPhotos(ctx context.Context) ([]RemotePhoto, error)
	// SetStatus and DeletePhoto accept an identifier or a slug.
	SetStatus(ctx context.Context, ref string, status domain.PhotoStatus) (RemotePhoto, error)
	DeletePhoto(ctx context.Context, ref string) error
	// Vocabulary returns the tag labels of the portfolio (F-27).
	Vocabulary(ctx context.Context) ([]string, error)
	// RecordSuggestions records the suggestions of a photo; returns how many were kept.
	RecordSuggestions(ctx context.Context, ref string, s Suggestions, decided map[string]domain.SuggestionStatus) (int, error)
	// FetchImage downloads a public image of the gallery (ImageURL).
	FetchImage(ctx context.Context, url string) ([]byte, error)
}

// ErrUnauthorized: token missing, unknown or revoked.
var ErrUnauthorized = errors.New("API token refused")

// ArchiveStore is the cold archive of the originals (F-25): RAW and XMP, never read by the
// application. Key: “<portfolio>/<year>/<month>/<file>”.
type ArchiveStore interface {
	// Stat describes a file already archived; found is false if it does not exist.
	Stat(ctx context.Context, key string) (f ArchivedFile, found bool, err error)
	// Put archives a file; sha256 is its hash (hexadecimal), kept with it.
	Put(ctx context.Context, key string, body io.Reader, size int64, sha256 string) error
}

// ArchivedFile describes a file of the archive. SHA256 (hexadecimal) is empty if the archive does
// not know it (file put there by hand): the file is then sent again.
type ArchivedFile struct {
	Size   int64
	SHA256 string
}

// ---- AI tag suggestions (CLI) ----

// SuggestRequest is what the model receives (S-09): a reduced copy without metadata, the vocabulary
// of the portfolio and a few useful shooting data.
type SuggestRequest struct {
	Image      []byte
	Vocabulary []string
	FocalMM    float64
	TakenAt    *time.Time
	// Locale is the language of the suggestions; empty: French.
	Locale domain.Locale
}

// SuggestedTag is a proposed tag; Existing is true if it belongs to the vocabulary.
type SuggestedTag struct {
	Label      string
	Confidence float64
	Existing   bool
}

// Suggestions is the validated reply of a model (F-27).
type Suggestions struct {
	Tags            []SuggestedTag
	Title, Alt      string
	Provider, Model string
}

// TagSuggester queries a vision model. It is optional: its absence, failure or slowness never
// prevents publishing (F-29).
type TagSuggester interface {
	Suggest(ctx context.Context, req SuggestRequest) (Suggestions, error)
}

var (
	// ErrSuggesterUnavailable: provider unreachable, failing or too slow.
	ErrSuggesterUnavailable = errors.New("AI provider unavailable")
	// ErrInvalidSuggestions: reply that does not follow the expected schema.
	ErrInvalidSuggestions = errors.New("invalid reply from the model")
)
