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
	setup := func(t *testing.T) app.TagSuggestionRepository {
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
}
