package main

import (
	"context"
	"fmt"
	"io/fs"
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

// Several disks gathered on a NAS (F-89): same names on both disks, a photo on both, scans without a
// date. Whatever the layout, every photo is found on the NAS, and the former disks can go.
func TestSyncDisksGatheredOnANAS(t *testing.T) {
	titles := []string{"alps", "sea", "both", "scan-a", "scan-b"}
	for name, layout := range map[string]map[string]string{
		"one folder per disk": {"disk1": "disk1", "disk2": "disk2"}, // with their identifiers
		"only the folders":    {"disk1/A": "A", "disk2/B": "B"},
		"merged":              {"disk1": ".", "disk2": "."},
		"sorted again": {"disk1/A/P1010001.RW2": "2024/raw/P1010001.RW2", "disk1/A/out/P1010001.jpg": "2024/web/P1010001.jpg",
			"disk2/B/P1010001.RW2": "2026/raw/P1010001.RW2", "disk2/B/out/P1010001.jpg": "2026/web/P1010001.jpg",
			"disk1/A/both.jpg": "2025/both.jpg", "disk1/A/0001.jpg": "scans/a.jpg", "disk2/B/0001.jpg": "scans/b.jpg"},
	} {
		t.Run(name, func(t *testing.T) {
			p, root := twoDisks(t)
			for from, to := range layout {
				copyAll(t, filepath.Join(root, from), filepath.Join(root, "nas", to))
			}
			p.run("", "master", "add", "NAS", filepath.Join(root, "nas"), "--copy")
			out := p.run("", "sync")
			wantAll(t, out, "5 photo(s) checked, 5 corrected")
			without(t, out, "⚠", "conflict")
			for _, disk := range []string{"1", "2"} {
				move(t, filepath.Join(root, "disk"+disk), filepath.Join(root, "unplugged", disk))
				without(t, p.run("", "sync"), "⚠", "found nowhere")
				without(t, p.run("", "master", "remove", "--yes", "Disk "+disk), "⚠")
			}
			out = p.run("", "sync")
			wantAll(t, out, "5 photo(s) checked, 0 corrected")
			without(t, out, "⚠")
			for _, title := range titles {
				out := p.run("", "where", title)
				wantAll(t, out, "NAS: ", "here: "+filepath.Join(root, "nas"))
				without(t, out, "Disk 1", "Disk 2", "no longer there")
			}
			wantAll(t, p.run("", "where", "alps"), "P1010001.RW2")
		})
	}
}

// A photo replaced by another one during the copy, and a photo that was not copied: reported, with the
// former disks plugged in or not (F-89).
func TestSyncWarnsAboutConflicts(t *testing.T) {
	p, root := twoDisks(t)
	disk1, disk2, nas := filepath.Join(root, "disk1"), filepath.Join(root, "disk2"), filepath.Join(root, "nas")
	// The folders of both disks have the same name on the NAS: the scan of the second disk takes the
	// place of the first one.
	copyAll(t, filepath.Join(disk1, "A"), filepath.Join(nas, "A"))
	copyAll(t, filepath.Join(disk2, "B", "0001.jpg"), filepath.Join(nas, "A", "0001.jpg"))
	copyAll(t, filepath.Join(disk2, "B", "both.jpg"), filepath.Join(nas, "B", "both.jpg"))
	p.run("", "master", "add", "NAS", nas)
	want := []string{"“Scan A” (scan-a)\n  ⚠ conflict: NAS: A/0001.jpg is not the same file as Disk 1: A/0001.jpg",
		"“NAS” holds a copy of a disk, but 1 of its photo(s) were not found there:\n  “Sea” (sea)\n", "Keep the former disks", "1 in conflict"}
	wantAll(t, p.run("", "sync", "-n"), want...)
	wantAll(t, p.run("", "sync"), want...)
	wantAll(t, p.run("", "where", "scan-b"), "NAS: A/0001.jpg")
	wantAll(t, p.run("", "where", "scan-a"), "here: "+filepath.Join(disk1, "A", "0001.jpg"))
	wantAll(t, p.run("n\n", "master", "remove", "Disk 1"), "“Disk 1” is the only known place of 1 photo(s)", "Cancelled")
	move(t, disk1, filepath.Join(root, "unplugged", "1"))
	move(t, disk2, filepath.Join(root, "unplugged", "2"))
	wantAll(t, p.run("", "sync"), want...)
	out := p.run("", "sync")
	wantAll(t, out, "the description file next to NAS: A/0001.jpg is that of another photo")
	without(t, out, "To send again")

	// Once the files are copied under other names, nothing is left to say.
	copyAll(t, filepath.Join(root, "unplugged", "1", "A", "0001.jpg"), filepath.Join(nas, "A", "0001-a.jpg"))
	copyAll(t, filepath.Join(root, "unplugged", "2", "B"), filepath.Join(nas, "B"))
	without(t, p.run("", "sync"), "conflict", "holds a copy")
}

// Two disks with a photo in common are not copies of each other (F-89).
func TestSyncTwoDisksWithACommonPhoto(t *testing.T) {
	p, root := twoDisks(t)
	save(t, filepath.Join(root, "disk2", "A", "both.jpg"), shot(t, 900, 600, 50, "2025:05:01 10:00:00"))
	without(t, p.run("", "sync"), "⚠", "conflict")
}

// With two photos online, one of which was replaced, half of the disk is still on the NAS (F-89).
func TestSyncConflictOnHalfOfADisk(t *testing.T) {
	p := photographer{t, startGallery(t), t.TempDir()}
	root, err := realPath(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	disk, nas := filepath.Join(root, "disk"), filepath.Join(root, "nas")
	save(t, filepath.Join(disk, "A", "0001.jpg"), plainJPEG(t, 900, 600, 20))
	save(t, filepath.Join(disk, "A", "0002.jpg"), plainJPEG(t, 900, 600, 60))
	p.run("", "master", "add", "Disk", disk)
	p.run("", "push", filepath.Join(disk, "A"))
	copyAll(t, filepath.Join(disk, "A", "0002.jpg"), filepath.Join(nas, "A", "0002.jpg"))
	p.run("", "master", "add", "NAS", nas)
	without(t, p.run("", "sync"), "⚠") // an ordinary disk with a photo in common, for all we know
	save(t, filepath.Join(nas, "A", "0001.jpg"), plainJPEG(t, 900, 600, 200))
	wantAll(t, p.run("", "sync"), "conflict: NAS: A/0001.jpg is not the same file as Disk: A/0001.jpg")
}

// A copy that was not finished, or whose files were all replaced, holds too few photos to be taken for
// a copy: the count of each disk tells it (F-89).
func TestSyncCountsThePhotosOfEachDisk(t *testing.T) {
	p, root := twoDisks(t)
	disk1, nas := filepath.Join(root, "disk1"), filepath.Join(root, "nas")
	out := p.run("", "sync")
	wantAll(t, out, "Disk 1: 3 photo(s), 2 without another copy", "Disk 2: 3 photo(s), 2 without another copy")
	copyAll(t, filepath.Join(disk1, "A", "both.jpg"), filepath.Join(nas, "A", "both.jpg"))
	p.run("", "master", "add", "NAS", nas)
	out = p.run("", "sync")
	wantAll(t, out, "Disk 1: 3 photo(s), 2 without another copy", "NAS: 1 photo(s), all with another copy")
	without(t, out, "⚠")

	// An original missing in the copy counts as much as an export.
	copyAll(t, filepath.Join(disk1, "A"), filepath.Join(nas, "A"))
	if err := os.Remove(filepath.Join(nas, "A", "P1010001.RW2")); err != nil {
		t.Fatal(err)
	}
	wantAll(t, p.run("", "sync"), "Disk 1: 3 photo(s), 1 without another copy", "NAS: 3 photo(s), all with another copy", "were not found there:\n  “Alps” (alps)\n")
	copyAll(t, filepath.Join(disk1, "A"), filepath.Join(nas, "A"))
	move(t, disk1, filepath.Join(root, "unplugged", "1"))
	wantAll(t, p.run("", "sync"), "Disk 1: 3 photo(s), all with another copy (not plugged in: as last seen)")
}

// The RAW files on a disk, the exports on another one: both are compared with the copy (F-89).
func TestSyncComparesOriginalsOnTheirOwnDisk(t *testing.T) {
	p := photographer{t, startGallery(t), t.TempDir()}
	root, err := realPath(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	raws, exports, nas := filepath.Join(root, "raws"), filepath.Join(root, "exports"), filepath.Join(root, "nas")
	for i := range 6 {
		name := fmt.Sprintf("P101000%d", i)
		save(t, filepath.Join(raws, "R", name+".RW2"), []byte("raw "+name))
		save(t, filepath.Join(exports, "E", name+".jpg"), shot(t, 900, 600, uint8(20*i), fmt.Sprintf("2025:05:01 10:00:0%d", i)))
		save(t, filepath.Join(exports, "E", name+".yaml"), fmt.Appendf(nil, "title: Photo %d\noriginal: %s\n", i, filepath.Join(raws, "R", name+".RW2")))
	}
	p.run("", "master", "add", "Raws", raws)
	p.run("", "master", "add", "Exports", exports)
	p.run("", "push", filepath.Join(exports, "E"))
	copyAll(t, raws, nas)
	copyAll(t, exports, nas)
	save(t, filepath.Join(nas, "R", "P1010002.RW2"), []byte("another file"))
	if err := os.Remove(filepath.Join(nas, "R", "P1010001.RW2")); err != nil {
		t.Fatal(err)
	}
	p.run("", "master", "add", "NAS", nas, "--copy")
	out := p.run("", "sync")
	wantAll(t, out, "conflict: NAS: R/P1010002.RW2 is not the same file as Raws: R/P1010002.RW2",
		"1 of its photo(s) were not found there:\n  “Photo 1” (photo-1)\n",
		"Raws: 6 photo(s), 2 without another copy", "Exports: 6 photo(s), all with another copy")
}

// The same description file written for several photos, or exchanged between two photos of a disk, is
// a change like any other (F-89).
func TestSyncSameDescriptionForSeveralPhotos(t *testing.T) {
	p, root := twoDisks(t)
	a := filepath.Join(root, "disk1", "A")
	time.Sleep(20 * time.Millisecond) // the clock of the files is less precise
	save(t, filepath.Join(a, "0001.yaml"), []byte("title: Alps\n"))
	save(t, filepath.Join(a, "out", "P1010001.yaml"), []byte("title: Scan A\n"))
	out := p.run("", "sync")
	wantAll(t, out, "“Alps” (alps): description file changed", "“Scan A” (scan-a): description file changed")
	without(t, out, "that of another photo")
}

// A file made again on the former disk after the copy is only there (F-89).
func TestSyncCountsTheLastVersionOfAPhoto(t *testing.T) {
	p, root := twoDisks(t)
	disk1, nas := filepath.Join(root, "disk1"), filepath.Join(root, "nas")
	copyAll(t, filepath.Join(disk1, "A"), filepath.Join(nas, "A"))
	p.run("", "master", "add", "NAS", nas)
	wantAll(t, p.run("", "sync"), "Disk 1: 3 photo(s), all with another copy")
	time.Sleep(20 * time.Millisecond) // the clock of the files is less precise
	save(t, filepath.Join(disk1, "A", "P1010001.RW2"), []byte("raw made again"))
	save(t, filepath.Join(disk1, "A", "both.jpg"), shot(t, 900, 600, 55, "2025:05:01 10:00:00"))
	wantAll(t, p.run("", "sync"), "“both” (both): export changed", "original changed since the export", "Disk 1: 3 photo(s), 2 without another copy", "NAS: 3 photo(s), all with another copy")
}

// The same new export on two disks, not sent yet: neither a conflict, nor a file without a copy (F-89).
func TestSyncNewExportCopiedToo(t *testing.T) {
	for _, known := range []bool{true, false} {
		p, root := twoDisks(t)
		disk1, nas := filepath.Join(root, "disk1"), filepath.Join(root, "nas")
		copyAll(t, filepath.Join(disk1, "A"), filepath.Join(nas, "A"))
		p.run("", "master", "add", "NAS", nas)
		if known {
			p.run("", "sync")
		}
		time.Sleep(20 * time.Millisecond) // the clock of the files is less precise
		for _, dir := range []string{disk1, nas} {
			save(t, filepath.Join(dir, "A", "both.jpg"), shot(t, 900, 600, 55, "2025:05:01 10:00:00"))
			save(t, filepath.Join(dir, "A", "P1010001.RW2"), []byte("raw made again"))
		}
		for range 2 {
			out := p.run("", "sync")
			wantAll(t, out, "“both” (both): export changed", "Disk 1: 3 photo(s), all with another copy", "NAS: 3 photo(s), all with another copy")
			without(t, out, "conflict", "not found there")
		}
	}
}

// Two ordinary disks with the same names, and the same small description file for both photos (F-89).
func TestSyncSameDescriptionOnTwoDisks(t *testing.T) {
	p, root := twoDisks(t)
	a, b := filepath.Join(root, "disk1", "A"), filepath.Join(root, "disk2", "A")
	save(t, filepath.Join(b, "0002.jpg"), plainJPEG(t, 900, 600, 30))
	save(t, filepath.Join(a, "0002.jpg"), plainJPEG(t, 900, 600, 160))
	save(t, filepath.Join(a, "0002.yaml"), []byte("series: [Trips]\n"))
	p.run("", "push", filepath.Join(a, "0002.jpg"))
	p.run("", "push", "--new", filepath.Join(b, "0002.jpg"))
	time.Sleep(20 * time.Millisecond)
	save(t, filepath.Join(b, "0002.yaml"), []byte("series: [Trips]\n"))
	out := p.run("", "sync")
	wantAll(t, out, "description file changed")
	without(t, out, "that of another photo")
}

// A disk copied over the identifier of the NAS: told, and repaired with the command given (F-86, F-89).
func TestSyncTellsThatAnIdentifierWasReplaced(t *testing.T) {
	p, root := twoDisks(t)
	nas := filepath.Join(root, "nas")
	p.run("", "master", "add", "NAS", nas+"-empty")
	copyAll(t, filepath.Join(root, "disk1"), nas+"-empty")
	wantAll(t, p.run("", "sync"), "Master folder “NAS”: not plugged in: “Disk 1” is in its place", "⚠ If “Disk 1” was copied to")
	p.run("", "master", "add", "NAS", nas+"-empty")
	out := p.run("", "sync")
	wantAll(t, out, "NAS: 3 photo(s), all with another copy")
	without(t, out, "⚠", "not plugged in")
}

// A disk forgotten too early: its photos are found on the NAS all the same (F-89).
func TestSyncAfterTheDiskWasForgotten(t *testing.T) {
	p, root := twoDisks(t)
	for _, disk := range []string{"1", "2"} {
		wantAll(t, p.run("", "master", "remove", "--yes", "Disk "+disk), "⚠ “Disk "+disk+"” is the only known place")
	}
	nas := filepath.Join(root, "nas")
	p.run("", "master", "add", "NAS", nas+"-empty")
	wantAll(t, p.run("", "sync"), "“Alps” (alps)", "export found nowhere, and no known place")
	copyAll(t, filepath.Join(root, "disk1"), filepath.Join(nas+"-empty", "1"))
	copyAll(t, filepath.Join(root, "disk2"), filepath.Join(nas+"-empty", "2"))
	out := p.run("", "sync")
	without(t, out, "found nowhere")
	wantAll(t, p.run("", "where", "alps"), "NAS: 1/A/P1010001.RW2", "NAS: 1/A/out/P1010001.jpg")
}

// twoDisks is a gallery whose photos come from two disks.
func twoDisks(t *testing.T) (photographer, string) {
	t.Helper()
	p := photographer{t, startGallery(t), t.TempDir()}
	root, err := realPath(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	a, b := filepath.Join(root, "disk1", "A"), filepath.Join(root, "disk2", "B")
	save(t, filepath.Join(a, "P1010001.RW2"), []byte("raw 1"))
	save(t, filepath.Join(a, "out", "P1010001.jpg"), shot(t, 900, 600, 10, "2024:05:01 10:00:00"))
	save(t, filepath.Join(a, "out", "P1010001.yaml"), []byte("title: Alps\n"))
	save(t, filepath.Join(b, "P1010001.RW2"), []byte("raw 2"))
	save(t, filepath.Join(b, "out", "P1010001.jpg"), shot(t, 900, 600, 90, "2026:05:01 10:00:00"))
	save(t, filepath.Join(b, "out", "P1010001.yaml"), []byte("title: Sea\n"))
	for _, dir := range []string{a, b} {
		save(t, filepath.Join(dir, "both.jpg"), shot(t, 900, 600, 50, "2025:05:01 10:00:00"))
	}
	save(t, filepath.Join(a, "0001.jpg"), plainJPEG(t, 900, 600, 120))
	save(t, filepath.Join(a, "0001.yaml"), []byte("title: Scan A\n"))
	save(t, filepath.Join(b, "0001.jpg"), plainJPEG(t, 900, 600, 200))
	save(t, filepath.Join(b, "0001.yaml"), []byte("title: Scan B\n"))
	if err := os.MkdirAll(filepath.Join(root, "nas-empty"), 0o755); err != nil {
		t.Fatal(err)
	}
	p.run("", "master", "add", "Disk 1", filepath.Join(root, "disk1"))
	p.run("", "master", "add", "Disk 2", filepath.Join(root, "disk2"))
	p.run("", "push", a, filepath.Join(a, "out"), filepath.Join(b, "0001.jpg"), filepath.Join(b, "out"))
	p.run("", "sync")
	return p, root
}

// copyAll copies a file or a folder, and replaces the files already there as cp does.
func copyAll(t *testing.T, from, to string) {
	t.Helper()
	err := filepath.WalkDir(from, func(path string, en fs.DirEntry, err error) error {
		if err != nil || en.IsDir() {
			return err
		}
		rel, err := filepath.Rel(from, path)
		if err != nil {
			return err
		}
		b, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		save(t, filepath.Join(to, rel), b)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
