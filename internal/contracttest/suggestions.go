package contracttest

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/almageste/graphorama/internal/app"
	"github.com/almageste/graphorama/internal/domain"
)

// TagSuggestions checks the contract of app.TagSuggestionRepository (F-27, F-37). newRepos returns
// empty repositories that share their data.
func TagSuggestions(t *testing.T, newRepos func(t *testing.T) (GalleryRepos, app.TagSuggestionRepository)) {
	ctx := context.Background()
	at := time.Date(2026, 12, 17, 10, 0, 0, 0, time.UTC)
	const (
		a     = domain.PortfolioID("10000000-0000-4000-8000-000000000001")
		b     = domain.PortfolioID("10000000-0000-4000-8000-000000000002")
		photo = domain.PhotoID("20000000-0000-4000-8000-000000000001")
		lac   = domain.TagID("30000000-0000-4000-8000-000000000001")
	)
	setupAll := func(t *testing.T) (GalleryRepos, app.TagSuggestionRepository) {
		t.Helper()
		g, repo := newRepos(t)
		for i, pid := range []domain.PortfolioID{a, b} {
			p, _ := domain.NewPortfolio(pid, []string{"alpha", "beta"}[i], "P", nil, at)
			if err := g.Portfolios.Create(ctx, p); err != nil {
				t.Fatal(err)
			}
		}
		if err := g.Photos.Save(ctx, domain.Photo{ID: photo, PortfolioID: a, SourceHash: "h", Slug: "lac", Title: "Lac",
			Width: 10, Height: 10, WebKeyPrefix: "a/1", Status: domain.PhotoPublished, CreatedAt: at, UpdatedAt: at}); err != nil {
			t.Fatal(err)
		}
		tg, _ := domain.NewTag(lac, a, "Lac")
		if err := g.Tags.Save(ctx, tg); err != nil {
			t.Fatal(err)
		}
		return g, repo
	}
	setup := func(t *testing.T) app.TagSuggestionRepository {
		t.Helper()
		_, repo := setupAll(t)
		return repo
	}
	n := 0
	sug := func(label string, conf float64, status domain.SuggestionStatus) domain.TagSuggestion {
		n++
		s := domain.TagSuggestion{ID: domain.TagSuggestionID(fmt.Sprintf("40000000-0000-4000-8000-%012d", n)),
			PortfolioID: a, PhotoID: photo, Label: label, Confidence: conf, Provider: "scaleway", Model: "m1",
			Status: status, CreatedAt: at}
		if status != domain.SuggestionPending {
			d := at.Add(time.Minute)
			s.DecidedAt = &d
		}
		return s
	}

	t.Run("saves, links to the vocabulary and lists by confidence", func(t *testing.T) {
		repo := setup(t)
		withTag := sug("Lac", 0.9, domain.SuggestionPending)
		withTag.ExistingTagID = lac
		saved, err := repo.Record(ctx, a, []domain.TagSuggestion{sug("Brume", 0.6, domain.SuggestionPending), withTag})
		if err != nil || len(saved) != 2 {
			t.Fatalf("%+v, %v", saved, err)
		}
		list, err := repo.ListByPhoto(ctx, a, photo)
		if err != nil || len(list) != 2 || list[0].Label != "Lac" || list[0].ExistingTagID != lac || list[0].Confidence != 0.9 ||
			list[1].Label != "Brume" || list[1].Status != domain.SuggestionPending || !list[1].CreatedAt.Equal(at) || list[1].Provider != "scaleway" {
			t.Errorf("list: %+v, %v", list, err)
		}
		if other, _ := repo.ListByPhoto(ctx, b, photo); len(other) != 0 {
			t.Errorf("visible from another portfolio: %+v", other)
		}
	})

	t.Run("a reviewed suggestion never becomes pending again (F-37)", func(t *testing.T) {
		repo := setup(t)
		if _, err := repo.Record(ctx, a, []domain.TagSuggestion{sug("Brume", 0.6, domain.SuggestionPending), sug("Nuit", 0.4, domain.SuggestionRejected)}); err != nil {
			t.Fatal(err)
		}
		// New run: pending, Brume is updated; rejected, Nuit stays rejected.
		saved, err := repo.Record(ctx, a, []domain.TagSuggestion{sug("Brume", 0.8, domain.SuggestionPending), sug("Nuit", 0.95, domain.SuggestionPending)})
		if err != nil || len(saved) != 1 || saved[0].Label != "Brume" || saved[0].Confidence != 0.8 {
			t.Errorf("second run: %+v, %v", saved, err)
		}
		list, _ := repo.ListByPhoto(ctx, a, photo)
		if len(list) != 2 || list[0].Label != "Brume" || list[1].Status != domain.SuggestionRejected || list[1].DecidedAt == nil {
			t.Errorf("after the second run: %+v", list)
		}
	})

	t.Run("refuses a photo of another portfolio or an unknown one", func(t *testing.T) {
		repo := setup(t)
		other := sug("Lac", 0.5, domain.SuggestionPending)
		other.PortfolioID = b
		if _, err := repo.Record(ctx, b, []domain.TagSuggestion{other}); !errors.Is(err, app.ErrPhotoNotFound) {
			t.Errorf("photo of another portfolio: %v", err)
		}
		unknown := sug("Lac", 0.5, domain.SuggestionPending)
		unknown.PhotoID = "20000000-0000-4000-8000-000000000099"
		if _, err := repo.Record(ctx, a, []domain.TagSuggestion{unknown}); !errors.Is(err, app.ErrPhotoNotFound) {
			t.Errorf("unknown photo: %v", err)
		}
	})

	t.Run("queue, review and statistics (F-36, F-37)", func(t *testing.T) {
		repo := setup(t)
		saved, err := repo.Record(ctx, a, []domain.TagSuggestion{sug("Brume", 0.6, domain.SuggestionPending),
			sug("Nuit", 0.9, domain.SuggestionPending), sug("Ciel", 0.3, domain.SuggestionRejected)})
		if err != nil || len(saved) != 3 {
			t.Fatal(saved, err)
		}
		pending, err := repo.ListPending(ctx, a)
		if err != nil || len(pending) != 2 || pending[0].Label != "Nuit" || pending[1].Label != "Brume" {
			t.Fatalf("pending: %+v, %v", pending, err)
		}
		if other, _ := repo.ListPending(ctx, b); len(other) != 0 {
			t.Errorf("queue visible from another portfolio: %+v", other)
		}
		got, err := repo.FindByID(ctx, a, pending[0].ID)
		if err != nil || got.Label != "Nuit" {
			t.Errorf("FindByID: %+v, %v", got, err)
		}
		if _, err := repo.FindByID(ctx, b, pending[0].ID); !errors.Is(err, app.ErrSuggestionNotFound) {
			t.Errorf("FindByID from another portfolio: %v", err)
		}
		if _, err := repo.FindByID(ctx, a, "not-a-uuid"); !errors.Is(err, app.ErrSuggestionNotFound) {
			t.Errorf("FindByID invalid identifier: %v", err)
		}
		decided := at.Add(time.Hour)
		if err := repo.Decide(ctx, b, pending[0].ID, domain.SuggestionAccepted, "", decided); !errors.Is(err, app.ErrSuggestionNotFound) {
			t.Errorf("Decide from another portfolio: %v", err)
		}
		if err := repo.Decide(ctx, a, pending[0].ID, domain.SuggestionAccepted, lac, decided); err != nil {
			t.Fatal(err)
		}
		if err := repo.Decide(ctx, a, pending[0].ID, domain.SuggestionRejected, "", decided); !errors.Is(err, app.ErrSuggestionNotFound) {
			t.Errorf("second decision: %v", err)
		}
		if err := repo.Decide(ctx, a, pending[1].ID, domain.SuggestionPending, "", decided); err == nil {
			t.Error("back to pending accepted")
		}
		if err := repo.Decide(ctx, a, pending[1].ID, domain.SuggestionRejected, "", decided); err != nil {
			t.Fatal(err)
		}
		got, _ = repo.FindByID(ctx, a, pending[0].ID)
		if got.Status != domain.SuggestionAccepted || got.ExistingTagID != lac || got.DecidedAt == nil || !got.DecidedAt.Equal(decided) {
			t.Errorf("after acceptance: %+v", got)
		}
		if left, _ := repo.ListPending(ctx, a); len(left) != 0 {
			t.Errorf("queue not empty: %+v", left)
		}
		// A rejected suggestion is no longer offered.
		if again, _ := repo.Record(ctx, a, []domain.TagSuggestion{sug("Brume", 0.99, domain.SuggestionPending)}); len(again) != 0 {
			t.Errorf("rejected one offered again: %+v", again)
		}
		other := sug("Lac", 0.5, domain.SuggestionPending)
		other.Provider, other.Model = "ollama", "llava"
		if _, err := repo.Record(ctx, a, []domain.TagSuggestion{other}); err != nil {
			t.Fatal(err)
		}
		stats, err := repo.Stats(ctx, a)
		want := []app.SuggestionStats{{Provider: "ollama", Model: "llava", Pending: 1}, {Provider: "scaleway", Model: "m1", Accepted: 1, Rejected: 2}}
		if err != nil || fmt.Sprint(stats) != fmt.Sprint(want) {
			t.Errorf("statistics: %+v, %v", stats, err)
		}
		if s, _ := repo.Stats(ctx, b); len(s) != 0 {
			t.Errorf("statistics of another portfolio: %+v", s)
		}
	})

	t.Run("merging tags: suggestions follow", func(t *testing.T) {
		g, repo := setupAll(t)
		const brume = domain.TagID("30000000-0000-4000-8000-000000000002")
		tg, _ := domain.NewTag(brume, a, "Brume")
		if err := g.Tags.Save(ctx, tg); err != nil {
			t.Fatal(err)
		}
		s := sug("Brume", 0.6, domain.SuggestionPending)
		s.ExistingTagID = brume
		if _, err := repo.Record(ctx, a, []domain.TagSuggestion{s}); err != nil {
			t.Fatal(err)
		}
		if err := repo.RetargetTag(ctx, b, brume, lac); err != nil {
			t.Fatal(err)
		}
		if got, _ := repo.FindByID(ctx, a, s.ID); got.ExistingTagID != brume {
			t.Errorf("another portfolio moved the suggestion: %+v", got)
		}
		if err := repo.RetargetTag(ctx, a, brume, lac); err != nil {
			t.Fatal(err)
		}
		if got, _ := repo.FindByID(ctx, a, s.ID); got.ExistingTagID != lac || got.Label != "Brume" {
			t.Errorf("after merging: %+v", got)
		}
	})
}
