package main

import (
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
	// Photos: those online, the most recent first, then those that are no longer.
	Photos []recordedPhoto `json:"photos"`
	// Forgotten are the digests of the exports that push --missing must no longer offer: another disk,
	// not plugged in at the time, can still have them in its own record.
	Forgotten []string `json:"forgotten,omitempty"`
}

type recordedPhoto struct {
	// ID on the server: it stays when the image is replaced, unlike the digests.
	ID         string             `json:"id"`
	SourceHash string             `json:"source_hash"`
	Slug       string             `json:"slug"`
	Title      string             `json:"title"`
	CaptionMD  string             `json:"caption_md,omitempty"`
	Status     domain.PhotoStatus `json:"status"`
	Featured   bool               `json:"featured,omitempty"`
	Tags       []string           `json:"tags,omitempty"`
	Series     []string           `json:"series,omitempty"`
	Products   []string           `json:"products,omitempty"`
	TakenAt    *time.Time         `json:"taken_at,omitempty"`

	ExportDigest   string             `json:"export_digest"`
	OriginalDigest string             `json:"original_digest"`
	SpecDigest     string             `json:"spec_digest,omitempty"`
	Locations      []recordedLocation `json:"locations"`
}

type recordedLocation struct {
	Kind   domain.SourceKind     `json:"kind"`
	Master domain.MasterFolderID `json:"master,omitempty"`
	Path   string                `json:"path"`
}

func newRecordedPhoto(p app.RemoteSource) recordedPhoto {
	out := recordedPhoto{ID: p.Photo.ID, SourceHash: p.Photo.SourceHash, Slug: p.Photo.Slug, Title: p.Photo.Title, CaptionMD: p.CaptionMD, Status: p.Photo.Status,
		Featured: p.Photo.Featured, Tags: p.Photo.Tags, Series: p.Photo.Series, Products: p.Products, TakenAt: p.TakenAt,
		ExportDigest: p.Source.ExportDigest, OriginalDigest: p.Source.OriginalDigest, SpecDigest: p.Source.SpecDigest}
	for _, l := range p.Source.Locations {
		out.Locations = append(out.Locations, recordedLocation{l.Kind, l.Master, l.Path})
	}
	return out
}

// remote gives the photo back in the form that CheckSources reads.
func (p recordedPhoto) remote() app.RemoteSource {
	src := &domain.PhotoSource{ExportDigest: p.ExportDigest, OriginalDigest: p.OriginalDigest, SpecDigest: p.SpecDigest}
	for _, l := range p.Locations {
		src.Locations = append(src.Locations, domain.SourceLocation{Kind: l.Kind, Master: l.Master, Path: l.Path})
	}
	return app.RemoteSource{Photo: app.RemotePhoto{Title: p.Title, Slug: p.Slug}, SourceDigest: p.ExportDigest, TakenAt: p.TakenAt, Source: src}
}

func (p recordedPhoto) isOnline(online []app.RemoteSource) bool {
	return slices.ContainsFunc(online, func(o app.RemoteSource) bool {
		return o.Photo.ID == p.ID || o.Photo.SourceHash == p.SourceHash || (o.SourceDigest != "" && o.SourceDigest == p.ExportDigest)
	})
}

// siteKey identifies a site by its address, whatever the scheme: two sites never share a record.
func siteKey(url string) string {
	_, rest, found := strings.Cut(url, "://")
	if !found {
		rest = url
	}
	return strings.ToLower(strings.Trim(rest, "/"))
}

func recordFile(dir, site string) string {
	return filepath.Join(dir, markerDir, recordPrefix+domain.Slugify(strings.NewReplacer(".", "-", "/", "-", ":", "-").Replace(siteKey(site)))+".json")
}

// readRecords merges the records of a site found on the disks plugged in, the most recent first.
// others are the addresses of the other sites found there.
func (d *disks) readRecords(site string) (merged siteRecord, others []string, err error) {
	merged = siteRecord{Site: site, Masters: map[domain.MasterFolderID]string{}}
	var records []siteRecord
	for _, id := range d.Plugged() {
		files, err := filepath.Glob(filepath.Join(escapeGlob(d.roots[id]), markerDir, recordPrefix+"*.json"))
		if err != nil {
			return merged, nil, err
		}
		for _, f := range files {
			b, err := os.ReadFile(f)
			if err != nil {
				return merged, nil, err
			}
			var r siteRecord
			if err := json.Unmarshal(b, &r); err != nil {
				return merged, nil, fmt.Errorf("%s is damaged: %w", f, err)
			}
			if siteKey(r.Site) == siteKey(site) {
				records = append(records, r)
			} else if !slices.Contains(others, r.Site) {
				others = append(others, r.Site)
			}
		}
	}
	slices.SortFunc(records, func(a, b siteRecord) int { return b.SavedAt.Compare(a.SavedAt) })
	for _, r := range records {
		for id, name := range r.Masters {
			if merged.Masters[id] == "" {
				merged.Masters[id] = name
			}
		}
		for _, f := range r.Forgotten {
			if !slices.Contains(merged.Forgotten, f) {
				merged.Forgotten = append(merged.Forgotten, f)
			}
		}
		for _, p := range r.Photos {
			if !slices.ContainsFunc(merged.Photos, func(o recordedPhoto) bool {
				return o.ID == p.ID || o.SourceHash == p.SourceHash || o.ExportDigest == p.ExportDigest
			}) {
				merged.Photos = append(merged.Photos, p)
			}
		}
	}
	merged.Photos = slices.DeleteFunc(merged.Photos, func(p recordedPhoto) bool { return slices.Contains(merged.Forgotten, p.ExportDigest) })
	return merged, others, nil
}

func escapeGlob(path string) string {
	if os.PathSeparator == '\\' {
		return path // no escape on Windows, and * or ? cannot be in a name
	}
	return strings.NewReplacer(`\`, `\\`, "*", `\*`, "?", `\?`, "[", `\[`).Replace(path)
}

// keepRecord updates the record on every disk plugged in. The photos that are no longer online stay
// in it: this is what push --missing is for. A failure is only reported, the gallery is up to date.
func (e env) keepRecord(ctx context.Context, client app.GalleryClient, site string, d *disks) {
	if len(d.roots) == 0 {
		return
	}
	err := func() error {
		online, err := client.ListSources(ctx, false)
		if err != nil {
			return err
		}
		former, _, err := d.readRecords(site)
		if err != nil {
			return err
		}
		r := siteRecord{Site: site, SavedAt: e.clock.Now().UTC(), Masters: former.Masters}
		maps.Copy(r.Masters, d.known)
		for _, p := range online {
			if p.Source != nil {
				r.Photos = append(r.Photos, newRecordedPhoto(p))
			}
		}
		for _, p := range former.Photos {
			if !p.isOnline(online) {
				r.Photos = append(r.Photos, p)
			}
		}
		// A photo published again is no longer forgotten.
		r.Forgotten = slices.DeleteFunc(former.Forgotten, func(digest string) bool {
			return slices.ContainsFunc(online, func(o app.RemoteSource) bool { return o.SourceDigest == digest })
		})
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
		target := c.Photo.Photo
		jobs = append(jobs, pushJob{path: d.path(l), prepare: func(src *app.PushSource) error {
			src.Target = &target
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
	// A new server does not know the disks: they still hold their identifier and their name.
	var undeclared []marker
	for id, dir := range e.masterPaths() {
		if m, err := readMarker(dir); err == nil && m.ID == id && known[id] == "" {
			undeclared = append(undeclared, m)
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
	rec, others, err := d.readRecords(site)
	if err != nil {
		return err
	}
	if len(rec.Photos) == 0 {
		if len(others) > 0 {
			return fmt.Errorf("no record of %s on the disks plugged in, but one of %s: if the site changed its address, run again with --from %s", site, strings.Join(others, ", "), others[0])
		}
		return fmt.Errorf("no record of %s on the disks plugged in", site)
	}
	online, err := r.client.ListSources(ctx, false)
	if err != nil {
		return err
	}
	check := &app.CheckSources{Client: r.client, Files: d, Warn: func(err error) { fmt.Fprintf(e.stdout, "  ⚠ %v\n", err) }}
	var jobs []pushJob
	var ready, later, lost []string
	var gone []recordedPhoto
	for _, p := range rec.Photos {
		if p.isOnline(online) {
			continue
		}
		name := fmt.Sprintf("“%s” (%s)", p.Title, p.Slug)
		place, unplugged, err := check.FindFile(ctx, p.remote(), domain.SourceExport)
		if err != nil {
			return err
		}
		if place != nil && slices.ContainsFunc(online, func(o app.RemoteSource) bool {
			return o.Source != nil && slices.ContainsFunc(o.Source.Of(domain.SourceExport), place.SamePlace)
		}) {
			continue // a former version, in the record of a disk that was not plugged in when it was replaced
		}
		gone = append(gone, p)
		switch {
		case place != nil:
			ready = append(ready, name)
			// The oldest first, so that the order of the gallery comes back.
			jobs = slices.Insert(jobs, 0, pushJob{path: d.path(*place), prepare: func(src *app.PushSource) error { return p.restore(ctx, src, check, d) }})
			continue
		case unplugged:
			later = append(later, name+": "+strings.Join(p.unpluggedNames(rec, d), ", "))
			continue
		}
		original, unplugged, err := check.FindFile(ctx, p.remote(), domain.SourceOriginal)
		if err != nil {
			return err
		}
		switch {
		case p.OriginalDigest == p.ExportDigest:
			lost = append(lost, name+": found nowhere")
		case original != nil:
			lost = append(lost, name+": to export again from "+d.path(*original))
		case unplugged:
			later = append(later, name+": "+strings.Join(p.unpluggedNames(rec, d), ", "))
		default:
			lost = append(lost, name+": found nowhere")
		}
	}
	if err := d.save(); err != nil {
		return err
	}
	if len(gone) == 0 {
		fmt.Fprintf(e.stdout, "Every photo of the record is online (%d).\n", len(rec.Photos))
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
	list("On a disk that is not plugged in", later)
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
			return e.forget(rec, gone, d)
		default:
			fmt.Fprintln(e.stdout, "Cancelled: nothing was changed.")
			return nil
		}
	}
	if len(jobs) == 0 {
		return errors.New("no photo is ready to be published")
	}
	for _, m := range undeclared {
		if err := r.client.SaveMaster(ctx, m.ID, m.Name); err != nil {
			return fmt.Errorf("master folder “%s”: %w", m.Name, err)
		}
		fmt.Fprintf(e.stdout, "Master folder “%s” declared on the server\n", m.Name)
	}
	// The photos are known not to be online, and their tags come from the record.
	r.opts.NewVersion, r.opts.Replace, r.opts.NoAI, r.opts.Review = true, false, true, nil
	r.masters, r.record = known, true
	if err := r.all(ctx, jobs); err != nil {
		return err
	}
	if n := len(later) + len(lost); n > 0 {
		fmt.Fprintf(e.stdout, "\n%d photo(s) left: run push --missing again once their files are there\n", n)
	}
	return nil
}

// restore completes a file with the texts of the record. Its description file may have changed since:
// sync then reports it.
func (p recordedPhoto) restore(ctx context.Context, src *app.PushSource, check *app.CheckSources, d *disks) error {
	id, _ := strings.CutPrefix(p.SourceHash, "id:")
	if id == p.SourceHash {
		id = "" // the digest of the file
	}
	hidden := src.Spec.Hidden // asked with --hidden
	src.Spec = app.PhotoSpec{ID: id, Slug: p.Slug, Title: p.Title, CaptionMD: p.CaptionMD, Tags: p.Tags, Series: p.Series,
		Products: p.Products, Featured: &p.Featured}
	src.NoSpec, src.SpecDigest, src.Status = false, p.SpecDigest, p.Status
	if hidden && p.Status == domain.PhotoPublished {
		src.Status = domain.PhotoHidden
	}
	if src.Original != nil || p.OriginalDigest == p.ExportDigest {
		return nil
	}
	// The original is no longer next to the export: the record tells where it is.
	place, _, err := check.FindFile(ctx, p.remote(), domain.SourceOriginal)
	if err != nil || place == nil {
		return err
	}
	o, err := originalFile(d.path(*place))
	if err != nil {
		return err
	}
	o.Place = *place
	src.Original = &o
	return nil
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

func (e env) forget(rec siteRecord, gone []recordedPhoto, d *disks) error {
	rec.Photos = slices.DeleteFunc(rec.Photos, func(p recordedPhoto) bool {
		return slices.ContainsFunc(gone, func(g recordedPhoto) bool { return g.SourceHash == p.SourceHash })
	})
	for _, g := range gone {
		rec.Forgotten = append(rec.Forgotten, g.ExportDigest)
	}
	rec.SavedAt = e.clock.Now().UTC()
	if err := d.writeRecord(rec); err != nil {
		return err
	}
	fmt.Fprintf(e.stdout, "✓ %d photo(s) forgotten; their files were left alone\n", len(gone))
	return nil
}
