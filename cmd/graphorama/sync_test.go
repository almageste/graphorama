package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func without(t *testing.T, out string, words ...string) {
	t.Helper()
	for _, w := range words {
		if strings.Contains(out, w) {
			t.Errorf("unexpected %q in:\n%s", w, out)
		}
	}
}

func move(t *testing.T, from, to string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(to), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(from, to); err != nil {
		t.Fatal(err)
	}
}

// Moves, copies, changes and unplugged disks (F-89): sync follows them, and leaves the gallery alone.
func TestSync(t *testing.T) {
	p := photographer{t, startGallery(t), t.TempDir()}
	root, err := realPath(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	disk, nas := filepath.Join(root, "disk"), filepath.Join(root, "nas")
	save(t, filepath.Join(disk, "Alps", "P1000001.RW2"), []byte("raw 1"))
	lake := save(t, filepath.Join(disk, "Alps", "out", "P1000001.jpg"), plainJPEG(t, 900, 600, 10))
	spec := save(t, filepath.Join(disk, "Alps", "out", "P1000001.yaml"), []byte("id: lake\ntitle: Lake\n"))
	if _, err := p.try("", "sync"); err == nil || !strings.Contains(err.Error(), "no master folder is plugged in") {
		t.Errorf("without a master folder: %v", err)
	}
	// Pushed before the disk was a master folder: its absolute path becomes a place in it.
	p.run("", "push", lake)
	p.run("", "master", "add", "Disk", disk)
	dry := p.run("", "sync", "-n")
	wantAll(t, dry, "+ original: Disk: Alps/P1000001.RW2", "1 to correct", "nothing was changed")
	without(t, p.run("", "where", "lake"), "Disk:")
	wantAll(t, p.run("", "sync"), "1 photo(s) checked, 1 corrected")
	out := p.run("", "where", "lake")
	wantAll(t, out, "Disk: Alps/P1000001.RW2", "Disk: Alps/out/P1000001.jpg")
	without(t, out, "outside")
	wantAll(t, p.run("", "sync"), "1 photo(s) checked, 0 corrected")

	// Sorted elsewhere on the disk; the RAW is renamed, and found by its number.
	move(t, filepath.Join(disk, "Alps", "P1000001.RW2"), filepath.Join(disk, "2026", "lake-1000001.RW2"))
	wantAll(t, p.run("", "sync"), "+ original: Disk: 2026/lake-1000001.RW2", "- original: Disk: Alps/P1000001.RW2")

	// Copied to a NAS: both places. The old disk unplugged: nothing is lost.
	if err := os.CopyFS(nas, os.DirFS(disk)); err != nil {
		t.Fatal(err)
	}
	p.run("", "master", "add", "NAS", nas)
	wantAll(t, p.run("", "sync"), "+ original: NAS: 2026/lake-1000001.RW2", "+ export: NAS: Alps/out/P1000001.jpg")
	move(t, disk, filepath.Join(root, "unplugged"))
	wantAll(t, p.run("", "sync"), "“Disk”: not plugged in", "0 corrected")
	wantAll(t, p.run("", "where", "lake"), "Disk: 2026/lake-1000001.RW2", "NAS: 2026/lake-1000001.RW2")
	move(t, nas, filepath.Join(root, "nas off"))
	if _, err := p.try("", "sync"); err == nil {
		t.Error("every disk unplugged: nothing said")
	}
	move(t, filepath.Join(root, "nas off"), nas)
	move(t, filepath.Join(root, "unplugged"), disk)

	// Export and description changed on one disk only: reported, never sent.
	later := time.Now().Add(time.Minute)
	touchLater := func(path string) {
		t.Helper()
		if err := os.Chtimes(path, later, later); err != nil {
			t.Fatal(err)
		}
	}
	save(t, lake, plainJPEG(t, 900, 600, 90))
	touchLater(lake)
	save(t, spec, []byte("id: lake\ntitle: Mountain lake\n"))
	wantAll(t, p.run("", "sync"), "“Lake” (lake): export and description file changed", lake)
	wantAll(t, p.run("", "list"), "Lake", "1 photo(s)")
	without(t, p.run("", "list"), "Mountain")
	p.run("", "push", lake)
	out = p.run("", "sync")
	without(t, out, "To send again") // the older copy on the NAS is not a change
	out = p.run("", "where", "lake")
	wantAll(t, out, "“Mountain lake”", "Disk: Alps/out/P1000001.jpg")
	without(t, out, "NAS: Alps/out")

	// Deleted from the disks: the last known place stays.
	for _, dir := range []string{disk, nas} {
		if err := os.Remove(filepath.Join(dir, "2026", "lake-1000001.RW2")); err != nil {
			t.Fatal(err)
		}
	}
	wantAll(t, p.run("", "sync"), "original found nowhere; last known place")
	wantAll(t, p.run("", "where", "lake"), "2026/lake-1000001.RW2")

	// Image lost on the server.
	if err := os.RemoveAll(p.server.webDir); err != nil {
		t.Fatal(err)
	}
	wantAll(t, p.run("", "sync"), "image missing on the server", lake)
}

// JPEG only, and photos published before the record existed: found by name, then by date.
func TestSyncAdoptsPhotosWithoutARecord(t *testing.T) {
	p := photographer{t, startGallery(t), t.TempDir()}
	dir, err := realPath(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	sea := save(t, filepath.Join(dir, "sea.jpg"), shot(t, 900, 600, 10, "2026:05:01 10:00:00"))
	p.run("", "push", sea)
	scan := save(t, filepath.Join(dir, "old-scan.jpg"), plainJPEG(t, 900, 600, 60))
	p.run("", "push", scan)
	// Forget the records, as if the photos had been published before.
	ctx := context.Background()
	photos, err := p.server.gallery.Photos.ListAll(ctx, "p1")
	if err != nil {
		t.Fatal(err)
	}
	for _, ph := range photos {
		p.server.gallery.Sources.Forget("p1", ph.ID)
	}
	if _, err := p.try("", "where", "sea"); err == nil {
		t.Fatal("still a record")
	}
	move(t, sea, filepath.Join(dir, "2026", "renamed.jpg"))
	move(t, scan, filepath.Join(dir, "scans", "old-scan.jpg"))
	p.run("", "master", "add", "Disk", dir)
	wantAll(t, p.run("", "sync"), "+ export: Disk: 2026/renamed.jpg", "+ export: Disk: scans/old-scan.jpg", "2 photo(s) checked, 2 corrected")
	wantAll(t, p.run("", "where", "sea"), "Original: the pushed file itself", "Disk: 2026/renamed.jpg")

	// Another shot takes the name of the first one: not a new version of it.
	move(t, filepath.Join(dir, "2026", "renamed.jpg"), filepath.Join(dir, "best", "sea.jpg"))
	other := save(t, filepath.Join(dir, "2026", "renamed.jpg"), shot(t, 900, 600, 200, "2026:06:01 10:00:00"))
	later := time.Now().Add(time.Minute)
	if err := os.Chtimes(other, later, later); err != nil {
		t.Fatal(err)
	}
	out := p.run("", "sync")
	wantAll(t, out, "+ export: Disk: best/sea.jpg", "- export: Disk: 2026/renamed.jpg")
	without(t, out, "To send again")
}

// The copy of a description file that was not updated is not a change (F-89): sending it would bring
// the former texts back.
func TestSyncIgnoresStaleDescriptions(t *testing.T) {
	p := photographer{t, startGallery(t), t.TempDir()}
	root := t.TempDir()
	disk, nas := filepath.Join(root, "disk"), filepath.Join(root, "nas")
	lake := save(t, filepath.Join(disk, "z", "lake.jpg"), plainJPEG(t, 900, 600, 10))
	spec := save(t, filepath.Join(disk, "z", "lake.yaml"), []byte("title: Lake\n"))
	p.run("", "master", "add", "Disk", disk)
	p.run("", "push", lake)
	if err := os.CopyFS(nas, os.DirFS(disk)); err != nil { // more recent dates
		t.Fatal(err)
	}
	move(t, filepath.Join(nas, "z"), filepath.Join(nas, "a"))
	p.run("", "master", "add", "NAS", nas)
	p.run("", "sync")

	at := func(path, text string, d time.Duration) {
		t.Helper()
		save(t, path, []byte(text))
		if when := time.Now().Add(d); os.Chtimes(path, when, when) != nil {
			t.Fatal("date of the file not changed")
		}
	}
	at(spec, "title: New title\n", time.Second)
	wantAll(t, p.run("", "sync", "-n"), "description file changed\n    "+lake)
	p.run("", "push", lake)
	for range 2 {
		without(t, p.run("", "sync"), "To send again")
	}
	// The up-to-date copy is not plugged in.
	move(t, disk, filepath.Join(root, "unplugged"))
	at(filepath.Join(nas, "a", "lake.yaml"), "title: Lake\n", -time.Minute)
	without(t, p.run("", "sync"), "To send again")
	move(t, filepath.Join(root, "unplugged"), disk)
	// Edited on the NAS only.
	at(filepath.Join(nas, "a", "lake.yaml"), "title: Edited on the NAS\n", time.Minute)
	wantAll(t, p.run("", "sync"), "description file changed\n    "+filepath.Join(nas, "a", "lake.jpg"))
}

// The image exported again on one disk, the description edited on another: both are reported, and the
// outdated description next to the new export is not a change once they are pushed (F-89).
func TestSyncFindsChangesOnTwoDisks(t *testing.T) {
	p := photographer{t, startGallery(t), t.TempDir()}
	root := t.TempDir()
	disk, nas := filepath.Join(root, "disk"), filepath.Join(root, "nas")
	lake := save(t, filepath.Join(disk, "lake.jpg"), plainJPEG(t, 900, 600, 10))
	spec := save(t, filepath.Join(disk, "lake.yaml"), []byte("title: Lake\n"))
	copied := save(t, filepath.Join(nas, "lake.jpg"), plainJPEG(t, 900, 600, 10))
	outdated := save(t, filepath.Join(nas, "lake.yaml"), []byte("title: Lake\n"))
	past := time.Now().Add(-time.Hour)
	for _, f := range []string{lake, spec, copied, outdated} {
		if err := os.Chtimes(f, past, past); err != nil {
			t.Fatal(err)
		}
	}
	p.run("", "master", "add", "Disk", disk)
	p.run("", "master", "add", "NAS", nas)
	p.run("", "push", lake)
	p.run("", "sync")
	save(t, spec, []byte("title: Mountain lake\n"))
	save(t, copied, plainJPEG(t, 900, 600, 90))
	wantAll(t, p.run("", "sync"), "export and description file changed\n    "+copied, "edited elsewhere: "+spec)

	text, err := os.ReadFile(spec)
	if err != nil {
		t.Fatal(err)
	}
	save(t, outdated, text)
	p.run("", "push", "--replace", copied)
	save(t, outdated, []byte("title: Lake\n"))
	if err := os.Chtimes(outdated, past, past); err != nil {
		t.Fatal(err)
	}
	without(t, p.run("", "sync"), "To send again")
}

// Files renamed without any clue in their names, a master folder declared inside another one, and a
// place that cannot be recorded (F-89).
func TestSyncFollowsRenamedFiles(t *testing.T) {
	p := photographer{t, startGallery(t), t.TempDir()}
	disk, err := realPath(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	raw := save(t, filepath.Join(disk, "a", "P1000001.RW2"), []byte("raw"))
	export := save(t, filepath.Join(disk, "a", "out", "P1000001.jpg"), shot(t, 900, 600, 10, "2026:05:01 10:00:00"))
	scan := save(t, filepath.Join(disk, "scans", "0001.jpg"), plainJPEG(t, 900, 600, 60))
	odd := save(t, filepath.Join(disk, "scans", "odd.jpg"), plainJPEG(t, 900, 600, 90))
	p.run("", "master", "add", "Disk", disk)
	p.run("", "push", export, scan, odd)
	move(t, raw, filepath.Join(disk, "b", "lake.RW2"))
	move(t, export, filepath.Join(disk, "b", "out", "lake.jpg"))
	move(t, scan, filepath.Join(disk, "scans", "grandmother.jpg"))
	move(t, odd, filepath.Join(disk, "two\nlines", "odd.jpg"))
	out := p.run("", "sync")
	wantAll(t, out, "+ original: Disk: b/lake.RW2", "+ export: Disk: b/out/lake.jpg", "+ export: Disk: scans/grandmother.jpg", "“odd”: its places were not corrected")
	without(t, out, "found nowhere")
	wantAll(t, p.run("", "where", "p1000001"), "Disk: b/lake.RW2")

	p.run("", "master", "add", "Scans", filepath.Join(disk, "scans"))
	wantAll(t, p.run("", "sync"), "+ export: Scans: grandmother.jpg", "- export: Disk: scans/grandmother.jpg")
	without(t, p.run("", "where", "0001"), "Disk:")
}
