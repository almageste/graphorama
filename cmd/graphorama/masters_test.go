package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/binary"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/almageste/graphorama/internal/adapters/system"
	"github.com/almageste/graphorama/internal/config"
)

// photographer runs the command from one computer, with its own configuration folder.
type photographer struct {
	t      *testing.T
	server galleryServer
	config string
}

func (p photographer) try(stdin string, args ...string) (string, error) {
	p.t.Helper()
	vars := map[string]string{"GRAPHORAMA_URL": p.server.url, "GRAPHORAMA_TOKEN": p.server.token}
	var out bytes.Buffer
	err := run(context.Background(), args, env{
		lookup: config.Lookup(func(k string) (string, bool) { v, ok := vars[k]; return v, ok }),
		stdin:  bufio.NewReader(strings.NewReader(stdin)), stdout: &out, stderr: &out, clock: system.Clock{}, configDir: p.config,
	})
	return out.String(), err
}

func (p photographer) run(stdin string, args ...string) string {
	p.t.Helper()
	out, err := p.try(stdin, args...)
	if err != nil {
		p.t.Fatalf("%q: %v\n%s", args, err, out)
	}
	return out
}

func wantAll(t *testing.T, out string, wants ...string) {
	t.Helper()
	for _, w := range wants {
		if !strings.Contains(out, w) {
			t.Errorf("missing %q in:\n%s", w, out)
		}
	}
}

func save(t *testing.T, path string, data []byte) string {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

// shot is a JPEG with a camera and a shooting date.
func shot(t *testing.T, w, h int, tint uint8, date string) []byte {
	t.Helper()
	le := binary.LittleEndian
	entry := func(tag, kind uint16, n, v uint32) []byte {
		b := le.AppendUint16(le.AppendUint16(nil, tag), kind)
		return le.AppendUint32(le.AppendUint32(b, n), v)
	}
	b := []byte("Exif\x00\x00II*\x00\x08\x00\x00\x00")
	b = le.AppendUint16(b, 2)
	b = append(b, entry(0x0110, 2, 8, 38)...) // Model, after this directory (8 + 2 + 24 + 4)
	b = append(b, entry(0x8769, 4, 1, 46)...) // EXIF directory
	b = le.AppendUint32(b, 0)
	b = append(b, "DC-TEST\x00"...)
	b = le.AppendUint16(b, 1)
	b = append(b, entry(0x9003, 2, 20, 64)...) // DateTimeOriginal
	b = le.AppendUint32(b, 0)
	b = append(b, date+"\x00"...)
	jpg := plainJPEG(t, w, h, tint)
	out := append([]byte{0xFF, 0xD8, 0xFF, 0xE1, byte((len(b) + 2) >> 8), byte(len(b) + 2)}, b...)
	return append(out, jpg[2:]...)
}

// The path of a photographer: two disks, one unplugged, a move, a copy, and no path on the site.
func TestMasterFoldersAndWhere(t *testing.T) {
	laptop := photographer{t, startGallery(t), t.TempDir()}
	root, err := realPath(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	disk := filepath.Join(root, "disk")
	save(t, filepath.Join(disk, "Alps", "P1.RW2"), []byte("raw"))
	export := save(t, filepath.Join(disk, "Alps", "exported", "P1.jpg"), plainJPEG(t, 900, 600, 10))
	save(t, filepath.Join(disk, "Alps", "exported", "P1.yaml"), []byte("id: lake\ntitle: Lake\n"))

	wantAll(t, laptop.run("", "master", "list"), "No master folder")
	wantAll(t, laptop.run("", "master", "add", "Disk 1", disk), "✓ master folder “Disk 1”")
	wantAll(t, laptop.run("", "push", export), "Original: Disk 1: Alps/P1.RW2")
	wantAll(t, laptop.run("", "where", "lake"), "“Lake” (lake), pushed on", "Original\n  Disk 1: Alps/P1.RW2\n",
		"here: "+filepath.Join(disk, "Alps", "P1.RW2"), "Export\n  Disk 1: Alps/exported/P1.jpg\n", "checked on")
	wantAll(t, laptop.run("", "master", "list"), "Disk 1", "plugged in", disk)

	// Another mount point: a push recognizes the disk by itself.
	moved := filepath.Join(root, "renamed")
	if err := os.Rename(disk, moved); err != nil {
		t.Fatal(err)
	}
	wantAll(t, laptop.run("", "master", "list"), "not plugged in")
	if out := laptop.run("", "where", "lake"); !strings.Contains(out, "Disk 1: Alps/P1.RW2") || strings.Contains(out, "here:") {
		t.Errorf("unplugged:\n%s", out)
	}
	wantAll(t, laptop.run("", "push", filepath.Join(moved, "Alps", "exported", "P1.jpg")), "Original: Disk 1: Alps/P1.RW2")
	if out, err := laptop.try("", "master", "add", "Disk 1", moved); err == nil || !strings.Contains(err.Error(), "--moved") {
		t.Errorf("no answer: %v\n%s", err, out)
	}
	wantAll(t, laptop.run("m\n", "master", "add", "Disk 1", moved), "“Disk 1” is now in "+moved)
	wantAll(t, laptop.run("", "where", "lake"), "here: "+filepath.Join(moved, "Alps", "P1.RW2"))
	// A path is only given for a file that is there.
	raw := filepath.Join(moved, "Alps", "P1.RW2")
	if err := os.Rename(raw, raw+".away"); err != nil {
		t.Fatal(err)
	}
	wantAll(t, laptop.run("", "where", "lake"), "Disk 1: Alps/P1.RW2\n    no longer there")
	if err := os.Rename(raw+".away", raw); err != nil {
		t.Fatal(err)
	}

	// A copy with its identifier, while the first disk is there: a second master folder.
	nas := filepath.Join(root, "nas")
	if err := os.CopyFS(nas, os.DirFS(moved)); err != nil {
		t.Fatal(err)
	}
	wantAll(t, laptop.run("", "master", "add", "NAS", nas), "Copy of “Disk 1”", "✓ master folder “NAS”")
	laptop.run("", "push", filepath.Join(nas, "Alps", "exported", "P1.jpg"))
	wantAll(t, laptop.run("", "where", "lake"), "Disk 1: Alps/P1.RW2", "NAS: Alps/P1.RW2")

	// Another computer: the same disk, whose path is not known there.
	desktop := photographer{t, laptop.server, t.TempDir()}
	wantAll(t, desktop.run("", "master", "list"), "not on this computer")
	wantAll(t, desktop.run("", "master", "add", "Disk 1", moved, "--moved"), "is now in")

	// Same name, other folder: refused, and nothing is left behind.
	other := filepath.Join(root, "other")
	save(t, filepath.Join(other, "x.txt"), nil)
	if _, err := laptop.try("", "master", "add", "nas", other); err == nil {
		t.Error("duplicate name accepted")
	}
	if _, err := os.Stat(filepath.Join(other, markerDir)); err == nil {
		t.Error("identifier written for a refused master folder")
	}
	wantAll(t, laptop.run("", "master", "add", "Archive", nas), "“Archive”, formerly “NAS”")

	// Nothing about the disks on the site.
	for _, page := range []string{"/", "/photos/lake", "/feed.xml", "/sitemap.xml"} {
		res, err := http.Get(laptop.server.url + page)
		if err != nil {
			t.Fatal(err)
		}
		b, _ := io.ReadAll(res.Body)
		res.Body.Close()
		for _, secret := range []string{"P1.RW2", "P1.jpg", "Disk 1", "Archive", "Alps", root} {
			if bytes.Contains(b, []byte(secret)) {
				t.Errorf("%s shows %q", page, secret)
			}
		}
	}

	wantAll(t, laptop.run("n\n", "master", "remove", "archive"), "1 photo(s)", "Cancelled")
	wantAll(t, laptop.run("", "master", "remove", "--yes", "archive"), "forgotten")
	if out := laptop.run("", "where", "lake"); strings.Contains(out, "Archive") {
		t.Errorf("place of a forgotten master folder:\n%s", out)
	}
	if _, err := os.Stat(filepath.Join(nas, "Alps", "P1.RW2")); err != nil {
		t.Error("master remove touched the files")
	}
	if _, err := laptop.try("", "master", "remove", "--yes", "unknown"); err == nil {
		t.Error("unknown master folder removed")
	}
}

// A photographer without RAW files: the original is a JPEG, or the pushed file itself.
func TestWhereWithJPEGOnly(t *testing.T) {
	p := photographer{t, startGallery(t), t.TempDir()}
	dir, err := realPath(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	const date = "2026:05:01 10:00:00"
	save(t, filepath.Join(dir, "sea.jpg"), shot(t, 1200, 800, 40, date))
	sea := save(t, filepath.Join(dir, "web", "sea.jpg"), shot(t, 900, 600, 60, date))
	save(t, filepath.Join(dir, "sand.jpg"), shot(t, 1200, 800, 80, "2026:05:01 10:00:07"))
	sand := save(t, filepath.Join(dir, "web", "sand.jpg"), shot(t, 900, 600, 100, date))

	wantAll(t, p.run("", "push", sea), "Original: "+filepath.ToSlash(filepath.Join(dir, "sea.jpg"))+" (outside the master folders)")
	// Same name, but another shot: not the original.
	wantAll(t, p.run("", "push", "--new", sand), "Original: the pushed file itself, "+filepath.ToSlash(sand))
	wantAll(t, p.run("", "where", "sand"), "Original: the pushed file itself", filepath.ToSlash(sand))

	// The description file names it: the record follows.
	save(t, filepath.Join(dir, "web", "sand.yaml"), []byte("title: Sand\noriginal: ../sand.jpg\n"))
	p.run("", "push", sand)
	wantAll(t, p.run("", "where", "sand"), "Original\n  "+filepath.ToSlash(filepath.Join(dir, "sand.jpg")), "Export\n")

	if _, err := p.try("", "where", "nothing"); err == nil {
		t.Error("unknown photo found")
	}
}

// Disks copied to a NAS with their identifiers, one folder each: the photos are on the NAS, whether
// the former disks are still there or not (F-86).
func TestDisksCopiedIntoAMasterFolder(t *testing.T) {
	p := photographer{t, startGallery(t), t.TempDir()}
	root, err := realPath(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	disk, nas := filepath.Join(root, "disk"), filepath.Join(root, "nas")
	save(t, filepath.Join(disk, "P1.RW2"), []byte("raw"))
	save(t, filepath.Join(disk, "lake.jpg"), plainJPEG(t, 900, 600, 10))
	p.run("", "master", "add", "Disk", disk)
	if err := os.CopyFS(filepath.Join(nas, "disk"), os.DirFS(disk)); err != nil {
		t.Fatal(err)
	}
	p.run("", "master", "add", "NAS", nas)
	copied := filepath.Join(nas, "disk", "lake.jpg")
	p.run("", "push", copied)
	wantAll(t, p.run("", "where", "lake"), "NAS: disk/lake.jpg", "here: "+copied)
	if err := os.Rename(disk, disk+" unplugged"); err != nil {
		t.Fatal(err)
	}
	sea := save(t, filepath.Join(nas, "disk", "sea.jpg"), plainJPEG(t, 900, 600, 90))
	p.run("", "push", sea)
	wantAll(t, p.run("", "where", "sea"), "NAS: disk/sea.jpg")

	// Declared itself: a master folder of its own.
	p.run("", "master", "add", "Disk", filepath.Join(nas, "disk"), "--moved")
	p.run("", "push", save(t, filepath.Join(nas, "disk", "hill.jpg"), plainJPEG(t, 900, 600, 150)))
	wantAll(t, p.run("", "where", "hill"), "Disk: hill.jpg")
}

// A whole disk copied onto the root of a NAS that was already declared: its identifier takes the place
// of that of the NAS (F-86).
func TestDiskCopiedOverTheIdentifierOfAnother(t *testing.T) {
	p := photographer{t, startGallery(t), t.TempDir()}
	root, err := realPath(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	disk, nas := filepath.Join(root, "disk"), filepath.Join(root, "nas")
	save(t, filepath.Join(disk, "lake.jpg"), plainJPEG(t, 900, 600, 10))
	sea := save(t, filepath.Join(nas, "sea.jpg"), plainJPEG(t, 900, 600, 90))
	p.run("", "master", "add", "Disk", disk)
	p.run("", "master", "add", "NAS", nas)
	b, err := os.ReadFile(filepath.Join(disk, markerDir, markerFile))
	if err != nil {
		t.Fatal(err)
	}
	save(t, filepath.Join(nas, markerDir, markerFile), b)

	p.run("", "push", sea)
	wantAll(t, p.run("", "where", "sea"), "NAS: sea.jpg")
	wantAll(t, p.run("", "master", "list"), "not plugged in: “Disk” is in its place", `graphorama master add "NAS" "`+nas+`" --copy`)

	// With the disk unplugged, it could be the disk itself, plugged in where the NAS was: its identifier
	// is not replaced without an answer.
	if err := os.Rename(disk, disk+" unplugged"); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"master", "add", "NAS", nas}, {"master", "add", "NAS", nas, "--moved"}} {
		if out, err := p.try("", args...); err == nil {
			t.Errorf("%v accepted:\n%s", args, out)
		}
	}
	if m, err := readMarker(nas); err != nil || m.Name != "Disk" {
		t.Errorf("the identifier changed: %+v, %v", m, err)
	}
	wantAll(t, p.run("c\n", "master", "add", "NAS", nas), "“NAS” has its identifier again")
	if err := os.Rename(disk+" unplugged", disk); err != nil {
		t.Fatal(err)
	}
	out := p.run("", "master", "list")
	if strings.Contains(out, "not plugged in") || strings.Count(out, "plugged in") != 2 {
		t.Errorf("both should be plugged in:\n%s", out)
	}
}
