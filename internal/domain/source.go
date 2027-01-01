package domain

import (
	"errors"
	"fmt"
	"path"
	"slices"
	"strings"
	"time"
	"unicode/utf8"
)

// Master folders and record of the uploads (F-86, F-87): where the originals of the photos online
// are, on disks that are not always plugged in. None of this is ever public.

const (
	// MaxMasterName bounds the name of a master folder.
	MaxMasterName = 60
	// MaxSourcePath bounds the path of a recorded file, in bytes (limit of Linux).
	MaxSourcePath = 4096
)

var (
	// ErrInvalidMasterName: empty, too long or with control characters.
	ErrInvalidMasterName = errors.New("name of the master folder empty or invalid")
	// ErrInvalidSource: unknown kind of file, empty or outgoing path, missing digest.
	ErrInvalidSource = errors.New("invalid record of the source of a photo")
)

// MasterFolderID identifies a master folder. The folder itself holds it, in “.graphorama/”.
type MasterFolderID string

// MasterFolder is a folder where the photographer keeps the originals and their exports.
type MasterFolder struct {
	ID          MasterFolderID
	PortfolioID PortfolioID
	Name        string
	CreatedAt   time.Time
}

// NewMasterFolder checks a master folder.
func NewMasterFolder(m MasterFolder) (MasterFolder, error) {
	m.Name = strings.Join(strings.Fields(m.Name), " ")
	if m.Name == "" || utf8.RuneCountInString(m.Name) > MaxMasterName || CheckText(m.Name, false) != nil {
		return m, ErrInvalidMasterName
	}
	return m, nil
}

// SourceKind tells the two files of a photo apart.
type SourceKind string

const (
	// SourceExport is the file that was pushed.
	SourceExport SourceKind = "export"
	// SourceOriginal is the RAW or the image it comes from; the pushed file itself without another one.
	SourceOriginal SourceKind = "original"
)

// SourceLocation is a place where a file of a photo was seen.
type SourceLocation struct {
	Kind SourceKind
	// Master is the master folder; empty: the file was outside of them, and Path is absolute.
	Master MasterFolderID
	// Path is relative to the master folder, with “/” separators.
	Path      string
	CheckedAt time.Time
}

// SamePlace tells whether two locations designate the same file.
func (l SourceLocation) SamePlace(o SourceLocation) bool {
	return l.Kind == o.Kind && l.Master == o.Master && l.Path == o.Path
}

// PhotoSource records where a photo online comes from (F-87).
type PhotoSource struct {
	PhotoID     PhotoID
	PortfolioID PortfolioID
	// ExportDigest and OriginalDigest are SHA-256 digests (“sha256:…”).
	ExportDigest, OriginalDigest string
	// SpecDigest is the digest of the description file at the last push; empty: there was none.
	SpecDigest string
	PushedAt   time.Time
	// Locations: a file can be in several places (a NAS and the disk that serves as its copy).
	Locations []SourceLocation
}

// NewPhotoSource checks a record.
func NewPhotoSource(s PhotoSource) (PhotoSource, error) {
	for i, d := range []string{s.ExportDigest, s.OriginalDigest, s.SpecDigest} {
		if i == 2 && d == "" {
			continue
		}
		if !strings.HasPrefix(d, "sha256:") || len(d) != len("sha256:")+64 || CheckText(d, false) != nil {
			return s, fmt.Errorf("digest %.80q: %w", d, ErrInvalidSource)
		}
	}
	for _, l := range s.Locations {
		if l.Kind != SourceExport && l.Kind != SourceOriginal {
			return s, fmt.Errorf("kind %.20q: %w", l.Kind, ErrInvalidSource)
		}
		if l.Path == "" || len(l.Path) > MaxSourcePath || CheckText(l.Path, false) != nil {
			return s, fmt.Errorf("path %.80q: %w", l.Path, ErrInvalidSource)
		}
		// Relative to the master folder, and inside it.
		if l.Master != "" && (path.IsAbs(l.Path) || path.Clean(l.Path) != l.Path || l.Path == ".." || strings.HasPrefix(l.Path, "../")) {
			return s, fmt.Errorf("path %.80q outside the master folder: %w", l.Path, ErrInvalidSource)
		}
	}
	return s, nil
}

// OriginalIsExport: no other file was found, the pushed file was taken as the original.
func (s PhotoSource) OriginalIsExport() bool { return s.OriginalDigest == s.ExportDigest }

// Of returns the locations of a kind of file.
func (s PhotoSource) Of(kind SourceKind) []SourceLocation {
	var out []SourceLocation
	for _, l := range s.Locations {
		if l.Kind == kind {
			out = append(out, l)
		}
	}
	return out
}

// After completes a new record with the former one: the other places of a file whose content did
// not change are kept, those of the former content are forgotten. An original already known is not
// replaced by an export pushed from a folder where it was not found.
func (s PhotoSource) After(old PhotoSource) PhotoSource {
	if s.OriginalIsExport() && !old.OriginalIsExport() {
		s.OriginalDigest, s.Locations = old.OriginalDigest, s.Of(SourceExport)
	}
	same := map[SourceKind]bool{SourceExport: s.ExportDigest == old.ExportDigest, SourceOriginal: s.OriginalDigest == old.OriginalDigest}
	s.Locations = slices.Clone(s.Locations)
	for _, l := range old.Locations {
		if same[l.Kind] && !slices.ContainsFunc(s.Locations, l.SamePlace) {
			s.Locations = append(s.Locations, l)
		}
	}
	return s
}
