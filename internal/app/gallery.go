package app

import (
	"context"
	"errors"

	"github.com/almageste/graphorama/internal/domain"
)

// Gallery groups the repositories read by the use cases of the public gallery (F-01 to F-09). The
// use cases only return published photos.
type Gallery struct {
	Photos PhotoRepository
	Series SeriesRepository
	Tags   TagRepository
	// Artists gives the authors of the photos (F-76); nil: none is shown.
	Artists ArtistRepository
	// Editions gives the limited sizes (F-71); nil: every size is free.
	Editions EditionRepository
	// Books are the photo books (F-44); nil: none.
	Books BookRepository
}

// SeriesSummary is a series with its number of published photos and its first photo.
type SeriesSummary struct {
	Series domain.Series
	Count  int
	Cover  *domain.Photo
}

// seriesSummaries returns the series that have at least one published photo.
func (g Gallery) seriesSummaries(ctx context.Context, pid domain.PortfolioID) ([]SeriesSummary, error) {
	all, err := g.Series.List(ctx, pid)
	if err != nil {
		return nil, err
	}
	var out []SeriesSummary
	for _, s := range all {
		photos, err := g.Photos.ListPublished(ctx, pid, PhotoFilter{SeriesID: &s.ID, Sort: SortManual})
		if err != nil {
			return nil, err
		}
		if len(photos) == 0 {
			continue
		}
		out = append(out, SeriesSummary{Series: s, Count: len(photos), Cover: &photos[0]})
	}
	return out, nil
}

// seriesOf returns the series of the photo that still exist, in the order of Photo.Series.
func (g Gallery) seriesOf(ctx context.Context, pid domain.PortfolioID, p domain.Photo) ([]domain.Series, error) {
	var out []domain.Series
	for _, id := range p.SeriesIDs() {
		s, err := g.Series.FindByID(ctx, pid, id)
		if errors.Is(err, ErrSeriesNotFound) {
			continue
		}
		if err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, nil
}
