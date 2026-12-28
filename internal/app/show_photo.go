package app

import (
	"context"
	"slices"

	"github.com/almageste/graphorama/internal/domain"
)

type PhotoPage struct {
	Photo domain.Photo
	// Series is the series being browsed: the requested one if the photo belongs to it, otherwise
	// the first of its series; nil outside series (F-05, F-10).
	Series *domain.Series
	// AllSeries lists every series of the photo, in the order of the series (F-10).
	AllSeries []domain.Series
	Tags      []domain.Tag
	Products  []domain.Product
	// Editions are the limited sizes, by product (F-71).
	Editions map[domain.ProductID]domain.EditionRegister
	// Author is nil if the portfolio has no artist (F-76).
	Author *domain.Artist
	// Prev and Next follow the order of the series, or failing that the most recent order (F-05).
	Prev, Next *domain.Photo
	// Position (starting at 1) and Total locate the photo in its series; 0 outside series.
	Position, Total int
	// Related holds other photos of the same series, starting from the next one.
	Related []domain.Photo
}

// RelatedLimit is the number of photos in “In the same series”.
const RelatedLimit = 3

// ShowPhoto prepares the page of a published photo (F-04, F-05). seriesSlug, optional, tells which
// series the visitor comes from: a photo in several series then follows the order of that one
// (F-10).
type ShowPhoto struct{ Gallery }

func (uc ShowPhoto) Execute(ctx context.Context, pid domain.PortfolioID, slug, seriesSlug string) (PhotoPage, error) {
	p, err := uc.Photos.FindPublishedBySlug(ctx, pid, slug)
	if err != nil {
		return PhotoPage{}, err
	}
	page := PhotoPage{Photo: p}
	if page.AllSeries, err = uc.seriesOf(ctx, pid, p); err != nil {
		return PhotoPage{}, err
	}
	if len(page.AllSeries) > 0 {
		page.Series = &page.AllSeries[0]
		for i := range page.AllSeries {
			if page.AllSeries[i].Slug == seriesSlug {
				page.Series = &page.AllSeries[i]
			}
		}
	}
	tags, err := uc.Photos.TagsOf(ctx, pid, []domain.PhotoID{p.ID})
	if err != nil {
		return PhotoPage{}, err
	}
	page.Tags = tags[p.ID]
	if page.Products, err = uc.Photos.ActiveProductsOf(ctx, pid, p.ID); err != nil {
		return PhotoPage{}, err
	}
	if uc.Editions != nil && len(page.Products) > 0 {
		list, err := uc.Editions.ListByPhoto(ctx, pid, p.ID)
		if err != nil {
			return PhotoPage{}, err
		}
		page.Editions = map[domain.ProductID]domain.EditionRegister{}
		for _, e := range list {
			page.Editions[e.ProductID] = e
		}
	}
	page.Products = slices.DeleteFunc(page.Products, func(pr domain.Product) bool {
		_, limited := page.Editions[pr.ID]
		return pr.Kind == domain.ProductNumbered && !limited
	})
	if page.Author, err = uc.author(ctx, p); err != nil {
		return PhotoPage{}, err
	}
	filter := PhotoFilter{Sort: SortRecent}
	if page.Series != nil {
		filter = PhotoFilter{SeriesID: &page.Series.ID, Sort: SortManual}
	}
	siblings, err := uc.Photos.ListPublished(ctx, pid, filter)
	if err != nil {
		return PhotoPage{}, err
	}
	page.Prev, page.Next = domain.Neighbors(siblings, p.ID)
	if page.Series != nil {
		i := slices.IndexFunc(siblings, func(s domain.Photo) bool { return s.ID == p.ID })
		page.Position, page.Total = i+1, len(siblings)
		for k := 1; k < len(siblings) && len(page.Related) < RelatedLimit; k++ {
			page.Related = append(page.Related, siblings[(i+k)%len(siblings)])
		}
	}
	return page, nil
}
