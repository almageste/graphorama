package domain

import (
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// WebWidths are the widths of the web files produced for each photo (F-06, F-22).
var WebWidths = []int{480, 1200, 2000}

// OpenGraphWidth is the width of the sharing thumbnail (F-07).
const OpenGraphWidth = 1200

// WebKey returns the storage key of the web file of a given width.
func WebKey(prefix string, width int) string {
	return strings.TrimSuffix(prefix, "/") + "/" + strconv.Itoa(width) + ".jpg"
}

// MaxTagFilters limits the number of tags combined in a filter (F-03).
const MaxTagFilters = 5

var (
	ErrEmptyTitle      = errors.New("title required")
	ErrInvalidSize     = errors.New("invalid dimensions")
	ErrTooManyFilters  = errors.New("too many combined tags")
	ErrDuplicateSeries = errors.New("series repeated for the same photo")
)

// NewPhoto validates a photo: slug, title, dimensions and web file prefix. Bounds of the texts of a
// photo (J3 QA, B4).
const (
	MaxPhotoTitle   = 200
	MaxPhotoCaption = 10_000
	// MaxPhotoTags bounds the number of tags of a photo.
	MaxPhotoTags = 50
)

func NewPhoto(p Photo) (Photo, error) {
	p.Title = strings.TrimSpace(p.Title)
	switch {
	case utf8.RuneCountInString(p.Title) > MaxPhotoTitle:
		return Photo{}, fmt.Errorf("title: at most %d characters: %w", MaxPhotoTitle, ErrTextTooLong)
	case utf8.RuneCountInString(p.CaptionMD) > MaxPhotoCaption:
		return Photo{}, fmt.Errorf("caption: at most %d characters: %w", MaxPhotoCaption, ErrTextTooLong)
	case !IsValidSlug(p.Slug):
		return Photo{}, fmt.Errorf("photo “%s”: %w", p.Slug, ErrInvalidSlug)
	case p.Title == "":
		return Photo{}, fmt.Errorf("photo “%s”: %w", p.Slug, ErrEmptyTitle)
	case p.Width <= 0 || p.Height <= 0:
		return Photo{}, fmt.Errorf("photo “%s”: %w", p.Slug, ErrInvalidSize)
	case p.WebKeyPrefix == "":
		return Photo{}, fmt.Errorf("photo “%s”: missing web file prefix", p.Slug)
	}
	for _, f := range []struct {
		name, value string
		multiline   bool
	}{
		{"title", p.Title, false}, {"caption", p.CaptionMD, true},
		{"camera", p.Technical.Camera, false}, {"lens", p.Technical.Lens, false}, {"shutter", p.Technical.Shutter, false},
	} {
		if err := CheckText(f.value, f.multiline); err != nil {
			return Photo{}, fmt.Errorf("photo “%s”, %s: %w", p.Slug, f.name, err)
		}
	}
	seen := map[SeriesID]bool{}
	for _, m := range p.Series {
		if m.SeriesID == "" || seen[m.SeriesID] {
			return Photo{}, fmt.Errorf("photo “%s”, series %q: %w", p.Slug, m.SeriesID, ErrDuplicateSeries)
		}
		seen[m.SeriesID] = true
	}
	if p.Status == "" {
		p.Status = PhotoDraft
	}
	return p, nil
}

// InSeries tells whether the photo belongs to series id (F-10).
func (p Photo) InSeries(id SeriesID) bool {
	return slices.ContainsFunc(p.Series, func(m SeriesMembership) bool { return m.SeriesID == id })
}

// SeriesIDs returns the series of the photo, in the order of Series.
func (p Photo) SeriesIDs() []SeriesID {
	out := make([]SeriesID, len(p.Series))
	for i, m := range p.Series {
		out[i] = m.SeriesID
	}
	return out
}

// AltText is the alternative text of the image: the title is the fallback (Q-04).
func (p Photo) AltText() string { return p.Title }

// HeightFor returns the height of a web file of width w, keeping proportions. An image narrower
// than w is never enlarged.
func (p Photo) HeightFor(w int) int {
	if p.Width <= 0 {
		return 0
	}
	if w > p.Width {
		w = p.Width
	}
	return (p.Height*w + p.Width/2) / p.Width
}

// DisplayWidth returns the actual width of a web file of width w: an image narrower than w is never
// enlarged, its width stays that of the original.
func (p Photo) DisplayWidth(w int) int {
	if p.Width > 0 && w > p.Width {
		return p.Width
	}
	return w
}

// WebSizes returns the widths actually available (without enlargement).
func (p Photo) WebSizes() []int {
	var out []int
	for _, w := range WebWidths {
		if w <= p.Width {
			out = append(out, w)
		}
	}
	if len(out) == 0 {
		out = []int{WebWidths[0]}
	}
	return out
}

// IsPublic tells whether visitors can see the photo.
func (p Photo) IsPublic() bool { return p.Status == PhotoPublished }

// NewSeries validates a series.
func NewSeries(s Series) (Series, error) {
	s.Title = strings.TrimSpace(s.Title)
	if !IsValidSlug(s.Slug) {
		return Series{}, fmt.Errorf("series “%s”: %w", s.Slug, ErrInvalidSlug)
	}
	if s.Title == "" {
		return Series{}, fmt.Errorf("series “%s”: %w", s.Slug, ErrEmptyTitle)
	}
	if err := CheckText(s.Title, false); err != nil {
		return Series{}, fmt.Errorf("series “%s”: %w", s.Slug, err)
	}
	return s, nil
}

// NewTag creates a tag from a free label; the slug is derived from it.
func NewTag(id TagID, portfolio PortfolioID, label string) (Tag, error) {
	label = strings.TrimSpace(label)
	if err := CheckText(label, false); err != nil {
		return Tag{}, fmt.Errorf("tag %q: %w", label, err)
	}
	if utf8.RuneCountInString(label) > MaxTagLabel {
		return Tag{}, fmt.Errorf("tag “%s”: at most %d characters: %w", label, MaxTagLabel, ErrTextTooLong)
	}
	slug := Slugify(label)
	if !IsValidSlug(slug) {
		return Tag{}, fmt.Errorf("tag “%s”: %w", label, ErrInvalidSlug)
	}
	return Tag{ID: id, PortfolioID: portfolio, Slug: slug, Label: label}, nil
}

// ParseTagFilter normalizes the tag slugs of a filter (F-03): deduplicated, sorted, valid, at most
// MaxTagFilters.
func ParseTagFilter(slugs []string) ([]string, error) {
	var out []string
	for _, s := range slugs {
		s = strings.ToLower(strings.TrimSpace(s))
		if s == "" || slices.Contains(out, s) {
			continue
		}
		if !IsValidSlug(s) {
			return nil, fmt.Errorf("tag “%s”: %w", s, ErrInvalidSlug)
		}
		out = append(out, s)
	}
	if len(out) > MaxTagFilters {
		return nil, fmt.Errorf("%d tags: %w (maximum %d)", len(out), ErrTooManyFilters, MaxTagFilters)
	}
	slices.Sort(out)
	return out, nil
}

// Neighbors returns the photos before and after current in an ordered list (F-05).
func Neighbors(photos []Photo, current PhotoID) (prev, next *Photo) {
	i := slices.IndexFunc(photos, func(p Photo) bool { return p.ID == current })
	if i < 0 {
		return nil, nil
	}
	if i > 0 {
		prev = &photos[i-1]
	}
	if i < len(photos)-1 {
		next = &photos[i+1]
	}
	return prev, next
}

// DisplayDate returns the date to display: when the photo was taken, otherwise when it was
// published.
func (p Photo) DisplayDate() time.Time {
	if p.TakenAt != nil {
		return *p.TakenAt
	}
	return p.CreatedAt
}
