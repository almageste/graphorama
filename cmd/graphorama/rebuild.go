package main

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/almageste/graphorama/internal/app"
	"github.com/almageste/graphorama/internal/domain"
)

// The record of the photos online is also kept in each master folder plugged in (F-90): it is what
// remains after the loss of the server.

const recordPrefix = "record-"

type siteRecord struct {
	Site    string                           `json:"site"`
	SavedAt time.Time                        `json:"saved_at"`
	Masters map[domain.MasterFolderID]string `json:"masters"`
	// Order lists the master folders, the first declared first: sync only takes a disk for the copy of
	// one declared before it.
	Order []domain.MasterFolderID `json:"order,omitempty"`
	// Photos: those online, the most recent first, then those that are no longer.
	Photos []recordedPhoto `json:"photos"`
	// Forgotten are the photos that push --missing must no longer offer: another disk, not plugged in
	// at the time, can still have them in its own record.
	Forgotten []forgottenPhoto `json:"forgotten,omitempty"`
}

// photoIdentity recognizes a photo from one record to another.
type photoIdentity struct {
	// ID on the server: it stays when the image is replaced, unlike the digests.
	ID string `json:"id"`
	// FormerIDs are those it had on servers since lost: a disk not plugged in during the rebuild only
	// knows these.
	FormerIDs    []string `json:"former_ids,omitempty"`
	SourceHash   string   `json:"source_hash"`
	ExportDigest string   `json:"export_digest"`
}

// same: another server gives other identifiers, hence the digests. The same file published under two
// identifiers of the photographer makes two photos.
func (a photoIdentity) same(b photoIdentity) bool {
	return a.sameID(b) || a.SourceHash == b.SourceHash ||
		(a.ExportDigest != "" && a.ExportDigest == b.ExportDigest && !(strings.HasPrefix(a.SourceHash, "id:") && strings.HasPrefix(b.SourceHash, "id:")))
}

// is tells the very same entry, not another version of the photo.
func (a photoIdentity) is(b photoIdentity) bool {
	return a.ID == b.ID && a.SourceHash == b.SourceHash && a.ExportDigest == b.ExportDigest
}

func (a photoIdentity) sameID(b photoIdentity) bool {
	return a.ID == b.ID || slices.Contains(a.FormerIDs, b.ID) || slices.Contains(b.FormerIDs, a.ID)
}

// follow notes the identifiers that a photo online had in the former records.
func (a *photoIdentity) follow(old []recordedPhoto, online map[string]bool) {
	for _, o := range old {
		// A former version published next to the new one is another photo.
		if !a.same(o.photoIdentity) || (o.ID != a.ID && online[o.ID]) {
			continue
		}
		for _, id := range append([]string{o.ID}, o.FormerIDs...) {
			if id != a.ID && !slices.Contains(a.FormerIDs, id) {
				a.FormerIDs = append(a.FormerIDs, id)
			}
		}
	}
}

func identityOf(p app.RemoteSource) photoIdentity {
	return photoIdentity{ID: p.Photo.ID, SourceHash: p.Photo.SourceHash, ExportDigest: p.SourceDigest}
}

type forgottenPhoto struct {
	photoIdentity
	At time.Time `json:"at"`
}

type recordedPhoto struct {
	photoIdentity
	// OnlineAt is when the photo was last known to be online.
	OnlineAt time.Time `json:"online_at"`
	// PushedAt is the date of the last push.
	PushedAt  time.Time          `json:"pushed_at"`
	Slug      string             `json:"slug"`
	Title     string             `json:"title"`
	CaptionMD string             `json:"caption_md,omitempty"`
	Status    domain.PhotoStatus `json:"status"`
	Featured  bool               `json:"featured,omitempty"`
	Tags      []string           `json:"tags,omitempty"`
	Series    []string           `json:"series,omitempty"`
	Products  []string           `json:"products,omitempty"`
	TakenAt   *time.Time         `json:"taken_at,omitempty"`

	OriginalDigest string             `json:"original_digest"`
	SpecDigest     string             `json:"spec_digest,omitempty"`
	Locations      []recordedLocation `json:"locations"`
}

type recordedLocation struct {
	Kind      domain.SourceKind     `json:"kind"`
	Master    domain.MasterFolderID `json:"master,omitempty"`
	Path      string                `json:"path"`
	CheckedAt time.Time             `json:"checked_at"`
}

func newRecordedPhoto(p app.RemoteSource, now time.Time) recordedPhoto {
	id := identityOf(p)
	id.ExportDigest = p.Source.ExportDigest
	out := recordedPhoto{photoIdentity: id, OnlineAt: now, PushedAt: p.Source.PushedAt, Slug: p.Photo.Slug, Title: p.Photo.Title, CaptionMD: p.CaptionMD, Status: p.Photo.Status,
		Featured: p.Photo.Featured, Tags: p.Photo.Tags, Series: p.Photo.Series, Products: p.Products, TakenAt: p.TakenAt,
		OriginalDigest: p.Source.OriginalDigest, SpecDigest: p.Source.SpecDigest}
	for _, l := range p.Source.Locations {
		out.Locations = append(out.Locations, recordedLocation(l))
	}
	return out
}

func (p recordedPhoto) source() *domain.PhotoSource {
	src := &domain.PhotoSource{ExportDigest: p.ExportDigest, OriginalDigest: p.OriginalDigest, SpecDigest: p.SpecDigest}
	for _, l := range p.Locations {
		src.Locations = append(src.Locations, domain.SourceLocation(l))
	}
	return src
}

// remote gives the photo back in the form that CheckSources reads.
func (p recordedPhoto) remote() app.RemoteSource {
	return app.RemoteSource{Photo: app.RemotePhoto{Title: p.Title, Slug: p.Slug}, SourceDigest: p.ExportDigest, TakenAt: p.TakenAt, Source: p.source()}
}

func (p photoIdentity) isOnline(online []app.RemoteSource) bool {
	return slices.ContainsFunc(online, func(o app.RemoteSource) bool { return p.same(identityOf(o)) })
}

// siteKey identifies a site by its address, whatever the scheme: two sites never share a record.
func siteKey(url string) string {
	_, rest, found := strings.Cut(url, "://")
	if !found {
		rest = url
	}
	return strings.ToLower(strings.Trim(rest, "/"))
}

// recordFile keeps the dots and the hyphens: a.b.fr and a-b.fr are two sites.
func recordFile(dir, site string) string {
	name := strings.Map(func(c rune) rune {
		if c == '.' || c == '-' || unicode.IsLetter(c) || unicode.IsDigit(c) {
			return c
		}
		return '_'
	}, siteKey(site))
	return filepath.Join(dir, markerDir, recordPrefix+name+".json")
}

// readRecords reads the records of a site found on the disks plugged in. others are the addresses of
// the other sites found there. A damaged record is reported: another disk can have a good one.
func (d *disks) readRecords(site string, warn func(error)) (records []siteRecord, others []string, err error) {
	for _, id := range d.Plugged() {
		files, err := filepath.Glob(filepath.Join(escapeGlob(d.roots[id]), markerDir, recordPrefix+"*.json"))
		if err != nil {
			return nil, nil, err
		}
		for _, f := range files {
			var r siteRecord
			b, err := os.ReadFile(f)
			if err == nil {
				err = json.Unmarshal(b, &r)
			}
			if err != nil {
				warn(fmt.Errorf("damaged copy of the record, left out: %s: %w", f, err))
				continue
			}
			if siteKey(r.Site) == siteKey(site) {
				records = append(records, r)
			} else if !slices.Contains(others, r.Site) {
				others = append(others, r.Site)
			}
		}
	}
	return records, others, nil
}

// mergeRecords keeps the most recent state of each photo.
func mergeRecords(site string, records []siteRecord) siteRecord {
	merged := siteRecord{Site: site, Masters: map[domain.MasterFolderID]string{}}
	records = slices.Clone(records)
	slices.SortStableFunc(records, func(a, b siteRecord) int { return b.SavedAt.Compare(a.SavedAt) })
	for i, r := range records {
		if i == 0 {
			merged.SavedAt = r.SavedAt
		}
		for id, name := range r.Masters {
			if merged.Masters[id] == "" {
				merged.Masters[id] = name
			}
		}
		for _, id := range r.Order {
			if !slices.Contains(merged.Order, id) {
				merged.Order = append(merged.Order, id)
			}
		}
		for _, f := range r.Forgotten {
			if !slices.ContainsFunc(merged.Forgotten, func(o forgottenPhoto) bool { return o.is(f.photoIdentity) && o.At.Equal(f.At) }) {
				merged.Forgotten = append(merged.Forgotten, f)
			}
		}
		// Compared with the other records only: all the photos of a record are different ones.
		known := merged.Photos[:len(merged.Photos):len(merged.Photos)]
		for _, p := range r.Photos {
			if !slices.ContainsFunc(known, func(o recordedPhoto) bool { return o.same(p.photoIdentity) }) {
				merged.Photos = append(merged.Photos, p)
			}
		}
	}
	merged.Photos = slices.DeleteFunc(merged.Photos, func(p recordedPhoto) bool {
		return slices.ContainsFunc(merged.Forgotten, func(f forgottenPhoto) bool { return f.same(p.photoIdentity) && !p.OnlineAt.After(f.At) })
	})
	return merged
}

func escapeGlob(path string) string {
	if os.PathSeparator == '\\' {
		return path // no escape on Windows, and * or ? cannot be in a name
	}
	return strings.NewReplacer(`\`, `\\`, "*", `\*`, "?", `\?`, "[", `\[`).Replace(path)
}

func (e env) warn(err error) { fmt.Fprintf(e.stdout, "  ⚠ %v\n", err) }

// keepRecord updates the record on every disk plugged in. The photos that are no longer online stay
// in it: this is what push --missing is for. After a change of address, former is the record of the
// former one. A failure is only reported, the gallery is up to date.
func (e env) keepRecord(ctx context.Context, client app.GalleryClient, site string, d *disks, former *siteRecord) {
	if len(d.roots) == 0 {
		return
	}
	err := func() error {
		online, err := client.ListSources(ctx, false)
		if err != nil {
			return err
		}
		records, _, err := d.readRecords(site, e.warn)
		if err != nil {
			return err
		}
		if former != nil {
			records = append(records, *former)
		}
		old := mergeRecords(site, records)
		now := e.clock.Now().UTC()
		r := siteRecord{Site: site, SavedAt: now, Masters: old.Masters}
		maps.Copy(r.Masters, d.known)
		masters, err := client.Masters(ctx)
		if err != nil {
			return err
		}
		slices.SortStableFunc(masters, func(a, b app.MasterUsage) int { return a.Master.CreatedAt.Compare(b.Master.CreatedAt) })
		for _, m := range masters {
			r.Order = append(r.Order, m.Master.ID)
		}
		for _, id := range old.Order {
			if !slices.Contains(r.Order, id) {
				r.Order = append(r.Order, id)
			}
		}
		ids := map[string]bool{}
		for _, p := range online {
			ids[p.Photo.ID] = true
		}
		for _, p := range online {
			if p.Source != nil {
				rec := newRecordedPhoto(p, now)
				rec.follow(old.Photos, ids)
				r.Photos = append(r.Photos, rec)
			}
		}
		for _, p := range old.Photos {
			if !p.isOnline(online) {
				r.Photos = append(r.Photos, p)
			}
		}
		// A photo published again is no longer forgotten.
		r.Forgotten = slices.DeleteFunc(old.Forgotten, func(f forgottenPhoto) bool { return f.isOnline(online) })
		return d.writeRecord(r)
	}()
	if err != nil {
		fmt.Fprintf(e.stdout, "⚠ The copy of the record on the disks was not updated: %v\n", err)
	}
}

func (d *disks) writeRecord(r siteRecord) error {
	var errs []error
	for _, dir := range d.roots {
		errs = append(errs, writeJSONFile(recordFile(dir, r.Site), r))
	}
	return errors.Join(errs...)
}

// changed sends again the photos online whose export or description file changed (F-90).
func (r pushRun) changed(ctx context.Context) error {
	check, d, err := r.env.checkSources(ctx, r.client)
	if err != nil {
		return err
	}
	checks, err := check.Execute(ctx)
	if err := errors.Join(err, d.save()); err != nil {
		return err
	}
	var jobs []pushJob
	var unplugged int
	for _, c := range checks {
		if c.Record == nil && c.Photo.Source != nil {
			unplugged++
		}
		if c.Changed == nil && !c.Photo.FilesMissing {
			continue
		}
		l, ok := c.Export()
		if !ok {
			fmt.Fprintf(r.env.stdout, "⚠ “%s”: image missing on the server, and its export is not at hand\n", c.Photo.Photo.Title)
			continue
		}
		load := loadOptions{missingOriginals: true}
		if c.NewSpec && !c.SpecOf.SamePlace(l) {
			if c.SameShot {
				load.specOf = d.path(*c.SpecOf)
			} else {
				// Perhaps another picture: this description is not for it.
				fmt.Fprintf(r.env.stdout, "⚠ “%s”: its description file was also edited, and is not sent with this image: %s\n", c.Photo.Photo.Title, findSidecar(d.path(*c.SpecOf)))
			}
		}
		jobs = append(jobs, pushJob{path: d.path(l), load: load, prepare: func(src *app.PushSource) error {
			if c.NewExport && !c.SameShot {
				return nil // perhaps another picture that took the name of the file: recognized, or asked
			}
			src.Target, src.Known = &c.Photo.Photo, c.Photo.Source
			if !c.NewSpec {
				// The description next to this copy can be an outdated one: the photo keeps its texts.
				src.Spec, src.NoSpec, src.SpecDigest = app.PhotoSpec{ID: src.Spec.ID}, true, ""
				if c.Photo.Source != nil {
					src.SpecDigest = c.Photo.Source.SpecDigest
					_, err := recordedOriginal(ctx, src, c.Photo, check, d)
					return err
				}
			}
			return nil
		}})
	}
	if unplugged > 0 {
		fmt.Fprintf(r.env.stdout, "%d photo(s) not checked: their disks are not plugged in\n", unplugged)
	}
	if len(jobs) == 0 {
		fmt.Fprintln(r.env.stdout, "Nothing to send: no export and no description file changed.")
		return nil
	}
	r.masters, r.record = d.known, true
	return r.all(ctx, jobs)
}

// missing publishes again the photos of the record that are no longer online (F-90): the server was
// lost, or they were deleted by mistake. Their texts come from the record.
func (r pushRun) missing(ctx context.Context, from string, yes bool) error {
	e := r.env
	known, ok := e.knownMasters(ctx, r.client)
	if !ok {
		return errors.New("--missing needs a server that records where the photos come from")
	}
	declared := maps.Clone(known)
	// A new server does not know the disks: they still hold their identifier and their name.
	for id, dir := range e.masterPaths() {
		if m, err := readMarker(dir); err == nil && m.ID == id && known[id] == "" {
			known[id] = m.Name
		}
	}
	d := e.disks(known)
	if len(d.roots) == 0 {
		return errors.New("no master folder is plugged in: plug a disk in, or declare its folder with graphorama master add <name> <folder>")
	}
	site := r.portfolio.URL
	if from != "" {
		site = from
	}
	records, others, err := d.readRecords(site, e.warn)
	if err != nil {
		return err
	}
	sites := []string{site}
	if len(records) > 0 && siteKey(site) != siteKey(r.portfolio.URL) {
		// Some photos are perhaps back at the new address, and changed there since.
		current, _, err := d.readRecords(r.portfolio.URL, func(error) {}) // already reported
		if err != nil {
			return err
		}
		if len(current) > 0 {
			records, sites = append(records, current...), append(sites, r.portfolio.URL)
		}
	}
	rec := mergeRecords(site, records)
	for id, name := range rec.Masters {
		if declared[id] == "" {
			known[id] = name // the marker holds the name given by the last site that declared the disk
		}
	}
	if len(records) == 0 {
		if len(others) > 0 {
			return fmt.Errorf("no record of %s on the disks plugged in, but one of %s: if the site changed its address, run again with --from %s", site, strings.Join(others, ", "), others[0])
		}
		return fmt.Errorf("no record of %s on the disks plugged in", site)
	}
	online, err := r.client.ListSources(ctx, false)
	if err != nil {
		return err
	}
	check := &app.CheckSources{Client: r.client, Files: d, Warn: e.warn}
	var jobs []pushJob
	var ready, later, replaced, lost, unknownFormats []string
	var gone []recordedPhoto
	for _, p := range rec.Photos {
		if p.isOnline(online) {
			continue
		}
		export, err := check.FindFile(ctx, p.remote(), domain.SourceExport)
		if err != nil {
			return err
		}
		taken := export.Changed && slices.ContainsFunc(online, func(o app.RemoteSource) bool {
			return o.Source != nil && slices.ContainsFunc(o.Source.Of(domain.SourceExport), export.Place.SamePlace)
		})
		if taken && export.SameShot {
			continue // a former version, in the record of a disk that was not plugged in when it was replaced
		}
		gone = append(gone, p)
		name := fmt.Sprintf("“%s” (%s)", p.Title, p.Slug)
		switch {
		case export.Place != nil && (!export.Changed || export.SameShot):
			if export.Changed {
				name += ": exported again since"
			}
			ready = append(ready, name)
			p.Products = slices.DeleteFunc(slices.Clone(p.Products), func(label string) bool {
				if slices.ContainsFunc(r.portfolio.Products, func(l string) bool { return strings.EqualFold(l, label) }) {
					return false
				}
				if !slices.Contains(unknownFormats, label) {
					unknownFormats = append(unknownFormats, label)
				}
				return true
			})
			// The oldest first, so that the order of the gallery comes back.
			jobs = slices.Insert(jobs, 0, pushJob{path: d.path(*export.Place), load: loadOptions{noSpec: true}, prepare: func(src *app.PushSource) error {
				return p.restore(ctx, src, export, check, d, declared)
			}})
			continue
		case export.Unplugged:
			later = append(later, name+": "+strings.Join(p.unpluggedNames(rec, d), ", "))
			continue
		case taken:
			replaced = append(replaced, name+": its file is now that of another photo online, or of its new version: "+d.path(*export.Place))
			continue
		case export.Changed:
			replaced = append(replaced, name+": "+d.path(*export.Place))
			continue
		case p.OriginalDigest == p.ExportDigest:
			lost = append(lost, name+": found nowhere")
			continue
		}
		original, err := check.FindFile(ctx, p.remote(), domain.SourceOriginal)
		if err != nil {
			return err
		}
		switch {
		case original.Place != nil:
			lost = append(lost, name+": to export again from "+d.path(*original.Place))
		case original.Unplugged:
			later = append(later, name+": "+strings.Join(p.unpluggedNames(rec, d), ", "))
		default:
			lost = append(lost, name+": found nowhere")
		}
	}
	if err := d.save(); err != nil {
		return err
	}
	if len(gone) == 0 {
		fmt.Fprintf(e.stdout, "Every photo of the record of %s is online (%d).\n", site, len(rec.Photos))
		if from == "" && len(others) > 0 {
			fmt.Fprintf(e.stdout, "The disks also hold the record of %s: use --from for a former address of this site.\n", strings.Join(others, ", "))
		}
		return nil
	}
	list := func(title string, names []string) {
		if len(names) == 0 {
			return
		}
		fmt.Fprintf(e.stdout, "\n%s (%d)\n", title, len(names))
		for _, n := range names {
			fmt.Fprintf(e.stdout, "  %s\n", n)
		}
	}
	list("No longer online, ready to be published again", ready)
	list("Formats that are not in the catalog, left out", unknownFormats)
	list("On a disk that is not plugged in", later)
	list("Another picture has taken the name of the file: push it yourself if it is the right one", replaced)
	list("Without their export", lost)
	if r.opts.DryRun {
		fmt.Fprintln(e.stdout, "\nDry run: nothing was changed.")
		return nil
	}
	if !yes {
		fmt.Fprintf(e.stdout, "\n  y: publish the %d photo(s) that are ready, f: forget the %d photo(s) that are no longer online, anything else: cancel\n  Answer: ", len(ready), len(gone))
		line, err := e.in().ReadString('\n')
		if err != nil && line == "" {
			fmt.Fprintln(e.stdout)
			return errors.New("nothing was sent (no terminal): run again with --yes to publish them")
		}
		switch strings.ToLower(strings.TrimSpace(line)) {
		case "y", "yes":
		case "f":
			return e.forget(rec, gone, d, sites)
		default:
			fmt.Fprintln(e.stdout, "Cancelled: nothing was changed.")
			return nil
		}
	}
	if len(jobs) == 0 {
		return errors.New("no photo is ready to be published")
	}
	if err := r.declare(ctx, gone, rec.Order, known, declared, d); err != nil {
		return err
	}
	// The photos are known not to be online, and their tags come from the record.
	r.opts.NewVersion, r.opts.Replace, r.opts.NoAI, r.opts.Review = true, false, true, nil
	r.masters, r.record = declared, true
	if from != "" {
		r.former = &rec // the photos left now belong to the new address
	}
	if err := r.all(ctx, jobs); err != nil {
		return err
	}
	if n := len(gone) - len(ready); n > 0 {
		fmt.Fprintf(e.stdout, "\n%d photo(s) left: run push --missing again once their files are there\n", n)
	}
	return nil
}

// declare makes the disks known to a new server, even those that are not plugged in: the photos keep
// their places there. They are declared in the same order as before, then by name.
func (r pushRun) declare(ctx context.Context, gone []recordedPhoto, order []domain.MasterFolderID, known, declared map[domain.MasterFolderID]string, d *disks) error {
	var ids []domain.MasterFolderID
	for id := range d.roots {
		ids = append(ids, id)
	}
	for _, p := range gone {
		for _, l := range p.Locations {
			if known[l.Master] != "" && !slices.Contains(ids, l.Master) {
				ids = append(ids, l.Master)
			}
		}
	}
	rank := func(id domain.MasterFolderID) int {
		if i := slices.Index(order, id); i >= 0 {
			return i
		}
		return len(order)
	}
	slices.SortFunc(ids, func(a, b domain.MasterFolderID) int {
		return cmp.Or(cmp.Compare(rank(a), rank(b)), strings.Compare(known[a], known[b]))
	})
	for _, id := range ids {
		if declared[id] != "" {
			continue
		}
		name, err := known[id], error(nil)
		for n := 2; n < 10; n++ {
			if err = r.client.SaveMaster(ctx, id, name); !errors.Is(err, app.ErrDuplicateMaster) {
				break
			}
			name = fmt.Sprintf("%s %d", known[id], n)
		}
		if err != nil {
			return fmt.Errorf("master folder “%s”: %w", name, err)
		}
		declared[id] = name
		fmt.Fprintf(r.env.stdout, "Master folder “%s” declared on the server\n", name)
	}
	return nil
}

// restore completes a file with the texts and the places of the record.
func (p recordedPhoto) restore(ctx context.Context, src *app.PushSource, export app.FoundFile, check *app.CheckSources, d *disks, declared map[domain.MasterFolderID]string) error {
	id, _ := strings.CutPrefix(p.SourceHash, "id:")
	if id == p.SourceHash {
		id = "" // the digest of the file
	}
	hidden := src.Spec.Hidden // asked with --hidden
	src.Spec = app.PhotoSpec{ID: id, Slug: p.Slug, Title: p.Title, CaptionMD: p.CaptionMD, Tags: p.Tags, Series: p.Series,
		Products: p.Products, Featured: &p.Featured}
	src.NoSpec, src.SpecDigest, src.Status = false, p.SpecDigest, p.Status
	src.PushedAt = p.PushedAt
	if hidden && p.Status == domain.PhotoPublished {
		src.Status = domain.PhotoHidden
	}
	src.Known = p.source()
	places := export.Places
	if p.OriginalDigest != p.ExportDigest {
		original, err := recordedOriginal(ctx, src, p.remote(), check, d)
		if err != nil {
			return err
		}
		places = slices.Concat(places, original)
	}
	src.Known.Locations = nil
	for _, l := range places {
		if l.Master != "" && declared[l.Master] == "" {
			continue
		}
		if l.CheckedAt.IsZero() {
			for _, former := range p.Locations {
				if l.SamePlace(domain.SourceLocation(former)) {
					l.CheckedAt = former.CheckedAt
				}
			}
		}
		src.Known.Locations = append(src.Known.Locations, l)
	}
	return nil
}

// recordedOriginal gives a file the original of the record rather than the one guessed from its name,
// and returns the places of this original.
func recordedOriginal(ctx context.Context, src *app.PushSource, p app.RemoteSource, check *app.CheckSources, d *disks) ([]domain.SourceLocation, error) {
	if p.Source.OriginalIsExport() {
		return nil, nil
	}
	found, err := check.FindFile(ctx, p, domain.SourceOriginal)
	if err != nil {
		return nil, err
	}
	if src.Original != nil {
		if found.Changed && d.path(*found.Place) == src.Original.Path {
			return found.Places, nil // edited since, then exported again
		}
		st, err := d.Stat(ctx, src.Original.Place)
		if err != nil {
			return nil, err
		}
		if st.Digest == p.Source.OriginalDigest {
			return found.Places, nil
		}
		src.Original, src.Originals = nil, nil
	}
	if found.Place == nil || found.Changed {
		return found.Places, nil // the push keeps the last known places
	}
	o, err := originalFile(d.path(*found.Place))
	if err != nil {
		return nil, err
	}
	o.Place = *found.Place
	src.Original = &o
	if len(src.Originals) == 0 {
		src.Originals = []app.OriginalFile{o}
	}
	return found.Places, nil
}

// unpluggedNames are the disks where the export could be.
func (p recordedPhoto) unpluggedNames(rec siteRecord, d *disks) []string {
	var out []string
	for _, l := range p.Locations {
		if l.Master == "" || d.roots[l.Master] != "" {
			continue
		}
		name := rec.Masters[l.Master]
		if name == "" {
			name = "unknown disk"
		}
		if !slices.Contains(out, name) {
			out = append(out, name)
		}
	}
	return out
}

func (e env) forget(rec siteRecord, gone []recordedPhoto, d *disks, sites []string) error {
	now := e.clock.Now().UTC()
	rec.Photos = slices.DeleteFunc(rec.Photos, func(p recordedPhoto) bool {
		return slices.ContainsFunc(gone, func(g recordedPhoto) bool { return g.is(p.photoIdentity) })
	})
	for _, g := range gone {
		rec.Forgotten = append(rec.Forgotten, forgottenPhoto{g.photoIdentity, now})
	}
	rec.SavedAt = now
	for _, rec.Site = range sites {
		if err := d.writeRecord(rec); err != nil {
			return err
		}
	}
	fmt.Fprintf(e.stdout, "✓ %d photo(s) forgotten; their files were left alone\n", len(gone))
	return nil
}
