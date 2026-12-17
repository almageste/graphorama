package app_test

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/almageste/graphorama/internal/app"
	"github.com/almageste/graphorama/internal/app/memory"
	"github.com/almageste/graphorama/internal/domain"
)

type galleryFixture struct {
	app.Gallery
	mem memory.Gallery
	pid domain.PortfolioID
	seq int
}

func newGalleryFixture() *galleryFixture {
	mem := memory.NewGallery()
	return &galleryFixture{
		Gallery: app.Gallery{Photos: mem.Photos, Series: mem.Series, Tags: mem.Tags},
		mem:     mem,
		pid:     "pf",
	}
}

func (f *galleryFixture) series(t *testing.T, slug string) domain.Series {
	t.Helper()
	f.seq++
	s := domain.Series{ID: domain.SeriesID(fmt.Sprintf("s%d", f.seq)), PortfolioID: f.pid, Slug: slug, Title: "Série " + slug, Position: f.seq}
	if err := f.mem.Series.Save(context.Background(), s); err != nil {
		t.Fatal(err)
	}
	return s
}

func (f *galleryFixture) photo(t *testing.T, slug string, mutate ...func(*domain.Photo)) domain.Photo {
	t.Helper()
	f.seq++
	p := domain.Photo{
		ID: domain.PhotoID(fmt.Sprintf("p%02d", f.seq)), PortfolioID: f.pid, SourceHash: slug, Slug: slug, Title: slug,
		Width: 3000, Height: 2000, WebKeyPrefix: fmt.Sprintf("x/%02d", f.seq), Status: domain.PhotoPublished,
		CreatedAt: time.Date(2026, 1, 1, f.seq, 0, 0, 0, time.UTC),
	}
	for _, m := range mutate {
		m(&p)
	}
	if err := f.mem.Photos.Save(context.Background(), p); err != nil {
		t.Fatal(err)
	}
	return p
}

func slugs(photos []domain.Photo) string {
	out := ""
	for i, p := range photos {
		if i > 0 {
			out += ","
		}
		out += p.Slug
	}
	return out
}

func TestShowHome(t *testing.T) {
	ctx := context.Background()

	t.Run("with nothing featured, shows the most recent one", func(t *testing.T) {
		f := newGalleryFixture()
		for _, s := range []string{"p1", "p2", "p3", "p4"} {
			f.photo(t, s)
		}
		page, err := app.ShowHome{Gallery: f.Gallery}.Execute(ctx, f.pid)
		if err != nil || slugs(page.Featured) != "p4" || slugs(page.Recent) != "p4,p3,p2" {
			t.Fatalf("%s / %s, %v", slugs(page.Featured), slugs(page.Recent), err)
		}
	})

	t.Run("shows the featured photos and the non-empty series", func(t *testing.T) {
		f := newGalleryFixture()
		alpes := f.series(t, "alpes")
		f.series(t, "empty")
		f.photo(t, "a", func(p *domain.Photo) { p.Series = []domain.SeriesMembership{{SeriesID: alpes.ID, Position: 2}} })
		f.photo(t, "b", func(p *domain.Photo) {
			p.Series = []domain.SeriesMembership{{SeriesID: alpes.ID, Position: 1}}
			p.Featured = true
		})
		f.photo(t, "draft", func(p *domain.Photo) {
			p.Series = []domain.SeriesMembership{{SeriesID: alpes.ID}}
			p.Status = domain.PhotoDraft
		})
		page, err := app.ShowHome{Gallery: f.Gallery}.Execute(ctx, f.pid)
		if err != nil {
			t.Fatal(err)
		}
		if slugs(page.Featured) != "b" {
			t.Errorf("featured: %s", slugs(page.Featured))
		}
		if len(page.Series) != 1 || page.Series[0].Series.Slug != "alpes" || page.Series[0].Count != 2 || page.Series[0].Cover.Slug != "b" {
			t.Errorf("series: %+v", page.Series)
		}
	})
}

func TestShowSeries(t *testing.T) {
	ctx := context.Background()
	f := newGalleryFixture()
	alpes := f.series(t, "alpes")
	f.series(t, "empty")
	f.photo(t, "two", func(p *domain.Photo) { p.Series = []domain.SeriesMembership{{SeriesID: alpes.ID, Position: 2}} })
	f.photo(t, "one", func(p *domain.Photo) { p.Series = []domain.SeriesMembership{{SeriesID: alpes.ID, Position: 1}} })
	uc := app.ShowSeries{Gallery: f.Gallery}

	page, err := uc.Execute(ctx, f.pid, "alpes")
	if err != nil || page.Series.ID != alpes.ID || slugs(page.Photos) != "one,two" || page.Number != 1 || page.Prev != nil || page.Next != nil {
		t.Fatalf("%+v, %v", page, err)
	}
	// Neighboring series: only published series, in the author's order.
	mer := f.series(t, "mer")
	f.photo(t, "vague", func(p *domain.Photo) { p.Series = []domain.SeriesMembership{{SeriesID: mer.ID}} })
	page, _ = uc.Execute(ctx, f.pid, "mer")
	if page.Number != 2 || page.Prev == nil || page.Prev.Slug != "alpes" || page.Next != nil {
		t.Errorf("neighbors of mer: %+v", page)
	}
	if first, err := (app.FirstSeries{Gallery: f.Gallery}).Execute(ctx, f.pid); err != nil || first.Slug != "alpes" {
		t.Errorf("first series: %v, %v", first.Slug, err)
	}
	if _, err := (app.FirstSeries{Gallery: f.Gallery}).Execute(ctx, "other"); !errors.Is(err, app.ErrSeriesNotFound) {
		t.Errorf("without a series: %v", err)
	}
	for _, slug := range []string{"empty", "unknown"} {
		if _, err := uc.Execute(ctx, f.pid, slug); !errors.Is(err, app.ErrSeriesNotFound) {
			t.Errorf("%s: %v", slug, err)
		}
	}
	if _, err := uc.Execute(ctx, "other", "alpes"); !errors.Is(err, app.ErrSeriesNotFound) {
		t.Errorf("other portfolio: %v", err)
	}
}

func TestShowPhoto(t *testing.T) {
	ctx := context.Background()
	f := newGalleryFixture()
	alpes := f.series(t, "alpes")
	f.photo(t, "one", func(p *domain.Photo) { p.Series = []domain.SeriesMembership{{SeriesID: alpes.ID, Position: 1}} })
	f.photo(t, "two", func(p *domain.Photo) { p.Series = []domain.SeriesMembership{{SeriesID: alpes.ID, Position: 2}} })
	f.photo(t, "three", func(p *domain.Photo) { p.Series = []domain.SeriesMembership{{SeriesID: alpes.ID, Position: 3}} })
	f.photo(t, "alone")
	f.photo(t, "draft", func(p *domain.Photo) { p.Status = domain.PhotoDraft })
	tag, _ := domain.NewTag("t1", f.pid, "Montagne")
	_ = f.mem.Tags.Save(ctx, tag)
	_ = f.mem.Photos.SetTags(ctx, f.pid, "p03", []domain.TagID{tag.ID})
	prod := domain.Product{ID: "pr1", PortfolioID: f.pid, Kind: domain.ProductPrint, Label: "A4", PriceCents: 4000, Currency: "EUR", Active: true}
	_ = f.mem.Products.Save(ctx, prod)
	_ = f.mem.Photos.SetProducts(ctx, f.pid, "p03", []domain.ProductID{prod.ID})
	uc := app.ShowPhoto{Gallery: f.Gallery}

	page, err := uc.Execute(ctx, f.pid, "two", "")
	if err != nil {
		t.Fatal(err)
	}
	if page.Series == nil || page.Series.Slug != "alpes" || page.Prev.Slug != "one" || page.Next.Slug != "three" {
		t.Errorf("series and neighbors: %+v", page)
	}
	if page.Position != 2 || page.Total != 3 || slugs(page.Related) != "three,one" {
		t.Errorf("position %d/%d, same series %s", page.Position, page.Total, slugs(page.Related))
	}
	if len(page.Tags) != 1 || page.Tags[0].Label != "Montagne" || len(page.Products) != 1 || page.Products[0].Label != "A4" {
		t.Errorf("tags and products: %+v %+v", page.Tags, page.Products)
	}

	// Outside series, neighbors follow the most recent order.
	page, _ = uc.Execute(ctx, f.pid, "alone", "")
	if page.Series != nil || page.Prev != nil || page.Next == nil || page.Next.Slug != "three" || page.Position != 0 || page.Related != nil {
		t.Errorf("photo outside series: prev %v next %v", page.Prev, page.Next)
	}
	if _, err := uc.Execute(ctx, f.pid, "draft", ""); !errors.Is(err, app.ErrPhotoNotFound) {
		t.Errorf("draft: %v", err)
	}
}

func TestBrowsePhotos(t *testing.T) {
	ctx := context.Background()
	f := newGalleryFixture()
	alpes := f.series(t, "alpes")
	tag := func(label string) domain.Tag {
		f.seq++
		tg, _ := domain.NewTag(domain.TagID(fmt.Sprintf("t%d", f.seq)), f.pid, label)
		_ = f.mem.Tags.Save(ctx, tg)
		return tg
	}
	montagne, lac := tag("Montagne"), tag("Lac")
	p1 := f.photo(t, "p1", func(p *domain.Photo) { p.Series = []domain.SeriesMembership{{SeriesID: alpes.ID, Position: 2}} })
	p2 := f.photo(t, "p2", func(p *domain.Photo) { p.Series = []domain.SeriesMembership{{SeriesID: alpes.ID, Position: 1}} })
	p3 := f.photo(t, "p3")
	_ = f.mem.Photos.SetTags(ctx, f.pid, p1.ID, []domain.TagID{montagne.ID, lac.ID})
	_ = f.mem.Photos.SetTags(ctx, f.pid, p2.ID, []domain.TagID{montagne.ID})
	_ = f.mem.Photos.SetTags(ctx, f.pid, p3.ID, []domain.TagID{lac.ID})
	// A tag and a series carried only by a draft stay invisible.
	hidden := f.series(t, "hidden")
	secret := tag("Secret")
	draft := f.photo(t, "p4", func(p *domain.Photo) {
		p.Status = domain.PhotoDraft
		p.Series = []domain.SeriesMembership{{SeriesID: hidden.ID}}
	})
	_ = f.mem.Photos.SetTags(ctx, f.pid, draft.ID, []domain.TagID{secret.ID})
	uc := app.BrowsePhotos{Gallery: f.Gallery}

	cases := []struct {
		name string
		q    app.BrowseQuery
		want string
	}{
		{"everything, most recent first", app.BrowseQuery{}, "p3,p2,p1"},
		{"one tag", app.BrowseQuery{TagSlugs: []string{"lac"}}, "p3,p1"},
		{"two tags with AND", app.BrowseQuery{TagSlugs: []string{"montagne", "lac"}}, "p1"},
		{"series, manual order", app.BrowseQuery{SeriesSlug: "alpes"}, "p2,p1"},
		{"series and tag", app.BrowseQuery{SeriesSlug: "alpes", TagSlugs: []string{"lac"}}, "p1"},
		{"duplicate tag and capitals", app.BrowseQuery{TagSlugs: []string{"Lac", "lac"}}, "p3,p1"},
	}
	for _, c := range cases {
		page, err := uc.Execute(ctx, f.pid, c.q)
		if err != nil || slugs(page.Photos) != c.want {
			t.Errorf("%s: %s, %v", c.name, slugs(page.Photos), err)
		}
	}
	page, _ := uc.Execute(ctx, f.pid, app.BrowseQuery{TagSlugs: []string{"montagne", "lac"}})
	if len(page.SelectedTags) != 2 || page.SelectedTags[0].Slug != "lac" || len(page.Tags) != 2 || len(page.AllSeries) != 1 {
		t.Errorf("page: %+v", page)
	}
	for name, q := range map[string]app.BrowseQuery{
		"unknown tag":                      {TagSlugs: []string{"mer"}},
		"invalid slug":                     {TagSlugs: []string{"a b"}},
		"too many tags":                    {TagSlugs: []string{"a", "b", "c", "d", "e", "f"}},
		"unknown series":                   {SeriesSlug: "vosges"},
		"tag of a draft":                   {TagSlugs: []string{"secret"}},
		"series without a published photo": {SeriesSlug: "hidden"},
	} {
		if _, err := uc.Execute(ctx, f.pid, q); !errors.Is(err, app.ErrTagNotFound) && !errors.Is(err, app.ErrSeriesNotFound) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// F-10: a photo in two series follows the order of the series the visitor comes from.
func TestShowPhotoInSeveralSeries(t *testing.T) {
	ctx := context.Background()
	f := newGalleryFixture()
	alpes, lacs := f.series(t, "alpes"), f.series(t, "lacs")
	f.photo(t, "col", func(p *domain.Photo) { p.Series = []domain.SeriesMembership{{SeriesID: alpes.ID, Position: 1}} })
	f.photo(t, "miroir", func(p *domain.Photo) {
		p.Series = []domain.SeriesMembership{{SeriesID: lacs.ID, Position: 2}, {SeriesID: alpes.ID, Position: 2}}
	})
	f.photo(t, "glacier", func(p *domain.Photo) { p.Series = []domain.SeriesMembership{{SeriesID: alpes.ID, Position: 3}} })
	f.photo(t, "etang", func(p *domain.Photo) { p.Series = []domain.SeriesMembership{{SeriesID: lacs.ID, Position: 1}} })
	uc := app.ShowPhoto{Gallery: f.Gallery}

	cases := []struct {
		from, series, prev, next string
		position, total          int
	}{
		{"", "alpes", "col", "glacier", 2, 3}, // without context: the first series in the order of the series
		{"alpes", "alpes", "col", "glacier", 2, 3},
		{"lacs", "lacs", "etang", "", 2, 2},
		{"unknown", "alpes", "col", "glacier", 2, 3}, // a series the photo does not belong to is ignored
	}
	for _, c := range cases {
		page, err := uc.Execute(ctx, f.pid, "miroir", c.from)
		if err != nil {
			t.Fatal(err)
		}
		next := ""
		if page.Next != nil {
			next = page.Next.Slug
		}
		if page.Series == nil || page.Series.Slug != c.series || page.Prev == nil || page.Prev.Slug != c.prev || next != c.next ||
			page.Position != c.position || page.Total != c.total {
			t.Errorf("from %q: series %v, %v ← → %q, %d/%d", c.from, page.Series, page.Prev, next, page.Position, page.Total)
		}
		if len(page.AllSeries) != 2 || page.AllSeries[0].Slug != "alpes" || page.AllSeries[1].Slug != "lacs" {
			t.Errorf("all series: %+v", page.AllSeries)
		}
	}
	// The photo counts in both series.
	home, _ := app.ShowHome{Gallery: f.Gallery}.Execute(ctx, f.pid)
	if len(home.Series) != 2 || home.Series[0].Count != 3 || home.Series[1].Count != 2 {
		t.Errorf("series on the home page: %+v", home.Series)
	}
}
