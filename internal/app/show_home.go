package app

import (
	"context"

	"github.com/almageste/graphorama/internal/domain"
)

const (
	// CarouselLimit is the maximum number of photos in the “Featured” carousel.
	CarouselLimit = 4
	// RecentLimit is the number of photos in the “Latest additions” section.
	RecentLimit = 3
)

type HomePage struct {
	// Featured holds the featured photos, or failing that the most recent one.
	Featured []domain.Photo
	// Recent holds the latest published photos.
	Recent []domain.Photo
	Series []SeriesSummary
}

// ShowHome prepares the home page (F-01): carousel of featured photos, latest additions and list of
// series.
type ShowHome struct{ Gallery }

func (uc ShowHome) Execute(ctx context.Context, pid domain.PortfolioID) (HomePage, error) {
	featured, err := uc.Photos.ListPublished(ctx, pid, PhotoFilter{FeaturedOnly: true, Sort: SortManual, Limit: CarouselLimit})
	if err != nil {
		return HomePage{}, err
	}
	recent, err := uc.Photos.ListPublished(ctx, pid, PhotoFilter{Sort: SortRecent, Limit: RecentLimit})
	if err != nil {
		return HomePage{}, err
	}
	if len(featured) == 0 && len(recent) > 0 {
		featured = recent[:1]
	}
	series, err := uc.seriesSummaries(ctx, pid)
	if err != nil {
		return HomePage{}, err
	}
	return HomePage{Featured: featured, Recent: recent, Series: series}, nil
}
