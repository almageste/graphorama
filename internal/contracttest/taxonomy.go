package contracttest

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/almageste/graphorama/internal/app"
	"github.com/almageste/graphorama/internal/domain"
)

// Taxonomy checks the management of series and tags (F-32): deletion, order of the photos in a
// series, merges, and portfolio isolation.
func Taxonomy(t *testing.T, newRepos func(t *testing.T) GalleryRepos) {
	ctx := context.Background()
	at := time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC)
	const (
		a = domain.PortfolioID("10000000-0000-4000-8000-0000000000c1")
		b = domain.PortfolioID("10000000-0000-4000-8000-0000000000c2")
	)
	type fx struct {
		GalleryRepos
		seq int
	}
	uuid := func(f *fx, kind int) string {
		f.seq++
		return fmt.Sprintf("%d0000000-0000-4000-8000-%012d", kind, f.seq)
	}
	setup := func(t *testing.T) *fx {
		t.Helper()
		f := &fx{GalleryRepos: newRepos(t)}
		for i, pid := range []domain.PortfolioID{a, b} {
			p, _ := domain.NewPortfolio(pid, []string{"tax-a", "tax-b"}[i], "P", nil, at)
			if err := f.Portfolios.Create(ctx, p); err != nil {
				t.Fatal(err)
			}
		}
		return f
	}
	series := func(t *testing.T, f *fx, pid domain.PortfolioID, title string, pos int) domain.Series {
		t.Helper()
		s, err := domain.NewSeries(domain.Series{ID: domain.SeriesID(uuid(f, 3)), PortfolioID: pid, Slug: domain.Slugify(title), Title: title, Position: pos})
		if err == nil {
			err = f.Series.Save(ctx, s)
		}
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	tag := func(t *testing.T, f *fx, pid domain.PortfolioID, label string) domain.Tag {
		t.Helper()
		tg, err := domain.NewTag(domain.TagID(uuid(f, 4)), pid, label)
		if err == nil {
			err = f.Tags.Save(ctx, tg)
		}
		if err != nil {
			t.Fatal(err)
		}
		return tg
	}
	photo := func(t *testing.T, f *fx, pid domain.PortfolioID, slug string, ms ...domain.SeriesMembership) domain.Photo {
		t.Helper()
		id := uuid(f, 2)
		p := domain.Photo{ID: domain.PhotoID(id), PortfolioID: pid, SourceHash: "h-" + slug, Slug: slug, Title: slug,
			Width: 10, Height: 10, WebKeyPrefix: string(pid) + "/" + id, Status: domain.PhotoPublished, Series: ms, CreatedAt: at, UpdatedAt: at}
		if err := f.Photos.Save(ctx, p); err != nil {
			t.Fatal(err)
		}
		return p
	}
	order := func(t *testing.T, f *fx, pid domain.PortfolioID, s domain.SeriesID) []string {
		t.Helper()
		list, err := f.Photos.ListPublished(ctx, pid, app.PhotoFilter{SeriesID: &s, Sort: app.SortManual})
		if err != nil {
			t.Fatal(err)
		}
		out := []string{}
		for _, p := range list {
			out = append(out, p.Slug)
		}
		return out
	}

	t.Run("deleting a series keeps its photos", func(t *testing.T) {
		f := setup(t)
		s, other := series(t, f, a, "Alpes", 0), series(t, f, a, "Forêts", 1)
		p := photo(t, f, a, "lac", domain.SeriesMembership{SeriesID: s.ID}, domain.SeriesMembership{SeriesID: other.ID})
		if err := f.Series.Delete(ctx, b, s.ID); !errors.Is(err, app.ErrSeriesNotFound) {
			t.Errorf("deletion from another portfolio: %v", err)
		}
		if err := f.Series.Delete(ctx, a, s.ID); err != nil {
			t.Fatal(err)
		}
		got, err := f.Photos.FindByID(ctx, a, p.ID)
		if err != nil || len(got.Series) != 1 || got.Series[0].SeriesID != other.ID {
			t.Errorf("photo after deletion: %+v, %v", got.Series, err)
		}
		if _, err := f.Series.FindByID(ctx, a, s.ID); !errors.Is(err, app.ErrSeriesNotFound) {
			t.Errorf("series still there: %v", err)
		}
		if err := f.Series.Delete(ctx, a, s.ID); !errors.Is(err, app.ErrSeriesNotFound) {
			t.Errorf("second deletion: %v", err)
		}
	})

	t.Run("order of the photos in a series", func(t *testing.T) {
		f := setup(t)
		s := series(t, f, a, "Alpes", 0)
		var ids []domain.PhotoID
		for i, slug := range []string{"one", "two", "three"} {
			ids = append(ids, photo(t, f, a, slug, domain.SeriesMembership{SeriesID: s.ID, Position: i}).ID)
		}
		outsider := photo(t, f, a, "no-series")
		if err := f.Series.SetPhotoOrder(ctx, a, s.ID, []domain.PhotoID{ids[2], outsider.ID, ids[0], ids[1]}); err != nil {
			t.Fatal(err)
		}
		if got := order(t, f, a, s.ID); !slices.Equal(got, []string{"three", "one", "two"}) {
			t.Errorf("order: %v", got)
		}
		if p, _ := f.Photos.FindByID(ctx, a, outsider.ID); len(p.Series) != 0 {
			t.Errorf("a photo outside the series entered it: %+v", p.Series)
		}
		if err := f.Series.SetPhotoOrder(ctx, b, s.ID, ids); !errors.Is(err, app.ErrSeriesNotFound) {
			t.Errorf("other portfolio: %v", err)
		}
	})

	t.Run("merging two series", func(t *testing.T) {
		f := setup(t)
		from, into := series(t, f, a, "Brumes", 0), series(t, f, a, "Matins", 1)
		photo(t, f, a, "m1", domain.SeriesMembership{SeriesID: into.ID, Position: 0})
		photo(t, f, a, "b2", domain.SeriesMembership{SeriesID: from.ID, Position: 1})
		photo(t, f, a, "b1", domain.SeriesMembership{SeriesID: from.ID, Position: 0})
		both := photo(t, f, a, "two-series", domain.SeriesMembership{SeriesID: from.ID, Position: 2}, domain.SeriesMembership{SeriesID: into.ID, Position: 1})
		if err := f.Series.Merge(ctx, b, from.ID, into.ID); !errors.Is(err, app.ErrSeriesNotFound) {
			t.Errorf("other portfolio: %v", err)
		}
		if err := f.Series.Merge(ctx, a, from.ID, into.ID); err != nil {
			t.Fatal(err)
		}
		if got := order(t, f, a, into.ID); !slices.Equal(got, []string{"m1", "two-series", "b1", "b2"}) {
			t.Errorf("order after merging: %v", got)
		}
		if _, err := f.Series.FindByID(ctx, a, from.ID); !errors.Is(err, app.ErrSeriesNotFound) {
			t.Errorf("source series still there: %v", err)
		}
		if p, _ := f.Photos.FindByID(ctx, a, both.ID); len(p.Series) != 1 {
			t.Errorf("photo of both series: %+v", p.Series)
		}
	})

	t.Run("tags: counts, deletion and merge", func(t *testing.T) {
		f := setup(t)
		mont, monts, vide := tag(t, f, a, "Montagne"), tag(t, f, a, "Montagnes"), tag(t, f, a, "Unused")
		tagOfB := tag(t, f, b, "Montagne")
		p1, p2 := photo(t, f, a, "p1"), photo(t, f, a, "p2")
		hidden := photo(t, f, a, "p3")
		hidden.Status = domain.PhotoHidden
		_ = f.Photos.Save(ctx, hidden)
		_ = f.Photos.SetTags(ctx, a, p1.ID, []domain.TagID{mont.ID, monts.ID})
		_ = f.Photos.SetTags(ctx, a, p2.ID, []domain.TagID{monts.ID})
		_ = f.Photos.SetTags(ctx, a, hidden.ID, []domain.TagID{monts.ID})

		counts := func() map[string]int {
			list, err := f.Tags.ListWithCounts(ctx, a)
			if err != nil {
				t.Fatal(err)
			}
			out := map[string]int{}
			for _, u := range list {
				out[u.Tag.Label] = u.Count
			}
			return out
		}
		if c := counts(); len(c) != 3 || c["Montagne"] != 1 || c["Montagnes"] != 3 || c["Unused"] != 0 {
			t.Errorf("counts (hidden photo included, unused tag included): %v", c)
		}
		if err := f.Tags.Merge(ctx, a, monts.ID, tagOfB.ID); !errors.Is(err, app.ErrTagNotFound) {
			t.Errorf("merge into a tag of another portfolio: %v", err)
		}
		if err := f.Tags.Merge(ctx, a, monts.ID, mont.ID); err != nil {
			t.Fatal(err)
		}
		if c := counts(); len(c) != 2 || c["Montagne"] != 3 {
			t.Errorf("after merging: %v", c)
		}
		tags, _ := f.Photos.TagsOf(ctx, a, []domain.PhotoID{p1.ID, p2.ID})
		if len(tags[p1.ID]) != 1 || len(tags[p2.ID]) != 1 || tags[p2.ID][0].ID != mont.ID {
			t.Errorf("tags of the photos: %+v", tags)
		}
		if err := f.Tags.Delete(ctx, b, vide.ID); !errors.Is(err, app.ErrTagNotFound) {
			t.Errorf("deletion from another portfolio: %v", err)
		}
		if err := f.Tags.Delete(ctx, a, mont.ID); err != nil {
			t.Fatal(err)
		}
		if tags, _ := f.Photos.TagsOf(ctx, a, []domain.PhotoID{p1.ID}); len(tags[p1.ID]) != 0 {
			t.Errorf("deleted tag still on the photo: %+v", tags[p1.ID])
		}
		if list, _ := f.Tags.ListWithCounts(ctx, b); len(list) != 1 {
			t.Errorf("portfolio b lost its tag: %+v", list)
		}
	})
}
