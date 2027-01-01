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
	// exist): bounds what is read of a file sent by a client.
	GetFirstBytes(ctx context.Context, key string, n int) ([]byte, error)
	Exists(ctx context.Context, key string) (bool, error)
	// Copy writes the content of a file under another key, without going through the server when the
	// storage can do it (a print file is large). ErrFileNotFound if the source does not exist.
	Copy(ctx context.Context, from, to string) error
	// Delete does nothing if the file does not exist.
	Delete(ctx context.Context, key string) error
}

// PublicFileStore serves the web files, with a public and stable URL (P-02).
type PublicFileStore interface {
	FileStore
	// PublicURL may be a path (“/media/…”) when the site itself serves the files: each portfolio then
	// shows them under its own domain name. AbsoluteURL completes it.
	PublicURL(key string) (string, error)
}

// PrivateFileStore keeps the print files; they are only read through a signed URL.
type PrivateFileStore interface {
	FileStore
	RangeReader
	// SignedGetURL refuses a duration above MaxSignedURLTTL (S-01).
	SignedGetURL(ctx context.Context, key string, ttl time.Duration) (string, error)
}

// RangeReader reads a large file piece by piece: the PDF of a book can weigh a gigabyte (F-44).
type RangeReader interface {
	// Size returns the size of a file in bytes (ErrFileNotFound if it does not exist).
	Size(ctx context.Context, key string) (int64, error)
	// ReadRange returns at most n bytes from an offset, fewer at the end of the file, none after it.
	ReadRange(ctx context.Context, key string, offset int64, n int) ([]byte, error)
}

// BookInspector reads the PDF of a book (F-44) without rendering it.
type BookInspector interface {
	// CountPages returns ErrProtectedBookFile for a PDF closed by a password, ErrUnreadableBookFile
	// for anything that is not a PDF it can read.
	CountPages(r io.ReaderAt, size int64) (int, error)
}

var (
	ErrUnreadableBookFile = errors.New("unreadable book file")
	ErrProtectedBookFile  = errors.New("password-protected book file")
)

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
	// List returns every portfolio of the instance, the oldest first.
	List(ctx context.Context) ([]domain.Portfolio, error)
	// Create returns ErrDuplicatePortfolio if the slug or a hostname is already taken.
	Create(ctx context.Context, p domain.Portfolio) error
	// SaveSettings replaces the settings of the portfolio (texts, appearance).
	SaveSettings(ctx context.Context, id domain.PortfolioID, s domain.PortfolioSettings) error
	// SaveIdentity replaces the name and the hostnames of the portfolio (F-34);
	// ErrDuplicatePortfolio if another portfolio already uses one of these hostnames.
	SaveIdentity(ctx context.Context, id domain.PortfolioID, name string, hostnames []string) error
	// Delete erases the portfolio with everything that belongs to it; ErrPortfolioInUse if it has
	// orders, which are kept.
	Delete(ctx context.Context, id domain.PortfolioID) error
}

// LogoRepository keeps the logos of the portfolios (F-67).
type LogoRepository interface {
	// Save adds a logo; ErrPortfolioNotFound for an unknown portfolio.
	Save(ctx context.Context, pid domain.PortfolioID, f LogoFile) error
	// Find returns ErrLogoNotFound for an unknown identifier or the logo of another portfolio.
	Find(ctx context.Context, pid domain.PortfolioID, id domain.LogoID) (LogoFile, error)
	// DeleteUnused erases the logos of the portfolio created before a time, except those to keep.
	DeleteUnused(ctx context.Context, pid domain.PortfolioID, keep []domain.LogoID, before time.Time) error
}

// AppearanceRepository keeps the draft and the previous version of the appearance of a portfolio
// (F-65). The published one is in the settings of the portfolio.
type AppearanceRepository interface {
	Versions(ctx context.Context, pid domain.PortfolioID) (domain.AppearanceVersions, error)
	// SaveDraft replaces the draft; nil erases it. ErrPortfolioNotFound for an unknown portfolio.
	SaveDraft(ctx context.Context, pid domain.PortfolioID, draft *domain.Appearance) error
	// Publish saves the settings and the name of p, keeps previous and replaces the draft (nil erases
	// it): all of it or nothing.
	Publish(ctx context.Context, p domain.Portfolio, previous domain.Appearance, draft *domain.Appearance) error
}

var (
	ErrPortfolioNotFound  = errors.New("portfolio not found")
	ErrDuplicatePortfolio = errors.New("portfolio already exists (slug or hostname)")
	ErrPortfolioInUse     = errors.New("this portfolio has photos or orders")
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
	// ReplaceWebFiles gives the photo another web prefix if it still has the one expected, and changes
	// nothing else; false if the photo was deleted or its files replaced meanwhile (F-93).
	ReplaceWebFiles(ctx context.Context, portfolio domain.PortfolioID, id domain.PhotoID, expected, prefix string) (bool, error)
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
	// ProductIDsOf returns the products offered for a photo, active or not (F-33).
	ProductIDsOf(ctx context.Context, portfolio domain.PortfolioID, photo domain.PhotoID) ([]domain.ProductID, error)
}

type SeriesRepository interface {
	Save(ctx context.Context, s domain.Series) error
	FindBySlug(ctx context.Context, portfolio domain.PortfolioID, slug string) (domain.Series, error)
	FindByID(ctx context.Context, portfolio domain.PortfolioID, id domain.SeriesID) (domain.Series, error)
	// List returns the series by position, then title.
	List(ctx context.Context, portfolio domain.PortfolioID) ([]domain.Series, error)
	// Delete deletes the series; its photos and its books (F-79) stay, without it. ErrSeriesNotFound if missing.
	Delete(ctx context.Context, portfolio domain.PortfolioID, id domain.SeriesID) error
	// SetPhotoOrder gives the photos of the series the ranks 0, 1, 2… in the order of photos. A
	// photo that is not in the series is ignored; a photo of the series that is not listed keeps
	// its rank.
	SetPhotoOrder(ctx context.Context, portfolio domain.PortfolioID, series domain.SeriesID, photos []domain.PhotoID) error
	// Merge moves the photos of from into into (after its own, in their order) and its books, then
	// deletes from.
	Merge(ctx context.Context, portfolio domain.PortfolioID, from, into domain.SeriesID) error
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
	// ListWithCounts returns the whole vocabulary, by slug, with the number of photos (every
	// status) that carry each tag: the admin also sees unused tags.
	ListWithCounts(ctx context.Context, portfolio domain.PortfolioID) ([]TagUsage, error)
	// Delete removes the tag from every photo and deletes it. ErrTagNotFound if it is missing.
	Delete(ctx context.Context, portfolio domain.PortfolioID, id domain.TagID) error
	// Merge puts into on the photos that carry from, then deletes from (F-32).
	Merge(ctx context.Context, portfolio domain.PortfolioID, from, into domain.TagID) error
}

type ProductRepository interface {
	Save(ctx context.Context, p domain.Product) error
	// List returns the catalog of the portfolio, by ascending price then label. The product of a book
	// (domain.Book) is not part of it.
	List(ctx context.Context, portfolio domain.PortfolioID) ([]domain.Product, error)
	// FindByID returns a product; ErrProductNotFound if it is missing.
	FindByID(ctx context.Context, portfolio domain.PortfolioID, id domain.ProductID) (domain.Product, error)
	// PhotoCounts returns, for each product, the number of photos that offer it.
	PhotoCounts(ctx context.Context, portfolio domain.PortfolioID) (map[domain.ProductID]int, error)
	// Delete removes the product from the catalog and from the photos. ErrProductHasOrders if it
	// appears in an order: it must then be withdrawn from sale (Active = false).
	Delete(ctx context.Context, portfolio domain.PortfolioID, id domain.ProductID) error
}

// BookRepository stores the photo books (F-44), each with its product.
type BookRepository interface {
	// Save creates or replaces a book (identity: ID) and its product. ErrDuplicateSlug if another
	// book of the portfolio has this slug, ErrFileKeyInUse if it has this PDF.
	Save(ctx context.Context, b domain.Book) error
	// FindByID and FindBySlug find a book, published or not, or return ErrBookNotFound.
	FindByID(ctx context.Context, portfolio domain.PortfolioID, id domain.BookID) (domain.Book, error)
	FindBySlug(ctx context.Context, portfolio domain.PortfolioID, slug string) (domain.Book, error)
	// FindByProduct finds the book sold as this product, or returns ErrBookNotFound.
	FindByProduct(ctx context.Context, portfolio domain.PortfolioID, product domain.ProductID) (domain.Book, error)
	// List returns every book, published or not, most recent first.
	List(ctx context.Context, portfolio domain.PortfolioID) ([]domain.Book, error)
	// Delete deletes a book and its product. ErrBookHasOrders if it was ordered, ErrCheckoutOpen during a payment.
	Delete(ctx context.Context, portfolio domain.PortfolioID, id domain.BookID) error
}

var (
	ErrBookNotFound = errors.New("book not found")
	// ErrBookHasOrders: an ordered book stays, for the history.
	ErrBookHasOrders = errors.New("book present in orders: hide it instead of deleting it")
)

// OrderRepository stores the orders (F-35; created by the payment since J4).
type OrderRepository interface {
	// Create records an order and gives it the next number of the portfolio. ErrDuplicateOrder if
	// the payment has already produced an order (S-06). In the same step, an item with an Edition gets
	// its number (domain.EditionRegister.Sell), or number 0 if the edition is sold out.
	Create(ctx context.Context, o domain.Order) (domain.Order, error)
	// List returns the orders of the portfolio, most recent first.
	List(ctx context.Context, portfolio domain.PortfolioID) ([]domain.Order, error)
	// FindByID returns ErrOrderNotFound if the order is missing.
	FindByID(ctx context.Context, portfolio domain.PortfolioID, id domain.OrderID) (domain.Order, error)
	// FindByPayment returns the order born from a payment (provider and reference), or
	// ErrOrderNotFound.
	FindByPayment(ctx context.Context, portfolio domain.PortfolioID, provider, ref string) (domain.Order, error)
	// FindByTracking returns the order of a tracking page (Order.TrackingToken, at least 128 random
	// bits given by Create), or ErrOrderNotFound.
	FindByTracking(ctx context.Context, portfolio domain.PortfolioID, token string) (domain.Order, error)
	// UpdateStatus saves the new state of o (status and dates), only if the order still has status
	// from: otherwise ErrOrderChanged (two tabs, two people).
	UpdateStatus(ctx context.Context, o domain.Order, from domain.OrderStatus) error
	// UpdateShipping corrects the delivery address of a paid order, not sent to the lab yet:
	// otherwise ErrOrderChanged.
	UpdateShipping(ctx context.Context, portfolio domain.PortfolioID, id domain.OrderID, a domain.Address) error
	// MarkNotified records that the order email was sent to the recipient (F-41, F-42);
	// ErrOrderNotFound if the order is missing.
	MarkNotified(ctx context.Context, portfolio domain.PortfolioID, id domain.OrderID, to domain.OrderRecipient, at time.Time) error
	// ClaimNotification atomically claims the sending of the email to the recipient: true if the
	// email has not been sent yet and no other send is in progress (or its claim dates from before
	// staleBefore, interrupted send). Two simultaneous notifications thus send a single email.
	// ErrOrderNotFound if the order is missing.
	ClaimNotification(ctx context.Context, portfolio domain.PortfolioID, id domain.OrderID, to domain.OrderRecipient, at, staleBefore time.Time) (bool, error)
	// HoldForCheckout prevents the photo and the product of an open payment from being deleted
	// until until (ErrCheckoutOpen on deletion): otherwise a settled payment could no longer have
	// an order. ErrPhotoNotFound or ErrProductNotFound if they are missing. A book has no photo.
	HoldForCheckout(ctx context.Context, portfolio domain.PortfolioID, photo domain.PhotoID, product domain.ProductID, until time.Time) error
	// ReleaseNotification releases the claim after a failed send, so that it can be retried.
	ReleaseNotification(ctx context.Context, portfolio domain.PortfolioID, id domain.OrderID, to domain.OrderRecipient) error
}

// MasterUsage is a master folder and the number of photos it holds a file of.
type MasterUsage struct {
	Master domain.MasterFolder
	Photos int
}

// SourceRepository stores the master folders and where the photos come from (F-86, F-87).
type SourceRepository interface {
	// SaveMaster creates or renames a master folder; ErrDuplicateMaster if another one has the name.
	SaveMaster(ctx context.Context, m domain.MasterFolder) error
	// ListMasters lists the master folders by name.
	ListMasters(ctx context.Context, portfolio domain.PortfolioID) ([]MasterUsage, error)
	// DeleteMaster also forgets the locations in it; ErrMasterNotFound if missing.
	DeleteMaster(ctx context.Context, portfolio domain.PortfolioID, id domain.MasterFolderID) error
	// SaveSource replaces the record of a photo; ErrPhotoNotFound, or ErrMasterNotFound for a location
	// in an unknown master folder. The record goes away with its photo.
	SaveSource(ctx context.Context, s domain.PhotoSource) error
	// FindSource returns ErrNoSource if the photo has no record. Locations: last checked first.
	FindSource(ctx context.Context, portfolio domain.PortfolioID, photo domain.PhotoID) (domain.PhotoSource, error)
	// ListSources returns the records of all the photos, in no particular order (F-88).
	ListSources(ctx context.Context, portfolio domain.PortfolioID) ([]domain.PhotoSource, error)
}

var (
	ErrMasterNotFound  = errors.New("master folder not found")
	ErrDuplicateMaster = errors.New("another master folder already has this name")
	// ErrNoSource: photo uploaded from the browser, or before the record existed.
	ErrNoSource = errors.New("no record of where this photo comes from")
	// ErrSourceChanged: the photo was pushed again since its record was read.
	ErrSourceChanged = errors.New("the photo was pushed again meanwhile")
	// ErrSourcesUnsupported: the server is older than the command.
	ErrSourcesUnsupported = errors.New("this server does not record where the photos come from yet: update it")
)

// ArtistUsage is an artist and the number of photos that name them.
type ArtistUsage struct {
	Artist domain.Artist
	Photos int
}

// ArtistRepository stores the artists of the portfolios (F-76).
type ArtistRepository interface {
	// Save creates or replaces an artist. A default artist takes the place of the previous one.
	Save(ctx context.Context, a domain.Artist) error
	// List returns the artists, the default one first, then by name.
	List(ctx context.Context, portfolio domain.PortfolioID) ([]ArtistUsage, error)
	// Delete returns ErrArtistHasPhotos if a photo or a sold print names the artist, ErrArtistNotFound if missing.
	Delete(ctx context.Context, portfolio domain.PortfolioID, id domain.ArtistID) error
}

var (
	ErrArtistNotFound  = errors.New("artist not found")
	ErrArtistHasPhotos = errors.New("this artist is the author of photos")
	// ErrDefaultArtist: the photos that name nobody are theirs.
	ErrDefaultArtist = errors.New("the default artist cannot be deleted while there are others")
)

// ShippingGroupUsage is a shipping group and the number of its products.
type ShippingGroupUsage struct {
	Group    domain.ShippingGroup
	Products int
}

// ShippingGroupRepository stores the shipping groups of the portfolios (F-80). The product names its
// group: ProductRepository.Save returns ErrShippingGroupNotFound if it is not one of the portfolio.
type ShippingGroupRepository interface {
	// Save creates or replaces a group.
	Save(ctx context.Context, g domain.ShippingGroup) error
	// List returns the groups by name.
	List(ctx context.Context, portfolio domain.PortfolioID) ([]ShippingGroupUsage, error)
	// Delete returns ErrShippingGroupUsed if a product is in the group, ErrShippingGroupNotFound if missing.
	Delete(ctx context.Context, portfolio domain.PortfolioID, id domain.ShippingGroupID) error
}

var (
	ErrShippingGroupNotFound = errors.New("shipping group not found")
	ErrShippingGroupUsed     = errors.New("this shipping group still has products")
)

// EditionRepository stores the limited editions and their registers (F-70, F-73).
type EditionRepository interface {
	// Create saves a new edition. ErrDuplicateEdition if the photo already has one in this size,
	// ErrPhotoNotFound or ErrProductNotFound if they are missing.
	Create(ctx context.Context, e domain.Edition) error
	// Find returns ErrEditionNotFound if the edition is missing.
	Find(ctx context.Context, portfolio domain.PortfolioID, id domain.EditionID) (domain.EditionRegister, error)
	// ListByPhoto returns the editions of a photo, oldest first.
	ListByPhoto(ctx context.Context, portfolio domain.PortfolioID, photo domain.PhotoID) ([]domain.EditionRegister, error)
	// Change applies fn to the register and saves the result, or nothing if fn fails. Changes of the
	// same edition run one after the other: two buyers never get the same number. fn changes the
	// size, the mention of the signature, the closing date and the copies; it removes no copy and
	// calls no repository. The reservations are replaced by those of the register.
	Change(ctx context.Context, portfolio domain.PortfolioID, id domain.EditionID, fn func(*domain.EditionRegister) error) (domain.EditionRegister, error)
	// Numbered tells whether a real print of this size, whatever the photo, was ever entered in a
	// register, or is being paid for at that time. Test sales do not count.
	Numbered(ctx context.Context, portfolio domain.PortfolioID, product domain.ProductID, at time.Time) (bool, error)
	// HasProduct tells whether a photo has an edition in this size.
	HasProduct(ctx context.Context, portfolio domain.PortfolioID, product domain.ProductID) (bool, error)
	// Delete removes an edition whose register is empty; otherwise ErrEditionInUse.
	Delete(ctx context.Context, portfolio domain.PortfolioID, id domain.EditionID) error
}

var (
	ErrEditionNotFound  = errors.New("edition not found")
	ErrDuplicateEdition = errors.New("this photo already has an edition in this size")
	// ErrProductNumbered: the numbered prints and their certificates state the size they were sold in.
	ErrProductNumbered = errors.New("limited prints are numbered or being paid for in this size: its name and its type stay")
	// ErrProductLimited: without its type, a size with editions would be sold without a limit.
	ErrProductLimited = errors.New("a photo has a limited edition in this size: its type stays")
	// ErrEditionInUse: the register is kept, close the edition instead.
	ErrEditionInUse = errors.New("the register of this edition is not empty: close the edition instead")
)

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
	// RevokeForUser revokes the tokens created by an account in a portfolio, or in all of them if
	// portfolio is empty. Already revoked tokens keep their date.
	RevokeForUser(ctx context.Context, user domain.UserID, portfolio domain.PortfolioID, at time.Time) error
	// Touch records the last use of the token; an unknown token is ignored.
	Touch(ctx context.Context, id domain.APITokenID, at time.Time) error
}

var (
	ErrPhotoNotFound   = errors.New("photo not found")
	ErrSeriesNotFound  = errors.New("series not found")
	ErrTagNotFound     = errors.New("tag not found")
	ErrProductNotFound = errors.New("product not found")
	ErrOrderNotFound   = errors.New("order not found")
	ErrDuplicateOrder  = errors.New("this payment has already produced an order")
	ErrOrderChanged    = errors.New("the order has changed in the meantime")
	// ErrProductHasOrders: an ordered product stays in the catalog, for the history.
	ErrProductHasOrders = errors.New("product present in orders or in the register of an edition: withdraw it from sale instead")
	ErrDuplicateSlug    = errors.New("identifier already used in this portfolio")
	// ErrFileKeyInUse: the given files already belong to another photo or book (S-01).
	ErrFileKeyInUse     = errors.New("file already used by another photo or book")
	ErrAPITokenNotFound = errors.New("API token not found")
	ErrPhotoHasOrders   = errors.New("photo tied to orders or to the register of an edition: hide it instead of deleting it")
	// ErrCheckoutOpen: a payment can still be settled for this photo or product (payment page
	// open); the deletion waits for it to expire.
	ErrCheckoutOpen = errors.New("a payment may be in progress: hide the photo or withdraw the product from sale, then delete it in 40 minutes")
)

// TagSuggestionRepository keeps the AI tag suggestions (F-27, F-36, F-37).
type TagSuggestionRepository interface {
	// Record records suggestions. A label already reviewed (accepted or rejected) for the photo is
	// not changed: a rejected suggestion is no longer offered (F-37). Returns the suggestions
	// created or updated.
	Record(ctx context.Context, portfolio domain.PortfolioID, s []domain.TagSuggestion) ([]domain.TagSuggestion, error)
	// ListByPhoto returns the suggestions of a photo, by descending confidence.
	ListByPhoto(ctx context.Context, portfolio domain.PortfolioID, photo domain.PhotoID) ([]domain.TagSuggestion, error)
	// ListPending returns the pending suggestions of the portfolio, by photo then by descending
	// confidence (F-36).
	ListPending(ctx context.Context, portfolio domain.PortfolioID) ([]domain.TagSuggestion, error)
	// FindByID returns a suggestion; ErrSuggestionNotFound if it is missing.
	FindByID(ctx context.Context, portfolio domain.PortfolioID, id domain.TagSuggestionID) (domain.TagSuggestion, error)
	// Decide settles a pending suggestion: accepted (tag: the tag put on the photo) or rejected
	// (empty tag). ErrSuggestionNotFound if it is missing or already reviewed.
	Decide(ctx context.Context, portfolio domain.PortfolioID, id domain.TagSuggestionID, status domain.SuggestionStatus, tag domain.TagID, at time.Time) error
	// RetargetTag attaches to into the suggestions that pointed to from (tag merge, F-32).
	RetargetTag(ctx context.Context, portfolio domain.PortfolioID, from, into domain.TagID) error
	// Stats counts the suggestions by provider and model, and by status (F-37).
	Stats(ctx context.Context, portfolio domain.PortfolioID) ([]SuggestionStats, error)
}

// SuggestionStats counts the suggestions of one provider and model.
type SuggestionStats struct {
	Provider, Model             string
	Pending, Accepted, Rejected int
}

// ErrSuggestionNotFound: suggestion missing, of another portfolio or already reviewed.
var ErrSuggestionNotFound = errors.New("suggestion not found or already reviewed")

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
	// Clean requests the private copy at the largest of Widths, without watermark or metadata (F-93).
	Clean bool
}

// Renditions are the files produced, all sRGB JPEGs without any metadata (S-02).
type Renditions struct {
	// Width and Height are the dimensions of the source, with the orientation applied.
	Width, Height int
	Web           map[int][]byte
	Print         []byte
	AICopy        []byte
	Clean         []byte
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
	// Products are the names of the formats of the catalog.
	Products []string
	// KeepsClean: the server keeps a private copy without a watermark (F-93). Version 1.3.0 does not.
	KeepsClean bool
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

// RemoteSource is a photo online with what is needed to find its files, or to publish it again.
type RemoteSource struct {
	Photo        RemotePhoto
	CaptionMD    string
	SourceDigest string
	TakenAt      *time.Time
	Camera       string
	// Products are the names of the formats for sale.
	Products []string
	// Source is the record (F-87); nil: none.
	Source *domain.PhotoSource
	// FilesMissing: an image or the print file is missing on the server.
	FilesMissing bool
}

// RemoteMatch is a PhotoMatch as seen by the CLI.
type RemoteMatch struct {
	Photo              RemotePhoto
	Reason             MatchReason
	Certain, Unchanged bool
}

// GalleryClient is the CLI's access to an online gallery, on behalf of an API token.
type GalleryClient interface {
	Portfolio(ctx context.Context) (RemotePortfolio, error)
	Presign(ctx context.Context, req UploadRequest) (UploadPlan, error)
	// Upload sends a file to a URL obtained from Presign.
	Upload(ctx context.Context, to SignedUpload, body []byte) error
	// Publish creates the photo or updates it (same SourceHash); created is true on creation.
	Publish(ctx context.Context, in PhotoInput) (photo RemotePhoto, created bool, err error)
	// Conflicts lists the values changed in the admin since the last push that Publish would
	// replace (F-31); empty if there are none. Nothing is written.
	Conflicts(ctx context.Context, in PhotoInput) ([]FieldChange, error)
	// Recognize finds the photos online that a file is, or could be, before it is sent (F-88);
	// ErrSourcesUnsupported on a server that does not do it.
	Recognize(ctx context.Context, req RecognizeRequest) ([]RemoteMatch, error)
	ListPhotos(ctx context.Context) ([]RemotePhoto, error)
	// SetStatus and DeletePhoto accept an identifier or a slug.
	SetStatus(ctx context.Context, ref string, status domain.PhotoStatus) (RemotePhoto, error)
	DeletePhoto(ctx context.Context, ref string) error
	// Masters, SaveMaster and DeleteMaster manage the master folders (F-86); ErrSourcesUnsupported on
	// a server that does not know them.
	Masters(ctx context.Context) ([]MasterUsage, error)
	SaveMaster(ctx context.Context, id domain.MasterFolderID, name string) error
	DeleteMaster(ctx context.Context, id domain.MasterFolderID) error
	// RecordSource notes where a photo comes from (F-87); FindSource also gives its title and slug.
	// ErrNoSource without a record.
	RecordSource(ctx context.Context, ref string, s domain.PhotoSource) error
	FindSource(ctx context.Context, ref string) (RemotePhoto, SourceDetails, error)
	// ListSources describes every photo online with its record, for a check against the disks (F-89).
	// checkFiles also looks for their files in the storage, which takes longer.
	ListSources(ctx context.Context, checkFiles bool) ([]RemoteSource, error)
	// CorrectSources replaces the places of the photos (PhotoID) after a check: those with a
	// CheckedAt were seen now, the others keep their date. The photos that could not be corrected
	// are returned with the reason: ErrSourceChanged if they were pushed again meanwhile.
	CorrectSources(ctx context.Context, list []domain.PhotoSource) (map[domain.PhotoID]error, error)
	// Vocabulary returns the tag labels of the portfolio (F-27).
	Vocabulary(ctx context.Context) ([]string, error)
	// RecordSuggestions records the suggestions of a photo; returns how many were kept.
	RecordSuggestions(ctx context.Context, ref string, s Suggestions, decided map[string]domain.SuggestionStatus) (int, error)
	// FetchImage downloads a public image of the gallery (ImageURL).
	FetchImage(ctx context.Context, url string) ([]byte, error)
	// StartBackup and BackupStatus: copies of the server outside it (F-69); ErrNoBackup if the server
	// has none, ErrBackupRecent right after a copy.
	StartBackup(ctx context.Context) (BackupStatus, error)
	BackupStatus(ctx context.Context) (BackupStatus, error)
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

// ---- Admin accounts and sessions (F-30, S-03) ----

// UserRepository stores the accounts and their memberships. Accounts are global to the instance;
// access to a portfolio always goes through a membership.
type UserRepository interface {
	// Create returns ErrDuplicateUser if the address is already taken.
	Create(ctx context.Context, u domain.User) error
	FindByEmail(ctx context.Context, email string) (domain.User, error)
	FindByID(ctx context.Context, id domain.UserID) (domain.User, error)
	SetPassword(ctx context.Context, id domain.UserID, hash string) error
	// SetTOTPSecret replaces the secret, resets the last step used and erases the rescue code.
	SetTOTPSecret(ctx context.Context, id domain.UserID, secret string) error
	// TOTPSecrets returns the secrets as they are stored, by account, those of accounts without any
	// portfolio included.
	TOTPSecrets(ctx context.Context) (map[domain.UserID]string, error)
	// ReplaceTOTPSecret writes another form of the same secret (encrypted, S-07), if it is still old: the
	// last step used and the rescue code stay. Does nothing otherwise.
	ReplaceTOTPSecret(ctx context.Context, id domain.UserID, old, value string) error
	// UseTOTPStep records the step of an accepted code, only if it is later than the last one:
	// returns false if another call has already consumed it (two simultaneous sign-ins).
	UseTOTPStep(ctx context.Context, id domain.UserID, step int64) (bool, error)
	// SetRescueCode replaces the rescue code of the account; its tries start again from zero.
	SetRescueCode(ctx context.Context, id domain.UserID, hash string, expires time.Time) error
	// TryRescueCode counts a try and returns the hash to compare; empty if the account has no code,
	// if it has expired, or if maxTries were already made. The try counts even if several arrive
	// together.
	TryRescueCode(ctx context.Context, id domain.UserID, now time.Time, maxTries int) (string, error)
	// UseRescueCode erases the code if it still has this hash: returns false if another call has
	// already consumed it.
	UseRescueCode(ctx context.Context, id domain.UserID, hash string) (bool, error)
	// Delete deletes the account, its memberships, its sessions and its API tokens.
	Delete(ctx context.Context, id domain.UserID) error
	// AddMembership creates or replaces the account's membership of the portfolio.
	AddMembership(ctx context.Context, m domain.Membership) error
	// MembershipOf returns ErrUserNotFound if the account is not a member of the portfolio.
	MembershipOf(ctx context.Context, portfolio domain.PortfolioID, user domain.UserID) (domain.Membership, error)
	// RemoveMembership returns ErrUserNotFound if the account is not a member of the portfolio.
	RemoveMembership(ctx context.Context, portfolio domain.PortfolioID, user domain.UserID) error
	// Memberships returns the memberships of an account in the whole instance.
	Memberships(ctx context.Context, user domain.UserID) ([]domain.Membership, error)
	// ListMembers returns the member accounts of the portfolio, by address.
	ListMembers(ctx context.Context, portfolio domain.PortfolioID) ([]domain.User, error)
}

var (
	ErrUserNotFound  = errors.New("account not found")
	ErrDuplicateUser = errors.New("email address already used by an account")
)

// AdminSessionRepository stores the sessions by the hash of their identifier.
type AdminSessionRepository interface {
	Create(ctx context.Context, s domain.AdminSession) error
	// Find returns ErrSessionNotFound if the hash is unknown, whatever the expiry.
	Find(ctx context.Context, idHash string) (domain.AdminSession, error)
	// Touch updates the last activity.
	Touch(ctx context.Context, idHash string, at time.Time) error
	// Delete does nothing if the session does not exist.
	Delete(ctx context.Context, idHash string) error
	// DeleteForUser closes every session of an account (password changed…), except keep.
	DeleteForUser(ctx context.Context, user domain.UserID, keep string) error
	// DeleteExpired deletes the sessions that expired before before.
	DeleteExpired(ctx context.Context, before time.Time) error
}

var ErrSessionNotFound = errors.New("session not found")

// LoginThrottle counts recent sign-in attempts by key (email address, network, pair of both),
// within a portfolio. They are in the database: the limit holds even with several container
// instances or after a restart. An attempt is recorded before the password is checked (simultaneous
// requests see each other), then forgotten if it succeeds.
type LoginThrottle interface {
	// RecordFailure records an attempt and returns its identifier (for Forget).
	RecordFailure(ctx context.Context, portfolio domain.PortfolioID, key string, at time.Time) (int64, error)
	// Forget deletes a recorded attempt; does nothing if it no longer exists.
	Forget(ctx context.Context, portfolio domain.PortfolioID, id int64) error
	// CountFailures counts the failures of the key later than since (excluded).
	CountFailures(ctx context.Context, portfolio domain.PortfolioID, key string, since time.Time) (int, error)
	// Clear deletes the failures of the key (successful sign-in).
	Clear(ctx context.Context, portfolio domain.PortfolioID, key string) error
	// DeleteBefore deletes the failures older than before, for all portfolios.
	DeleteBefore(ctx context.Context, before time.Time) error
}

// PasswordHasher hashes the passwords (Argon2id, S-03).
type PasswordHasher interface {
	Hash(password string) (string, error)
	// Verify compares in constant time; an unreadable hash is an error, not a refusal.
	Verify(hash, password string) (bool, error)
}

// ---- Payment (F-40, F-41, F-45, S-06) ----
//
// Payment is optional: without a provider, the photo page has no “Order” button. The amount is
// always computed by the server from the catalog, never read from the form. Card data stays with
// the provider (S-08).

// CheckoutItem is an item of the payment page: a photo in one size.
type CheckoutItem struct {
	// Photo is empty for a book, which its product identifies.
	Photo   domain.PhotoID
	Product domain.ProductID
	// Label is the label displayed on the payment page: “Winter Lake · Print 30 × 40”.
	Label string
	// ImageURL is optional: public (watermarked) thumbnail displayed on the payment page.
	ImageURL        string
	Quantity        int
	UnitAmountCents int
	// Limited: sold as a print of an edition (F-72); it comes back in PaymentItem.
	Limited bool
}

// CheckoutRequest describes a purchase: one or more items (cart, Q-03), one currency.
type CheckoutRequest struct {
	Portfolio domain.PortfolioID
	Items     []CheckoutItem
	Currency  string
	// ShippingCents is charged once, under ShippingLabel; without a label, no shipping is shown (F-80).
	ShippingCents int
	ShippingLabel string
	// SuccessURL and CancelURL are the return addresses on the gallery.
	SuccessURL, CancelURL string
	// ExpiresAt: the payment page can no longer be paid after it (at least 30 minutes at Stripe);
	// the order thus stays possible as long as the payment is.
	ExpiresAt time.Time
	// Locale is the language of the payment page: that of the portfolio (F-55).
	Locale domain.Locale
	// CardOnly refuses the delayed payment methods, confirmed after the page expires (F-72).
	CardOnly bool
	// Reservation holds the limited prints of the page; it comes back in Payment.
	Reservation domain.ReservationID
}

// CheckoutSession is a payment page open at the provider.
type CheckoutSession struct {
	// Ref identifies the payment at the provider; the order takes it over (PaymentRef).
	Ref string
	URL string
	// Reserved: the page holds prints of limited editions (set by StartCheckout).
	Reserved bool
}

// PaymentItem is a paid item: it comes back as CheckoutItem gave it.
type PaymentItem struct {
	Photo           domain.PhotoID
	Product         domain.ProductID
	Quantity        int
	UnitAmountCents int
	Limited         bool
}

// Payment is a payment confirmed by the provider, after checking its signature. Portfolio and Items
// come back as CheckoutRequest gave them; AmountCents is the amount actually collected.
type Payment struct {
	Provider, Ref               string
	Portfolio                   domain.PortfolioID
	Items                       []PaymentItem
	AmountCents                 int
	ShippingCents               int
	Currency                    string
	CustomerName, CustomerEmail string
	// Test: no real money moved (test mode of the provider).
	Test     bool
	Shipping domain.Address
	// Reservation is the one of the request, empty without a limited print.
	Reservation domain.ReservationID
}

// PaymentProvider opens payment pages and reads the provider's notifications.
type PaymentProvider interface {
	// Name is the name of the provider, recorded in the order (“stripe”).
	Name() string
	// TestMode: no real money moves (test key).
	TestMode() bool
	// CreateCheckout opens a payment page; ErrPaymentUnavailable if the provider is unreachable or
	// refuses the request.
	CreateCheckout(ctx context.Context, req CheckoutRequest) (CheckoutSession, error)
	// ParseWebhook checks the signature of a notification, then reads it (S-06). It returns paid =
	// true for a confirmed payment, false for an event with no follow-up (pending payment, other
	// event type). ErrInvalidWebhook if the signature is missing, wrong or too old;
	// ErrUnexpectedPayment if the notification is properly signed but its content is unreadable or
	// unexpected.
	ParseWebhook(payload []byte, signature string) (p Payment, paid bool, err error)
}

var (
	// ErrPaymentUnavailable: payment provider unreachable or failing.
	ErrPaymentUnavailable = errors.New("payment unavailable at the moment")
	// ErrInvalidWebhook: notification not signed by the provider, replayed or unreadable.
	ErrInvalidWebhook = errors.New("payment notification refused")
	// ErrUnexpectedPayment: genuine notification with unexpected content (zero quantity, unreadable
	// object); to be looked into, it is not a forgery.
	ErrUnexpectedPayment = errors.New("payment notification with unexpected content")
)

// ---- E-mail (F-41, F-42) ------------------------------------------------------------------
//
// Email is optional: without a provider, notifications go to the log and the admin shows the orders
// to process.

// Email is a plain text message (UTF-8): no HTML, no remote image, no tracker.
type Email struct {
	To      []string
	ReplyTo string
	Subject string
	Text    string
}

// Mailer sends emails.
type Mailer interface {
	// Send sends the message. ErrInvalidEmail if an address or the subject is invalid (line break,
	// control character); ErrMailUnavailable if the server refuses or does not reply.
	Send(ctx context.Context, m Email) error
	// Delivers tells whether messages are really sent (false for the log).
	Delivers() bool
}

var (
	ErrInvalidEmail    = errors.New("invalid email")
	ErrMailUnavailable = errors.New("email cannot be sent at the moment")
)

// CheckEmail checks a message before it is sent: at least one recipient, simple addresses
// (“name@domain”, without a display name or a line break) and a one-line subject. Nothing can thus
// add a header or a recipient (header injection).
func CheckEmail(m Email) error {
	if len(m.To) == 0 || len(m.To) > 10 {
		return fmt.Errorf("%d recipients: %w", len(m.To), ErrInvalidEmail)
	}
	addrs := append([]string{}, m.To...)
	if m.ReplyTo != "" {
		addrs = append(addrs, m.ReplyTo)
	}
	for _, a := range addrs {
		if _, err := domain.NormalizeEmail(a); err != nil || strings.TrimSpace(a) != a {
			return fmt.Errorf("address %s: %w", MaskEmail(a), ErrInvalidEmail)
		}
		// A Unicode address (“élodie@…”) requires SMTPUTF8, which many servers lack: an explicit
		// refusal rather than a lost email.
		for _, c := range a {
			if c > 0x7e {
				return fmt.Errorf("address %s: non-ASCII characters not supported: %w", MaskEmail(a), ErrInvalidEmail)
			}
		}
	}
	if strings.TrimSpace(m.Subject) == "" || len(m.Subject) > 250 || strings.ContainsAny(m.Subject, "\r\n") || domain.CheckText(m.Subject, false) != nil {
		return fmt.Errorf("subject: %w", ErrInvalidEmail)
	}
	return nil
}

// SourceFiles gives access to the files of the photographer, in the master folders plugged in and
// elsewhere on the computer. Read only: nothing is ever changed there (F-86).
type SourceFiles interface {
	// Plugged lists the master folders that can be read now.
	Plugged() []domain.MasterFolderID
	// Locate gives the master folder of a file recorded with an absolute path, or in a master folder
	// that holds another one, if it is in one now.
	Locate(l domain.SourceLocation) domain.SourceLocation
	// Stat reads a file; fs.ErrNotExist if it is not there.
	Stat(ctx context.Context, l domain.SourceLocation) (FileState, error)
	// Photos lists the paths of the RAW files and of the images of a master folder.
	Photos(ctx context.Context, master domain.MasterFolderID) ([]string, error)
	// Shot reads the shooting date of an image; nil without one.
	Shot(ctx context.Context, l domain.SourceLocation) (*time.Time, error)
	// Original finds the original of an export; nil if the export is its own original.
	Original(ctx context.Context, export domain.SourceLocation) (*domain.SourceLocation, error)
	// Spec reads the description file of an export; without one, the digest is empty.
	Spec(ctx context.Context, export domain.SourceLocation) (FileState, error)
}

// FileState is the content of a file at a given moment.
type FileState struct {
	Digest  string
	ModTime time.Time
}
