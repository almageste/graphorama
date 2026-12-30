package app

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"path"
	"slices"
	"strings"
	"time"

	"github.com/almageste/graphorama/internal/domain"
)

// SourceCheck is the result of the comparison of a photo online with the disks (F-89).
type SourceCheck struct {
	Photo RemoteSource
	// Checked: at least one of its files was looked for. False when its disks are all unplugged.
	Checked bool
	// Record is the corrected record; nil without one, or if nothing was checked.
	Record *domain.PhotoSource
	// Added and Removed are the places that changed.
	Added, Removed []domain.SourceLocation
	// Lost are the kinds of files found nowhere: their last known places are kept.
	Lost []domain.SourceKind
	// Changed is the export to push again, because its content or its description file changed.
	Changed            *domain.SourceLocation
	NewExport, NewSpec bool
	// SameShot: the shooting dates confirm that the new export is the same photo.
	SameShot bool
	// SpecOf is the export whose description file is the one to send: another copy than Changed when
	// the image was exported again on one disk and the description edited on another.
	SpecOf *domain.SourceLocation
	// OriginalChanged is an original whose content is not the one the export came from.
	OriginalChanged *domain.SourceLocation
}

// Export is a place of the export seen during the check, or the last known one.
func (c SourceCheck) Export() (domain.SourceLocation, bool) {
	if c.Changed != nil {
		return *c.Changed, true
	}
	if c.Record == nil {
		return domain.SourceLocation{}, false
	}
	list := c.Record.Of(domain.SourceExport)
	if i := slices.IndexFunc(list, func(l domain.SourceLocation) bool { return !l.CheckedAt.IsZero() }); i >= 0 {
		return list[i], true
	}
	return domain.SourceLocation{}, false
}

// CheckSources compares the photos online with the master folders plugged in (F-89). It reads the
// known places first, then looks for the files that are not there by name and by date, and only
// computes the digest of those. Nothing is written: see Apply.
type CheckSources struct {
	Client GalleryClient
	Files  SourceFiles
	// Progress, if given, is called before each photo.
	Progress func(done, total int)
	// Warn, if given, receives the files that could not be read.
	Warn func(error)

	indexes map[domain.MasterFolderID]*photoIndex
}

// photoIndex finds the photos of a master folder by name, then by date if needed.
type photoIndex struct {
	paths    []string
	byName   map[string][]string
	byNumber map[string][]string
	byTitle  map[string][]string
	byDate   map[int64][]string
	undated  []string // images without a shooting date
}

func (uc *CheckSources) Execute(ctx context.Context) ([]SourceCheck, error) {
	photos, err := uc.Client.ListSources(ctx, true)
	if err != nil {
		return nil, err
	}
	out := make([]SourceCheck, 0, len(photos))
	for i, p := range photos {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if uc.Progress != nil {
			uc.Progress(i, len(photos))
		}
		c, err := uc.check(ctx, p)
		if err != nil {
			return nil, fmt.Errorf("“%s”: %w", p.Photo.Title, err)
		}
		out = append(out, c)
	}
	return out, nil
}

// Apply records the results of a check, and returns the photos that could not be corrected.
func (uc *CheckSources) Apply(ctx context.Context, checks []SourceCheck) (map[domain.PhotoID]error, error) {
	var list []domain.PhotoSource
	for _, c := range checks {
		if c.Record != nil {
			rec := *c.Record
			rec.PhotoID = domain.PhotoID(c.Photo.Photo.ID)
			list = append(list, rec)
		}
	}
	return uc.Client.CorrectSources(ctx, list)
}

func (uc *CheckSources) check(ctx context.Context, p RemoteSource) (SourceCheck, error) {
	if p.Source == nil {
		return uc.adopt(ctx, p)
	}
	c := SourceCheck{Photo: p}
	rec := *p.Source
	export, err := uc.places(ctx, p, domain.SourceExport, rec.ExportDigest, false)
	if err != nil {
		return c, err
	}
	original := export
	if !rec.OriginalIsExport() {
		if original, err = uc.places(ctx, p, domain.SourceOriginal, rec.OriginalDigest, false); err != nil {
			return c, err
		}
		c.OriginalChanged = original.changed
		if original.lost {
			if err := uc.followOriginal(ctx, rec.OriginalDigest, export, &original); err != nil {
				return c, err
			}
		}
	}
	c.Checked = export.checked || original.checked
	if !c.Checked {
		return c, nil
	}
	rec.Locations = slices.Clone(export.list)
	for _, l := range original.list {
		l.Kind = domain.SourceOriginal
		rec.Locations = append(rec.Locations, l)
	}
	c.Record = &rec
	for _, l := range rec.Locations {
		if !slices.ContainsFunc(p.Source.Locations, l.SamePlace) {
			c.Added = append(c.Added, l)
		}
	}
	for _, l := range p.Source.Locations {
		if !slices.ContainsFunc(rec.Locations, l.SamePlace) {
			c.Removed = append(c.Removed, l)
		}
	}
	if export.lost {
		c.Lost = append(c.Lost, domain.SourceExport)
	}
	if original.lost && !rec.OriginalIsExport() {
		c.Lost = append(c.Lost, domain.SourceOriginal)
	}
	if export.changed != nil {
		c.Changed, c.NewExport, c.SameShot = export.changed, true, export.sameShot
	}
	return c, uc.checkSpec(ctx, &c, export)
}

// FoundFile is what the disks say about one file of a photo, online or not (F-90).
type FoundFile struct {
	// Place is where the file is; nil: not found.
	Place *domain.SourceLocation
	// Changed: another content is at its place. SameShot: it is another export of the same shot,
	// according to the shooting dates; false: nothing tells.
	Changed, SameShot bool
	// Unplugged: it could be on a disk that is not plugged in.
	Unplugged bool
	// Places are the places to record: seen now if they have a CheckedAt, otherwise the last known.
	Places []domain.SourceLocation
}

// FindFile looks for one file of a photo. The recorded content is preferred to a more recent one.
func (uc *CheckSources) FindFile(ctx context.Context, p RemoteSource, kind domain.SourceKind) (FoundFile, error) {
	digest := p.Source.ExportDigest
	if kind == domain.SourceOriginal {
		digest = p.Source.OriginalDigest
	}
	found, err := uc.places(ctx, p, kind, digest, true)
	out := FoundFile{Unplugged: found.unplugged, Places: found.list}
	switch {
	case err != nil:
	case len(found.seen) > 0:
		out.Place = &found.seen[0].SourceLocation
	case found.changed != nil:
		out.Place, out.Changed, out.SameShot = found.changed, true, found.sameShot
	}
	return out, err
}

// followOriginal looks for a renamed original next to the export, which was perhaps renamed with it.
func (uc *CheckSources) followOriginal(ctx context.Context, digest string, export foundPlaces, original *foundPlaces) error {
	for _, e := range export.seen {
		l, err := uc.Files.Original(ctx, e.SourceLocation)
		if err != nil || l == nil {
			if err != nil {
				if err := uc.warn(ctx, err); err != nil {
					return err
				}
			}
			continue
		}
		st, err := uc.Files.Stat(ctx, *l)
		if err != nil || st.Digest != digest {
			continue
		}
		l.Kind, l.CheckedAt = domain.SourceOriginal, time.Now()
		if original.lost {
			original.list, original.lost = nil, false
		}
		original.list = append(original.list, *l)
	}
	return nil
}

// checkSpec compares the description files next to the export with the pushed one. A copy that was
// not updated since the last push is not a change: pushing it would bring the former texts back.
func (uc *CheckSources) checkSpec(ctx context.Context, c *SourceCheck, export foundPlaces) error {
	places := export.seen
	if export.changed != nil {
		places = append(slices.Clone(places), datedPlace{*export.changed, time.Time{}})
	}
	var pushed time.Time // date of the most recent copy of the pushed description file
	var other *datedPlace
	for _, p := range places {
		st, err := uc.Files.Spec(ctx, p.SourceLocation)
		if err != nil {
			if err := uc.warn(ctx, err); err != nil {
				return err
			}
			continue
		}
		switch {
		case st.Digest == "":
			// Without a description file, the photo keeps its texts (F-88): there is nothing to send.
		case st.Digest == c.Record.SpecDigest:
			if st.ModTime.After(pushed) {
				pushed = st.ModTime
			}
		case other == nil || st.ModTime.After(other.at):
			other = &datedPlace{p.SourceLocation, st.ModTime}
		}
	}
	if pushed.IsZero() && (export.unplugged || c.Record.SpecDigest != "") {
		// The pushed one is on a disk that is not plugged in, or next to a former export.
		pushed = c.Photo.Source.PushedAt
	}
	if other == nil || !other.at.After(pushed) {
		return nil
	}
	c.NewSpec, c.SpecOf = true, &other.SourceLocation
	if c.Changed == nil {
		c.Changed = c.SpecOf
	}
	return nil
}

// adopt gives a record to a photo that has none, if the very file that was published is found.
func (uc *CheckSources) adopt(ctx context.Context, p RemoteSource) (SourceCheck, error) {
	c := SourceCheck{Photo: p}
	digest := p.SourceDigest
	if digest == "" {
		return c, nil
	}
	for _, m := range uc.Files.Plugged() {
		c.Checked = true
		l, err := uc.search(ctx, p, m, domain.SourceExport, digest, nil, true)
		if err != nil {
			return c, err
		}
		if l == nil {
			continue
		}
		if c.Record == nil {
			from, err := uc.Files.Original(ctx, *l)
			if err != nil {
				return c, uc.warn(ctx, err)
			}
			spec, err := uc.Files.Spec(ctx, *l)
			if err != nil {
				return c, uc.warn(ctx, err)
			}
			c.Record = &domain.PhotoSource{ExportDigest: digest, OriginalDigest: digest, SpecDigest: spec.Digest}
			original := *l
			if from != nil {
				st, err := uc.Files.Stat(ctx, *from)
				if err != nil {
					c.Record = nil
					return c, uc.warn(ctx, err)
				}
				original, c.Record.OriginalDigest = *from, st.Digest
			}
			original.Kind, original.CheckedAt = domain.SourceOriginal, time.Now()
			c.Record.Locations = append(c.Record.Locations, original)
		}
		c.Record.Locations = append(c.Record.Locations, *l)
	}
	if c.Record != nil {
		c.Added = c.Record.Locations
	}
	return c, nil
}

// datedPlace is a place with the date of its file.
type datedPlace struct {
	domain.SourceLocation
	at time.Time
}

// foundPlaces is what the disks say about one file of a photo.
type foundPlaces struct {
	checked bool
	// list are the places to record; those seen now have a CheckedAt.
	list []domain.SourceLocation
	// changed is a place whose content is more recent than the one online.
	changed *domain.SourceLocation
	// sameShot: the shooting dates confirm that the changed content is the same photo.
	sameShot bool
	lost     bool
	// seen are the places whose content is the one online.
	seen []datedPlace
	// unplugged: a known place is on a disk that is not plugged in.
	unplugged bool
}

// places looks for a file at its known places, then elsewhere on the disks where it is not. With deep,
// the search is thorough even if another content is at its place.
func (uc *CheckSources) places(ctx context.Context, p RemoteSource, kind domain.SourceKind, digest string, deep bool) (foundPlaces, error) {
	var out foundPlaces
	var kept, gone []domain.SourceLocation
	var seen, other []datedPlace
	var names []string
	plugged := uc.Files.Plugged()
	for _, known := range p.Source.Of(kind) {
		names = append(names, known.Path)
		l := uc.Files.Locate(known)
		unplugged := l.Master != "" && !slices.Contains(plugged, l.Master)
		l.CheckedAt = time.Time{}
		if unplugged {
			kept, out.unplugged = append(kept, l), true
			continue
		}
		st, err := uc.Files.Stat(ctx, l)
		switch {
		case errors.Is(err, fs.ErrNotExist) && l.Master == "":
			kept = append(kept, l) // perhaps the path of another computer
		case errors.Is(err, fs.ErrNotExist):
			out.checked = true
			gone = append(gone, l)
		case err != nil:
			if err := uc.warn(ctx, err); err != nil {
				return out, err
			}
			kept = append(kept, l)
		case st.Digest == digest:
			out.checked = true
			l.CheckedAt = time.Now()
			if !slices.ContainsFunc(seen, func(d datedPlace) bool { return d.SamePlace(l) }) {
				seen = append(seen, datedPlace{l, st.ModTime})
			}
		default:
			out.checked = true
			// Another shot that took the name: the file is no longer there.
			taken, err := uc.Files.Shot(ctx, l)
			if err != nil {
				if err := uc.warn(ctx, err); err != nil {
					return out, err
				}
			}
			if taken != nil && p.TakenAt != nil && !sameSecond(*taken, *p.TakenAt) {
				gone = append(gone, l)
				continue
			}
			other = append(other, datedPlace{l, st.ModTime})
		}
	}
	for _, m := range plugged {
		if slices.ContainsFunc(seen, func(d datedPlace) bool { return d.Master == m }) {
			continue
		}
		out.checked = true
		l, err := uc.search(ctx, p, m, kind, digest, names, len(gone) > 0 || (deep && len(other) > 0))
		if err != nil {
			return out, err
		}
		if l != nil {
			st, err := uc.Files.Stat(ctx, *l)
			if err != nil {
				return out, err
			}
			seen = append(seen, datedPlace{*l, st.ModTime})
		}
	}
	out.seen = seen
	var last *datedPlace
	for i, d := range seen {
		out.list = append(out.list, d.SourceLocation)
		if last == nil || d.at.After(last.at) {
			last = &seen[i]
		}
	}
	// Another content at a known place: a more recent one is a change to push, an older one is a copy
	// that was not updated.
	for i, d := range other {
		if last != nil && !d.at.After(last.at) {
			continue
		}
		last, out.changed = &other[i], &other[i].SourceLocation
	}
	if out.changed != nil && p.TakenAt != nil {
		taken, err := uc.Files.Shot(ctx, *out.changed)
		out.sameShot = err == nil && taken != nil
	}
	out.list = append(out.list, kept...)
	if out.changed != nil && !slices.ContainsFunc(out.list, out.changed.SamePlace) {
		out.list = append(out.list, *out.changed)
	}
	if len(out.list) == 0 {
		// Found nowhere: the last known places remain the best clue.
		out.list, out.lost = gone, len(gone) > 0
	}
	return out, nil
}

// search looks for a file in a master folder: same name, same number, or same shooting date if
// deep. It returns nil if no candidate has the right content.
func (uc *CheckSources) search(ctx context.Context, p RemoteSource, m domain.MasterFolderID, kind domain.SourceKind, digest string, names []string, deep bool) (*domain.SourceLocation, error) {
	ix, err := uc.index(ctx, m)
	if err != nil {
		return nil, err
	}
	tried := map[string]bool{}
	try := func(paths []string) (*domain.SourceLocation, error) {
		for _, c := range paths {
			if tried[c] {
				continue
			}
			tried[c] = true
			l := domain.SourceLocation{Kind: kind, Master: m, Path: c}
			st, err := uc.Files.Stat(ctx, l)
			if err != nil {
				if err := uc.warn(ctx, err); err != nil {
					return nil, err
				}
				continue
			}
			if st.Digest == digest {
				l.CheckedAt = time.Now()
				return &l, nil
			}
		}
		return nil, nil
	}
	for _, n := range names {
		if l, err := try(ix.byName[nameKey(n)]); l != nil || err != nil {
			return l, err
		}
	}
	for _, n := range names {
		if l, err := try(ix.byNumber[numberKey(n)]); l != nil || err != nil {
			return l, err
		}
	}
	if !deep {
		return nil, nil
	}
	if names == nil {
		if l, err := try(ix.byTitle[domain.Slugify(p.Photo.Title)]); l != nil || err != nil {
			return l, err
		}
	}
	if p.TakenAt == nil && !slices.ContainsFunc(append(slices.Clone(names), p.Photo.Title+".jpg"), isImage) {
		return nil, nil
	}
	if ix.byDate == nil {
		ix.byDate = map[int64][]string{}
		for _, c := range ix.paths {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			at, err := uc.Files.Shot(ctx, domain.SourceLocation{Kind: kind, Master: m, Path: c})
			if err != nil {
				if err := uc.warn(ctx, err); err != nil {
					return nil, err
				}
				continue
			}
			if at != nil {
				ix.byDate[at.Unix()] = append(ix.byDate[at.Unix()], c)
			} else if isImage(c) {
				ix.undated = append(ix.undated, c)
			}
		}
	}
	if p.TakenAt == nil {
		return try(ix.undated) // a scan: only its content tells
	}
	return try(ix.byDate[p.TakenAt.Unix()])
}

func (uc *CheckSources) index(ctx context.Context, m domain.MasterFolderID) (*photoIndex, error) {
	if ix := uc.indexes[m]; ix != nil {
		return ix, nil
	}
	paths, err := uc.Files.Photos(ctx, m)
	if err != nil {
		return nil, err
	}
	ix := &photoIndex{paths: paths, byName: map[string][]string{}, byNumber: map[string][]string{}, byTitle: map[string][]string{}}
	for _, p := range paths {
		ix.byName[nameKey(p)] = append(ix.byName[nameKey(p)], p)
		if k := numberKey(p); k != "" {
			ix.byNumber[k] = append(ix.byNumber[k], p)
		}
		title := domain.Slugify(titleOf("", p))
		ix.byTitle[title] = append(ix.byTitle[title], p)
	}
	if uc.indexes == nil {
		uc.indexes = map[domain.MasterFolderID]*photoIndex{}
	}
	uc.indexes[m] = ix
	return ix, nil
}

// isImage excludes the RAW files, whose shooting date is not read.
func isImage(p string) bool {
	return slices.Contains([]string{".jpg", ".jpeg", ".tif", ".tiff", ".png"}, strings.ToLower(path.Ext(p)))
}

func nameKey(p string) string { return strings.ToLower(path.Base(p)) }

func numberKey(p string) string {
	n := domain.ShotNumber(p)
	if n == "" {
		return ""
	}
	return n + strings.ToLower(path.Ext(p))
}

// warn reports a file that could not be read, and goes on; an interruption stops the check.
func (uc *CheckSources) warn(ctx context.Context, err error) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if uc.Warn != nil {
		uc.Warn(err)
	}
	return nil
}
