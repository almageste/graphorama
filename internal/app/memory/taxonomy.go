package memory

import (
	"cmp"
	"context"
	"slices"

	"github.com/almageste/graphorama/internal/app"
	"github.com/almageste/graphorama/internal/domain"
)

// Management of series and tags from the admin (F-32).

func (r *SeriesRepository) Delete(_ context.Context, pid domain.PortfolioID, id domain.SeriesID) error {
	r.d.mu.Lock()
	defer r.d.mu.Unlock()
	if s, ok := r.d.series[id]; !ok || s.PortfolioID != pid {
		return app.ErrSeriesNotFound
	}
	delete(r.d.series, id)
	r.d.moveBooks(id, "")
	for pidPhoto, p := range r.d.photos {
		p.Series = slices.DeleteFunc(slices.Clone(p.Series), func(m domain.SeriesMembership) bool { return m.SeriesID == id })
		r.d.photos[pidPhoto] = p
	}
	return nil
}

// moveBooks links the books of a series to another one, or to none (call with the lock held).
func (d *galleryData) moveBooks(from, into domain.SeriesID) {
	for id, b := range d.books {
		if b.SeriesID == from {
			b.SeriesID = into
			d.books[id] = b
		}
	}
}

func (r *SeriesRepository) SetPhotoOrder(_ context.Context, pid domain.PortfolioID, series domain.SeriesID, photos []domain.PhotoID) error {
	r.d.mu.Lock()
	defer r.d.mu.Unlock()
	if s, ok := r.d.series[series]; !ok || s.PortfolioID != pid {
		return app.ErrSeriesNotFound
	}
	for i, id := range photos {
		p, ok := r.d.photos[id]
		if !ok || p.PortfolioID != pid {
			continue
		}
		p.Series = slices.Clone(p.Series)
		for j := range p.Series {
			if p.Series[j].SeriesID == series {
				p.Series[j].Position = i
			}
		}
		r.d.photos[id] = p
	}
	return nil
}

func (r *SeriesRepository) Merge(_ context.Context, pid domain.PortfolioID, from, into domain.SeriesID) error {
	r.d.mu.Lock()
	defer r.d.mu.Unlock()
	for _, id := range []domain.SeriesID{from, into} {
		if s, ok := r.d.series[id]; !ok || s.PortfolioID != pid {
			return app.ErrSeriesNotFound
		}
	}
	if from == into {
		return nil
	}
	type moved struct {
		id  domain.PhotoID
		pos int
	}
	var list []moved
	next := 0
	for id, p := range r.d.photos {
		for _, m := range p.Series {
			if m.SeriesID == into {
				next = max(next, m.Position+1)
			}
			if m.SeriesID == from && !p.InSeries(into) {
				list = append(list, moved{id, m.Position})
			}
		}
	}
	slices.SortFunc(list, func(a, b moved) int { return cmp.Or(cmp.Compare(a.pos, b.pos), cmp.Compare(a.id, b.id)) })
	for i, m := range list {
		p := r.d.photos[m.id]
		p.Series = append(slices.Clone(p.Series), domain.SeriesMembership{SeriesID: into, Position: next + i})
		r.d.photos[m.id] = p
	}
	delete(r.d.series, from)
	r.d.moveBooks(from, into)
	for id, p := range r.d.photos {
		p.Series = slices.DeleteFunc(slices.Clone(p.Series), func(m domain.SeriesMembership) bool { return m.SeriesID == from })
		r.d.photos[id] = p
	}
	return nil
}

func (r *TagRepository) ListWithCounts(_ context.Context, pid domain.PortfolioID) ([]app.TagUsage, error) {
	r.d.mu.Lock()
	defer r.d.mu.Unlock()
	counts := map[domain.TagID]int{}
	for photoID, tags := range r.d.photoTags {
		if p := r.d.photos[photoID]; p.PortfolioID == pid {
			for _, id := range tags {
				counts[id]++
			}
		}
	}
	out := []app.TagUsage{}
	for _, t := range r.d.tags {
		if t.PortfolioID == pid {
			out = append(out, app.TagUsage{Tag: t, Count: counts[t.ID]})
		}
	}
	slices.SortFunc(out, func(a, b app.TagUsage) int {
		return cmp.Or(cmp.Compare(a.Tag.Slug, b.Tag.Slug), cmp.Compare(a.Tag.ID, b.Tag.ID))
	})
	return out, nil
}

func (r *TagRepository) Delete(_ context.Context, pid domain.PortfolioID, id domain.TagID) error {
	r.d.mu.Lock()
	defer r.d.mu.Unlock()
	if t, ok := r.d.tags[id]; !ok || t.PortfolioID != pid {
		return app.ErrTagNotFound
	}
	delete(r.d.tags, id)
	for photo, tags := range r.d.photoTags {
		r.d.photoTags[photo] = slices.DeleteFunc(slices.Clone(tags), func(t domain.TagID) bool { return t == id })
	}
	return nil
}

func (r *TagRepository) Merge(_ context.Context, pid domain.PortfolioID, from, into domain.TagID) error {
	r.d.mu.Lock()
	defer r.d.mu.Unlock()
	for _, id := range []domain.TagID{from, into} {
		if t, ok := r.d.tags[id]; !ok || t.PortfolioID != pid {
			return app.ErrTagNotFound
		}
	}
	if from == into {
		return nil
	}
	for photo, tags := range r.d.photoTags {
		if !slices.Contains(tags, from) {
			continue
		}
		tags = slices.DeleteFunc(slices.Clone(tags), func(t domain.TagID) bool { return t == from })
		if !slices.Contains(tags, into) {
			tags = append(tags, into)
		}
		r.d.photoTags[photo] = tags
	}
	delete(r.d.tags, from)
	return nil
}
