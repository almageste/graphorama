package app

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/almageste/graphorama/internal/domain"
)

// Books manages the photo books of a portfolio (F-44). The browser sends the pictures and the PDF
// straight to the storage; nothing counts before it was checked here.
type Books struct {
	Books      BookRepository
	WebFiles   PublicUploadTarget
	PrintFiles PrivateUploadTarget
	Inspector  BookInspector
	IDs        IDGenerator
	Clock      Clock
	// CheckLab refuses a book for sale whose lab does not know its reference (ErrPrintProduct); nil: no check.
	CheckLab func(ctx context.Context, portfolio domain.PortfolioID, lab, ref string) error
}

var (
	ErrUnknownPicture  = errors.New("unknown picture")
	ErrBookFileTooBig  = errors.New("book file too large")
	ErrBookFileTooLong = errors.New("too many pages")
)

const (
	bookFileType = "application/pdf"
	// Reading the structure of a PDF takes a few blocks; a file that needs more than this is refused.
	bookReadLimit   = 64 << 20
	bookReadTimeout = time.Minute
)

// BookInput is what was entered for a book. Label describes the object sold.
type BookInput struct {
	Title, DescriptionMD, Label string
	PriceCents                  int
	Published, ForSale          bool
	// Provider prints the book, under the reference ProviderRef; empty: by hand.
	Provider, ProviderRef string
	// SeriesID links the book to a series (F-79); empty: none.
	SeriesID domain.SeriesID
	// Shipping costs (F-80), as for a product of the catalog.
	ShippingGroup domain.ShippingGroupID
	OwnShipping   bool
	Shipping      domain.ShippingRate
}

func (uc Books) List(ctx context.Context, pid domain.PortfolioID) ([]domain.Book, error) {
	return uc.Books.List(ctx, pid)
}

func (uc Books) Find(ctx context.Context, pid domain.PortfolioID, id domain.BookID) (domain.Book, error) {
	return uc.Books.FindByID(ctx, pid, id)
}

// Create adds a book, hidden and out of sale: its pictures come next.
func (uc Books) Create(ctx context.Context, pid domain.PortfolioID, in BookInput) (domain.Book, error) {
	wanted := domain.Slugify(in.Title)
	if wanted == "" {
		wanted = "book"
	}
	slug, err := freeSlug(wanted, func(slug string) (bool, error) {
		_, err := uc.Books.FindBySlug(ctx, pid, slug)
		if errors.Is(err, ErrBookNotFound) {
			return true, nil
		}
		return false, err
	})
	if err != nil {
		return domain.Book{}, err
	}
	in.Published, in.ForSale = false, false
	return uc.save(ctx, in.on(domain.Book{ID: domain.BookID(uc.IDs.NewID()), PortfolioID: pid, Slug: slug, CreatedAt: uc.Clock.Now().UTC(),
		Product: domain.Product{ID: domain.ProductID(uc.IDs.NewID())}}))
}

func (in BookInput) on(b domain.Book) domain.Book {
	b.Title, b.DescriptionMD, b.Published, b.SeriesID = in.Title, in.DescriptionMD, in.Published, in.SeriesID
	b.Product.Label, b.Product.PriceCents, b.Product.Active = in.Label, in.PriceCents, in.ForSale
	b.Product.Provider, b.Product.ProviderRef = in.Provider, in.ProviderRef
	b.Product.ShippingGroup, b.Product.OwnShipping, b.Product.Shipping = in.ShippingGroup, in.OwnShipping, in.Shipping
	return b
}

func (uc Books) save(ctx context.Context, b domain.Book) (domain.Book, error) {
	b.UpdatedAt = uc.Clock.Now().UTC()
	b, err := domain.NewBook(b)
	if err != nil {
		return domain.Book{}, err
	}
	return b, uc.Books.Save(ctx, b)
}

// Update keeps the address of the book: it may have been shared.
func (uc Books) Update(ctx context.Context, pid domain.PortfolioID, id domain.BookID, in BookInput) (domain.Book, error) {
	b, err := uc.Books.FindByID(ctx, pid, id)
	if err != nil {
		return domain.Book{}, err
	}
	b = in.on(b)
	if uc.CheckLab != nil && in.ForSale {
		if err := uc.CheckLab(ctx, pid, in.Provider, in.ProviderRef); err != nil {
			return domain.Book{}, err
		}
	}
	return uc.save(ctx, b)
}

// Delete removes a book that was never ordered (ErrBookHasOrders), then its files.
func (uc Books) Delete(ctx context.Context, pid domain.PortfolioID, id domain.BookID) error {
	b, err := uc.Books.FindByID(ctx, pid, id)
	if err != nil {
		return err
	}
	if err := uc.Books.Delete(ctx, pid, id); err != nil {
		return err
	}
	for _, p := range b.Pictures {
		uc.removePicture(ctx, p.WebKeyPrefix)
	}
	uc.removeFile(ctx, b.File.Key)
	return nil
}

// ---- Pictures ----

// files does for the pictures of a book what publishing does for a photo: the same checks (S-01,
// S-02), then a key that no upload URL can write to.
func (uc Books) files() PublishPhoto {
	return PublishPhoto{WebFiles: uc.WebFiles, PrintFiles: uc.PrintFiles, IDs: uc.IDs}
}

// AddPicture adds a picture just sent under webKeyPrefix (PresignUpload). The first one is the cover.
func (uc Books) AddPicture(ctx context.Context, pid domain.PortfolioID, id domain.BookID, sent domain.BookPicture) (domain.Book, error) {
	// Only a new upload: a prefix already in place may belong to a photo.
	if err := checkOwnKey(pid, sent.WebKeyPrefix, true); err != nil || !isUpload(pid, sent.WebKeyPrefix) {
		return domain.Book{}, fmt.Errorf("key %q: %w", sent.WebKeyPrefix, ErrInvalidUpload)
	}
	defer uc.removePicture(ctx, sent.WebKeyPrefix)
	b, err := uc.Books.FindByID(ctx, pid, id)
	if err != nil {
		return domain.Book{}, err
	}
	if len(b.Pictures) >= domain.MaxBookPictures {
		return domain.Book{}, domain.ErrTooManyPictures
	}
	if sent.Width <= 0 || sent.Height <= 0 {
		return domain.Book{}, domain.ErrInvalidSize
	}
	files := uc.files()
	p := domain.Photo{PortfolioID: pid, Width: sent.Width, Height: sent.Height, WebKeyPrefix: sent.WebKeyPrefix}
	web, err := files.checkWebFiles(ctx, p)
	if err != nil {
		return domain.Book{}, err
	}
	if p, err = files.keepUpload(ctx, p, web); err != nil {
		return domain.Book{}, err
	}
	b.Pictures = append(slices.Clone(b.Pictures), domain.BookPicture{WebKeyPrefix: p.WebKeyPrefix, Width: p.Width, Height: p.Height})
	saved, err := uc.save(ctx, b)
	if err != nil {
		uc.removePicture(ctx, p.WebKeyPrefix)
	}
	return saved, err
}

// RemovePicture removes a picture; the last one of a published book stays (ErrBookWithoutPicture).
func (uc Books) RemovePicture(ctx context.Context, pid domain.PortfolioID, id domain.BookID, webKeyPrefix string) error {
	b, i, err := uc.picture(ctx, pid, id, webKeyPrefix)
	if err != nil {
		return err
	}
	b.Pictures = slices.Delete(slices.Clone(b.Pictures), i, i+1)
	if _, err := uc.save(ctx, b); err != nil {
		return err
	}
	uc.removePicture(ctx, webKeyPrefix)
	return nil
}

// SetCover puts a picture first.
func (uc Books) SetCover(ctx context.Context, pid domain.PortfolioID, id domain.BookID, webKeyPrefix string) error {
	b, i, err := uc.picture(ctx, pid, id, webKeyPrefix)
	if err != nil {
		return err
	}
	cover := b.Pictures[i]
	b.Pictures = slices.Insert(slices.Delete(slices.Clone(b.Pictures), i, i+1), 0, cover)
	_, err = uc.save(ctx, b)
	return err
}

func (uc Books) picture(ctx context.Context, pid domain.PortfolioID, id domain.BookID, webKeyPrefix string) (domain.Book, int, error) {
	b, err := uc.Books.FindByID(ctx, pid, id)
	if err != nil {
		return domain.Book{}, 0, err
	}
	i := slices.IndexFunc(b.Pictures, func(p domain.BookPicture) bool { return p.WebKeyPrefix == webKeyPrefix })
	if i < 0 {
		return domain.Book{}, 0, ErrUnknownPicture
	}
	return b, i, nil
}

func (uc Books) removePicture(ctx context.Context, webKeyPrefix string) {
	uc.files().removeReplaced(ctx, domain.Photo{WebKeyPrefix: webKeyPrefix}, domain.Photo{})
}

// ---- PDF ----

// PresignFile prepares the upload of the PDF to the private storage.
func (uc Books) PresignFile(ctx context.Context, pid domain.PortfolioID) (key string, u SignedUpload, err error) {
	key = uploadPrefixOf(pid) + uc.IDs.NewID() + "/book.pdf"
	u, err = uc.PrintFiles.SignedPutURL(ctx, key, PutOptions{ContentType: bookFileType}, UploadTTL)
	return key, u, err
}

// SetFile checks the PDF just sent, then makes it the one of the book. A refused file is deleted and
// the previous one stays.
func (uc Books) SetFile(ctx context.Context, pid domain.PortfolioID, id domain.BookID, key, name string) (domain.Book, error) {
	if err := checkOwnKey(pid, key, false); err != nil || !isUpload(pid, key) || !strings.HasSuffix(key, ".pdf") {
		return domain.Book{}, fmt.Errorf("key %q: %w", key, ErrInvalidUpload)
	}
	b, err := uc.Books.FindByID(ctx, pid, id)
	if err != nil {
		return domain.Book{}, err
	}
	size, pages, err := uc.inspect(ctx, key)
	if err != nil {
		if !errors.Is(err, ErrMissingFile) {
			uc.removeFile(ctx, key)
		}
		return domain.Book{}, err
	}
	old := b.File.Key
	b.File = domain.BookFile{Key: string(pid) + "/" + uc.IDs.NewID() + "/book.pdf", Name: name, Bytes: size, Pages: pages}
	if err := uc.PrintFiles.Copy(ctx, key, b.File.Key); err != nil {
		return domain.Book{}, err
	}
	uc.removeFile(ctx, key)
	saved, err := uc.save(ctx, b)
	if err != nil {
		uc.removeFile(ctx, b.File.Key)
		return domain.Book{}, err
	}
	uc.removeFile(ctx, old)
	return saved, nil
}

func (uc Books) inspect(ctx context.Context, key string) (size int64, pages int, err error) {
	ctx, cancel := context.WithTimeout(ctx, bookReadTimeout)
	defer cancel()
	f, err := OpenStoredFile(ctx, uc.PrintFiles, key, bookReadLimit)
	if errors.Is(err, ErrFileNotFound) {
		return 0, 0, fmt.Errorf("%s: %w", key, ErrMissingFile)
	}
	if err != nil {
		return 0, 0, err
	}
	if f.Size > domain.MaxBookFileBytes {
		return 0, 0, ErrBookFileTooBig
	}
	pages, err = uc.Inspector.CountPages(f, f.Size)
	if f.Err() != nil { // the storage failed: this says nothing about the PDF
		return 0, 0, f.Err()
	}
	if err == nil && pages > domain.MaxBookPages {
		err = ErrBookFileTooLong
	}
	return f.Size, pages, err
}

// RemoveFile removes the PDF; a book on sale printed by a lab keeps it (ErrBookWithoutFile).
func (uc Books) RemoveFile(ctx context.Context, pid domain.PortfolioID, id domain.BookID) error {
	b, err := uc.Books.FindByID(ctx, pid, id)
	if err != nil {
		return err
	}
	old := b.File.Key
	b.File = domain.BookFile{}
	if _, err := uc.save(ctx, b); err != nil {
		return err
	}
	uc.removeFile(ctx, old)
	return nil
}

// FileURL signs a short link to the PDF, for the photographer (S-01).
func (uc Books) FileURL(ctx context.Context, pid domain.PortfolioID, id domain.BookID) (string, error) {
	b, err := uc.Books.FindByID(ctx, pid, id)
	if err != nil {
		return "", err
	}
	if b.File.Key == "" {
		return "", ErrFileNotFound
	}
	return uc.PrintFiles.SignedGetURL(ctx, b.File.Key, MaxSignedURLTTL)
}

// removeFile deletes a file of the private storage, on a best-effort basis.
func (uc Books) removeFile(ctx context.Context, key string) {
	if key != "" {
		_ = uc.PrintFiles.Delete(ctx, key)
	}
}
