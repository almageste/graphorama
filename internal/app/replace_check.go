package app

import (
	"errors"
	"fmt"
	"math"
	"time"

	"github.com/almageste/graphorama/internal/domain"
)

// ImageIdentity describes the image sent for a photo. When the identity (SourceHash) designates an
// existing photo, it tells a new export of the same shot from an identifier reused by mistake for
// another photo (F-24).
type ImageIdentity struct {
	SourceHash string
	// Digest is the SHA-256 hash of the source file (“sha256:…”).
	Digest        string
	TakenAt       *time.Time
	Width, Height int
}

// ErrImageChanged: the identifier already designates a photo whose shot or framing differ.
// Replacing its image requires an explicit confirmation (--replace).
var ErrImageChanged = errors.New("this identifier already designates another photo")

// MaxRatioChange is the difference in proportions tolerated for a new export of the same photo.
const MaxRatioChange = 0.02

// checkSameImage compares the existing photo with the image sent. replaced reports a different
// image (changed hash); err reports an image that seems to be another photo: other shooting date,
// or other proportions.
func checkSameImage(old domain.Photo, img ImageIdentity) (replaced bool, err error) {
	if img.Digest == "" || old.SourceDigest == img.Digest {
		return false, nil
	}
	ref := old.Slug
	if old.TakenAt != nil && img.TakenAt != nil && !old.TakenAt.Truncate(time.Second).Equal(img.TakenAt.Truncate(time.Second)) {
		return true, fmt.Errorf("“%s” was taken on %s, the image sent on %s: %w",
			ref, old.TakenAt.Format("02/01/2006 15:04:05"), img.TakenAt.Format("02/01/2006 15:04:05"), ErrImageChanged)
	}
	if old.Width > 0 && old.Height > 0 && img.Width > 0 && img.Height > 0 {
		before := float64(old.Width) / float64(old.Height)
		after := float64(img.Width) / float64(img.Height)
		if math.Abs(after-before)/before > MaxRatioChange {
			return true, fmt.Errorf("“%s” measures %d × %d, the image sent %d × %d: %w",
				ref, old.Width, old.Height, img.Width, img.Height, ErrImageChanged)
		}
	}
	// Old photo without a known hash: there is no telling whether the image changed.
	return old.SourceDigest != "", nil
}
