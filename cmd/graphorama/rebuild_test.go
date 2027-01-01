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
	const date = "2026:05:01 10:00:00"
	lake := save(t, filepath.Join(disk, "lake.jpg"), shot(t, 900, 600, 10, date))
	spec := save(t, filepath.Join(disk, "lake.yaml"), []byte("title: Lake\n"))
	save(t, filepath.Join(disk, "sea.jpg"), plainJPEG(t, 900, 600, 40))
	p.run("", "master", "add", "Disk", disk)
	p.run("", "push", disk)
	wantAll(t, p.run("", "push", "--changed"), "Nothing to send")

	later := time.Now().Add(time.Minute)
	save(t, lake, shot(t, 900, 600, 90, date))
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
	wantAll(t, p.run("", "push", "--missing"), "is online (2)")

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
	twin := save(t, filepath.Join(disk, "twin.jpg"), plainJPEG(t, 900, 600, 10))
	one := save(t, filepath.Join(disk, "P1000001.jpg"), shot(t, 900, 600, 10, "2026:05:01 10:00:00"))
	again := save(t, filepath.Join(disk, "P1000001_01.jpg"), shot(t, 900, 600, 90, "2026:05:01 10:00:00"))
	next := save(t, filepath.Join(disk, "P1000002.jpg"), shot(t, 900, 600, 120, "2026:05:01 10:00:00"))
	if out := p.run("", "push", "-n", one, again, next); strings.Count(out, "would publish") != 2 || !strings.Contains(out, "would ask what to do: same shot as "+one) {
		t.Errorf("same shot in the batch:\n%s", out)
	}
	version := save(t, filepath.Join(disk, "lake_01.jpg"), plainJPEG(t, 900, 600, 70))
	wantAll(t, p.run("", "push", "-n", lake, twin, version), "nothing more to send: same file as "+lake, "would ask what to do: same original as "+lake)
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
	wantAll(t, first.run("", "push", "--missing"), "is online (4)")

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

	// The other disk is back; the former address is no longer needed.
	move(t, filepath.Join(root, "unplugged"), other)
	wantAll(t, second.run("y\n", "push", "--missing"), "✓ P4 (created)")

	// Deleted on purpose: forgotten, even if another disk still remembers it.
	second.run("", "delete", "--yes", "p4")
	wantAll(t, second.run("", "push", "--missing", "-n"), "“P4”")
	move(t, disk, filepath.Join(root, "unplugged"))
	wantAll(t, second.run("f\n", "push", "--missing"), "1 photo(s) forgotten")
	move(t, filepath.Join(root, "unplugged"), disk)
	wantAll(t, second.run("", "push", "--missing"), "is online (2)")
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
	wantAll(t, p.run("", "push", "--missing", "--yes"), "left out (1)\n  Tirage A4", "✓ Lake (created)")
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
	without(t, out, "✓ lake")
	wantAll(t, second.run("", "list"), "2 photo(s)")
}

// Another picture without a shooting date took the name of a scan: never published in its place.
func TestAnotherPictureTookTheName(t *testing.T) {
	p := photographer{t, startGallery(t), t.TempDir()}
	disk := t.TempDir()
	scan := save(t, filepath.Join(disk, "0001.jpg"), plainJPEG(t, 900, 600, 10))
	save(t, filepath.Join(disk, "0001.yaml"), []byte("title: Grandmother\n"))
	p.run("", "master", "add", "Disk", disk)
	p.run("", "push", scan)
	kept := save(t, filepath.Join(disk, "kept", "copy.jpg"), plainJPEG(t, 900, 600, 10))
	save(t, scan, plainJPEG(t, 900, 600, 200))
	later := time.Now().Add(time.Minute)
	if err := os.Chtimes(scan, later, later); err != nil {
		t.Fatal(err)
	}
	wantAll(t, p.run("", "push", "--changed", "-n"), "would ask what to do")
	if out, err := p.try("", "push", "--changed"); err == nil {
		t.Errorf("sent without asking:\n%s", out)
	}
	p.run("", "delete", "--yes", "grandmother")
	// The very file is somewhere else on the disk.
	wantAll(t, p.run("", "push", "--missing", "-n"), "ready to be published again (1)")
	if err := os.Remove(kept); err != nil {
		t.Fatal(err)
	}
	wantAll(t, p.run("", "push", "--missing", "-n"), "Another picture has taken the name", "“Grandmother” (grandmother): "+scan)
	if out, err := p.try("", "push", "--missing", "--yes"); err == nil {
		t.Errorf("published:\n%s", out)
	}
	wantAll(t, p.run("", "list"), "0 photo(s)")
}

// The disk of the RAW files is not plugged in during the rebuild: their places are not lost, and the
// description file that names them does not prevent anything (F-90).
func TestPushMissingKeepsTheOriginals(t *testing.T) {
	first := photographer{t, startGallery(t), t.TempDir()}
	root := t.TempDir()
	raws, exports := filepath.Join(root, "raws"), filepath.Join(root, "exports")
	raw := save(t, filepath.Join(raws, "2026", "P1.RW2"), []byte("raw"))
	save(t, filepath.Join(exports, "P1.jpg"), shot(t, 900, 600, 10, "2026:05:01 10:00:00"))
	spec := save(t, filepath.Join(exports, "P1.yaml"), []byte("title: Lake\noriginal: "+raw+"\n"))
	first.run("", "master", "add", "Raws", raws)
	first.run("", "master", "add", "Exports", exports)
	first.run("", "push", exports)
	move(t, raws, filepath.Join(root, "unplugged"))
	// Text changed meanwhile.
	save(t, spec, []byte("title: Mountain lake\noriginal: "+raw+"\n"))
	later := time.Now().Add(time.Minute)
	if err := os.Chtimes(spec, later, later); err != nil {
		t.Fatal(err)
	}
	wantAll(t, first.run("", "push", "--changed"), "✓ Mountain lake (updated)")
	wantAll(t, first.run("", "where", "lake"), "Raws: 2026/P1.RW2")

	second := photographer{t, startGallery(t), first.config}
	second.run("", "master", "add", "Raws", t.TempDir()) // name taken
	wantAll(t, second.run("", "push", "--missing", "--yes", "--from", first.server.url), "Master folder “Raws 2” declared", "✓ Mountain lake (created)")
	wantAll(t, second.run("", "where", "lake"), "Original\n  Raws 2: 2026/P1.RW2")
	move(t, filepath.Join(root, "unplugged"), raws)
	without(t, second.run("", "sync"), "corrected: ", "found nowhere")
	wantAll(t, second.run("", "where", "lake"), "here: "+raw)
}

// One file published under two identifiers, and a photo forgotten then published again: every photo
// comes back (F-90).
func TestPushMissingForgetsNothing(t *testing.T) {
	p := photographer{t, startGallery(t), t.TempDir()}
	root := t.TempDir()
	disk, other := filepath.Join(root, "disk"), filepath.Join(root, "other")
	for _, n := range []string{"one", "two"} {
		save(t, filepath.Join(disk, n+".jpg"), plainJPEG(t, 900, 600, 10))
		save(t, filepath.Join(disk, n+".yaml"), []byte("id: "+n+"\ntitle: "+n+"\n"))
	}
	sea := save(t, filepath.Join(disk, "sea.jpg"), plainJPEG(t, 900, 600, 90))
	if err := os.MkdirAll(other, 0o755); err != nil {
		t.Fatal(err)
	}
	p.run("", "master", "add", "Disk", disk)
	p.run("", "master", "add", "Other", other)
	p.run("", "push", "--new", disk)
	p.run("", "delete", "--yes", "sea")
	wantAll(t, p.run("f\n", "push", "--missing"), "1 photo(s) forgotten")
	move(t, other, filepath.Join(root, "unplugged"))
	p.run("", "push", sea)
	move(t, filepath.Join(root, "unplugged"), other)
	// A damaged copy does not prevent the use of the other one.
	files, err := filepath.Glob(filepath.Join(other, markerDir, recordPrefix+"*"))
	if err != nil || len(files) != 1 {
		t.Fatalf("records: %v, %v", files, err)
	}
	for _, slug := range []string{"one", "two", "sea"} {
		p.run("", "delete", "--yes", slug)
	}
	wantAll(t, p.run("", "push", "--missing", "-n"), "again (3)")
	save(t, files[0], []byte(`{"site":`))
	wantAll(t, p.run("", "push", "--missing", "--yes"), "damaged copy of the record", "✓ one (created)", "✓ two (created)", "✓ sea (created)")
}

func TestForgottenWithAFormerVersion(t *testing.T) {
	p := photographer{t, startGallery(t), t.TempDir()}
	root := t.TempDir()
	disk, copied := filepath.Join(root, "disk"), filepath.Join(root, "copy")
	sea := save(t, filepath.Join(disk, "sea.jpg"), plainJPEG(t, 900, 600, 10))
	p.run("", "master", "add", "Disk", disk)
	p.run("", "push", sea)
	if err := os.CopyFS(copied, os.DirFS(disk)); err != nil {
		t.Fatal(err)
	}
	p.run("", "master", "add", "Copy", copied)
	p.run("", "sync")
	move(t, copied, filepath.Join(root, "unplugged"))
	save(t, sea, plainJPEG(t, 900, 600, 90))
	p.run("", "push", "--replace", sea)
	p.run("", "delete", "--yes", "sea")
	p.run("f\n", "push", "--missing")
	move(t, filepath.Join(root, "unplugged"), copied)
	wantAll(t, p.run("", "push", "--missing", "-n"), "is online (0)")
}

func TestRecordFileOfEachSite(t *testing.T) {
	names := map[string]string{}
	for _, site := range []string{"https://a.b.fr", "https://a-b.fr", "https://a.b.fr/gallery", "https://a.b.fr:8080", "https://a.b.fr/gallery-2"} {
		f := recordFile("/disk", site)
		if names[f] != "" {
			t.Errorf("%s and %s share %s", site, names[f], f)
		}
		names[f] = site
	}
	if recordFile("/disk", "http://A.b.fr/") != recordFile("/disk", "https://a.b.fr") {
		t.Error("same site, two files")
	}
}

// The original named by the description file is preferred to a RAW file of the same name (F-90).
func TestPushMissingKeepsTheNamedOriginal(t *testing.T) {
	first := photographer{t, startGallery(t), t.TempDir()}
	disk := t.TempDir()
	save(t, filepath.Join(disk, "P1.RW2"), []byte("raw"))
	save(t, filepath.Join(disk, "edit", "lake.png"), plainJPEG(t, 900, 600, 20))
	export := save(t, filepath.Join(disk, "out", "P1.jpg"), plainJPEG(t, 900, 600, 10))
	save(t, filepath.Join(disk, "out", "P1.yaml"), []byte("title: Lake\noriginal: ../edit/lake.png\n"))
	first.run("", "master", "add", "Disk", disk)
	first.run("", "push", export)

	second := photographer{t, startGallery(t), first.config}
	missing := []string{"push", "--missing", "--yes", "--from", first.server.url}
	second.run("", missing...)
	out := second.run("", "where", "lake")
	wantAll(t, out, "Disk: edit/lake.png")
	without(t, out, "P1.RW2")

	// It is found nowhere: its last known place stays.
	if err := os.Remove(filepath.Join(disk, "edit", "lake.png")); err != nil {
		t.Fatal(err)
	}
	third := photographer{t, startGallery(t), first.config}
	third.run("", append(missing[:4:4], second.server.url)...)
	out = third.run("", "where", "lake")
	wantAll(t, out, "Disk: edit/lake.png")
	without(t, out, "P1.RW2")
}

// After a rebuild, the photo has another identifier on the server: a disk plugged in again with the
// first version of a photo replaced since does not bring it back (F-90).
func TestFormerVersionAfterARebuild(t *testing.T) {
	first := photographer{t, startGallery(t), t.TempDir()}
	root := t.TempDir()
	disk, copied := filepath.Join(root, "disk"), filepath.Join(root, "copy")
	// So that the identifiers of the two servers differ.
	save(t, filepath.Join(disk, "sea.jpg"), plainJPEG(t, 900, 600, 40))
	first.run("", "master", "add", "Disk", disk)
	first.run("", "push", disk)
	lake := save(t, filepath.Join(disk, "lake.jpg"), plainJPEG(t, 900, 600, 10))
	first.run("", "push", lake)
	first.run("", "delete", "--yes", "sea")
	first.run("f\n", "push", "--missing")
	if err := os.CopyFS(copied, os.DirFS(disk)); err != nil {
		t.Fatal(err)
	}
	first.run("", "master", "add", "Copy", copied)
	first.run("", "sync")
	move(t, copied, filepath.Join(root, "unplugged"))

	second := photographer{t, startGallery(t), first.config}
	second.run("", "push", "--missing", "--yes", "--from", first.server.url)
	save(t, lake, plainJPEG(t, 900, 600, 90))
	second.run("", "push", "--replace", lake)
	move(t, filepath.Join(root, "unplugged"), copied)
	wantAll(t, second.run("", "push", "--missing", "-n", "--from", first.server.url), "is online (1)")

	// The first version published on purpose next to the new one is another photo.
	second.run("", "push", "--new", filepath.Join(copied, "lake.jpg"))
	wantAll(t, second.run("", "list"), "2 photo(s)")
	second.run("", "delete", "--yes", "lake-2")
	wantAll(t, second.run("", "push", "--missing", "-n"), "ready to be published again (1)")
}

// The image exported again on one disk, the description edited on another: both are sent (F-90).
func TestPushChangedOnTwoDisks(t *testing.T) {
	p := photographer{t, startGallery(t), t.TempDir()}
	root := t.TempDir()
	disk, nas := filepath.Join(root, "disk"), filepath.Join(root, "nas")
	const date = "2026:05:01 10:00:00"
	past := time.Now().Add(-time.Hour)
	for _, dir := range []string{disk, nas} {
		for _, f := range []string{save(t, filepath.Join(dir, "lake.jpg"), shot(t, 900, 600, 10, date)), save(t, filepath.Join(dir, "lake.yaml"), []byte("title: Lake\n"))} {
			if err := os.Chtimes(f, past, past); err != nil {
				t.Fatal(err)
			}
		}
	}
	p.run("", "master", "add", "Disk", disk)
	p.run("", "master", "add", "NAS", nas)
	p.run("", "push", filepath.Join(disk, "lake.jpg"))
	p.run("", "sync")
	save(t, filepath.Join(disk, "lake.yaml"), []byte("title: Mountain lake\n"))
	save(t, filepath.Join(nas, "lake.jpg"), shot(t, 900, 600, 90, date))
	wantAll(t, p.run("", "push", "--changed"), "✓ Mountain lake (updated, new image)")
	wantAll(t, p.run("", "push", "--changed"), "Nothing to send")
	without(t, p.run("", "sync"), "To send again")
	wantAll(t, p.run("", "list"), "Mountain lake")
}

// A description edited before the loss of the server, and not sent, is still a change afterwards (F-90).
func TestPushMissingKeepsTheDateOfTheTexts(t *testing.T) {
	first := photographer{t, startGallery(t), t.TempDir()}
	disk := t.TempDir()
	lake := save(t, filepath.Join(disk, "lake.jpg"), plainJPEG(t, 900, 600, 10))
	spec := save(t, filepath.Join(disk, "lake.yaml"), []byte("title: Lake\n"))
	first.run("", "master", "add", "Disk", disk)
	first.run("", "push", lake)
	time.Sleep(20 * time.Millisecond) // the clock of the files is less precise
	save(t, spec, []byte("title: Mountain lake\n"))
	wantAll(t, first.run("", "sync"), "description file changed")
	time.Sleep(20 * time.Millisecond)

	second := photographer{t, startGallery(t), first.config}
	wantAll(t, second.run("", "push", "--missing", "--yes", "--from", first.server.url), "✓ Lake (created)")
	wantAll(t, second.run("", "sync"), "description file changed")
	wantAll(t, second.run("", "push", "--changed"), "✓ Mountain lake (updated)")
	wantAll(t, second.run("", "push", "--changed"), "Nothing to send")
}

// Two disks gathered on a NAS, then forgotten; the server is lost: the NAS alone gives the gallery
// back (F-90).
func TestPushMissingFromANASThatGathersTwoDisks(t *testing.T) {
	first, root := twoDisks(t)
	nas := filepath.Join(root, "nas")
	copyAll(t, filepath.Join(root, "disk1"), filepath.Join(nas, "1")) // with their identifiers
	copyAll(t, filepath.Join(root, "disk2"), filepath.Join(nas, "2"))
	first.run("", "master", "add", "NAS", nas)
	first.run("", "sync")
	first.run("", "master", "remove", "--yes", "Disk 1")
	first.run("", "master", "remove", "--yes", "Disk 2")
	move(t, filepath.Join(root, "disk1"), filepath.Join(root, "unplugged", "1"))
	move(t, filepath.Join(root, "disk2"), filepath.Join(root, "unplugged", "2"))

	second := photographer{t, startGallery(t), first.config}
	out := second.run("", "push", "--missing", "--yes", "--from", first.server.url)
	wantAll(t, out, "ready to be published again (5)", "✓ Alps (created)", "✓ Sea (created)", "✓ both (created)", "✓ Scan A (created)", "✓ Scan B (created)")
	wantAll(t, second.run("", "where", "alps"), "NAS: 1/A/P1010001.RW2", "NAS: 1/A/out/P1010001.jpg")
	wantAll(t, second.run("", "where", "sea"), "NAS: 2/B/P1010001.RW2")
	without(t, second.run("", "sync"), "⚠", "To send again")
}

// A scan whose place on the NAS was taken by that of another disk, with its description file: its
// texts never go to the other photo, even without the former disks (F-90).
func TestPushChangedAfterAConflict(t *testing.T) {
	p, root := twoDisks(t)
	nas := filepath.Join(root, "nas")
	copyAll(t, filepath.Join(root, "disk1", "A"), filepath.Join(nas, "A"))
	copyAll(t, filepath.Join(root, "disk2", "B", "0001.jpg"), filepath.Join(nas, "A", "0001.jpg"))
	p.run("", "master", "add", "NAS", nas)
	p.run("", "sync")
	move(t, filepath.Join(root, "disk1"), filepath.Join(root, "unplugged", "1"))
	move(t, filepath.Join(root, "disk2"), filepath.Join(root, "unplugged", "2"))
	wantAll(t, p.run("", "push", "--changed"), "Nothing to send")
	wantAll(t, p.run("", "list"), "Scan A", "Scan B", "5 photo(s)")
}

// After a rebuild, the copy of a disk is still known as such, whatever their names (F-89, F-90).
func TestPushMissingKeepsTheOrderOfTheDisks(t *testing.T) {
	first, root := twoDisks(t)
	first.run("", "master", "add", "Zenith", filepath.Join(root, "disk1")) // another name for Disk 1
	nas := filepath.Join(root, "nas")
	copyAll(t, filepath.Join(root, "disk1", "A"), filepath.Join(nas, "A"))
	if err := os.Remove(filepath.Join(nas, "A", "both.jpg")); err != nil {
		t.Fatal(err)
	}
	first.run("", "master", "add", "NAS", nas)
	const lost = "were not found there:\n  “both” (both)\n"
	wantAll(t, first.run("", "sync"), lost)

	second := photographer{t, startGallery(t), first.config}
	second.run("", "push", "--missing", "--yes", "--from", first.server.url)
	wantAll(t, second.run("", "sync"), lost)
}

// The same small description file added next to several photos, one after the other (F-90).
func TestPushChangedWithTheSameDescription(t *testing.T) {
	p, root := twoDisks(t)
	for _, name := range []string{"disk1/A/0001", "disk1/A/out/P1010001", "disk2/B/out/P1010001"} {
		time.Sleep(20 * time.Millisecond) // the clock of the files is less precise
		save(t, filepath.Join(root, name+".yaml"), []byte("series: [Trips]\n"))
		without(t, p.run("", "push", "--changed"), "Nothing to send", "that of another photo")
	}
}
