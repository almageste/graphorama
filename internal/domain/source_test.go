package domain

import (
	"errors"
	"strings"
	"testing"
)

func digestOf(c string) string { return "sha256:" + strings.Repeat(c, 64) }

func TestNewMasterFolder(t *testing.T) {
	if m, err := NewMasterFolder(MasterFolder{Name: "  Disk   1 "}); err != nil || m.Name != "Disk 1" {
		t.Errorf("%q, %v", m.Name, err)
	}
	for _, name := range []string{" ", strings.Repeat("a", MaxMasterName+1), "a\x00b", "a\u202eb"} {
		if _, err := NewMasterFolder(MasterFolder{Name: name}); !errors.Is(err, ErrInvalidMasterName) {
			t.Errorf("%q: %v", name, err)
		}
	}
}

func TestNewPhotoSource(t *testing.T) {
	source := func(l SourceLocation) PhotoSource {
		return PhotoSource{ExportDigest: digestOf("a"), OriginalDigest: digestOf("b"), Locations: []SourceLocation{l}}
	}
	for _, tc := range []struct {
		name string
		s    PhotoSource
		ok   bool
	}{
		{"in a master folder", source(SourceLocation{Kind: SourceExport, Master: "m", Path: "2026/lac d'été.jpg"}), true},
		{"elsewhere", source(SourceLocation{Kind: SourceOriginal, Path: "/home/lou/lac.jpg"}), true},
		{"name starting with dots", source(SourceLocation{Kind: SourceExport, Master: "m", Path: "..lac.jpg"}), true},
		{"outside its master folder", source(SourceLocation{Kind: SourceExport, Master: "m", Path: "../lac.jpg"}), false},
		{"hidden way out", source(SourceLocation{Kind: SourceExport, Master: "m", Path: "a/../../lac.jpg"}), false},
		{"absolute in a master folder", source(SourceLocation{Kind: SourceExport, Master: "m", Path: "/lac.jpg"}), false},
		{"without a path", source(SourceLocation{Kind: SourceExport}), false},
		{"path too long", source(SourceLocation{Kind: SourceExport, Path: "/" + strings.Repeat("a", MaxSourcePath)}), false},
		{"control character", source(SourceLocation{Kind: SourceExport, Path: "/a\x1b[2J"}), false},
		{"unknown kind", source(SourceLocation{Kind: "x", Path: "/a"}), false},
		{"without a digest", PhotoSource{ExportDigest: digestOf("a")}, false},
	} {
		if _, err := NewPhotoSource(tc.s); (err == nil) != tc.ok || (err != nil && !errors.Is(err, ErrInvalidSource)) {
			t.Errorf("%s: %v", tc.name, err)
		}
	}
}

func TestPhotoSourceAfter(t *testing.T) {
	old := PhotoSource{ExportDigest: digestOf("a"), OriginalDigest: digestOf("b"), Locations: []SourceLocation{
		{Kind: SourceExport, Master: "disk", Path: "lac.jpg"}, {Kind: SourceOriginal, Master: "disk", Path: "lac.rw2"}}}
	// New export of the same RAW, from the NAS: the disk still holds the original, no longer the export.
	s := PhotoSource{ExportDigest: digestOf("c"), OriginalDigest: digestOf("b"), Locations: []SourceLocation{
		{Kind: SourceExport, Master: "nas", Path: "lac.jpg"}, {Kind: SourceOriginal, Master: "nas", Path: "lac.rw2"}}}.After(old)
	if e, o := s.Of(SourceExport), s.Of(SourceOriginal); len(e) != 1 || e[0].Master != "nas" || len(o) != 2 || o[1].Master != "disk" {
		t.Errorf("%+v", s.Locations)
	}
	// Pushed again from a folder without the RAW: its places are not lost.
	alone := PhotoSource{ExportDigest: digestOf("d"), OriginalDigest: digestOf("d"), Locations: []SourceLocation{
		{Kind: SourceExport, Path: "/tmp/lac.jpg"}, {Kind: SourceOriginal, Path: "/tmp/lac.jpg"}}}.After(s)
	if e, o := alone.Of(SourceExport), alone.Of(SourceOriginal); len(e) != 1 || len(o) != 2 || alone.OriginalDigest != digestOf("b") {
		t.Errorf("original forgotten: %+v", alone)
	}
	if again := s.After(s); len(again.Locations) != 3 {
		t.Errorf("same places repeated: %+v", again.Locations)
	}
}
