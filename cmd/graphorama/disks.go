package main

import (
	"context"
	"encoding/json"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/almageste/graphorama/internal/adapters/exif"
	"github.com/almageste/graphorama/internal/app"
	"github.com/almageste/graphorama/internal/domain"
)

// exifHead is enough to hold the shooting data of a JPEG, at the start of the file.
const exifHead = 256 << 10

// disks reads the files of the photographer (F-89), in the master folders plugged in and elsewhere.
// It remembers the digests and the shooting dates it computed, as long as the size and the date of
// the file do not change: reading tens of thousands of photos again each time would take hours.
type disks struct {
	known map[domain.MasterFolderID]string // names, known to the server
	roots map[domain.MasterFolderID]string // paths of those plugged in
	cache map[string]cachedFile
	file  string // where the cache is; empty: nowhere
	dirty bool
}

type cachedFile struct {
	Size    int64      `json:"size"`
	ModTime time.Time  `json:"mod_time"`
	Digest  string     `json:"digest,omitempty"`
	Shot    *time.Time `json:"shot,omitempty"`
	NoShot  bool       `json:"no_shot,omitempty"`
}

var _ app.SourceFiles = (*disks)(nil)

func (e env) disks(known map[domain.MasterFolderID]string) *disks {
	d := &disks{known: known, roots: map[domain.MasterFolderID]string{}, cache: map[string]cachedFile{}}
	for id, dir := range e.masterPaths() {
		if known[id] != "" && pluggedIn(dir, id) {
			d.roots[id] = dir
		}
	}
	if e.configDir != "" {
		d.file = filepath.Join(e.configDir, "files.json")
		if b, err := os.ReadFile(d.file); err == nil && json.Unmarshal(b, &d.cache) != nil {
			d.cache = map[string]cachedFile{} // damaged: computed again
		}
	}
	return d
}

func (d *disks) save() error {
	if d.file == "" || !d.dirty {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(d.file), 0o700); err != nil {
		return err
	}
	return writeJSONFile(d.file, d.cache)
}

func (d *disks) Plugged() []domain.MasterFolderID {
	var out []domain.MasterFolderID
	for id := range d.roots {
		out = append(out, id)
	}
	slices.SortFunc(out, func(a, b domain.MasterFolderID) int { return strings.Compare(d.known[a], d.known[b]) })
	return out
}

// path is the full path of a file on this computer; empty if its master folder is not plugged in.
func (d *disks) path(l domain.SourceLocation) string {
	if l.Master == "" {
		return filepath.FromSlash(l.Path)
	}
	root := d.roots[l.Master]
	if root == "" {
		return ""
	}
	return filepath.Join(root, filepath.FromSlash(l.Path))
}

func (d *disks) Locate(l domain.SourceLocation) domain.SourceLocation {
	path := d.path(l)
	if path == "" {
		return l
	}
	if found, err := locate(path, d.known, d.roots); err == nil && found.Master != "" && d.roots[found.Master] != "" {
		l.Master, l.Path = found.Master, found.Path
	}
	return l
}

// entry returns what is remembered of a file, nothing if it changed since.
func (d *disks) entry(l domain.SourceLocation) (key, path string, c cachedFile, err error) {
	path = d.path(l)
	if path == "" {
		return "", "", c, fs.ErrNotExist
	}
	fi, err := os.Stat(path)
	if err != nil {
		return "", path, c, err
	}
	if !fi.Mode().IsRegular() {
		return "", path, c, fs.ErrNotExist
	}
	key = string(l.Master) + ":" + l.Path
	c = d.cache[key]
	if c.Size != fi.Size() || !c.ModTime.Equal(fi.ModTime()) {
		c = cachedFile{Size: fi.Size(), ModTime: fi.ModTime()}
	}
	return key, path, c, nil
}

func (d *disks) Stat(ctx context.Context, l domain.SourceLocation) (app.FileState, error) {
	if err := ctx.Err(); err != nil {
		return app.FileState{}, err
	}
	key, path, c, err := d.entry(l)
	if err != nil {
		return app.FileState{}, err
	}
	if c.Digest == "" {
		f, err := os.Open(path)
		if err != nil {
			return app.FileState{}, err
		}
		defer f.Close()
		if c.Digest, err = app.DigestOf(f); err != nil {
			return app.FileState{}, err
		}
		d.cache[key], d.dirty = c, true
	}
	return app.FileState{Digest: c.Digest, ModTime: c.ModTime}, nil
}

func (d *disks) Shot(ctx context.Context, l domain.SourceLocation) (*time.Time, error) {
	if err := ctx.Err(); err != nil || !hasExt(l.Path, imageExts) {
		return nil, err
	}
	key, path, c, err := d.entry(l)
	if err != nil {
		return nil, err
	}
	if c.Shot == nil && !c.NoShot {
		f, err := os.Open(path)
		if err != nil {
			return nil, err
		}
		defer f.Close()
		size := int64(exifHead)
		if hasExt(l.Path, []string{".tif", ".tiff"}) {
			size = maxSource // the shooting data can be at the end
		}
		head, err := io.ReadAll(io.LimitReader(f, size))
		if err != nil {
			return nil, err
		}
		if meta, err := (exif.Reader{}).Read(head); err == nil {
			c.Shot = meta.TakenAt
		}
		c.NoShot = c.Shot == nil
		d.cache[key], d.dirty = c, true
	}
	return c.Shot, nil
}

func (d *disks) Photos(ctx context.Context, m domain.MasterFolderID) ([]string, error) {
	root := d.roots[m]
	var out []string
	err := filepath.WalkDir(root, func(path string, en fs.DirEntry, err error) error {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err != nil {
			if path == root {
				return err
			}
			return nil // a folder of the system that cannot be read does not stop the search
		}
		name := en.Name()
		if en.IsDir() {
			if path == root {
				return nil
			}
			if strings.HasPrefix(name, ".") {
				return filepath.SkipDir
			}
			for _, other := range d.roots {
				if path == other {
					return filepath.SkipDir // another master folder
				}
			}
			return nil
		}
		if strings.HasPrefix(name, ".") || !(hasExt(name, imageExts) || hasExt(name, rawExts)) {
			return nil
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		out = append(out, filepath.ToSlash(rel))
		return nil
	})
	return out, err
}

func (d *disks) Original(_ context.Context, export domain.SourceLocation) (*domain.SourceLocation, error) {
	path := d.path(export)
	src, err := loadSource(path)
	if err != nil {
		return nil, err
	}
	if err := findPlaces(&src, path, d.known, d.roots); err != nil || src.Original == nil {
		return nil, err
	}
	return &src.Original.Place, nil
}

func (d *disks) Spec(_ context.Context, export domain.SourceLocation) (app.FileState, error) {
	path := findSidecar(d.path(export))
	if path == "" {
		return app.FileState{}, nil
	}
	f, err := os.Open(path)
	if err != nil {
		return app.FileState{}, err
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		return app.FileState{}, err
	}
	digest, err := app.DigestOf(f)
	return app.FileState{Digest: digest, ModTime: fi.ModTime()}, err
}
