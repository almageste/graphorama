package contracttest

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/almageste/graphorama/internal/app"
	"github.com/almageste/graphorama/internal/domain"
)

// Artists checks the contract of app.ArtistRepository (F-76). newRepos returns empty repositories
// that share their data.
func Artists(t *testing.T, newRepos func(t *testing.T) (GalleryRepos, app.ArtistRepository)) {
	ctx := context.Background()
	at := time.Date(2026, 12, 28, 9, 0, 0, 0, time.UTC)
	const (
		a = domain.PortfolioID("10000000-0000-4000-8000-0000000000a1")
		b = domain.PortfolioID("10000000-0000-4000-8000-0000000000a2")
	)
	g, repo := newRepos(t)
	for i, pid := range []domain.PortfolioID{a, b} {
		p, _ := domain.NewPortfolio(pid, []string{"art-a", "art-b"}[i], "P", nil, at)
		if err := g.Portfolios.Create(ctx, p); err != nil {
			t.Fatal(err)
		}
	}
	zoe := domain.Artist{ID: "90000000-0000-4000-8000-000000000001", PortfolioID: a, Name: "Zoe", Default: true,
		Address: domain.Address{Name: "Zoe", Line1: "1 rue", PostalCode: "35000", City: "Rennes", Country: "FR"}}
	lou := domain.Artist{ID: "90000000-0000-4000-8000-000000000002", PortfolioID: a, Name: "Lou"}
	other := domain.Artist{ID: "90000000-0000-4000-8000-000000000003", PortfolioID: b, Name: "Other", Default: true}
	for _, x := range []domain.Artist{lou, zoe, other} {
		if err := repo.Save(ctx, x); err != nil {
			t.Fatal(err)
		}
	}
	want := func(step string, list ...app.ArtistUsage) {
		t.Helper()
		got, err := repo.List(ctx, a)
		ok := err == nil && len(got) == len(list)
		for i := 0; ok && i < len(got); i++ {
			ok = got[i] == list[i]
		}
		if !ok {
			t.Errorf("%s: %+v, %v, want %+v", step, got, err, list)
		}
	}
	want("default first", app.ArtistUsage{Artist: zoe}, app.ArtistUsage{Artist: lou})

	photo := domain.Photo{ID: "20000000-0000-4000-8000-0000000000a1", PortfolioID: a, SourceHash: "h", Slug: "lac", Title: "Lac", Width: 10, Height: 10,
		WebKeyPrefix: string(a) + "/1", Status: domain.PhotoPublished, CreatedAt: at, UpdatedAt: at, ArtistID: lou.ID}
	if err := g.Photos.Save(ctx, photo); err != nil {
		t.Fatal(err)
	}
	if p, err := g.Photos.FindBySlug(ctx, a, "lac"); err != nil || p.ArtistID != lou.ID {
		t.Errorf("author read back: %q, %v", p.ArtistID, err)
	}
	stolen := photo
	stolen.ArtistID = other.ID
	if err := g.Photos.Save(ctx, stolen); !errors.Is(err, app.ErrArtistNotFound) {
		t.Errorf("author of another portfolio (F-51): %v", err)
	}

	lou.Default, zoe.Default = true, false
	if err := repo.Save(ctx, lou); err != nil {
		t.Fatal(err)
	}
	want("new default", app.ArtistUsage{Artist: lou, Photos: 1}, app.ArtistUsage{Artist: zoe})
	if list, err := repo.List(ctx, b); err != nil || len(list) != 1 || list[0].Artist != other {
		t.Errorf("the other portfolio keeps its default: %+v, %v", list, err)
	}

	thief := lou
	thief.PortfolioID, thief.Default = b, false
	if err := repo.Save(ctx, thief); !errors.Is(err, app.ErrArtistNotFound) {
		t.Errorf("artist changed from another portfolio: %v", err)
	}
	for _, id := range []domain.ArtistID{lou.ID, "x"} {
		if err := repo.Delete(ctx, b, id); !errors.Is(err, app.ErrArtistNotFound) {
			t.Errorf("deletion of %s from another portfolio: %v", id, err)
		}
	}
	if err := repo.Delete(ctx, a, lou.ID); !errors.Is(err, app.ErrArtistHasPhotos) {
		t.Errorf("deletion of the author of a photo: %v", err)
	}
	photo.ArtistID = ""
	if err := g.Photos.Save(ctx, photo); err != nil {
		t.Fatal(err)
	}
	if err := repo.Delete(ctx, a, lou.ID); err != nil {
		t.Error(err)
	}
	want("after the deletion", app.ArtistUsage{Artist: zoe})
}
