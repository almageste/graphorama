package app

import (
	"context"

	"github.com/almageste/graphorama/internal/domain"
)

// FeedLimit is the number of photos in the Atom feed (F-09).
const FeedLimit = 20

// ListRecentPhotos returns the latest published photos, for the Atom feed (F-09).
type ListRecentPhotos struct{ Gallery }

func (uc ListRecentPhotos) Execute(ctx context.Context, pid domain.PortfolioID) ([]domain.Photo, error) {
	return uc.Photos.ListPublished(ctx, pid, PhotoFilter{Sort: SortRecent, Limit: FeedLimit})
}
