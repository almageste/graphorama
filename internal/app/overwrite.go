package app

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/almageste/graphorama/internal/domain"
)

// Overwriting a change made elsewhere (F-31). The CLI and the admin write the same photo; neither
// source wins by default. When a write would replace values changed by the other one since they
// were last seen, it is refused with the list of the fields concerned, and only goes through after
// confirmation. Both paths call checkOverwrite: same rule, same list, same warning.

// ErrWouldOverwrite: the photo has changed since it was last read (admin) or last pushed (CLI), and
// the write would replace those changes.
var ErrWouldOverwrite = errors.New("the photo was changed elsewhere since: confirm to replace these values")

// FieldChange is a field a write would replace: current value, new value.
type FieldChange struct {
	Field   string `json:"field"`
	Current string `json:"current"`
	New     string `json:"new"`
}

// Names of the fields listed in a FieldChange. The administration translates them, along with
// the values of FieldVisibility and FieldFeatured (F-55).
const (
	FieldTitle      = "Title"
	FieldCaption    = "Caption"
	FieldVisibility = "Visibility"
	FieldFeatured   = "Featured"
	FieldRank       = "Rank"
	FieldTags       = "Tags"
	FieldSeries     = "Series"
	FieldProducts   = "Products"
	FieldArtist     = "Author"
)

// OverwriteError carries the list of changes; errors.Is(err, ErrWouldOverwrite) recognizes it.
type OverwriteError struct {
	Photo string
	// Revision is the current revision: sending it back confirms the overwrite knowingly.
	Revision int
	Changes  []FieldChange
}

func (e *OverwriteError) Error() string {
	return fmt.Sprintf("“%s”: %v", e.Photo, ErrWouldOverwrite)
}

func (e *OverwriteError) Unwrap() error { return ErrWouldOverwrite }

// photoFields describes what a write would give; a nil field stays unchanged.
type photoFields struct {
	Title, CaptionMD *string
	Status           *domain.PhotoStatus
	Featured         *bool
	Position         *int
	Tags, Series     *[]string
	Products         *[]domain.ProductID
	Artist           *domain.ArtistID
}

// checkOverwrite applies the common rule: nothing to report if the photo has not changed since
// revision seen, or if the overwrite is confirmed; otherwise, an OverwriteError lists the fields
// whose current value would be replaced.
func (g Gallery) checkOverwrite(ctx context.Context, pid domain.PortfolioID, p domain.Photo, seen int, confirmed bool,
	f photoFields, catalog ProductRepository) error {
	if confirmed || p.Revision == seen {
		return nil
	}
	changes, err := g.fieldChanges(ctx, pid, p, f, catalog)
	if err != nil || len(changes) == 0 {
		return err
	}
	return &OverwriteError{Photo: p.Title, Revision: p.Revision, Changes: changes}
}

// fieldChanges compares the stored photo with the planned write. Tags and series are compared by
// slug, regardless of order; products by identifier.
func (g Gallery) fieldChanges(ctx context.Context, pid domain.PortfolioID, p domain.Photo, f photoFields,
	catalog ProductRepository) ([]FieldChange, error) {
	var out []FieldChange
	add := func(field, cur, next string) {
		if cur != next {
			out = append(out, FieldChange{Field: field, Current: cur, New: next})
		}
	}
	if f.Title != nil {
		add(FieldTitle, p.Title, strings.TrimSpace(*f.Title))
	}
	if f.CaptionMD != nil {
		add(FieldCaption, strings.TrimSpace(p.CaptionMD), strings.TrimSpace(*f.CaptionMD))
	}
	if f.Status != nil {
		add(FieldVisibility, statusLabel(p.Status), statusLabel(*f.Status))
	}
	if f.Featured != nil {
		add(FieldFeatured, yesNo(p.Featured), yesNo(*f.Featured))
	}
	if f.Position != nil {
		add(FieldRank, strconv.Itoa(p.Position), strconv.Itoa(*f.Position))
	}
	if f.Tags != nil {
		tags, err := g.Photos.TagsOf(ctx, pid, []domain.PhotoID{p.ID})
		if err != nil {
			return nil, err
		}
		var cur, curSlugs []string
		for _, t := range tags[p.ID] {
			cur, curSlugs = append(cur, t.Label), append(curSlugs, t.Slug)
		}
		if !sameSet(curSlugs, slugsOf(*f.Tags)) {
			add(FieldTags, joinList(cur), joinList(trimmed(*f.Tags)))
		}
	}
	if f.Series != nil {
		all, err := g.Series.List(ctx, pid)
		if err != nil {
			return nil, err
		}
		var cur, curSlugs, next, nextSlugs []string
		for _, s := range all {
			if slices.Contains(p.SeriesIDs(), s.ID) {
				cur, curSlugs = append(cur, s.Title), append(curSlugs, s.Slug)
			}
		}
		for _, label := range trimmed(*f.Series) {
			slug := domain.Slugify(label)
			if i := seriesByLabel(all, label); i >= 0 {
				label, slug = all[i].Title, all[i].Slug
			}
			next, nextSlugs = append(next, label), append(nextSlugs, slug)
		}
		if !sameSet(curSlugs, nextSlugs) {
			add(FieldSeries, joinList(cur), joinList(next))
		}
	}
	if f.Products != nil {
		cur, err := g.currentProducts(ctx, pid, p.ID)
		if err != nil {
			return nil, err
		}
		if !sameSet(productStrings(cur), productStrings(*f.Products)) {
			label := func(ids []domain.ProductID) string { return joinList(productStrings(ids)) }
			if catalog != nil {
				list, err := catalog.List(ctx, pid)
				if err != nil {
					return nil, err
				}
				label = func(ids []domain.ProductID) string {
					var names []string
					for _, id := range ids {
						name := string(id)
						if i := slices.IndexFunc(list, func(pr domain.Product) bool { return pr.ID == id }); i >= 0 {
							name = list[i].Label
						}
						names = append(names, name)
					}
					return joinList(names)
				}
			}
			add(FieldProducts, label(cur), label(*f.Products))
		}
	}
	if f.Artist != nil && *f.Artist != p.ArtistID {
		cur, err := g.authorName(ctx, p)
		if err != nil {
			return nil, err
		}
		p.ArtistID = *f.Artist
		next, err := g.authorName(ctx, p)
		if err != nil {
			return nil, err
		}
		add(FieldArtist, cur, next)
	}
	return out, nil
}

func (g Gallery) authorName(ctx context.Context, p domain.Photo) (string, error) {
	a, err := g.author(ctx, p)
	if a == nil || err != nil {
		return "", err
	}
	return a.Name, nil
}

// currentProducts returns the products offered for the photo, active or not.
func (g Gallery) currentProducts(ctx context.Context, pid domain.PortfolioID, id domain.PhotoID) ([]domain.ProductID, error) {
	return g.Photos.ProductIDsOf(ctx, pid, id)
}

func statusLabel(s domain.PhotoStatus) string {
	switch s {
	case domain.PhotoPublished:
		return "published"
	case domain.PhotoHidden:
		return "hidden"
	case domain.PhotoDraft:
		return "draft"
	}
	return string(s)
}

func yesNo(b bool) string {
	if b {
		return "yes"
	}
	return "no"
}

func trimmed(list []string) []string {
	out := make([]string, 0, len(list))
	for _, s := range list {
		if s = strings.TrimSpace(s); s != "" {
			out = append(out, s)
		}
	}
	return out
}

func slugsOf(labels []string) []string {
	out := make([]string, 0, len(labels))
	for _, l := range labels {
		if s := domain.Slugify(l); s != "" {
			out = append(out, s)
		}
	}
	return out
}

func productStrings(ids []domain.ProductID) []string {
	out := make([]string, 0, len(ids))
	for _, id := range ids {
		out = append(out, string(id))
	}
	return out
}

// sameSet compares two lists regardless of order and duplicates.
func sameSet(a, b []string) bool {
	a, b = slices.Clone(a), slices.Clone(b)
	slices.Sort(a)
	slices.Sort(b)
	return slices.Equal(slices.Compact(a), slices.Compact(b))
}

func joinList(list []string) string {
	return strings.Join(list, ", ")
}
