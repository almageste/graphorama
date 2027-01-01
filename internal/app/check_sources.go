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
	// Conflicts are the places, in a copy of a disk, where another file took that of this photo.
	Conflicts []SourceConflict
	// NotCopied are the copies of a disk of this photo where it was not found.
	NotCopied []domain.MasterFolderID
	// OtherSpec is an export next to the description file of another photo.
	OtherSpec *domain.SourceLocation
	// OriginalChanged is an original whose content is not the one the export came from.
	OriginalChanged *domain.SourceLocation

	export foundPlaces
	// latest are the places of the changed export or original, the same content on several disks or not.
	latest []domain.SourceLocation
}

// SourceConflict is a known place of a photo, and the other file found where its copy should be.
type SourceConflict struct {
	Known, Found domain.SourceLocation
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
	specs   map[string][]RemoteSource // the photos of each description file pushed
	copies  map[diskPair]copyState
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
	uc.specs = map[string][]RemoteSource{}
	for _, p := range photos {
		if p.Source != nil && p.Source.SpecDigest != "" {
			uc.specs[p.Source.SpecDigest] = append(uc.specs[p.Source.SpecDigest], p)
		}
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
	if err := uc.compareCopies(ctx, out); err != nil {
		return nil, err
	}
	for i := range out {
		if out[i].Photo.Source == nil || out[i].Record == nil {
			continue
		}
		if err := uc.checkSpec(ctx, &out[i], out[i].export); err != nil {
			return nil, fmt.Errorf("“%s”: %w", out[i].Photo.Photo.Title, err)
		}
	}
	return out, nil
}

// DiskContent is what a master folder holds of the photos online.
type DiskContent struct {
	// Photos are those with at least one file there; Alone, those with a file, export or original,
	// that is known nowhere else, or whose last version is: they would be lost with the disk.
	Photos, Alone int
}

// DiskContents counts the photos of each master folder, as last seen for those not plugged in.
func (uc *CheckSources) DiskContents(checks []SourceCheck) map[domain.MasterFolderID]DiskContent {
	plugged := uc.Files.Plugged()
	out := map[domain.MasterFolderID]DiskContent{}
	for _, c := range checks {
		rec := c.Record
		if rec == nil {
			rec = c.Photo.Source
		}
		if rec == nil {
			continue
		}
		holds := map[domain.MasterFolderID]bool{} // true: alone
		for _, kind := range []domain.SourceKind{domain.SourceExport, domain.SourceOriginal} {
			if kind == domain.SourceOriginal && rec.OriginalIsExport() {
				continue
			}
			on, latest := map[domain.MasterFolderID]bool{}, map[domain.MasterFolderID]bool{}
			for _, l := range rec.Of(kind) {
				switch {
				case slices.ContainsFunc(c.latest, func(o domain.SourceLocation) bool { return o.Kind == kind && o.SamePlace(l) }):
					latest[l.Master] = true
				case !l.CheckedAt.IsZero(), l.Master != "" && !slices.Contains(plugged, l.Master):
					on[l.Master] = true
				}
			}
			for id := range latest {
				holds[id] = holds[id] || len(latest) == 1 // the other copies are those of the former version
			}
			for id := range on {
				holds[id] = holds[id] || (len(on) == 1 && len(latest) == 0)
			}
		}
		for id, alone := range holds {
			d := out[id]
			d.Photos++
			if alone {
				d.Alone++
			}
			out[id] = d
		}
	}
	return out
}

// diskPair is a disk and a more recent one.
type diskPair struct{ from, to domain.MasterFolderID }

// copyState tells whether a disk is the copy of another one. With exactly half of its photos, it is
// only perhaps one: another file at the very place of a photo is reported, a missing photo is not.
type copyState int

const (
	notCopy copyState = iota
	perhapsCopy
	isCopyOf
)

// pairKind is a pair of disks for one kind of file: the originals and the exports can be on
// different disks.
type pairKind struct {
	diskPair
	kind domain.SourceKind
}

// compareCopies looks for the photos lost when a disk was copied to another one, such as a NAS: not
// copied, or replaced by another file of the same name. A disk is taken for the copy of another one,
// declared before it, if it holds more than half of its exports or of its originals: two disks with a
// few photos in common are not copies. DiskContents tells the rest without a guess.
func (uc *CheckSources) compareCopies(ctx context.Context, checks []SourceCheck) error {
	plugged := uc.Files.Plugged()
	if len(plugged) == 0 || len(checks) == 0 {
		return nil
	}
	masters, err := uc.Client.Masters(ctx)
	if err != nil {
		return err
	}
	declared := map[domain.MasterFolderID]time.Time{}
	for _, m := range masters {
		declared[m.Master.ID] = m.Master.CreatedAt
	}
	total, copied := map[pairKind]int{}, map[pairKind]int{}
	for _, c := range checks {
		for _, kind := range []domain.SourceKind{domain.SourceExport, domain.SourceOriginal} {
			seen := map[diskPair]bool{}
			for _, known := range c.recorded(kind) {
				for _, to := range plugged {
					p := diskPair{known.Master, to}
					if known.Master == "" || seen[p] || !declared[to].After(declared[known.Master]) {
						continue
					}
					seen[p] = true
					total[pairKind{p, kind}]++
					if slices.ContainsFunc(c.recorded(kind), seenOn(to)) {
						copied[pairKind{p, kind}]++
					}
				}
			}
		}
	}
	// “A/lake.jpg” found at “disk1/A/lake.jpg” means that the disk was copied in “disk1/”.
	folders := map[domain.MasterFolderID][]string{}
	copyOf := func(p diskPair) copyState {
		state := notCopy
		for _, kind := range []domain.SourceKind{domain.SourceExport, domain.SourceOriginal} {
			switch n := 2*copied[pairKind{p, kind}] - total[pairKind{p, kind}]; {
			case n > 0:
				return isCopyOf
			case n == 0 && copied[pairKind{p, kind}] > 0:
				state = perhapsCopy
			}
		}
		return state
	}
	uc.copies = map[diskPair]copyState{}
	for p := range total {
		uc.copies[p.diskPair] = copyOf(p.diskPair)
	}
	isCopy := func(p diskPair) copyState { return uc.copies[p] }
	for _, c := range checks {
		for _, kind := range []domain.SourceKind{domain.SourceExport, domain.SourceOriginal} {
			for _, known := range c.recorded(kind) {
				for _, l := range c.recorded(kind) {
					folder, ok := strings.CutSuffix(l.Path, known.Path)
					if ok && isCopy(diskPair{known.Master, l.Master}) != notCopy && (folder == "" || strings.HasSuffix(folder, "/")) && !slices.Contains(folders[l.Master], folder) {
						folders[l.Master] = append(folders[l.Master], folder)
					}
				}
			}
		}
	}
	for i := range checks {
		for _, to := range plugged {
			if err := uc.compareCopy(ctx, &checks[i], to, folders[to], func(from domain.MasterFolderID) copyState { return isCopy(diskPair{from, to}) }); err != nil {
				return err
			}
		}
	}
	return nil
}

// compareCopy looks for a photo of other disks on the one where they were copied.
func (uc *CheckSources) compareCopy(ctx context.Context, c *SourceCheck, to domain.MasterFolderID, folders []string, isCopy func(from domain.MasterFolderID) copyState) error {
	lost := false
	for _, kind := range []domain.SourceKind{domain.SourceExport, domain.SourceOriginal} {
		list := c.recorded(kind)
		if (kind == domain.SourceOriginal && c.Record != nil && c.Record.OriginalIsExport()) ||
			slices.ContainsFunc(list, func(l domain.SourceLocation) bool { return l.Master == to }) ||
			!slices.ContainsFunc(list, func(l domain.SourceLocation) bool { return isCopy(l.Master) != notCopy }) {
			continue
		}
		// Renamed in the copy? Its name was already looked for.
		digest, names := c.Record.ExportDigest, []string{}
		if kind == domain.SourceOriginal {
			digest = c.Record.OriginalDigest
		}
		for _, l := range list {
			names = append(names, l.Path)
		}
		found, err := uc.search(ctx, c.Photo, to, kind, digest, names, true)
		if err != nil {
			return err
		}
		if found != nil {
			c.add(*found)
			continue
		}
		conflict, err := uc.conflict(ctx, list, to, folders, isCopy)
		if err != nil {
			return err
		}
		if same, err := uc.sameContent(ctx, c, conflict); err != nil {
			return err
		} else if same {
			c.latest = append(c.latest, conflict.Found)
			c.add(conflict.Found)
			continue
		}
		if conflict != nil {
			c.Conflicts = append(c.Conflicts, *conflict)
		} else if slices.ContainsFunc(list, func(l domain.SourceLocation) bool { return isCopy(l.Master) == isCopyOf }) {
			lost = true
		}
	}
	if lost {
		c.NotCopied = append(c.NotCopied, to)
	}
	return nil
}

// sameContent tells whether the other file is the changed one, not sent yet, copied too.
func (uc *CheckSources) sameContent(ctx context.Context, c *SourceCheck, conflict *SourceConflict) (bool, error) {
	if conflict == nil {
		return false, nil
	}
	i := slices.IndexFunc(c.latest, func(l domain.SourceLocation) bool { return l.Kind == conflict.Found.Kind })
	if i < 0 {
		return false, nil
	}
	changed, err := uc.Files.Stat(ctx, c.latest[i])
	if err != nil {
		return false, uc.warn(ctx, err)
	}
	found, err := uc.Files.Stat(ctx, conflict.Found)
	if err != nil {
		return false, uc.warn(ctx, err)
	}
	return found.Digest == changed.Digest, nil
}

// conflict finds the other file that is where the copy of a photo should be.
func (uc *CheckSources) conflict(ctx context.Context, list []domain.SourceLocation, to domain.MasterFolderID, folders []string, isCopy func(from domain.MasterFolderID) copyState) (*SourceConflict, error) {
	for _, known := range list {
		if isCopy(known.Master) == notCopy {
			continue
		}
		for _, folder := range folders {
			l := domain.SourceLocation{Kind: known.Kind, Master: to, Path: folder + known.Path}
			_, err := uc.Files.Stat(ctx, l)
			switch {
			case err == nil:
				return &SourceConflict{Known: known, Found: l}, nil
			case !errors.Is(err, fs.ErrNotExist):
				if err := uc.warn(ctx, err); err != nil {
					return nil, err
				}
			}
		}
	}
	return nil, nil
}

func seenOn(id domain.MasterFolderID) func(domain.SourceLocation) bool {
	return func(l domain.SourceLocation) bool { return l.Master == id && !l.CheckedAt.IsZero() }
}

// recorded are the places of a file in the corrected record.
func (c SourceCheck) recorded(kind domain.SourceKind) []domain.SourceLocation {
	if c.Record == nil {
		return nil
	}
	return c.Record.Of(kind)
}

// add notes a place found after the check.
func (c *SourceCheck) add(l domain.SourceLocation) {
	places := []domain.SourceLocation{l}
	if c.Record.OriginalIsExport() {
		l.Kind = domain.SourceOriginal
		places = append(places, l)
	}
	c.Record.Locations = append(c.Record.Locations, places...)
	c.Added = append(c.Added, places...)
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
		c.latest = append(c.latest, original.latest...)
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
		c.latest = append(c.latest, export.latest...)
	}
	c.export = export
	return c, nil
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
		case uc.mixedUp(c.Photo, p.SourceLocation, st.Digest):
			// Mixed up by a copy: it would give this photo the texts of the other one.
			c.OtherSpec = &p.SourceLocation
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

// mixedUp tells whether the description file next to an export was copied there from another disk, where
// it is that of another photo of the same name. The same text written for several photos, or moved
// from one to another on a disk, is a choice.
func (uc *CheckSources) mixedUp(p RemoteSource, at domain.SourceLocation, digest string) bool {
	stem := strings.TrimSuffix(at.Path, path.Ext(at.Path))
	return slices.ContainsFunc(uc.specs[digest], func(o RemoteSource) bool {
		return o.Photo.ID != p.Photo.ID && slices.ContainsFunc(o.Source.Of(domain.SourceExport), func(l domain.SourceLocation) bool {
			other := strings.TrimSuffix(l.Path, path.Ext(l.Path))
			return uc.copies[diskPair{l.Master, at.Master}] != notCopy && (stem == other || strings.HasSuffix(stem, "/"+other))
		})
	})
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
	// latest are the places with that content, changed included.
	latest []domain.SourceLocation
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
	var contents []string // of other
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
			other, contents = append(other, datedPlace{l, st.ModTime}), append(contents, st.Digest)
		}
	}
	for _, m := range plugged {
		if slices.ContainsFunc(seen, func(d datedPlace) bool { return d.Master == m }) {
			continue
		}
		out.checked = true
		l, err := uc.search(ctx, p, m, kind, digest, names, len(gone) > 0 || len(names) == 0 || (deep && len(other) > 0))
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
	var latest string
	for i, d := range other {
		if last != nil && !d.at.After(last.at) {
			continue
		}
		last, out.changed, latest = &other[i], &other[i].SourceLocation, contents[i]
	}
	for i, d := range other {
		if out.changed != nil && contents[i] == latest {
			out.latest = append(out.latest, d.SourceLocation)
		}
	}
	if out.changed != nil && p.TakenAt != nil {
		taken, err := uc.Files.Shot(ctx, *out.changed)
		out.sameShot = err == nil && taken != nil
	}
	out.list = append(out.list, kept...)
	for _, l := range out.latest {
		if !slices.ContainsFunc(out.list, l.SamePlace) {
			out.list = append(out.list, l)
		}
	}
	if len(out.list) == 0 {
		// Found nowhere: the last known places remain the best clue.
		out.list, out.lost = gone, len(gone) > 0 || len(names) == 0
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
