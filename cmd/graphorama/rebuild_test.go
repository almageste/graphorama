package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Only the photos that changed are sent again, and the admin keeps its word (F-90, F-31).
func TestPushChanged(t *testing.T) {
	p := photographer{t, startGallery(t), t.TempDir()}
	disk := t.TempDir()
	lake := save(t, filepath.Join(disk, "lake.jpg"), plainJPEG(t, 900, 600, 10))
	spec := save(t, filepath.Join(disk, "lake.yaml"), []byte("title: Lake\n"))
	save(t, filepath.Join(disk, "sea.jpg"), plainJPEG(t, 900, 600, 40))
	p.run("", "master", "add", "Disk", disk)
	p.run("", "push", disk)
	wantAll(t, p.run("", "push", "--changed"), "Nothing to send")

	later := time.Now().Add(time.Minute)
	save(t, lake, plainJPEG(t, 900, 600, 90))
	save(t, spec, []byte("title: Mountain lake\n"))
	if err := os.Chtimes(lake, later, later); err != nil {
		t.Fatal(err)
	}
	wantAll(t, p.run("", "push", "--changed", "-n"), "would update “Lake”", "nothing was changed")
	without(t, p.run("", "list"), "Mountain")
	// No question: the photo is known, even without an identifier.
	out := p.run("", "push", "--changed")
	wantAll(t, out, "✓ Mountain lake (updated, new image)")
	without(t, out, "sea.jpg", "Answer")
	wantAll(t, p.run("", "list"), "Mountain lake", "2 photo(s)")
	wantAll(t, p.run("", "push", "--changed"), "Nothing to send")
	// The former version of the photo is not a missing photo.
	wantAll(t, p.run("", "push", "--missing"), "Every photo of the record is online (2)")

	// Images lost on the server.
	entries, err := os.ReadDir(p.server.webDir)
	if err != nil {
		t.Fatal(err)
	}
	for _, en := range entries {
		if err := os.RemoveAll(filepath.Join(p.server.webDir, en.Name())); err != nil {
			t.Fatal(err)
		}
	}
	out = p.run("", "push", "--changed")
	wantAll(t, out, "✓ Mountain lake (updated)", "✓ sea (updated)")
	for _, args := range [][]string{{"push", "--changed", lake}, {"push", "--changed", "--missing"}, {"push", "--yes", lake}} {
		if _, err := p.try("", args...); err == nil {
			t.Errorf("%q accepted", args)
		}
	}
}

// A dry run changes nothing: neither the gallery, nor the record, nor the disks.
func TestPushDryRun(t *testing.T) {
	p := photographer{t, startGallery(t), t.TempDir()}
	disk := t.TempDir()
	save(t, filepath.Join(disk, "lake.RW2"), []byte("raw"))
	lake := save(t, filepath.Join(disk, "lake.jpg"), plainJPEG(t, 900, 600, 10))
	p.run("", "master", "add", "Disk", disk)
	wantAll(t, p.run("", "push", "-n", lake), "would publish a new photo", "nothing was changed")
	wantAll(t, p.run("", "list"), "0 photo(s)")
	if files, _ := filepath.Glob(filepath.Join(disk, markerDir, recordPrefix+"*")); len(files) != 0 {
		t.Errorf("record written: %v", files)
	}
	p.run("", "push", lake)
	wantAll(t, p.run("", "push", "--dry-run", lake), "nothing to send: “lake” is online as is")
	save(t, lake, plainJPEG(t, 900, 600, 90))
	wantAll(t, p.run("", "push", "-n", lake), "would ask what to do", "same original")
	wantAll(t, p.run("", "push", "-n", "--replace", lake), "would update “lake”")
}

// The server is lost: the disks give the gallery back, with its texts (F-90).
func TestPushMissing(t *testing.T) {
	first := photographer{t, startGallery(t), t.TempDir()}
	root := t.TempDir()
	disk, other := filepath.Join(root, "disk"), filepath.Join(root, "other")
	save(t, filepath.Join(disk, "P1.RW2"), []byte("raw 1"))
	save(t, filepath.Join(disk, "out", "P1.jpg"), plainJPEG(t, 900, 600, 10))
	save(t, filepath.Join(disk, "out", "P1.yaml"), []byte("id: lake\ntitle: Lake\ncaption: At **dawn**\ntags: [water]\nseries: [Alps]\nproducts: Tirage A4\nfeatured: true\n"))
	save(t, filepath.Join(disk, "out", "P2.jpg"), plainJPEG(t, 900, 600, 40)) // JPEG only
	save(t, filepath.Join(disk, "P3.RW2"), []byte("raw 3"))
	third := save(t, filepath.Join(disk, "out", "P3.jpg"), plainJPEG(t, 900, 600, 70))
	save(t, filepath.Join(other, "P4.jpg"), plainJPEG(t, 900, 600, 100))
	first.run("", "master", "add", "Disk", disk)
	first.run("", "master", "add", "Other", other)
	first.run("", "push", filepath.Join(disk, "out"))
	first.run("", "push", other)
	first.run("", "hide", "p2")
	first.run("", "sync")
	wantAll(t, first.run("", "push", "--missing"), "Every photo of the record is online (4)")

	// A new, empty server, at another address; one disk is unplugged, one export was deleted.
	second := photographer{t, startGallery(t), first.config}
	move(t, other, filepath.Join(root, "unplugged"))
	if err := os.Remove(third); err != nil {
		t.Fatal(err)
	}
	if _, err := second.try("", "push", "--missing"); err == nil || !strings.Contains(err.Error(), "--from "+first.server.url) {
		t.Errorf("other address: %v", err)
	}
	missing := []string{"push", "--missing", "--from", first.server.url}
	out := second.run("", append(missing, "-n")...)
	wantAll(t, out, "ready to be published again (2)", "not plugged in (1)", "“P4” (p4): Other", "to export again from "+filepath.Join(disk, "P3.RW2"), "nothing was changed")
	wantAll(t, second.run("", "list"), "0 photo(s)")
	wantAll(t, second.run("", "master", "list"), "No master folder")
	if _, err := second.try("", missing...); err == nil || !strings.Contains(err.Error(), "--yes") {
		t.Errorf("without a terminal: %v", err)
	}
	wantAll(t, second.run("n\n", missing...), "Cancelled")
	wantAll(t, second.run("", "list"), "0 photo(s)")

	out = second.run("y\n", missing...)
	wantAll(t, out, "Master folder “Disk” declared", "✓ Lake (created)", "✓ P2 (created, hidden)", "2 photo(s) left")
	out = second.run("", "list")
	wantAll(t, out, "2 photo(s)", "lake", "water", "Alps", "for sale", "hidden")
	wantAll(t, second.run("", "where", "lake"), "Disk: P1.RW2", "Disk: out/P1.jpg")
	photos, err := second.server.gallery.Photos.FindPublishedBySlug(t.Context(), "p1", "lake")
	if err != nil || photos.CaptionMD != "At **dawn**" || !photos.Featured || photos.SourceHash != "id:lake" {
		t.Errorf("texts: %+v, %v", photos, err)
	}
	wantAll(t, second.run("", "push", filepath.Join(disk, "out", "P1.jpg")), "nothing to send")

	// The other disk is back.
	move(t, filepath.Join(root, "unplugged"), other)
	wantAll(t, second.run("y\n", missing...), "✓ P4 (created)")

	// Deleted on purpose: forgotten, even if another disk still remembers it.
	second.run("", "delete", "--yes", "p4")
	wantAll(t, second.run("", "push", "--missing", "-n"), "“P4”")
	move(t, disk, filepath.Join(root, "unplugged"))
	wantAll(t, second.run("f\n", "push", "--missing"), "1 photo(s) forgotten")
	move(t, filepath.Join(root, "unplugged"), disk)
	wantAll(t, second.run("", "push", "--missing"), "Every photo of the record is online")
}

// Without the catalog of the former server, the photos come back without being for sale.
func TestPushMissingWithoutTheCatalog(t *testing.T) {
	p := photographer{t, startGallery(t), t.TempDir()}
	disk := t.TempDir()
	save(t, filepath.Join(disk, "lake.jpg"), plainJPEG(t, 900, 600, 10))
	save(t, filepath.Join(disk, "lake.yaml"), []byte("title: Lake\nproducts: Tirage A4\n"))
	p.run("", "master", "add", "Disk", disk)
	p.run("", "push", disk)
	p.run("", "delete", "--yes", "lake")
	products, err := p.server.gallery.Products.List(t.Context(), "p1")
	if err != nil {
		t.Fatal(err)
	}
	products[0].Label = "Other"
	if err := p.server.gallery.Products.Save(t.Context(), products[0]); err != nil {
		t.Fatal(err)
	}
	wantAll(t, p.run("", "push", "--missing", "--yes"), "published without being for sale", "✓ Lake (created)")
}

// A disk that was not plugged in keeps an old record: a photo replaced since does not come back twice.
func TestPushMissingIgnoresFormerVersions(t *testing.T) {
	first := photographer{t, startGallery(t), t.TempDir()}
	root := t.TempDir()
	disk, other := filepath.Join(root, "disk"), filepath.Join(root, "other")
	lake := save(t, filepath.Join(disk, "lake.jpg"), plainJPEG(t, 900, 600, 10))
	save(t, filepath.Join(other, "sea.jpg"), plainJPEG(t, 900, 600, 40))
	first.run("", "master", "add", "Disk", disk)
	first.run("", "master", "add", "Other", other)
	first.run("", "push", disk, other)
	move(t, other, filepath.Join(root, "unplugged"))

	second := photographer{t, startGallery(t), first.config}
	missing := []string{"push", "--missing", "--yes", "--from", first.server.url}
	wantAll(t, second.run("", missing...), "✓ lake (created)", "1 photo(s) left")
	save(t, lake, plainJPEG(t, 900, 600, 90))
	second.run("", "push", "--replace", lake)
	move(t, filepath.Join(root, "unplugged"), other)
	out := second.run("", missing...)
	wantAll(t, out, "✓ sea (created)")
	without(t, out, "lake")
	wantAll(t, second.run("", "list"), "2 photo(s)")
}
