package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// No duplicate by accident (F-88), with a RAW file.
func TestPushRecognizesAPhotoOnline(t *testing.T) {
	p := photographer{t, startGallery(t), t.TempDir()}
	dir, err := realPath(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	count := func(want string) {
		t.Helper()
		wantAll(t, p.run("", "list"), want+" photo(s)")
	}
	refused := func(wants []string, args ...string) {
		t.Helper()
		out, err := p.try("", args...)
		if err == nil {
			t.Fatalf("%q accepted:\n%s", args, out)
		}
		wantAll(t, out, wants...)
	}
	save(t, filepath.Join(dir, "P1010234.RW2"), []byte("raw 1"))
	lake := save(t, filepath.Join(dir, "out", "P1010234.jpg"), plainJPEG(t, 900, 600, 10))
	yaml := save(t, filepath.Join(dir, "out", "P1010234.yaml"), []byte("title: Lake\ntags: [water]\nproducts: Tirage A4\n"))
	wantAll(t, p.run("", "push", lake), "✓ Lake (created)")

	// Same file: nothing is sent. Renamed and without its description file: the texts stay.
	wantAll(t, p.run("", "push", lake), "nothing to send")
	renamed := save(t, filepath.Join(dir, "elsewhere", "copy.jpg"), plainJPEG(t, 900, 600, 10))
	wantAll(t, p.run("", "push", renamed), "✓ Lake: already online, nothing to send")
	count("1")

	// An identifier added afterwards is attached, then removed without being lost.
	save(t, yaml, []byte("id: lake\ntitle: Lake\ntags: [water]\nproducts: Tirage A4\n"))
	wantAll(t, p.run("", "push", lake), "Identifier “lake” attached", "✓ Lake (updated)")
	wantAll(t, p.run("", "push", lake), "nothing to send")
	if err := os.Remove(yaml); err != nil {
		t.Fatal(err)
	}
	wantAll(t, p.run("", "push", lake), "nothing to send")
	count("1")

	// New export of the same original, without its identifier: asked, never decided alone.
	save(t, lake, plainJPEG(t, 900, 600, 90))
	refused([]string{"“Lake” (lake): same original", "--replace", "--new"}, "push", lake)
	if out, err := p.try("s\n", "push", lake); err == nil || !strings.Contains(out, "skipped") {
		t.Errorf("skip: %v\n%s", err, out)
	}
	wantAll(t, p.run("what?\nr\n", "push", lake), "not in the list", "✓ Lake (updated, new image)")
	wantAll(t, p.run("", "list"), "1 photo(s)", "water", "for sale")
	wantAll(t, p.run("", "push", lake), "nothing to send")

	// Second version, black and white for example; its next export only concerns itself.
	bw := save(t, filepath.Join(dir, "out", "P1010234_01.jpg"), plainJPEG(t, 900, 600, 150))
	wantAll(t, p.run("n\n", "push", bw), "(created)")
	count("2")
	save(t, bw, plainJPEG(t, 900, 600, 170))
	out := p.run("r\n", "push", bw)
	if wantAll(t, out, "(updated, new image)"); strings.Contains(out, "“Lake”") {
		t.Errorf("the first version is offered too:\n%s", out)
	}
	// From another folder, the command cannot tell which one: by its number, never with --replace.
	other := save(t, filepath.Join(dir, "web", "P1010234.jpg"), plainJPEG(t, 900, 600, 200))
	refused([]string{"--replace cannot choose"}, "push", "--replace", other)
	out = p.run("n\n", "push", other)
	wantAll(t, out, "1. “", "2. “", "its number")
	count("3")

	if _, err := p.try("", "push", "--new", "--replace", other); err == nil {
		t.Error("--new and --replace accepted together")
	}
}

// The same rules without any RAW file, with an answer for the whole batch.
func TestPushRecognizesJPEGOnly(t *testing.T) {
	p := photographer{t, startGallery(t), t.TempDir()}
	dir, err := realPath(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	p.run("", "master", "add", "Disk", dir)
	const date = "2026:05:01 10:00:00"
	// A burst: two shots in the same second, told apart by the number of the camera.
	for i, name := range []string{"P1000001.jpg", "P1000002.jpg"} {
		save(t, filepath.Join(dir, "web", name), shot(t, 900, 600, uint8(10+40*i), date))
	}
	scan := save(t, filepath.Join(dir, "web", "scan.jpg"), plainJPEG(t, 900, 600, 120))
	web := filepath.Join(dir, "web")
	p.run("", "push", web)
	wantAll(t, p.run("", "list"), "3 photo(s)")

	// All edited in place: one question, one answer.
	for i, name := range []string{"P1000001.jpg", "P1000002.jpg"} {
		save(t, filepath.Join(web, name), shot(t, 900, 600, uint8(20+40*i), date))
	}
	save(t, scan, plainJPEG(t, 900, 600, 130))
	out := p.run("ra\n", "push", web)
	wantAll(t, out, "same camera, same second, same file number", "Replaces “scan” (same place in the master folder, other content)")
	if n := strings.Count(out, "Answer:"); n != 1 {
		t.Errorf("%d questions:\n%s", n, out)
	}
	wantAll(t, p.run("", "list"), "3 photo(s)")
	if out := p.run("", "push", web); strings.Count(out, "nothing to send") != 3 {
		t.Errorf("second push:\n%s", out)
	}
}

// The size added to the names of the exports is not the number of the shot: the photos of a burst
// never replace each other.
func TestPushBurstWithSizesInTheNames(t *testing.T) {
	p := photographer{t, startGallery(t), t.TempDir()}
	dir := t.TempDir()
	const date = "2026:05:01 10:00:00"
	for i, name := range []string{"P1000001-2048.jpg", "P1000002-2048.jpg"} {
		save(t, filepath.Join(dir, name), shot(t, 900, 600, uint8(10+40*i), date))
	}
	for i, name := range []string{"IMG_1234-2048.jpg", "IMG_1235-2048.jpg"} {
		save(t, filepath.Join(dir, name), shot(t, 900, 600, uint8(90+40*i), "2026:05:01 11:00:00"))
	}
	p.run("", "push", filepath.Join(dir, "P1000001-2048.jpg"))
	p.run("", "push", "--replace", filepath.Join(dir, "P1000002-2048.jpg"))
	wantAll(t, p.run("", "list"), "2 photo(s)")
	p.run("", "push", filepath.Join(dir, "IMG_1234-2048.jpg"))
	if out, err := p.try("", "push", "--replace", filepath.Join(dir, "IMG_1235-2048.jpg")); err == nil || !strings.Contains(out, "cannot tell for sure") {
		t.Errorf("doubt: %v\n%s", err, out)
	}
	wantAll(t, p.run("n\n", "push", filepath.Join(dir, "IMG_1235-2048.jpg")), "created")
	wantAll(t, p.run("", "list"), "4 photo(s)")
}
