package app_test

import (
	"context"
	"errors"
	"testing"

	"github.com/almageste/graphorama/internal/app"
	"github.com/almageste/graphorama/internal/app/memory"
	"github.com/almageste/graphorama/internal/domain"
)

// F-31: the CLI and the admin write the same photo; neither replaces what the other changed without
// saying so. The same rule produces the same list of changes on both sides.
func TestOverwriteNeedsConfirmation(t *testing.T) {
	ctx := context.Background()
	uc, _, web := newPublisher()
	putWebFiles(t, web, "p1/u1", 3000, 2000)
	push := func(title string, tags []string, overwrite bool) (app.PublishResult, error) {
		return uc.Execute(ctx, "p1", app.PhotoInput{SourceHash: "lac", Title: title, CaptionMD: "Au matin.",
			Tags: tags, Width: 3000, Height: 2000, WebKeyPrefix: "p1/u1", Overwrite: overwrite})
	}
	res, err := push("Lac", []string{"Eau"}, false)
	if err != nil {
		t.Fatal(err)
	}
	// Two pushes in a row: the second replaces the first without asking.
	if res, err = push("Lac gelé", []string{"Eau", "Hiver"}, false); err != nil {
		t.Fatalf("push after push: %v", err)
	}
	update := app.UpdatePhoto{Gallery: uc.Gallery, IDs: uc.IDs, Clock: uc.Clock}
	id := res.Photo.ID
	rev := res.Photo.Revision

	// The admin corrects the title and the tags.
	title, tags := "Lac de Gaube", []string{"Eau", "Montagne"}
	if _, err := update.Execute(ctx, "p1", id, app.PhotoPatch{Title: &title, Tags: &tags, IfRevision: &rev}); err != nil {
		t.Fatalf("change in the admin: %v", err)
	}

	// A push that changes nothing of what the admin changed goes through.
	if _, err := uc.Conflicts(ctx, "p1", app.PhotoInput{SourceHash: "lac", Title: "Lac de Gaube", CaptionMD: "Au matin.",
		Tags: []string{"montagne", "eau"}}); err != nil {
		t.Fatal(err)
	}
	// The CLI sends the old description file again: refused, with the replaced fields.
	want := []app.FieldChange{
		{Field: app.FieldTitle, Current: "Lac de Gaube", New: "Lac gelé"},
		{Field: app.FieldTags, Current: "Eau, Montagne", New: "Eau, Hiver"},
	}
	changes, err := uc.Conflicts(ctx, "p1", app.PhotoInput{SourceHash: "lac", Title: "Lac gelé", CaptionMD: "Au matin.", Tags: []string{"Eau", "Hiver"}})
	if err != nil || !equalChanges(changes, want) {
		t.Fatalf("Conflicts = %v, %v; want %v", changes, err, want)
	}
	_, err = push("Lac gelé", []string{"Eau", "Hiver"}, false)
	var oe *app.OverwriteError
	if !errors.As(err, &oe) || !errors.Is(err, app.ErrWouldOverwrite) || !equalChanges(oe.Changes, want) {
		t.Fatalf("push without confirmation: %v", err)
	}
	// Confirmed: the push goes through and becomes the new reference.
	if res, err = push("Lac gelé", []string{"Eau", "Hiver"}, true); err != nil {
		t.Fatalf("confirmed push: %v", err)
	}
	if res.Photo.Title != "Lac gelé" || res.Photo.PushRevision != res.Photo.Revision {
		t.Errorf("after confirmation: %+v", res.Photo)
	}

	// Admin side: a page opened before that push does not overwrite it without saying so.
	stale := rev + 1
	title = "Lac de Gaube"
	_, err = update.Execute(ctx, "p1", id, app.PhotoPatch{Title: &title, Tags: &tags, IfRevision: &stale})
	wantAdmin := []app.FieldChange{
		{Field: app.FieldTitle, Current: "Lac gelé", New: "Lac de Gaube"},
		{Field: app.FieldTags, Current: "Eau, Hiver", New: "Eau, Montagne"},
	}
	if !errors.As(err, &oe) || !equalChanges(oe.Changes, wantAdmin) || oe.Revision != res.Photo.Revision {
		t.Fatalf("admin on a stale page: %v", err)
	}
	// Sending back the announced revision counts as confirmation.
	ap, err := update.Execute(ctx, "p1", id, app.PhotoPatch{Title: &title, Tags: &tags, IfRevision: &oe.Revision})
	if err != nil || ap.Photo.Title != "Lac de Gaube" {
		t.Fatalf("confirmed admin: %v", err)
	}
	// An identical field triggers nothing: only the stale page that changes a value is stopped.
	same := "Lac de Gaube"
	if _, err := update.Execute(ctx, "p1", id, app.PhotoPatch{Title: &same, IfRevision: &stale}); err != nil {
		t.Errorf("stale page without an actual change: %v", err)
	}
	// Without IfRevision (API, hiding a photo from the CLI): no check.
	hidden := domain.PhotoHidden
	if _, err := update.Execute(ctx, "p1", id, app.PhotoPatch{Status: &hidden}); err != nil {
		t.Errorf("hide: %v", err)
	}
}

func equalChanges(a, b []app.FieldChange) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// Products ticked in the admin count too: a push that would remove them says so (F-31, F-33).
func TestOverwriteProducts(t *testing.T) {
	ctx := context.Background()
	uc, g, web := newPublisher()
	print := &memory.PrivateFileStore{}
	uc.PrintFiles = print
	_ = print.Put(ctx, "p1/print", []byte("print"), app.PutOptions{})
	putWebFiles(t, web, "p1/u1", 3000, 2000)
	for _, pr := range []domain.Product{
		{ID: "a4", PortfolioID: "p1", Kind: domain.ProductPrint, Label: "Tirage A4", PriceCents: 4000, Currency: "EUR", Active: true},
		{ID: "a3", PortfolioID: "p1", Kind: domain.ProductPrint, Label: "Tirage A3", PriceCents: 6000, Currency: "EUR", Active: true},
	} {
		if err := g.Products.Save(ctx, pr); err != nil {
			t.Fatal(err)
		}
	}
	in := app.PhotoInput{SourceHash: "lac", Title: "Lac", Width: 3000, Height: 2000, WebKeyPrefix: "p1/u1", PrintKey: "p1/print",
		Products: []string{"Tirage A4"}}
	res, err := uc.Execute(ctx, "p1", in)
	if err != nil {
		t.Fatal(err)
	}
	update := app.UpdatePhoto{Gallery: uc.Gallery, IDs: uc.IDs, Clock: uc.Clock, Products: g.Products}
	both, rev := []domain.ProductID{"a4", "a3"}, res.Photo.Revision
	if _, err := update.Execute(ctx, "p1", res.Photo.ID, app.PhotoPatch{Products: &both, IfRevision: &rev}); err != nil {
		t.Fatal(err)
	}
	changes, err := uc.Conflicts(ctx, "p1", in)
	want := app.FieldChange{Field: app.FieldProducts, Current: "Tirage A3, Tirage A4", New: "Tirage A4"}
	if err != nil || len(changes) != 1 || changes[0] != want {
		t.Errorf("Conflicts: %v, %v", changes, err)
	}
}
