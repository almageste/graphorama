package app

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"time"

	"github.com/almageste/graphorama/internal/domain"
)

// UploadTTL is the lifetime of the upload URLs: enough to send a photo over a slow connection,
// without exceeding the limit of signed URLs (S-01).
const UploadTTL = 15 * time.Minute

// Cache-Control of the web files: their key changes with their content (P-02).
const WebCacheControl = "public, max-age=31536000, immutable"

// UploadRequest describes the files a client wants to send for a photo.
type UploadRequest struct {
	// Widths are the web widths produced, among domain.WebWidths.
	Widths []int
	// Print requests a URL for the print file (photo for sale).
	Print bool
	// Clean requests a URL for the private copy without a watermark (F-93).
	Clean bool
	// Image, if given, is compared with the photo of the same identity before anything is sent: an
	// identifier reused for another photo is refused (ErrImageChanged), unless Replace is set.
	Image   *ImageIdentity
	Replace bool
}

// UploadPlan gives the keys to use and the direct upload URLs.
type UploadPlan struct {
	WebKeyPrefix string
	Web          map[int]SignedUpload
	PrintKey     string
	Print        *SignedUpload
	CleanKey     string
	Clean        *SignedUpload
}

var ErrInvalidUpload = fmt.Errorf("invalid upload")

// UploadPrefix holds the files just sent, “uploads/<portfolio>/<id>/…”. An upload URL stays valid for
// 15 minutes: PublishPhoto moves the files it accepts to keys that no URL can write to. What remains
// under this prefix belongs to abandoned uploads and can be deleted after a day.
const UploadPrefix = "uploads/"

func uploadPrefixOf(pid domain.PortfolioID) string { return UploadPrefix + string(pid) + "/" }

// PresignUpload prepares the direct upload of a photo's files to storage (F-23). The keys are
// chosen by the server, under the upload prefix of the portfolio: a client cannot write anywhere
// else, in particular over a published photo.
type PresignUpload struct {
	Web   PublicUploadTarget
	Print PrivateUploadTarget
	IDs   IDGenerator
	// Photos allows checking UploadRequest.Image; without it, only PublishPhoto checks.
	Photos PhotoRepository
}

func (uc PresignUpload) Execute(ctx context.Context, pid domain.PortfolioID, req UploadRequest) (UploadPlan, error) {
	if len(req.Widths) == 0 {
		return UploadPlan{}, fmt.Errorf("no width requested: %w", ErrInvalidUpload)
	}
	if req.Image != nil && !req.Replace && uc.Photos != nil {
		old, err := uc.Photos.FindBySourceHash(ctx, pid, req.Image.SourceHash)
		switch {
		case err == nil:
			if _, err := checkSameImage(old, *req.Image); err != nil {
				return UploadPlan{}, err
			}
		case !errors.Is(err, ErrPhotoNotFound):
			return UploadPlan{}, err
		}
	}
	plan := UploadPlan{WebKeyPrefix: uploadPrefixOf(pid) + uc.IDs.NewID(), Web: map[int]SignedUpload{}}
	for _, w := range req.Widths {
		if !slices.Contains(domain.WebWidths, w) {
			return UploadPlan{}, fmt.Errorf("width %d (expected %v): %w", w, domain.WebWidths, ErrInvalidUpload)
		}
		u, err := uc.Web.SignedPutURL(ctx, domain.WebKey(plan.WebKeyPrefix, w),
			PutOptions{ContentType: "image/jpeg", CacheControl: WebCacheControl}, UploadTTL)
		if err != nil {
			return UploadPlan{}, err
		}
		plan.Web[w] = u
	}
	var err error
	if req.Print {
		if plan.PrintKey, plan.Print, err = uc.private(ctx, pid, printFileName); err != nil {
			return UploadPlan{}, err
		}
	}
	if req.Clean {
		if plan.CleanKey, plan.Clean, err = uc.private(ctx, pid, cleanFileName); err != nil {
			return UploadPlan{}, err
		}
	}
	return plan, nil
}

// Names of the private files of a photo.
const (
	printFileName = "/print.jpg"
	cleanFileName = "/clean.jpg"
)

// private prepares the upload of a file to the private storage.
func (uc PresignUpload) private(ctx context.Context, pid domain.PortfolioID, name string) (string, *SignedUpload, error) {
	key := uploadPrefixOf(pid) + uc.IDs.NewID() + name
	u, err := uc.Print.SignedPutURL(ctx, key, PutOptions{ContentType: "image/jpeg"}, UploadTTL)
	return key, &u, err
}

// AbsoluteURL completes the URL of a file, which a store served by the site gives as a path, with the
// scheme and the host of base. An absolute URL is left as it is.
func AbsoluteURL(base, file string) string {
	b, err := url.Parse(base)
	if err != nil {
		return file
	}
	u, err := b.Parse(file)
	if err != nil {
		return file
	}
	return u.String()
}
