package app

import (
	"context"
	"fmt"
	"slices"

	"github.com/almageste/graphorama/internal/domain"
)

type BrowseQuery struct {
	TagSlugs   []string
	SeriesSlug string
}

type BrowsePage struct {
	// SelectedTags follows the order of the normalized slugs (alphabetical).
	SelectedTags []domain.Tag
	Series       *domain.Series
	Photos       []domain.Photo
	// Tags lists every tag in use, to build the filter.
	Tags []TagUsage
	// AllSeries lists the published series, for the filter by series.
	AllSeries []SeriesSummary
}

// BrowsePhotos filters published photos by tags (combined with AND) and by series (F-03). A tag or
// a series that is unknown or has no published photo returns ErrTagNotFound or ErrSeriesNotFound.
type BrowsePhotos struct{ Gallery }

func (uc BrowsePhotos) Execute(ctx context.Context, pid domain.PortfolioID, q BrowseQuery) (BrowsePage, error) {
	slugs, err := domain.ParseTagFilter(q.TagSlugs)
	if err != nil {
		return BrowsePage{}, fmt.Errorf("%w: %w", ErrTagNotFound, err)
	}
	var page BrowsePage
	// Only tags and series with at least one published photo exist for the visitor: a label tied
	// only to drafts must not leak (as for /series/{slug}).
	if page.Tags, err = uc.Tags.ListUsed(ctx, pid); err != nil {
		return BrowsePage{}, err
	}
	if page.AllSeries, err = uc.seriesSummaries(ctx, pid); err != nil {
		return BrowsePage{}, err
	}
	filter := PhotoFilter{Sort: SortRecent}
	if len(slugs) > 0 {
		bySlug := make(map[string]domain.Tag, len(page.Tags))
		for _, u := range page.Tags {
			bySlug[u.Tag.Slug] = u.Tag
		}
		for _, slug := range slugs {
			t, ok := bySlug[slug]
			if !ok {
				return BrowsePage{}, fmt.Errorf("%s: %w", slug, ErrTagNotFound)
			}
			page.SelectedTags = append(page.SelectedTags, t)
			filter.TagIDs = append(filter.TagIDs, t.ID)
		}
	}
	if q.SeriesSlug != "" {
		i := slices.IndexFunc(page.AllSeries, func(s SeriesSummary) bool { return s.Series.Slug == q.SeriesSlug })
		if i < 0 {
			return BrowsePage{}, fmt.Errorf("%s: %w", q.SeriesSlug, ErrSeriesNotFound)
		}
		s := page.AllSeries[i].Series
		page.Series = &s
		filter.SeriesID = &s.ID
		filter.Sort = SortManual
	}
	if page.Photos, err = uc.Photos.ListPublished(ctx, pid, filter); err != nil {
		return BrowsePage{}, err
	}
	return page, nil
}
