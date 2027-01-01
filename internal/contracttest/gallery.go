package contracttest

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/almageste/graphorama/internal/app"
	"github.com/almageste/graphorama/internal/domain"
)

// GalleryRepos groups the repositories tested together: they share the same data.
type GalleryRepos struct {
	Portfolios app.PortfolioRepository
	Photos     app.PhotoRepository
	Series     app.SeriesRepository
	Tags       app.TagRepository
	Products   app.ProductRepository
	Artists    app.ArtistRepository
}

// Gallery checks the contract of the gallery repositories, including portfolio isolation (F-51).
// newRepos must return empty repositories on each call.
func Gallery(t *testing.T, newRepos func(t *testing.T) GalleryRepos) {
	ctx := context.Background()
	base := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)

	type fixture struct {
		GalleryRepos
		a, b domain.PortfolioID
		seq  int
	}
	setup := func(t *testing.T) *fixture {
		t.Helper()
		f := &fixture{GalleryRepos: newRepos(t)}
		for i, slug := range []string{"alpha", "beta"} {
			p, _ := domain.NewPortfolio(domain.PortfolioID(fmt.Sprintf("10000000-0000-4000-8000-%012d", i+1)), slug, slug, nil, base)
			if err := f.Portfolios.Create(ctx, p); err != nil {
				t.Fatal(err)
			}
		}
		f.a, f.b = "10000000-0000-4000-8000-000000000001", "10000000-0000-4000-8000-000000000002"
		return f
	}
	id := func(f *fixture) string {
		f.seq++
		return fmt.Sprintf("20000000-0000-4000-8000-%012d", f.seq)
	}
	photo := func(t *testing.T, f *fixture, pid domain.PortfolioID, slug string, mutate ...func(*domain.Photo)) domain.Photo {
		t.Helper()
		pidID := id(f)
		p := domain.Photo{
			ID: domain.PhotoID(pidID), PortfolioID: pid, SourceHash: "sha-" + slug, Slug: slug, Title: "Photo " + slug,
			Width: 3000, Height: 2000, WebKeyPrefix: string(pid) + "/" + pidID, Status: domain.PhotoPublished,
			CreatedAt: base.Add(time.Duration(f.seq) * time.Hour), UpdatedAt: base,
		}
		for _, m := range mutate {
			m(&p)
		}
		if err := f.Photos.Save(ctx, p); err != nil {
			t.Fatalf("Save(%s): %v", slug, err)
		}
		return p
	}
	tag := func(t *testing.T, f *fixture, pid domain.PortfolioID, label string) domain.Tag {
		t.Helper()
		tg, err := domain.NewTag(domain.TagID(id(f)), pid, label)
		if err != nil {
			t.Fatal(err)
		}
		if err := f.Tags.Save(ctx, tg); err != nil {
			t.Fatal(err)
		}
		return tg
	}
	series := func(t *testing.T, f *fixture, pid domain.PortfolioID, slug string, position int) domain.Series {
		t.Helper()
		s := domain.Series{ID: domain.SeriesID(id(f)), PortfolioID: pid, Slug: slug, Title: "Série " + slug, Position: position}
		if err := f.Series.Save(ctx, s); err != nil {
			t.Fatal(err)
		}
		return s
	}
	slugsOf := func(photos []domain.Photo) []string {
		out := []string{}
		for _, p := range photos {
			out = append(out, p.Slug)
		}
		return out
	}

	t.Run("reads back a published photo with all its fields", func(t *testing.T) {
		f := setup(t)
		s := series(t, f, f.a, "alpes", 0)
		taken := base.AddDate(-1, 0, 0)
		want := photo(t, f, f.a, "lac", func(p *domain.Photo) {
			p.CaptionMD = "Au *matin*"
			p.TakenAt = &taken
			p.SourceDigest = "sha256:abc"
			p.Technical = domain.TechnicalData{Camera: "Lumix G9", Lens: "12-60", FocalMM: 25, Aperture: 5.6, Shutter: "1/250", ISO: 200}
			p.PrintKey = "print/lac.tif"
			p.Featured = true
			p.Series = []domain.SeriesMembership{{SeriesID: s.ID, Position: 4}}
			p.Position = 3
			p.Revision, p.PushRevision = 7, 5
		})
		got, err := f.Photos.FindPublishedBySlug(ctx, f.a, "lac")
		if err != nil {
			t.Fatal(err)
		}
		if got.ID != want.ID || got.CaptionMD != want.CaptionMD || got.Technical != want.Technical || got.PrintKey != want.PrintKey ||
			!got.Featured || len(got.Series) != 1 || got.Series[0] != (domain.SeriesMembership{SeriesID: s.ID, Position: 4}) || got.Position != 3 || got.TakenAt == nil ||
			!got.TakenAt.Equal(taken) || got.SourceDigest != "sha256:abc" || !got.CreatedAt.Equal(want.CreatedAt) || got.Width != 3000 || got.WebKeyPrefix != want.WebKeyPrefix ||
			got.Revision != 7 || got.PushRevision != 5 {
			t.Errorf("read back: %+v\nwant: %+v", got, want)
		}
	})

	t.Run("keeps the time zone of the shot (F-04)", func(t *testing.T) {
		f := setup(t)
		for slug, zone := range map[string]*time.Location{
			"paris": time.FixedZone("+02:00", 2*3600), "quito": time.FixedZone("-05:00", -5*3600), "utc": time.UTC,
		} {
			taken := time.Date(2026, 12, 31, 23, 30, 0, 0, zone)
			photo(t, f, f.a, slug, func(p *domain.Photo) { p.TakenAt = &taken })
			got, err := f.Photos.FindPublishedBySlug(ctx, f.a, slug)
			if err != nil {
				t.Fatal(err)
			}
			if got.TakenAt == nil || !got.TakenAt.Equal(taken) || got.TakenAt.Format("2006-01-02 15:04 -07:00") != taken.Format("2006-01-02 15:04 -07:00") {
				t.Errorf("%s: read back %v, want %v", slug, got.TakenAt, taken)
			}
		}
	})

	t.Run("one photo in several series, with a rank per series (F-10)", func(t *testing.T) {
		f := setup(t)
		mer := series(t, f, f.a, "mer", 1)
		alpes := series(t, f, f.a, "alpes", 0)
		in := func(pos map[domain.SeriesID]int, order ...domain.SeriesID) func(*domain.Photo) {
			return func(p *domain.Photo) {
				for _, id := range order {
					p.Series = append(p.Series, domain.SeriesMembership{SeriesID: id, Position: pos[id]})
				}
			}
		}
		photo(t, f, f.a, "lac", in(map[domain.SeriesID]int{mer.ID: 1, alpes.ID: 3}, mer.ID, alpes.ID))
		photo(t, f, f.a, "vague", in(map[domain.SeriesID]int{mer.ID: 2}, mer.ID))
		photo(t, f, f.a, "col", in(map[domain.SeriesID]int{alpes.ID: 1}, alpes.ID))
		got, err := f.Photos.FindPublishedBySlug(ctx, f.a, "lac")
		if err != nil {
			t.Fatal(err)
		}
		// The series of a photo follow the series order, whatever the writing order.
		want := []domain.SeriesMembership{{SeriesID: alpes.ID, Position: 3}, {SeriesID: mer.ID, Position: 1}}
		if len(got.Series) != 2 || got.Series[0] != want[0] || got.Series[1] != want[1] {
			t.Errorf("series read back %+v, want %+v", got.Series, want)
		}
		for _, c := range []struct {
			s    domain.SeriesID
			want string
		}{{alpes.ID, "col,lac"}, {mer.ID, "lac,vague"}} {
			list, err := f.Photos.ListPublished(ctx, f.a, app.PhotoFilter{SeriesID: &c.s, Sort: app.SortManual})
			if err != nil {
				t.Fatal(err)
			}
			if got := strings.Join(slugsOf(list), ","); got != c.want {
				t.Errorf("series %s: %s, want %s", c.s, got, c.want)
			}
		}
		// Removing one series leaves the other alone; a repeated series is refused.
		got.Series = []domain.SeriesMembership{{SeriesID: mer.ID, Position: 5}}
		if err := f.Photos.Save(ctx, got); err != nil {
			t.Fatal(err)
		}
		if list, _ := f.Photos.ListPublished(ctx, f.a, app.PhotoFilter{SeriesID: &alpes.ID}); !slices.Equal(slugsOf(list), []string{"col"}) {
			t.Errorf("after removal, alpes contains %s", slugsOf(list))
		}
		got.Series = append(got.Series, domain.SeriesMembership{SeriesID: mer.ID, Position: 6})
		if err := f.Photos.Save(ctx, got); !errors.Is(err, domain.ErrDuplicateSeries) {
			t.Errorf("repeated series: %v", err)
		}
		if again, _ := f.Photos.FindPublishedBySlug(ctx, f.a, "lac"); len(again.Series) != 1 || again.Series[0].Position != 5 {
			t.Errorf("a refused save changed the photo: %+v", again.Series)
		}
	})

	t.Run("administration: search across all statuses, list, deletion (F-26)", func(t *testing.T) {
		f := setup(t)
		alpes := series(t, f, f.a, "alpes", 0)
		visible := photo(t, f, f.a, "visible", func(p *domain.Photo) { p.Series = []domain.SeriesMembership{{SeriesID: alpes.ID, Position: 4}} })
		hidden := photo(t, f, f.a, "hidden", func(p *domain.Photo) { p.Status = domain.PhotoHidden })
		other := photo(t, f, f.b, "elsewhere")
		for name, find := range map[string]func() (domain.Photo, error){
			"FindByID":         func() (domain.Photo, error) { return f.Photos.FindByID(ctx, f.a, hidden.ID) },
			"FindBySlug":       func() (domain.Photo, error) { return f.Photos.FindBySlug(ctx, f.a, "hidden") },
			"FindBySourceHash": func() (domain.Photo, error) { return f.Photos.FindBySourceHash(ctx, f.a, "sha-hidden") },
		} {
			if got, err := find(); err != nil || got.ID != hidden.ID || got.Status != domain.PhotoHidden {
				t.Errorf("%s: %+v, %v", name, got, err)
			}
		}
		for name, find := range map[string]func() (domain.Photo, error){
			"FindByID other portfolio":   func() (domain.Photo, error) { return f.Photos.FindByID(ctx, f.a, other.ID) },
			"FindBySlug other portfolio": func() (domain.Photo, error) { return f.Photos.FindBySlug(ctx, f.a, "elsewhere") },
			"FindBySourceHash unknown":   func() (domain.Photo, error) { return f.Photos.FindBySourceHash(ctx, f.a, "sha-unknown") },
			"FindByID malformed":         func() (domain.Photo, error) { return f.Photos.FindByID(ctx, f.a, "not-a-uuid") },
		} {
			if _, err := find(); !errors.Is(err, app.ErrPhotoNotFound) {
				t.Errorf("%s: %v", name, err)
			}
		}
		all, err := f.Photos.ListAll(ctx, f.a)
		if err != nil || !slices.Equal(slugsOf(all), []string{"hidden", "visible"}) {
			t.Errorf("ListAll: %v, %v", slugsOf(all), err)
		}
		if n, err := f.Photos.NextSeriesPosition(ctx, f.a, alpes.ID); err != nil || n != 5 {
			t.Errorf("NextSeriesPosition = %d, %v", n, err)
		}
		if n, _ := f.Photos.NextSeriesPosition(ctx, f.b, alpes.ID); n != 0 {
			t.Errorf("NextSeriesPosition from B = %d", n)
		}
		if err := f.Photos.Delete(ctx, f.b, visible.ID); !errors.Is(err, app.ErrPhotoNotFound) {
			t.Errorf("deletion from B: %v", err)
		}
		if err := f.Photos.Delete(ctx, f.a, visible.ID); err != nil {
			t.Fatal(err)
		}
		if _, err := f.Photos.FindByID(ctx, f.a, visible.ID); !errors.Is(err, app.ErrPhotoNotFound) {
			t.Errorf("deleted photo still found: %v", err)
		}
		if n, _ := f.Photos.NextSeriesPosition(ctx, f.a, alpes.ID); n != 0 {
			t.Errorf("the deleted photo still takes a place in the series: %d", n)
		}
		if err := f.Photos.Delete(ctx, f.a, visible.ID); !errors.Is(err, app.ErrPhotoNotFound) {
			t.Errorf("double deletion: %v", err)
		}
	})

	t.Run("tag vocabulary and product catalog", func(t *testing.T) {
		f := setup(t)
		tag(t, f, f.a, "Été")
		tag(t, f, f.a, "Montagne")
		tag(t, f, f.b, "Elsewhere")
		tags, err := f.Tags.List(ctx, f.a)
		if err != nil || len(tags) != 2 || tags[0].Slug != "ete" || tags[1].Slug != "montagne" {
			t.Errorf("List: %+v, %v", tags, err)
		}
		for i, pr := range []struct {
			pid   domain.PortfolioID
			label string
			price int
		}{{f.a, "A3", 6500}, {f.a, "A4", 4000}, {f.b, "B", 1}} {
			p := domain.Product{ID: domain.ProductID(id(f)), PortfolioID: pr.pid, Kind: domain.ProductPrint, Label: pr.label, Provider: "manual", PriceCents: pr.price, Currency: "EUR", Active: i != 0}
			if err := f.Products.Save(ctx, p); err != nil {
				t.Fatal(err)
			}
		}
		products, err := f.Products.List(ctx, f.a)
		if err != nil || len(products) != 2 || products[0].Label != "A4" || products[1].Label != "A3" || products[1].Active {
			t.Errorf("catalog: %+v, %v", products, err)
		}
	})

	t.Run("shows only published photos", func(t *testing.T) {
		f := setup(t)
		photo(t, f, f.a, "visible")
		photo(t, f, f.a, "draft", func(p *domain.Photo) { p.Status = domain.PhotoDraft })
		photo(t, f, f.a, "hidden", func(p *domain.Photo) { p.Status = domain.PhotoHidden })
		list, _ := f.Photos.ListPublished(ctx, f.a, app.PhotoFilter{})
		if got := slugsOf(list); !slices.Equal(got, []string{"visible"}) {
			t.Errorf("ListPublished = %v", got)
		}
		if _, err := f.Photos.FindPublishedBySlug(ctx, f.a, "hidden"); !errors.Is(err, app.ErrPhotoNotFound) {
			t.Errorf("hidden photo: %v", err)
		}
	})

	t.Run("Save replaces an existing photo", func(t *testing.T) {
		f := setup(t)
		p := photo(t, f, f.a, "lac")
		p.Title = "New title"
		if err := f.Photos.Save(ctx, p); err != nil {
			t.Fatal(err)
		}
		got, _ := f.Photos.FindPublishedBySlug(ctx, f.a, "lac")
		if got.Title != "New title" {
			t.Errorf("title = %q", got.Title)
		}
	})

	t.Run("refuses a duplicate slug or hash within a portfolio, not across portfolios", func(t *testing.T) {
		f := setup(t)
		photo(t, f, f.a, "lac")
		dup := domain.Photo{ID: domain.PhotoID(id(f)), PortfolioID: f.a, SourceHash: "other", Slug: "lac", Title: "x", Width: 1, Height: 1, WebKeyPrefix: "x", Status: domain.PhotoPublished, CreatedAt: base, UpdatedAt: base}
		if err := f.Photos.Save(ctx, dup); !errors.Is(err, app.ErrDuplicateSlug) {
			t.Errorf("duplicate slug: %v", err)
		}
		dup.Slug, dup.SourceHash = "other", "sha-lac"
		if err := f.Photos.Save(ctx, dup); !errors.Is(err, app.ErrDuplicateSlug) {
			t.Errorf("duplicate hash: %v", err)
		}
		photo(t, f, f.b, "lac")
	})

	t.Run("replaces the web files of a photo only if they are still the expected ones (F-93)", func(t *testing.T) {
		f := setup(t)
		lac := photo(t, f, f.a, "lac", func(p *domain.Photo) { p.CleanKey = string(f.a) + "/c/clean.jpg" })
		for _, c := range []struct {
			pid              domain.PortfolioID
			expected, prefix string
			want             bool
		}{{f.b, lac.WebKeyPrefix, "x/1", false}, {f.a, "another", "x/2", false}, {f.a, lac.WebKeyPrefix, "x/3", true}, {f.a, lac.WebKeyPrefix, "x/4", false}} {
			if ok, err := f.Photos.ReplaceWebFiles(ctx, c.pid, lac.ID, c.expected, c.prefix); err != nil || ok != c.want {
				t.Errorf("%+v: %v %v", c, ok, err)
			}
		}
		got, err := f.Photos.FindByID(ctx, f.a, lac.ID)
		if err != nil || got.WebKeyPrefix != "x/3" || got.CleanKey != lac.CleanKey || got.Title != lac.Title || got.Revision != lac.Revision {
			t.Errorf("%+v %v", got, err)
		}
	})

	t.Run("refuses two photos sharing a file (S-01)", func(t *testing.T) {
		f := setup(t)
		lac := photo(t, f, f.a, "lac", func(p *domain.Photo) {
			p.PrintKey, p.CleanKey = string(f.a)+"/tirage-lac/print.jpg", string(f.a)+"/lac/clean.jpg"
		})
		other := func(slug string, mutate func(*domain.Photo)) domain.Photo {
			p := domain.Photo{ID: domain.PhotoID(id(f)), PortfolioID: f.a, SourceHash: "sha-" + slug, Slug: slug, Title: slug,
				Width: 1, Height: 1, WebKeyPrefix: string(f.a) + "/" + slug, Status: domain.PhotoPublished, CreatedAt: base, UpdatedAt: base}
			mutate(&p)
			return p
		}
		if err := f.Photos.Save(ctx, other("web", func(p *domain.Photo) { p.WebKeyPrefix = lac.WebKeyPrefix })); !errors.Is(err, app.ErrFileKeyInUse) {
			t.Errorf("shared web prefix: %v", err)
		}
		if err := f.Photos.Save(ctx, other("tirage", func(p *domain.Photo) { p.PrintKey = lac.PrintKey })); !errors.Is(err, app.ErrFileKeyInUse) {
			t.Errorf("shared print file: %v", err)
		}
		if err := f.Photos.Save(ctx, other("clean", func(p *domain.Photo) { p.CleanKey = lac.CleanKey })); !errors.Is(err, app.ErrFileKeyInUse) {
			t.Errorf("shared copy without a watermark: %v", err)
		}
		// Without a print file, no conflict; and a photo keeps its own keys.
		photo(t, f, f.a, "sans-tirage")
		photo(t, f, f.a, "other-without-print")
		lac.Title = "Lac, encore"
		if err := f.Photos.Save(ctx, lac); err != nil {
			t.Errorf("updating the photo with its own keys: %v", err)
		}
	})

	t.Run("sorts by hand or by date and applies the limit", func(t *testing.T) {
		f := setup(t)
		photo(t, f, f.a, "one", func(p *domain.Photo) { p.Position = 2 })
		photo(t, f, f.a, "two", func(p *domain.Photo) { p.Position = 1 })
		photo(t, f, f.a, "three", func(p *domain.Photo) { p.Position = 3; p.Featured = true })
		manual, _ := f.Photos.ListPublished(ctx, f.a, app.PhotoFilter{Sort: app.SortManual})
		if got := slugsOf(manual); !slices.Equal(got, []string{"two", "one", "three"}) {
			t.Errorf("manual order = %v", got)
		}
		recent, _ := f.Photos.ListPublished(ctx, f.a, app.PhotoFilter{Sort: app.SortRecent, Limit: 2})
		if got := slugsOf(recent); !slices.Equal(got, []string{"three", "two"}) {
			t.Errorf("newest = %v", got)
		}
		featured, _ := f.Photos.ListPublished(ctx, f.a, app.PhotoFilter{FeaturedOnly: true})
		if got := slugsOf(featured); !slices.Equal(got, []string{"three"}) {
			t.Errorf("featured = %v", got)
		}
	})

	t.Run("filters by series and by tags combined with AND", func(t *testing.T) {
		f := setup(t)
		alpes := series(t, f, f.a, "alpes", 0)
		montagne, lac, ville := tag(t, f, f.a, "Montagne"), tag(t, f, f.a, "Lac"), tag(t, f, f.a, "Ville")
		p1 := photo(t, f, f.a, "p1", func(p *domain.Photo) { p.Series = []domain.SeriesMembership{{SeriesID: alpes.ID}} })
		p2 := photo(t, f, f.a, "p2", func(p *domain.Photo) { p.Series = []domain.SeriesMembership{{SeriesID: alpes.ID, Position: 1}} })
		p3 := photo(t, f, f.a, "p3")
		for photoID, tags := range map[domain.PhotoID][]domain.TagID{
			p1.ID: {montagne.ID, lac.ID}, p2.ID: {montagne.ID}, p3.ID: {montagne.ID, lac.ID, ville.ID},
		} {
			if err := f.Photos.SetTags(ctx, f.a, photoID, tags); err != nil {
				t.Fatal(err)
			}
		}
		cases := []struct {
			name   string
			filter app.PhotoFilter
			want   []string
		}{
			{"series", app.PhotoFilter{SeriesID: &alpes.ID, Sort: app.SortManual}, []string{"p1", "p2"}},
			{"one tag", app.PhotoFilter{TagIDs: []domain.TagID{lac.ID}, Sort: app.SortManual}, []string{"p1", "p3"}},
			{"two tags", app.PhotoFilter{TagIDs: []domain.TagID{lac.ID, ville.ID}}, []string{"p3"}},
			{"series and tag", app.PhotoFilter{SeriesID: &alpes.ID, TagIDs: []domain.TagID{lac.ID}}, []string{"p1"}},
		}
		for _, c := range cases {
			list, err := f.Photos.ListPublished(ctx, f.a, c.filter)
			if err != nil {
				t.Fatal(err)
			}
			got := slugsOf(list)
			slices.Sort(got)
			if !slices.Equal(got, c.want) {
				t.Errorf("%s: %v, want %v", c.name, got, c.want)
			}
		}
		tags, _ := f.Photos.TagsOf(ctx, f.a, []domain.PhotoID{p1.ID, p3.ID})
		if len(tags[p1.ID]) != 2 || tags[p1.ID][0].Label != "Lac" || len(tags[p3.ID]) != 3 {
			t.Errorf("TagsOf = %+v", tags)
		}
		used, _ := f.Tags.ListUsed(ctx, f.a)
		if len(used) != 3 || used[0].Tag.Label != "Lac" || used[0].Count != 2 || used[1].Count != 3 {
			t.Errorf("ListUsed = %+v", used)
		}
	})

	t.Run("ListUsed ignores the tags of unpublished photos", func(t *testing.T) {
		f := setup(t)
		secret := tag(t, f, f.a, "Secret")
		p := photo(t, f, f.a, "draft", func(p *domain.Photo) { p.Status = domain.PhotoDraft })
		if err := f.Photos.SetTags(ctx, f.a, p.ID, []domain.TagID{secret.ID}); err != nil {
			t.Fatal(err)
		}
		masque := tag(t, f, f.a, "Hidden")
		h := photo(t, f, f.a, "hidden", func(p *domain.Photo) { p.Status = domain.PhotoHidden })
		if err := f.Photos.SetTags(ctx, f.a, h.ID, []domain.TagID{masque.ID}); err != nil {
			t.Fatal(err)
		}
		if used, _ := f.Tags.ListUsed(ctx, f.a); len(used) != 0 {
			t.Errorf("ListUsed = %+v", used)
		}
	})

	t.Run("sorts tags regardless of accents", func(t *testing.T) {
		f := setup(t)
		ids := []domain.TagID{}
		for _, label := range []string{"Ville", "Été", "Hiver"} {
			ids = append(ids, tag(t, f, f.a, label).ID)
		}
		p := photo(t, f, f.a, "p")
		_ = f.Photos.SetTags(ctx, f.a, p.ID, ids)
		used, _ := f.Tags.ListUsed(ctx, f.a)
		tags, _ := f.Photos.TagsOf(ctx, f.a, []domain.PhotoID{p.ID})
		for name, labels := range map[string][]string{
			"ListUsed": {used[0].Tag.Label, used[1].Tag.Label, used[2].Tag.Label},
			"TagsOf":   {tags[p.ID][0].Label, tags[p.ID][1].Label, tags[p.ID][2].Label},
		} {
			if !slices.Equal(labels, []string{"Été", "Hiver", "Ville"}) {
				t.Errorf("%s: %v", name, labels)
			}
		}
	})

	t.Run("SetTags replaces the tags", func(t *testing.T) {
		f := setup(t)
		a, b := tag(t, f, f.a, "A"), tag(t, f, f.a, "B")
		p := photo(t, f, f.a, "p")
		_ = f.Photos.SetTags(ctx, f.a, p.ID, []domain.TagID{a.ID})
		_ = f.Photos.SetTags(ctx, f.a, p.ID, []domain.TagID{b.ID})
		tags, _ := f.Photos.TagsOf(ctx, f.a, []domain.PhotoID{p.ID})
		if len(tags[p.ID]) != 1 || tags[p.ID][0].ID != b.ID {
			t.Errorf("tags = %+v", tags[p.ID])
		}
	})

	t.Run("active products by increasing price", func(t *testing.T) {
		f := setup(t)
		p := photo(t, f, f.a, "p")
		var ids []domain.ProductID
		for i, pr := range []struct {
			label  string
			price  int
			active bool
		}{{"A3", 6000, true}, {"A4", 4000, true}, {"Old", 1000, false}} {
			prod := domain.Product{ID: domain.ProductID(id(f)), PortfolioID: f.a, Kind: domain.ProductPrint, Label: pr.label, Provider: "manual", PriceCents: pr.price, Currency: "EUR", Active: pr.active}
			if err := f.Products.Save(ctx, prod); err != nil {
				t.Fatalf("product %d: %v", i, err)
			}
			ids = append(ids, prod.ID)
		}
		if err := f.Photos.SetProducts(ctx, f.a, p.ID, ids); err != nil {
			t.Fatal(err)
		}
		got, _ := f.Photos.ActiveProductsOf(ctx, f.a, p.ID)
		if len(got) != 2 || got[0].Label != "A4" || got[0].PriceCents != 4000 || got[1].Label != "A3" || got[0].Currency != "EUR" {
			t.Errorf("products = %+v", got)
		}
	})

	t.Run("series by position, lookup by slug and by id", func(t *testing.T) {
		f := setup(t)
		b := series(t, f, f.a, "b", 2)
		series(t, f, f.a, "a", 1)
		list, _ := f.Series.List(ctx, f.a)
		if len(list) != 2 || list[0].Slug != "a" {
			t.Errorf("List = %+v", list)
		}
		if got, err := f.Series.FindBySlug(ctx, f.a, "b"); err != nil || got.ID != b.ID || got.Title != "Série b" {
			t.Errorf("FindBySlug = %+v, %v", got, err)
		}
		if _, err := f.Series.FindByID(ctx, f.a, b.ID); err != nil {
			t.Errorf("FindByID: %v", err)
		}
		dup := domain.Series{ID: domain.SeriesID(id(f)), PortfolioID: f.a, Slug: "b", Title: "x"}
		if err := f.Series.Save(ctx, dup); !errors.Is(err, app.ErrDuplicateSlug) {
			t.Errorf("duplicate series slug: %v", err)
		}
		dupTag, _ := domain.NewTag(domain.TagID(id(f)), f.a, "Lac")
		_ = f.Tags.Save(ctx, dupTag)
		dupTag.ID = domain.TagID(id(f))
		if err := f.Tags.Save(ctx, dupTag); !errors.Is(err, app.ErrDuplicateSlug) {
			t.Errorf("duplicate tag slug: %v", err)
		}
	})

	t.Run("isolates portfolios (F-51)", func(t *testing.T) {
		f := setup(t)
		sa := series(t, f, f.a, "alpes", 0)
		ta := tag(t, f, f.a, "Montagne")
		pa := photo(t, f, f.a, "lac", func(p *domain.Photo) { p.Series = []domain.SeriesMembership{{SeriesID: sa.ID}} })
		_ = f.Photos.SetTags(ctx, f.a, pa.ID, []domain.TagID{ta.ID})
		prod := domain.Product{ID: domain.ProductID(id(f)), PortfolioID: f.a, Kind: domain.ProductPrint, Label: "A4", Provider: "manual", PriceCents: 1, Currency: "EUR", Active: true}
		_ = f.Products.Save(ctx, prod)
		_ = f.Photos.SetProducts(ctx, f.a, pa.ID, []domain.ProductID{prod.ID})

		// Nothing of A is visible from B.
		if list, _ := f.Photos.ListPublished(ctx, f.b, app.PhotoFilter{}); len(list) != 0 {
			t.Error("photos of A visible from B")
		}
		if _, err := f.Photos.FindPublishedBySlug(ctx, f.b, "lac"); !errors.Is(err, app.ErrPhotoNotFound) {
			t.Error("photo of A found from B")
		}
		if _, err := f.Series.FindBySlug(ctx, f.b, "alpes"); !errors.Is(err, app.ErrSeriesNotFound) {
			t.Error("series of A found by slug from B")
		}
		if _, err := f.Series.FindByID(ctx, f.b, sa.ID); !errors.Is(err, app.ErrSeriesNotFound) {
			t.Error("series of A found by id from B")
		}
		if l, _ := f.Series.List(ctx, f.b); len(l) != 0 {
			t.Error("series of A listed from B")
		}
		if l, _ := f.Tags.FindBySlugs(ctx, f.b, []string{"montagne"}); len(l) != 0 {
			t.Error("tag of A found from B")
		}
		if l, _ := f.Tags.ListUsed(ctx, f.b); len(l) != 0 {
			t.Error("tags of A listed from B")
		}
		if m, _ := f.Photos.TagsOf(ctx, f.b, []domain.PhotoID{pa.ID}); len(m) != 0 {
			t.Error("tags of a photo of A read from B")
		}
		if l, _ := f.Photos.ActiveProductsOf(ctx, f.b, pa.ID); len(l) != 0 {
			t.Error("products of a photo of A read from B")
		}

		// No write from B can touch A or link data of A.
		if err := f.Photos.SetTags(ctx, f.b, pa.ID, nil); !errors.Is(err, app.ErrPhotoNotFound) {
			t.Errorf("SetTags on a photo of A from B: %v", err)
		}
		pb := photo(t, f, f.b, "other")
		if err := f.Photos.SetTags(ctx, f.b, pb.ID, []domain.TagID{ta.ID}); !errors.Is(err, app.ErrTagNotFound) {
			t.Errorf("tag of A put on a photo of B: %v", err)
		}
		if err := f.Photos.SetProducts(ctx, f.b, pb.ID, []domain.ProductID{prod.ID}); !errors.Is(err, app.ErrProductNotFound) {
			t.Errorf("product of A offered for a photo of B: %v", err)
		}
		pb.Series = []domain.SeriesMembership{{SeriesID: sa.ID}}
		if err := f.Photos.Save(ctx, pb); !errors.Is(err, app.ErrSeriesNotFound) {
			t.Errorf("photo of B put in a series of A: %v", err)
		}
		stolen := pa
		stolen.PortfolioID = f.b
		stolen.Series = nil
		if err := f.Photos.Save(ctx, stolen); !errors.Is(err, app.ErrPhotoNotFound) {
			t.Errorf("photo of A moved to B: %v", err)
		}
		if got, _ := f.Photos.FindPublishedBySlug(ctx, f.a, "lac"); got.ID != pa.ID {
			t.Error("the photo of A was changed")
		}
	})
}
