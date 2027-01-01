package main

import (
	"bytes"
	"cmp"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/almageste/graphorama/internal/adapters/exif"
	"github.com/almageste/graphorama/internal/adapters/sidecar"
	"github.com/almageste/graphorama/internal/app"
	"github.com/almageste/graphorama/internal/domain"
)

// maxSource bounds the size of an export read into memory (a 100 MP 16-bit TIFF takes 600 MB).
const maxSource = 1 << 30

var (
	imageExts = []string{".jpg", ".jpeg", ".tif", ".tiff", ".png"}
	// rawExts: common raw formats (Panasonic, Canon, Nikon, Sony, Olympus, Fujifilm,
	// Pentax, Samsung, Leica, Adobe).
	rawExts = []string{".rw2", ".raw", ".cr2", ".cr3", ".crw", ".nef", ".nrw", ".arw", ".srf", ".sr2", ".orf",
		".raf", ".pef", ".srw", ".rwl", ".dng", ".3fr", ".iiq", ".x3f"}
	// darktable numbers duplicates: P1010234_01.jpg comes from P1010234.RW2.
	duplicateSuffix = regexp.MustCompile(`_\d{2}$`)
)

func hasExt(name string, exts []string) bool {
	return slices.Contains(exts, strings.ToLower(filepath.Ext(name)))
}

// expandSources replaces each folder with its images (without going into subfolders).
func expandSources(args []string) ([]string, error) {
	var out []string
	for _, a := range args {
		fi, err := os.Stat(a)
		if err != nil {
			return nil, err
		}
		if !fi.IsDir() {
			if !hasExt(a, imageExts) {
				return nil, fmt.Errorf("%s: %w", a, app.ErrUnsupportedImage)
			}
			out = append(out, a)
			continue
		}
		entries, err := os.ReadDir(a)
		if err != nil {
			return nil, err
		}
		n := len(out)
		for _, en := range entries {
			if en.Type().IsRegular() && hasExt(en.Name(), imageExts) && !strings.HasPrefix(en.Name(), ".") {
				out = append(out, filepath.Join(a, en.Name()))
			}
		}
		if len(out) == n {
			return nil, fmt.Errorf("%s: no JPEG, TIFF or PNG image", a)
		}
	}
	return out, nil
}

// loadSource reads an export and its description file, and finds its originals.
func loadSource(path string) (app.PushSource, error) { return loadSourceFor(path, loadOptions{}) }

// loadOptions are for the files found through the record (F-90).
type loadOptions struct {
	// noSpec leaves the description file out.
	noSpec bool
	// specOf is the export whose description file is read; empty: that of the export itself.
	specOf string
	// missingOriginals accepts originals that are not there: their disk is perhaps not plugged in.
	missingOriginals bool
}

func loadSourceFor(path string, o loadOptions) (app.PushSource, error) {
	fi, err := os.Stat(path)
	if err != nil {
		return app.PushSource{}, err
	}
	if fi.Size() > maxSource {
		return app.PushSource{}, fmt.Errorf("%s: over 1 GB", path)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return app.PushSource{}, err
	}
	specPath := ""
	if !o.noSpec {
		specPath = findSidecar(cmp.Or(o.specOf, path))
	}
	src := app.PushSource{Name: filepath.Base(path), Data: data, NoSpec: specPath == ""}
	if specPath != "" {
		raw, err := os.ReadFile(specPath)
		if err != nil {
			return src, err
		}
		if src.Spec, err = sidecar.Parse(raw); err != nil {
			return src, fmt.Errorf("%s: %w", specPath, err)
		}
		if src.SpecDigest, err = app.DigestOf(bytes.NewReader(raw)); err != nil {
			return src, err
		}
	}
	var originals []string
	if len(src.Spec.Originals) > 0 {
		base := filepath.Dir(specPath)
		for _, o := range src.Spec.Originals {
			if !filepath.IsAbs(o) {
				o = filepath.Join(base, o)
			}
			originals = append(originals, o)
		}
	} else {
		originals = findOriginals(path)
	}
	for _, name := range originals {
		f, err := originalFile(name)
		if o.missingOriginals && errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return src, err
		}
		src.Originals = append(src.Originals, f)
	}
	return src, nil
}

func originalFile(path string) (app.OriginalFile, error) {
	fi, err := os.Stat(path)
	if err != nil {
		return app.OriginalFile{}, fmt.Errorf("original: %w", err)
	}
	if !fi.Mode().IsRegular() {
		return app.OriginalFile{}, fmt.Errorf("original %s: not a file", path)
	}
	return app.OriginalFile{Name: filepath.Base(path), Path: path, Size: fi.Size(),
		Open: func() (io.ReadCloser, error) { return os.Open(path) }}, nil
}

// findPlaces fills in where the export and its original are (F-87). The original is the file named
// by the description file, or the RAW of the same name; without a RAW, the image of the same name
// in the parent folder, if it is the same shot; otherwise the pushed file itself.
func findPlaces(src *app.PushSource, path string, masters, paths map[domain.MasterFolderID]string) (err error) {
	if src.Place, err = locate(path, masters, paths); err != nil {
		return err
	}
	src.Original = nil
	for _, o := range src.Originals {
		if !strings.EqualFold(filepath.Ext(o.Name), ".xmp") {
			src.Original = &o
			break
		}
	}
	if src.Original == nil {
		if p := findOriginalImage(path, src.Data); p != "" {
			o, err := originalFile(p)
			if err != nil {
				return err
			}
			src.Original = &o
		}
	}
	if o := src.Original; o != nil {
		if o.Place, err = locate(o.Path, masters, paths); err != nil {
			return err
		}
		if o.Place == src.Place {
			src.Original = nil
		}
	}
	return nil
}

// findOriginalImage looks in the parent folder for the image an export comes from, for a
// photographer without RAW files: same name, same camera, same second.
func findOriginalImage(path string, data []byte) string {
	meta, err := exif.Reader{}.Read(data)
	if err != nil || meta.TakenAt == nil || meta.Technical.Camera == "" {
		return ""
	}
	parent := filepath.Dir(filepath.Dir(path))
	entries, err := os.ReadDir(parent)
	if err != nil {
		return ""
	}
	stems := exportStems(path)
	for _, en := range entries {
		name := en.Name()
		if !en.Type().IsRegular() || !hasExt(name, imageExts) || !slices.Contains(stems, strings.TrimSuffix(name, filepath.Ext(name))) {
			continue
		}
		p := filepath.Join(parent, name)
		if fi, err := en.Info(); err != nil || fi.Size() > maxSource {
			continue
		}
		b, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		m, err := exif.Reader{}.Read(b)
		if err == nil && m.TakenAt != nil && m.Technical.Camera == meta.Technical.Camera &&
			m.TakenAt.Truncate(time.Second).Equal(meta.TakenAt.Truncate(time.Second)) {
			return p
		}
	}
	return ""
}

// exportStems are the names an original can have: that of the export, without its extension nor the
// duplicate suffix of darktable.
func exportStems(path string) []string {
	base := filepath.Base(path)
	stem := strings.TrimSuffix(base, filepath.Ext(base))
	stems := []string{stem}
	if s := duplicateSuffix.ReplaceAllString(stem, ""); s != stem {
		stems = append(stems, s)
	}
	return stems
}

// findSidecar looks for “photo.jpg.yaml”, then “photo.yaml” (and .yml).
func findSidecar(path string) string {
	stem := strings.TrimSuffix(path, filepath.Ext(path))
	for _, c := range []string{path + ".yaml", path + ".yml", stem + ".yaml", stem + ".yml"} {
		if fi, err := os.Stat(c); err == nil && fi.Mode().IsRegular() {
			return c
		}
	}
	return ""
}

// findOriginals finds the RAW of a darktable export and its XMP files: same name (without the “_01”
// duplicate suffix), in the folder of the export or its parent (by default darktable exports into
// “darktable_exported/”).
func findOriginals(path string) []string {
	stems := exportStems(path)
	dir := filepath.Dir(path)
	for _, d := range []string{dir, filepath.Dir(dir)} {
		entries, err := os.ReadDir(d)
		if err != nil {
			continue
		}
		var raws []string
		for _, en := range entries {
			name := en.Name()
			if en.Type().IsRegular() && hasExt(name, rawExts) && slices.Contains(stems, strings.TrimSuffix(name, filepath.Ext(name))) {
				raws = append(raws, filepath.Join(d, name))
			}
		}
		if len(raws) == 0 {
			continue
		}
		var out []string
		for _, raw := range raws {
			out = append(out, raw)
			// XMP from darktable (P1.RW2.xmp, P1.RW2_01.xmp…) or other software (P1.xmp).
			rawBase := filepath.Base(raw)
			rawStem := strings.TrimSuffix(rawBase, filepath.Ext(rawBase))
			for _, en := range entries {
				name := en.Name()
				if !en.Type().IsRegular() || !strings.EqualFold(filepath.Ext(name), ".xmp") {
					continue
				}
				n := strings.TrimSuffix(name, filepath.Ext(name))
				if n == rawBase || n == rawStem || (strings.HasPrefix(n, rawBase+"_") && duplicateSuffix.MatchString(n)) {
					out = append(out, filepath.Join(d, name))
				}
			}
		}
		slices.Sort(out)
		return slices.Compact(out)
	}
	return nil
}
