package app

import (
	"context"
	"slices"

	"github.com/almageste/graphorama/internal/domain"
)

type SeriesPage struct {
	Series domain.Series
	Photos []domain.Photo
	// Number is the rank of the series among the published series, starting at 1.
	Number int
	// Prev and Next are the neighboring published series, in the order chosen by the author.
	Prev, Next *domain.Series
	// Books are the published books of the series (F-79), newest first.
	Books []domain.Book
}

// ShowSeries prepares the page of a series, photos in manual order (F-02). A series without a
// published photo cannot be found by the public.
type ShowSeries struct{ Gallery }

func (uc ShowSeries) Execute(ctx context.Context, pid domain.PortfolioID, slug string) (SeriesPage, error) {
	all, err := uc.seriesSummaries(ctx, pid)
	if err != nil {
		return SeriesPage{}, err
	}
	i := slices.IndexFunc(all, func(s SeriesSummary) bool { return s.Series.Slug == slug })
	if i < 0 {
		return SeriesPage{}, ErrSeriesNotFound
	}
	s := all[i].Series
	photos, err := uc.Photos.ListPublished(ctx, pid, PhotoFilter{SeriesID: &s.ID, Sort: SortManual})
	if err != nil {
		return SeriesPage{}, err
	}
	page := SeriesPage{Series: s, Photos: photos, Number: i + 1}
	if i > 0 {
		page.Prev = &all[i-1].Series
	}
	if i < len(all)-1 {
		page.Next = &all[i+1].Series
	}
	books, err := uc.PublishedBooks(ctx, pid)
	if err != nil {
		return SeriesPage{}, err
	}
	page.Books = slices.DeleteFunc(books, func(b domain.Book) bool { return b.SeriesID != s.ID })
	return page, nil
}

// FirstSeries returns the first published series (“Series” menu), or ErrSeriesNotFound.
type FirstSeries struct{ Gallery }

func (uc FirstSeries) Execute(ctx context.Context, pid domain.PortfolioID) (domain.Series, error) {
	all, err := uc.Series.List(ctx, pid)
	if err != nil {
		return domain.Series{}, err
	}
	// The menu of every page asks for it: one photo is enough to know that a series is published.
	for _, s := range all {
		photos, err := uc.Photos.ListPublished(ctx, pid, PhotoFilter{SeriesID: &s.ID, Limit: 1})
		if err != nil {
			return domain.Series{}, err
		}
		if len(photos) > 0 {
			return s, nil
		}
	}
	return domain.Series{}, ErrSeriesNotFound
}
