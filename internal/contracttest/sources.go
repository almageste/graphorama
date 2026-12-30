package contracttest

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/almageste/graphorama/internal/app"
	"github.com/almageste/graphorama/internal/domain"
)

// Sources checks the contract of app.SourceRepository (F-86, F-87). newRepos returns empty
// repositories that share their data.
func Sources(t *testing.T, newRepos func(t *testing.T) (GalleryRepos, app.SourceRepository)) {
	ctx := context.Background()
	at := time.Date(2026, 12, 30, 9, 0, 0, 0, time.UTC)
	const (
		a = domain.PortfolioID("10000000-0000-4000-8000-0000000000b1")
		b = domain.PortfolioID("10000000-0000-4000-8000-0000000000b2")
	)
	g, repo := newRepos(t)
	for i, pid := range []domain.PortfolioID{a, b} {
		p, _ := domain.NewPortfolio(pid, []string{"src-a", "src-b"}[i], "P", nil, at)
		if err := g.Portfolios.Create(ctx, p); err != nil {
			t.Fatal(err)
		}
	}
	photo := domain.Photo{ID: "20000000-0000-4000-8000-0000000000b1", PortfolioID: a, SourceHash: "h", Slug: "lac", Title: "Lac", Width: 10, Height: 10,
		WebKeyPrefix: string(a) + "/1", Status: domain.PhotoPublished, CreatedAt: at, UpdatedAt: at}
	if err := g.Photos.Save(ctx, photo); err != nil {
		t.Fatal(err)
	}
	disk := domain.MasterFolder{ID: "a0000000-0000-4000-8000-000000000001", PortfolioID: a, Name: "disk", CreatedAt: at}
	nas := domain.MasterFolder{ID: "a0000000-0000-4000-8000-000000000002", PortfolioID: a, Name: "NAS", CreatedAt: at}
	// The same folder can serve two portfolios, under another name.
	shared := domain.MasterFolder{ID: disk.ID, PortfolioID: b, Name: "Shared", CreatedAt: at}
	for _, m := range []domain.MasterFolder{nas, disk, shared} {
		if err := repo.SaveMaster(ctx, m); err != nil {
			t.Fatal(err)
		}
	}
	masters := func(step string, pid domain.PortfolioID, want ...app.MasterUsage) {
		t.Helper()
		if got, err := repo.ListMasters(ctx, pid); err != nil || !reflect.DeepEqual(got, want) {
			t.Errorf("%s: %+v, %v, want %+v", step, got, err, want)
		}
	}
	masters("by name", a, app.MasterUsage{Master: disk}, app.MasterUsage{Master: nas})
	same := nas
	same.Name = "DISK"
	if err := repo.SaveMaster(ctx, same); !errors.Is(err, app.ErrDuplicateMaster) {
		t.Errorf("name already used: %v", err)
	}
	disk.Name = "Disk 1"
	if err := repo.SaveMaster(ctx, disk); err != nil {
		t.Fatal(err)
	}
	masters("other portfolio not renamed", b, app.MasterUsage{Master: shared})

	if _, err := repo.FindSource(ctx, a, photo.ID); !errors.Is(err, app.ErrNoSource) {
		t.Errorf("without a record: %v", err)
	}
	src := domain.PhotoSource{PhotoID: photo.ID, PortfolioID: a, ExportDigest: "sha256:aa", OriginalDigest: "sha256:bb", SpecDigest: "sha256:cc", PushedAt: at,
		Locations: []domain.SourceLocation{
			{Kind: domain.SourceExport, Path: "/home/lou/lac.jpg", CheckedAt: at},
			{Kind: domain.SourceOriginal, Master: nas.ID, Path: "2026/lac.rw2", CheckedAt: at.Add(time.Hour)},
			{Kind: domain.SourceOriginal, Master: disk.ID, Path: strings.Repeat("long/", 700) + "lac.rw2", CheckedAt: at}}}
	for range 2 { // a new record replaces the former one
		if err := repo.SaveSource(ctx, src); err != nil {
			t.Fatal(err)
		}
	}
	if got, err := repo.FindSource(ctx, a, photo.ID); err != nil || !reflect.DeepEqual(got, src) {
		t.Errorf("read back: %+v, %v", got, err)
	}
	if got, err := repo.ListSources(ctx, a); err != nil || !reflect.DeepEqual(got, []domain.PhotoSource{src}) {
		t.Errorf("all the records: %+v, %v", got, err)
	}
	if got, err := repo.ListSources(ctx, b); err != nil || len(got) != 0 {
		t.Errorf("records of another portfolio: %+v, %v", got, err)
	}
	masters("with a photo", a, app.MasterUsage{Master: disk, Photos: 1}, app.MasterUsage{Master: nas, Photos: 1})

	// F-51: nothing crosses from one portfolio to the other.
	if _, err := repo.FindSource(ctx, b, photo.ID); !errors.Is(err, app.ErrNoSource) {
		t.Errorf("record read from another portfolio: %v", err)
	}
	foreign := src
	foreign.PortfolioID = b
	if err := repo.SaveSource(ctx, foreign); !errors.Is(err, app.ErrPhotoNotFound) {
		t.Errorf("record of the photo of another portfolio: %v", err)
	}
	unknown := src
	unknown.Locations = []domain.SourceLocation{{Kind: domain.SourceExport, Master: "a0000000-0000-4000-8000-000000000009", Path: "x", CheckedAt: at}}
	if err := repo.SaveSource(ctx, unknown); !errors.Is(err, app.ErrMasterNotFound) {
		t.Errorf("unknown master folder: %v", err)
	}
	if got, err := repo.FindSource(ctx, a, photo.ID); err != nil || len(got.Locations) != 3 {
		t.Errorf("a refused record changed the former one: %+v, %v", got, err)
	}
	if err := repo.DeleteMaster(ctx, b, nas.ID); !errors.Is(err, app.ErrMasterNotFound) {
		t.Errorf("master folder removed from another portfolio: %v", err)
	}

	if err := repo.DeleteMaster(ctx, a, disk.ID); err != nil {
		t.Fatal(err)
	}
	if got, err := repo.FindSource(ctx, a, photo.ID); err != nil || len(got.Locations) != 2 {
		t.Errorf("locations of a removed master folder: %+v, %v", got, err)
	}
	masters("the other portfolio keeps the folder", b, app.MasterUsage{Master: shared})
	if err := g.Photos.Delete(ctx, a, photo.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.FindSource(ctx, a, photo.ID); !errors.Is(err, app.ErrNoSource) {
		t.Errorf("record of a deleted photo: %v", err)
	}
}
