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

func TestArtistsDefault(t *testing.T) {
	ctx := context.Background()
	g := memory.NewGallery()
	uc := app.Artists{Artists: g.Artists, IDs: &memory.IDGenerator{}}
	first, err := uc.Create(ctx, "p1", app.ArtistInput{Name: "Alex"})
	if err != nil || !first.Default {
		t.Fatalf("the first artist is the default: %+v, %v", first, err)
	}
	second, err := uc.Create(ctx, "p1", app.ArtistInput{Name: "Lou"})
	if err != nil || second.Default {
		t.Fatalf("second artist: %+v, %v", second, err)
	}
	// Unticking the box does not leave the portfolio without a default artist.
	if a, err := uc.Update(ctx, "p1", first.ID, app.ArtistInput{Name: "Alex L."}); err != nil || !a.Default {
		t.Errorf("update of the default artist: %+v, %v", a, err)
	}
	if err := uc.Delete(ctx, "p1", first.ID); !errors.Is(err, app.ErrDefaultArtist) {
		t.Errorf("deletion of the default artist: %v", err)
	}
	if _, err := uc.Update(ctx, "p1", second.ID, app.ArtistInput{Name: "Lou", Default: true}); err != nil {
		t.Fatal(err)
	}
	if err := uc.Delete(ctx, "p1", first.ID); err != nil {
		t.Errorf("deletion of the former default artist: %v", err)
	}
	if err := uc.Delete(ctx, "p1", second.ID); err != nil {
		t.Errorf("deletion of the last artist: %v", err)
	}
	if _, err := uc.Update(ctx, "p2", second.ID, app.ArtistInput{Name: "X"}); !errors.Is(err, app.ErrArtistNotFound) {
		t.Errorf("artist of another portfolio (F-51): %v", err)
	}
}

func TestUpdatePhotoArtist(t *testing.T) {
	ctx := context.Background()
	g := memory.NewGallery()
	gal := app.Gallery{Photos: g.Photos, Series: g.Series, Tags: g.Tags, Artists: g.Artists}
	artists := app.Artists{Artists: g.Artists, IDs: &memory.IDGenerator{}}
	alex, _ := artists.Create(ctx, "p1", app.ArtistInput{Name: "Alex"})
	lou, _ := artists.Create(ctx, "p1", app.ArtistInput{Name: "Lou"})
	if err := g.Photos.Save(ctx, domain.Photo{ID: "ph", PortfolioID: "p1", SourceHash: "h", Slug: "lac", Title: "Lac", Width: 10, Height: 10,
		WebKeyPrefix: "p1/a", Status: domain.PhotoPublished}); err != nil {
		t.Fatal(err)
	}
	author := func() string {
		page, err := app.ShowPhoto{Gallery: gal}.Execute(ctx, "p1", "lac", "")
		if err != nil || page.Author == nil {
			t.Fatalf("author: %+v, %v", page.Author, err)
		}
		return page.Author.Name
	}
	if author() != alex.Name {
		t.Error("a photo that names nobody belongs to the default artist")
	}
	uc := app.UpdatePhoto{Gallery: gal, IDs: &memory.IDGenerator{}, Clock: memory.NewClock(time.Date(2026, 12, 28, 9, 0, 0, 0, time.UTC))}
	if _, err := uc.Execute(ctx, "p1", "ph", app.PhotoPatch{Artist: &lou.ID}); err != nil || author() != lou.Name {
		t.Errorf("author chosen: %v", err)
	}
	unknown := domain.ArtistID("nobody")
	if _, err := uc.Execute(ctx, "p1", "ph", app.PhotoPatch{Artist: &unknown}); !errors.Is(err, app.ErrArtistNotFound) {
		t.Errorf("unknown artist: %v", err)
	}
	// Changed elsewhere: the author is part of the values to confirm (F-31).
	stale, nobody := 0, domain.ArtistID("")
	var overwrite *app.OverwriteError
	_, err := uc.Execute(ctx, "p1", "ph", app.PhotoPatch{Artist: &nobody, IfRevision: &stale})
	if !errors.As(err, &overwrite) || len(overwrite.Changes) != 1 || overwrite.Changes[0] != (app.FieldChange{Field: app.FieldArtist, Current: "Lou", New: "Alex"}) {
		t.Errorf("overwrite: %v", err)
	}
	if err := artists.Delete(ctx, "p1", lou.ID); !errors.Is(err, app.ErrArtistHasPhotos) {
		t.Errorf("deletion of an artist with photos: %v", err)
	}
}
