package app

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/almageste/graphorama/internal/domain"
)

// Management of series and tags from the admin (F-32): create, rename, order, merge, delete.

// ErrSameTarget: merging a series or a tag with itself.
var ErrSameTarget = errors.New("the source and the destination are the same")

// ErrTagTooLong: tag label longer than domain.MaxTagLabel characters.
var ErrTagTooLong = errors.New("tag label too long")

// SeriesOverview is a series as the admin sees it, with its photos of every status.
type SeriesOverview struct {
	Series    domain.Series
	Count     int
	Published int
	Cover     *domain.Photo
}

// Taxonomy groups the use cases of series and tags.
type Taxonomy struct {
	Gallery
	IDs IDGenerator
	// Suggestions, if set, follows tag merges: a pending suggestion that pointed to the merged tag
	// then points to the destination tag.
	Suggestions TagSuggestionRepository
}

// ListSeries returns every series, in order, with their number of photos.
func (uc Taxonomy) ListSeries(ctx context.Context, pid domain.PortfolioID) ([]SeriesOverview, error) {
	all, err := uc.Series.List(ctx, pid)
	if err != nil {
		return nil, err
	}
	photos, err := uc.Photos.ListAll(ctx, pid)
	if err != nil {
		return nil, err
	}
	out := make([]SeriesOverview, 0, len(all))
	for _, s := range all {
		o := SeriesOverview{Series: s}
		for _, p := range seriesOrder(photos, s.ID) {
			o.Count++
			if p.IsPublic() {
				o.Published++
				if o.Cover == nil {
					c := p
					o.Cover = &c
				}
			}
		}
		out = append(out, o)
	}
	return out, nil
}

// seriesOrder returns the photos of the series by rank, then creation date.
func seriesOrder(photos []domain.Photo, id domain.SeriesID) []domain.Photo {
	var in []domain.Photo
	for _, p := range photos {
		if p.InSeries(id) {
			in = append(in, p)
		}
	}
	rank := func(p domain.Photo) int {
		for _, m := range p.Series {
			if m.SeriesID == id {
				return m.Position
			}
		}
		return 0
	}
	slices.SortStableFunc(in, func(a, b domain.Photo) int {
		if d := rank(a) - rank(b); d != 0 {
			return d
		}
		return a.CreatedAt.Compare(b.CreatedAt)
	})
	return in
}

// SeriesDetail is a series and its photos in order, of every status.
type SeriesDetail struct {
	Series domain.Series
	Photos []domain.Photo
	Others []domain.Series // series to merge into
}

func (uc Taxonomy) SeriesDetail(ctx context.Context, pid domain.PortfolioID, id domain.SeriesID) (SeriesDetail, error) {
	s, err := uc.Series.FindByID(ctx, pid, id)
	if err != nil {
		return SeriesDetail{}, err
	}
	photos, err := uc.Photos.ListAll(ctx, pid)
	if err != nil {
		return SeriesDetail{}, err
	}
	all, err := uc.Series.List(ctx, pid)
	if err != nil {
		return SeriesDetail{}, err
	}
	d := SeriesDetail{Series: s, Photos: seriesOrder(photos, id)}
	for _, o := range all {
		if o.ID != id {
			d.Others = append(d.Others, o)
		}
	}
	return d, nil
}

// SeriesInput is what was entered for a series. Empty slug: derived from the title.
type SeriesInput struct {
	Title, Slug, DescriptionMD string
}

// CreateSeries adds a series at the end of the list.
func (uc Taxonomy) CreateSeries(ctx context.Context, pid domain.PortfolioID, in SeriesInput) (domain.Series, error) {
	all, err := uc.Series.List(ctx, pid)
	if err != nil {
		return domain.Series{}, err
	}
	pos := 0
	for _, s := range all {
		pos = max(pos, s.Position+1)
	}
	return uc.saveSeries(ctx, domain.Series{ID: domain.SeriesID(uc.IDs.NewID()), PortfolioID: pid, Position: pos}, in)
}

// UpdateSeries renames a series, changes its address (slug) or its description.
func (uc Taxonomy) UpdateSeries(ctx context.Context, pid domain.PortfolioID, id domain.SeriesID, in SeriesInput) (domain.Series, error) {
	s, err := uc.Series.FindByID(ctx, pid, id)
	if err != nil {
		return domain.Series{}, err
	}
	return uc.saveSeries(ctx, s, in)
}

func (uc Taxonomy) saveSeries(ctx context.Context, s domain.Series, in SeriesInput) (domain.Series, error) {
	s.Title = strings.TrimSpace(in.Title)
	if s.Title == "" {
		return domain.Series{}, domain.ErrEmptyTitle
	}
	s.Slug = strings.TrimSpace(in.Slug)
	if s.Slug == "" {
		s.Slug = domain.Slugify(s.Title)
	}
	s.DescriptionMD = strings.TrimSpace(in.DescriptionMD)
	if err := domain.CheckText(s.Title, false); err != nil {
		return domain.Series{}, err
	}
	if err := domain.CheckText(s.DescriptionMD, true); err != nil {
		return domain.Series{}, err
	}
	s, err := domain.NewSeries(s)
	if err != nil {
		return domain.Series{}, err
	}
	if err := uc.Series.Save(ctx, s); err != nil {
		return domain.Series{}, err
	}
	return s, nil
}

// MoveSeries moves a series by one place in the order (delta -1: up, +1: down).
func (uc Taxonomy) MoveSeries(ctx context.Context, pid domain.PortfolioID, id domain.SeriesID, delta int) error {
	all, err := uc.Series.List(ctx, pid)
	if err != nil {
		return err
	}
	i := slices.IndexFunc(all, func(s domain.Series) bool { return s.ID == id })
	if i < 0 {
		return ErrSeriesNotFound
	}
	j := i + delta
	if j < 0 || j >= len(all) {
		return nil
	}
	all[i], all[j] = all[j], all[i]
	for k, s := range all {
		if s.Position != k {
			s.Position = k
			if err := uc.Series.Save(ctx, s); err != nil {
				return err
			}
		}
	}
	return nil
}

// MovePhotoInSeries moves a photo by one place in the order of the series (F-02).
func (uc Taxonomy) MovePhotoInSeries(ctx context.Context, pid domain.PortfolioID, id domain.SeriesID, photo domain.PhotoID, delta int) error {
	d, err := uc.SeriesDetail(ctx, pid, id)
	if err != nil {
		return err
	}
	i := slices.IndexFunc(d.Photos, func(p domain.Photo) bool { return p.ID == photo })
	if i < 0 {
		return ErrPhotoNotFound
	}
	j := i + delta
	if j < 0 || j >= len(d.Photos) {
		return nil
	}
	d.Photos[i], d.Photos[j] = d.Photos[j], d.Photos[i]
	ids := make([]domain.PhotoID, len(d.Photos))
	for k, p := range d.Photos {
		ids[k] = p.ID
	}
	return uc.Series.SetPhotoOrder(ctx, pid, id, ids)
}

// DeleteSeries deletes a series; its photos stay online.
func (uc Taxonomy) DeleteSeries(ctx context.Context, pid domain.PortfolioID, id domain.SeriesID) error {
	return uc.Series.Delete(ctx, pid, id)
}

// MergeSeries moves the photos of from into into, then deletes from.
func (uc Taxonomy) MergeSeries(ctx context.Context, pid domain.PortfolioID, from, into domain.SeriesID) error {
	if from == into {
		return ErrSameTarget
	}
	return uc.Series.Merge(ctx, pid, from, into)
}

// ListTags returns the whole vocabulary with the number of photos of each tag.
func (uc Taxonomy) ListTags(ctx context.Context, pid domain.PortfolioID) ([]TagUsage, error) {
	return uc.Tags.ListWithCounts(ctx, pid)
}

// RenameTag changes the label of a tag, and therefore its address (/tags/<slug>). If the new label
// is that of another tag, ErrDuplicateSlug: they must be merged.
func (uc Taxonomy) RenameTag(ctx context.Context, pid domain.PortfolioID, id domain.TagID, label string) (domain.Tag, error) {
	all, err := uc.Tags.List(ctx, pid)
	if err != nil {
		return domain.Tag{}, err
	}
	i := slices.IndexFunc(all, func(t domain.Tag) bool { return t.ID == id })
	if i < 0 {
		return domain.Tag{}, ErrTagNotFound
	}
	label = strings.Join(strings.Fields(label), " ")
	if len([]rune(label)) > domain.MaxTagLabel {
		return domain.Tag{}, fmt.Errorf("“%s”: %w", label, ErrTagTooLong)
	}
	if err := domain.CheckText(label, false); err != nil {
		return domain.Tag{}, err
	}
	t, err := domain.NewTag(id, pid, label)
	if err != nil {
		return domain.Tag{}, err
	}
	if err := uc.Tags.Save(ctx, t); err != nil {
		return domain.Tag{}, fmt.Errorf("“%s”: %w", label, err)
	}
	return t, nil
}

// MergeTags puts into on all the photos of from, then deletes from.
func (uc Taxonomy) MergeTags(ctx context.Context, pid domain.PortfolioID, from, into domain.TagID) error {
	if from == into {
		return ErrSameTarget
	}
	all, err := uc.Tags.List(ctx, pid)
	if err != nil {
		return err
	}
	for _, id := range []domain.TagID{from, into} {
		if !slices.ContainsFunc(all, func(t domain.Tag) bool { return t.ID == id }) {
			return ErrTagNotFound
		}
	}
	if uc.Suggestions != nil {
		// Before the merge: the source tag then disappears and the database would delete the link.
		if err := uc.Suggestions.RetargetTag(ctx, pid, from, into); err != nil {
			return err
		}
	}
	return uc.Tags.Merge(ctx, pid, from, into)
}

// DeleteTag removes a tag from every photo and deletes it.
func (uc Taxonomy) DeleteTag(ctx context.Context, pid domain.PortfolioID, id domain.TagID) error {
	return uc.Tags.Delete(ctx, pid, id)
}
