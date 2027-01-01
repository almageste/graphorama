package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/almageste/graphorama/internal/app"
	"github.com/almageste/graphorama/internal/domain"
)

// dryRunFlag declares -n and --dry-run.
func dryRunFlag(fset *flag.FlagSet) *bool {
	dry := fset.Bool("dry-run", false, "show what would be done, change nothing")
	fset.BoolVar(dry, "n", false, "same as --dry-run")
	return dry
}

// runSync corrects the record of where the photos come from (F-89). It never changes the gallery,
// nor the files of the disks.
func runSync(ctx context.Context, args []string, e env) error {
	fset := flag.NewFlagSet("sync", flag.ContinueOnError)
	fset.SetOutput(e.stderr)
	dry := dryRunFlag(fset)
	if err := fset.Parse(args); err != nil {
		return errUsage
	}
	if fset.NArg() > 0 {
		return fmt.Errorf("sync takes no file: %w", errUsage)
	}
	client, err := e.client()
	if err != nil {
		return err
	}
	portfolio, err := client.Portfolio(ctx)
	if err != nil {
		return err
	}
	check, d, err := e.checkSources(ctx, client)
	if err != nil {
		return err
	}
	checks, err := check.Execute(ctx)
	// What was computed is kept even if the check was interrupted.
	if err := errors.Join(err, d.save()); err != nil {
		return err
	}

	var checked, corrected, unplugged, unknown, conflicts int
	notCopied := map[domain.MasterFolderID][]string{}
	var send []string
	for _, c := range checks {
		switch {
		case c.Photo.FilesMissing:
			send = append(send, fmt.Sprintf("“%s” (%s): image missing on the server%s", c.Photo.Photo.Title, c.Photo.Photo.Slug, d.exportPath(c)))
		case c.Changed != nil:
			send = append(send, fmt.Sprintf("“%s” (%s): %s changed%s", c.Photo.Photo.Title, c.Photo.Photo.Slug, whatChanged(c), d.exportPath(c)))
		}
		if c.Record == nil {
			if c.Photo.Source == nil {
				unknown++
			} else {
				unplugged++
			}
			continue
		}
		checked++
		describeCheck(e, c, d)
		if len(c.Added)+len(c.Removed) > 0 {
			corrected++
		}
		if len(c.Conflicts) > 0 {
			conflicts++
		}
		for _, id := range c.NotCopied {
			notCopied[id] = append(notCopied[id], fmt.Sprintf("“%s” (%s)", c.Photo.Photo.Title, c.Photo.Photo.Slug))
		}
	}
	for _, id := range d.Plugged() {
		if names := notCopied[id]; len(names) > 0 {
			fmt.Fprintf(e.stdout, "⚠ “%s” holds a copy of a disk, but %d of its photo(s) were not found there:\n", d.known[id], len(names))
			for _, n := range names {
				fmt.Fprintf(e.stdout, "  %s\n", n)
			}
		}
	}
	if conflicts > 0 || len(notCopied) > 0 {
		fmt.Fprintln(e.stdout, "Keep the former disks until every photo is copied: nothing was copied nor replaced by this command.")
	}
	d.describeContents(e, check.DiskContents(checks))
	if !*dry {
		failed, err := check.Apply(ctx, checks)
		if err != nil {
			return err
		}
		for _, c := range checks {
			switch err := failed[domain.PhotoID(c.Photo.Photo.ID)]; {
			case err == nil:
			case errors.Is(err, app.ErrSourceChanged), errors.Is(err, app.ErrPhotoNotFound):
				fmt.Fprintf(e.stdout, "  ⚠ “%s” was pushed again or deleted meanwhile: run sync again\n", c.Photo.Photo.Title)
			default:
				fmt.Fprintf(e.stdout, "  ⚠ “%s”: its places were not corrected: %v\n", c.Photo.Photo.Title, err)
			}
		}
	}
	if len(send) > 0 {
		fmt.Fprintln(e.stdout, "\nTo send again, all at once with graphorama push --changed:")
		for _, s := range send {
			fmt.Fprintf(e.stdout, "  %s\n", s)
		}
	}
	verb := "corrected"
	if *dry {
		verb = "to correct"
	}
	fmt.Fprintf(e.stdout, "\n%d photo(s) checked, %d %s", checked, corrected, verb)
	if unplugged > 0 {
		fmt.Fprintf(e.stdout, ", %d not checked: their disks are not plugged in", unplugged)
	}
	if unknown > 0 {
		fmt.Fprintf(e.stdout, ", %d without a record: their files were not found", unknown)
	}
	if conflicts > 0 {
		fmt.Fprintf(e.stdout, ", %d in conflict", conflicts)
	}
	fmt.Fprintln(e.stdout)
	if *dry {
		fmt.Fprintln(e.stdout, "Dry run: nothing was changed.")
		return nil
	}
	e.keepRecord(ctx, client, portfolio.URL, d, nil)
	return nil
}

// checkSources prepares the comparison with the disks plugged in, and lists them.
func (e env) checkSources(ctx context.Context, client app.GalleryClient) (*app.CheckSources, *disks, error) {
	masters, err := client.Masters(ctx)
	if err != nil {
		return nil, nil, err
	}
	known := map[domain.MasterFolderID]string{}
	for _, m := range masters {
		known[m.Master.ID] = m.Master.Name
	}
	d := e.disks(known)
	if len(d.roots) == 0 {
		return nil, nil, errors.New("no master folder is plugged in: plug a disk in, or declare its folder with graphorama master add <name> <folder>")
	}
	paths := e.masterPaths()
	var advices []string
	for _, m := range masters {
		state, advice := masterState(m.Master.ID, known, paths)
		if advice != "" {
			advices = append(advices, advice)
		}
		if dir := d.roots[m.Master.ID]; dir != "" {
			state = dir
		}
		fmt.Fprintf(e.stdout, "Master folder “%s”: %s\n", m.Master.Name, state)
	}
	for _, a := range advices {
		fmt.Fprintf(e.stdout, "⚠ %s\n", a)
	}
	return &app.CheckSources{Client: client, Files: d, Warn: func(err error) { fmt.Fprintf(e.stdout, "  ⚠ %v\n", err) }}, d, nil
}

// describeContents tells how many photos each disk holds, and which disks cannot be given up yet.
func (d *disks) describeContents(e env, held map[domain.MasterFolderID]app.DiskContent) {
	if len(d.known) < 2 {
		return
	}
	ids := slices.Collect(maps.Keys(d.known))
	slices.SortFunc(ids, func(a, b domain.MasterFolderID) int { return strings.Compare(d.known[a], d.known[b]) })
	fmt.Fprintln(e.stdout, "\nPhotos online on each disk:")
	for _, id := range ids {
		c := held[id]
		line := fmt.Sprintf("  %s: %d photo(s)", d.known[id], c.Photos)
		switch {
		case c.Alone > 0:
			line += fmt.Sprintf(", %d without another copy", c.Alone)
		case c.Photos > 0:
			line += ", all with another copy"
		}
		if d.roots[id] == "" {
			line += " (not plugged in: as last seen)"
		}
		fmt.Fprintln(e.stdout, line)
	}
}

func describeCheck(e env, c app.SourceCheck, d *disks) {
	if len(c.Added)+len(c.Removed)+len(c.Lost)+len(c.Conflicts) == 0 && c.OriginalChanged == nil && c.OtherSpec == nil {
		return
	}
	fmt.Fprintf(e.stdout, "“%s” (%s)\n", c.Photo.Photo.Title, c.Photo.Photo.Slug)
	for _, l := range c.Added {
		fmt.Fprintf(e.stdout, "  + %s: %s\n", l.Kind, describePlace(l, d.known[l.Master]))
	}
	for _, l := range c.Removed {
		fmt.Fprintf(e.stdout, "  - %s: %s\n", l.Kind, describePlace(l, d.known[l.Master]))
	}
	for _, kind := range c.Lost {
		var last []string
		for _, l := range c.Record.Of(kind) {
			last = append(last, describePlace(l, d.known[l.Master]))
		}
		if len(last) == 0 {
			fmt.Fprintf(e.stdout, "  ⚠ %s found nowhere, and no known place\n", kind)
			continue
		}
		fmt.Fprintf(e.stdout, "  ⚠ %s found nowhere; last known place: %s\n", kind, strings.Join(last, ", "))
	}
	for _, x := range c.Conflicts {
		fmt.Fprintf(e.stdout, "  ⚠ conflict: %s is not the same file as %s\n", describePlace(x.Found, d.known[x.Found.Master]), describePlace(x.Known, d.known[x.Known.Master]))
	}
	if l := c.OtherSpec; l != nil {
		fmt.Fprintf(e.stdout, "  ⚠ the description file next to %s is that of another photo: left out\n", describePlace(*l, d.known[l.Master]))
	}
	if l := c.OriginalChanged; l != nil {
		fmt.Fprintf(e.stdout, "  ⚠ original changed since the export: %s\n", describePlace(*l, d.known[l.Master]))
	}
}

func whatChanged(c app.SourceCheck) string {
	switch {
	case c.NewExport && c.NewSpec:
		return "export and description file"
	case c.NewExport:
		return "export"
	}
	return "description file"
}

// exportPath is the path to give to push, if the export is at hand.
func (d *disks) exportPath(c app.SourceCheck) string {
	if l, ok := c.Export(); ok {
		out := "\n    " + d.path(l)
		if c.NewSpec && !c.SpecOf.SamePlace(l) {
			out += "\n    after a copy next to it of the description file edited elsewhere: " + findSidecar(d.path(*c.SpecOf))
		}
		return out
	}
	return "; its export is not at hand"
}
