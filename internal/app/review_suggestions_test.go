package app_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/almageste/graphorama/internal/app"
	"github.com/almageste/graphorama/internal/app/memory"
	"github.com/almageste/graphorama/internal/domain"
)

type reviewFixture struct {
	uc  app.ReviewSuggestions
	g   memory.Gallery
	sug *memory.TagSuggestionRepository
	ids map[string]domain.TagSuggestionID
}

func newReviewFixture(t *testing.T) reviewFixture {
	t.Helper()
	ctx := context.Background()
	now := time.Date(2026, 12, 19, 10, 0, 0, 0, time.UTC)
	g := memory.NewGallery()
	sug := &memory.TagSuggestionRepository{Photos: g.Photos}
	gal := app.Gallery{Photos: g.Photos, Series: g.Series, Tags: g.Tags}
	f := reviewFixture{g: g, sug: sug, ids: map[string]domain.TagSuggestionID{},
		uc: app.ReviewSuggestions{Gallery: gal, Suggestions: sug, IDs: &memory.IDGenerator{}, Clock: memory.NewClock(now)}}
	for _, p := range []domain.Photo{
		{ID: "ph1", PortfolioID: "pa", SourceHash: "h1", Slug: "lac", Title: "Lac", Width: 10, Height: 10, WebKeyPrefix: "a/1", Status: domain.PhotoPublished, CreatedAt: now, UpdatedAt: now},
		{ID: "ph2", PortfolioID: "pa", SourceHash: "h2", Slug: "givre", Title: "Givre", Width: 10, Height: 10, WebKeyPrefix: "a/2", Status: domain.PhotoPublished, CreatedAt: now.Add(time.Hour), UpdatedAt: now},
	} {
		if err := g.Photos.Save(ctx, p); err != nil {
			t.Fatal(err)
		}
	}
	for _, l := range []string{"Forêt", "Montagne"} {
		tg, _ := domain.NewTag(domain.TagID("t-"+domain.Slugify(l)), "pa", l)
		_ = g.Tags.Save(ctx, tg)
	}
	_ = g.Photos.SetTags(ctx, "pa", "ph1", []domain.TagID{"t-montagne"})
	rec := app.RecordSuggestions{Gallery: gal, Suggestions: sug, IDs: f.uc.IDs, Clock: memory.NewClock(now)}
	for photo, in := range map[domain.PhotoID][]app.SuggestionInput{
		"ph1": {{Label: "foret", Confidence: 0.9}, {Label: "Brume", Confidence: 0.7}, {Label: "Nuit", Confidence: 0.2}},
		"ph2": {{Label: "Givre", Confidence: 0.95}, {Label: "Hiver", Confidence: 0.5}},
	} {
		saved, err := rec.Execute(ctx, "pa", photo, "scaleway", "mistral", in)
		if err != nil {
			t.Fatal(err)
		}
		for _, s := range saved {
			f.ids[s.Label] = s.ID
		}
	}
	return f
}

func (f reviewFixture) tagsOf(t *testing.T, photo domain.PhotoID) []string {
	t.Helper()
	m, _ := f.g.Photos.TagsOf(context.Background(), "pa", []domain.PhotoID{photo})
	var out []string
	for _, tg := range m[photo] {
		out = append(out, tg.Label)
	}
	return out
}

func TestReviewSuggestionsQueue(t *testing.T) {
	f := newReviewFixture(t)
	ctx := context.Background()
	q, err := f.uc.Queue(ctx, "pa")
	if err != nil || len(q) != 2 || q[0].Photo.ID != "ph2" || len(q[1].Pending) != 3 || q[1].Pending[0].Label != "Forêt" || len(q[1].Tags) != 1 {
		t.Fatalf("queue: %+v, %v", q, err)
	}
	if n, _ := f.uc.PendingCount(ctx, "pa"); n != 5 {
		t.Errorf("pending: %d", n)
	}
	if q, _ := f.uc.Queue(ctx, "pb"); len(q) != 0 {
		t.Errorf("queue of another portfolio: %+v", q)
	}
}

func TestReviewSuggestionsAccept(t *testing.T) {
	f := newReviewFixture(t)
	ctx := context.Background()
	// Existing tag: attached, no tag created.
	tg, err := f.uc.Accept(ctx, "pa", f.ids["Forêt"], "")
	if err != nil || tg.ID != "t-foret" {
		t.Fatalf("Forêt: %+v, %v", tg, err)
	}
	// New tag renamed when accepted.
	tg, err = f.uc.Accept(ctx, "pa", f.ids["Brume"], "  Brume   matinale ")
	if err != nil || tg.Label != "Brume matinale" || tg.Slug != "brume-matinale" {
		t.Fatalf("Brume: %+v, %v", tg, err)
	}
	if got := f.tagsOf(t, "ph1"); len(got) != 3 {
		t.Errorf("tags of ph1: %v", got)
	}
	// Each added tag is a change to the photo (F-31).
	if p, _ := f.g.Photos.FindByID(ctx, "pa", "ph1"); p.Revision != 2 {
		t.Errorf("revision of ph1: %d, want 2", p.Revision)
	}
	// Merge on accepting: the label entered is that of an existing tag.
	tg, err = f.uc.Accept(ctx, "pa", f.ids["Hiver"], "montagne")
	if err != nil || tg.ID != "t-montagne" {
		t.Fatalf("Hiver → Montagne: %+v, %v", tg, err)
	}
	vocab, _ := f.g.Tags.List(ctx, "pa")
	if len(vocab) != 3 {
		t.Errorf("vocabulary: %+v", vocab)
	}
	// Already reviewed, other portfolio, invalid label.
	if _, err := f.uc.Accept(ctx, "pa", f.ids["Forêt"], ""); !errors.Is(err, app.ErrSuggestionNotFound) {
		t.Errorf("second acceptance: %v", err)
	}
	if _, err := f.uc.Accept(ctx, "pb", f.ids["Givre"], ""); !errors.Is(err, app.ErrSuggestionNotFound) {
		t.Errorf("other portfolio: %v", err)
	}
	if _, err := f.uc.Accept(ctx, "pa", f.ids["Givre"], "!!!"); !errors.Is(err, domain.ErrInvalidSlug) {
		t.Errorf("label without a letter: %v", err)
	}
	if _, err := f.uc.Accept(ctx, "pa", f.ids["Givre"], string(make([]rune, 61))); err == nil {
		t.Error("label too long accepted")
	}
	if s, _ := f.sug.FindByID(ctx, "pa", f.ids["Givre"]); s.Status != domain.SuggestionPending {
		t.Errorf("a refused input settled the suggestion: %+v", s)
	}
}

func TestReviewSuggestionsRejectAndThreshold(t *testing.T) {
	f := newReviewFixture(t)
	ctx := context.Background()
	if err := f.uc.Reject(ctx, "pa", f.ids["Nuit"]); err != nil {
		t.Fatal(err)
	}
	if err := f.uc.Reject(ctx, "pa", f.ids["Nuit"]); !errors.Is(err, app.ErrSuggestionNotFound) {
		t.Errorf("second rejection: %v", err)
	}
	// A rejected suggestion is no longer offered (F-37).
	rec := app.RecordSuggestions{Gallery: f.uc.Gallery, Suggestions: f.sug, IDs: f.uc.IDs, Clock: f.uc.Clock}
	if again, _ := rec.Execute(ctx, "pa", "ph1", "scaleway", "mistral", []app.SuggestionInput{{Label: "nuit", Confidence: 1}}); len(again) != 0 {
		t.Errorf("rejected one offered again: %+v", again)
	}
	if _, err := f.uc.AcceptAbove(ctx, "pa", "", 1.5); err == nil {
		t.Error("out-of-range threshold accepted")
	}
	// Threshold on a photo, then on the whole portfolio.
	if n, err := f.uc.AcceptAbove(ctx, "pa", "ph2", 0.6); err != nil || n != 1 {
		t.Errorf("threshold ph2: %d, %v", n, err)
	}
	if n, err := f.uc.AcceptAbove(ctx, "pa", "", 0.6); err != nil || n != 2 {
		t.Errorf("global threshold: %d, %v", n, err)
	}
	if n, err := f.uc.RejectRest(ctx, "pa", "ph2"); err != nil || n != 1 {
		t.Errorf("rejecting the rest: %d, %v", n, err)
	}
	if n, _ := f.uc.PendingCount(ctx, "pa"); n != 0 {
		t.Errorf("%d still pending", n)
	}
	stats, _ := f.uc.Stats(ctx, "pa")
	if len(stats) != 1 || stats[0].Accepted != 3 || stats[0].Rejected != 2 {
		t.Errorf("statistics: %+v", stats)
	}
}

func TestMergeTagsRetargetsSuggestions(t *testing.T) {
	f := newReviewFixture(t)
	ctx := context.Background()
	tax := app.Taxonomy{Gallery: f.uc.Gallery, IDs: &memory.IDGenerator{}, Suggestions: f.sug}
	if err := tax.MergeTags(ctx, "pa", "t-foret", "t-montagne"); err != nil {
		t.Fatal(err)
	}
	if err := tax.MergeTags(ctx, "pa", "t-montagne", "t-absent"); !errors.Is(err, app.ErrTagNotFound) {
		t.Errorf("merge into a missing tag: %v", err)
	}
	// The suggestion “Forêt” now adds “Montagne”, without creating “Forêt” again.
	tg, err := f.uc.Accept(ctx, "pa", f.ids["Forêt"], "")
	if err != nil || tg.ID != "t-montagne" {
		t.Fatalf("%+v, %v", tg, err)
	}
	vocab, _ := f.g.Tags.List(ctx, "pa")
	if len(vocab) != 1 {
		t.Errorf("vocabulary: %+v", vocab)
	}
}
