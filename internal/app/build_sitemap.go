package app

import (
	"context"

	"github.com/almageste/graphorama/internal/domain"
)

type Sitemap struct {
	Photos []domain.Photo
	Series []SeriesSummary
	Tags   []TagUsage
	Books  []domain.Book
}

// BuildSitemap lists every public page to index (F-09).
type BuildSitemap struct{ Gallery }

func (uc BuildSitemap) Execute(ctx context.Context, pid domain.PortfolioID) (Sitemap, error) {
	var s Sitemap
	var err error
	if s.Photos, err = uc.Photos.ListPublished(ctx, pid, PhotoFilter{Sort: SortRecent}); err != nil {
		return Sitemap{}, err
	}
	if s.Series, err = uc.seriesSummaries(ctx, pid); err != nil {
		return Sitemap{}, err
	}
	if s.Tags, err = uc.Tags.ListUsed(ctx, pid); err != nil {
		return Sitemap{}, err
	}
	if s.Books, err = uc.PublishedBooks(ctx, pid); err != nil {
		return Sitemap{}, err
	}
	return s, nil
}
