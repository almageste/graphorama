package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/almageste/graphorama/internal/adapters/system"
	"github.com/almageste/graphorama/internal/app"
	"github.com/almageste/graphorama/internal/domain"
)

// Master folders (F-86). The folder itself holds its identifier, in .graphorama/master.json: a disk
// is recognized under any name and mount point, on any computer. The configuration folder of the
// command only remembers the last path of each one.

const (
	markerDir  = ".graphorama"
	markerFile = "master.json"
)

type marker struct {
	ID   domain.MasterFolderID `json:"id"`
	Name string                `json:"name"`
}

// readMarker returns fs.ErrNotExist for a folder that is not a master folder.
func readMarker(dir string) (marker, error) {
	var m marker
	path := filepath.Join(dir, markerDir, markerFile)
	b, err := os.ReadFile(path)
	if err != nil {
		return m, err
	}
	if err := json.Unmarshal(b, &m); err != nil || m.ID == "" {
		return m, fmt.Errorf("%s is unreadable: delete it, then declare the folder again", path)
	}
	return m, nil
}

func writeMarker(dir string, m marker) error {
	if err := os.MkdirAll(filepath.Join(dir, markerDir), 0o755); err != nil {
		return err
	}
	return writeJSONFile(filepath.Join(dir, markerDir, markerFile), m)
}

// writeJSONFile replaces a file in one go: an interruption leaves the former one.
func writeJSONFile(path string, v any) error {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, append(b, '\n'), 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// realPath is the absolute path of a file, without symbolic links.
func realPath(path string) (string, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	return filepath.EvalSymlinks(abs)
}

// locate finds the master folder of a file, by looking for its identifier in the parent folders.
// known are those of the portfolio; outside of them, the place is the absolute path. paths are where
// they are on this computer: a disk copied with its identifier into a folder of another master folder
// is a part of the latter, and so is one copied over the identifier of the latter.
func locate(path string, known, paths map[domain.MasterFolderID]string) (domain.SourceLocation, error) {
	real, err := realPath(path)
	if err != nil {
		return domain.SourceLocation{}, err
	}
	found := domain.SourceLocation{Path: filepath.ToSlash(real)}
	for dir := filepath.Dir(real); ; dir = filepath.Dir(dir) {
		if m, err := readMarker(dir); err == nil && known[m.ID] != "" {
			declared := paths[m.ID] == dir
			if own := overwritten(dir, m.ID, known, paths); len(own) == 1 && pluggedIn(paths[m.ID], m.ID) {
				m.ID, declared = own[0], true
			}
			if declared || found.Master == "" {
				rel, err := filepath.Rel(dir, real)
				if err != nil {
					return domain.SourceLocation{}, err
				}
				found = domain.SourceLocation{Master: m.ID, Path: filepath.ToSlash(rel)}
			}
			if declared {
				return found, nil
			}
		}
		if dir == filepath.Dir(dir) {
			return found, nil
		}
	}
}

// ---- Paths on this computer ----

func (e env) pathsFile() string {
	if e.configDir == "" {
		return ""
	}
	return filepath.Join(e.configDir, "masters.json")
}

// masterPaths are the last known paths of the master folders; empty if nothing was declared here.
func (e env) masterPaths() map[domain.MasterFolderID]string {
	paths := map[domain.MasterFolderID]string{}
	if f := e.pathsFile(); f != "" {
		if b, err := os.ReadFile(f); err == nil {
			_ = json.Unmarshal(b, &paths)
		}
	}
	return paths
}

func (e env) savePaths(paths map[domain.MasterFolderID]string) error {
	f := e.pathsFile()
	if f == "" {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(f), 0o700); err != nil {
		return err
	}
	return writeJSONFile(f, paths)
}

// pluggedIn: the folder is at this path now, and it is the right one.
func pluggedIn(dir string, id domain.MasterFolderID) bool {
	if dir == "" {
		return false
	}
	m, err := readMarker(dir)
	return err == nil && m.ID == id
}

// overwritten gives the master folders declared at this path, when it now holds the identifier of
// another one: that disk was copied there, .graphorama included, or it is mounted there instead. Two
// disks declared at the same path, one plugged in after the other, are not such a case.
func overwritten(dir string, found domain.MasterFolderID, known, paths map[domain.MasterFolderID]string) []domain.MasterFolderID {
	if known[found] == "" || paths[found] == dir {
		return nil
	}
	var own []domain.MasterFolderID
	for id, path := range paths {
		if path == dir && known[id] != "" {
			own = append(own, id)
		}
	}
	return own
}

// masterState describes where a master folder that is not plugged in should be.
func masterState(id domain.MasterFolderID, known, paths map[domain.MasterFolderID]string) (state, advice string) {
	dir := paths[id]
	if m, err := readMarker(dir); dir != "" && err == nil && len(overwritten(dir, m.ID, known, paths)) > 0 {
		return fmt.Sprintf("not plugged in: “%s” is in its place", known[m.ID]),
			fmt.Sprintf("If “%s” was copied to %s, give “%s” its identifier back: graphorama master add \"%s\" \"%s\" --copy", known[m.ID], dir, known[id], known[id], dir)
	}
	return "not plugged in", ""
}

// ---- Commands ----

func runMaster(ctx context.Context, args []string, e env) error {
	if len(args) == 0 {
		return fmt.Errorf("master expects add, list or remove: %w", errUsage)
	}
	switch args[0] {
	case "add":
		return runMasterAdd(ctx, args[1:], e)
	case "list":
		return runMasterList(ctx, args[1:], e)
	case "remove":
		return runMasterRemove(ctx, args[1:], e)
	}
	return fmt.Errorf("unknown command “master %s”: %w", args[0], errUsage)
}

func runMasterAdd(ctx context.Context, args []string, e env) error {
	fset := flag.NewFlagSet("master add", flag.ContinueOnError)
	fset.SetOutput(e.stderr)
	moved := fset.Bool("moved", false, "the folder is a known master folder, at a new path")
	copied := fset.Bool("copy", false, "the folder is a copy of a known master folder")
	if err := fset.Parse(interspersed(args, "moved", "copy")); err != nil {
		return errUsage
	}
	if fset.NArg() != 2 || (*moved && *copied) {
		return fmt.Errorf("master add expects a name and a folder: %w", errUsage)
	}
	name := fset.Arg(0)
	dir, err := realPath(fset.Arg(1))
	if err != nil {
		return err
	}
	if fi, err := os.Stat(dir); err != nil {
		return err
	} else if !fi.IsDir() {
		return fmt.Errorf("%s is not a folder", dir)
	}
	client, err := e.client()
	if err != nil {
		return err
	}
	masters, err := client.Masters(ctx)
	if err != nil {
		return err
	}
	known := map[domain.MasterFolderID]string{}
	for _, m := range masters {
		known[m.Master.ID] = m.Master.Name
	}
	paths := e.masterPaths()

	found, err := readMarker(dir)
	id, restored := found.ID, false
	if err == nil {
		for _, own := range overwritten(dir, found.ID, known, paths) {
			if strings.EqualFold(known[own], name) {
				id, restored = own, true
			}
		}
	}
	switch {
	case restored && (*copied || (!*moved && pluggedIn(paths[found.ID], found.ID))): // a disk was copied over it
	case errors.Is(err, fs.ErrNotExist):
		id = domain.MasterFolderID(system.UUIDGenerator{}.NewID())
	case err != nil:
		return err
	case known[found.ID] != "" && paths[found.ID] != dir:
		// The identifier came with the files: is it the same folder, or a copy of it?
		isCopy := *copied
		if !*moved && !*copied {
			if pluggedIn(paths[found.ID], found.ID) {
				fmt.Fprintf(e.stdout, "Copy of “%s”, which is still in %s\n", known[found.ID], paths[found.ID])
				isCopy = true
			} else if isCopy, err = e.askCopy(known[found.ID]); err != nil {
				return err
			}
		}
		if restored = restored && isCopy; restored {
			break
		}
		id = found.ID
		if isCopy {
			id = domain.MasterFolderID(system.UUIDGenerator{}.NewID())
		}
	}
	if err := client.SaveMaster(ctx, id, name); err != nil {
		return err
	}
	if id != found.ID || name != found.Name {
		if err := writeMarker(dir, marker{ID: id, Name: name}); err != nil {
			if known[id] == "" {
				_ = client.DeleteMaster(ctx, id) // a folder nobody can recognize is of no use
			}
			return fmt.Errorf("the folder must be writable, to hold its identifier: %w", err)
		}
	}
	paths[id] = dir
	if err := e.savePaths(paths); err != nil {
		return err
	}
	switch old := known[id]; {
	case restored:
		fmt.Fprintf(e.stdout, "✓ “%s” has its identifier again: %s\n", name, dir)
	case old == "":
		fmt.Fprintf(e.stdout, "✓ master folder “%s”: %s\n", name, dir)
	case old == name:
		fmt.Fprintf(e.stdout, "✓ “%s” is now in %s\n", name, dir)
	default:
		fmt.Fprintf(e.stdout, "✓ “%s”, formerly “%s”, is in %s\n", name, old, dir)
	}
	return nil
}

func (e env) askCopy(name string) (bool, error) {
	fmt.Fprintf(e.stdout, "This folder holds the identifier of the master folder “%s”.\n", name)
	fmt.Fprint(e.stdout, "  m: it is the same folder, moved or plugged in elsewhere\n  c: it is a copy, and the first one still exists\n[m/c] ")
	line, _ := e.in().ReadString('\n')
	switch strings.ToLower(strings.TrimSpace(line)) {
	case "m":
		return false, nil
	case "c":
		return true, nil
	}
	fmt.Fprintln(e.stdout)
	return false, errors.New("nothing was changed; answer m or c, or run again with --moved or --copy")
}

func runMasterList(ctx context.Context, args []string, e env) error {
	if len(args) > 0 {
		return fmt.Errorf("master list takes no argument: %w", errUsage)
	}
	client, err := e.client()
	if err != nil {
		return err
	}
	masters, err := client.Masters(ctx)
	if err != nil {
		return err
	}
	if len(masters) == 0 {
		fmt.Fprintln(e.stdout, "No master folder: declare one with graphorama master add <name> <folder>")
		return nil
	}
	paths := e.masterPaths()
	known := map[domain.MasterFolderID]string{}
	for _, m := range masters {
		known[m.Master.ID] = m.Master.Name
	}
	var advices []string
	tw := tabwriter.NewWriter(e.stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintln(tw, "NAME\tPHOTOS\tSTATE\tFOLDER")
	for _, m := range masters {
		dir := paths[m.Master.ID]
		state, advice := masterState(m.Master.ID, known, paths)
		if advice != "" {
			advices = append(advices, advice)
		}
		if pluggedIn(dir, m.Master.ID) {
			state = "plugged in"
		}
		if dir == "" {
			state, dir = "not on this computer", "-"
		}
		fmt.Fprintf(tw, "%s\t%d\t%s\t%s\n", m.Master.Name, m.Photos, state, dir)
	}
	if err := tw.Flush(); err != nil {
		return err
	}
	for _, a := range advices {
		fmt.Fprintln(e.stdout, a)
	}
	return nil
}

// onlyIn counts the photos whose export or original has no other known place than a master folder.
func onlyIn(ctx context.Context, client app.GalleryClient, id domain.MasterFolderID) int {
	list, err := client.ListSources(ctx, false)
	if err != nil {
		return 0 // a warning that cannot be given does not prevent the command
	}
	n := 0
	for _, p := range list {
		if p.Source == nil {
			continue
		}
		for _, kind := range []domain.SourceKind{domain.SourceExport, domain.SourceOriginal} {
			places := p.Source.Of(kind)
			if len(places) > 0 && !slices.ContainsFunc(places, func(l domain.SourceLocation) bool { return l.Master != id }) {
				n++
				break
			}
		}
	}
	return n
}

func runMasterRemove(ctx context.Context, args []string, e env) error {
	fset := flag.NewFlagSet("master remove", flag.ContinueOnError)
	fset.SetOutput(e.stderr)
	yes := fset.Bool("yes", false, "do not ask for confirmation")
	if err := fset.Parse(interspersed(args, "yes")); err != nil {
		return errUsage
	}
	if fset.NArg() != 1 {
		return fmt.Errorf("master remove expects a name: %w", errUsage)
	}
	client, err := e.client()
	if err != nil {
		return err
	}
	masters, err := client.Masters(ctx)
	if err != nil {
		return err
	}
	for _, m := range masters {
		if !strings.EqualFold(m.Master.Name, fset.Arg(0)) {
			continue
		}
		if n := onlyIn(ctx, client, m.Master.ID); n > 0 {
			fmt.Fprintf(e.stdout, "⚠ “%s” is the only known place of %d photo(s): if they are elsewhere now, plug that disk in and run graphorama sync first\n", m.Master.Name, n)
		}
		if !*yes {
			fmt.Fprintf(e.stdout, "Forget the master folder “%s” and the places of %d photo(s) in it? Its files are left alone. [y/N] ", m.Master.Name, m.Photos)
			answer, _ := e.in().ReadString('\n')
			if a := strings.ToLower(strings.TrimSpace(answer)); a != "y" && a != "yes" {
				fmt.Fprintln(e.stdout, "Cancelled: nothing was changed.")
				return nil
			}
		}
		if err := client.DeleteMaster(ctx, m.Master.ID); err != nil {
			return err
		}
		paths := e.masterPaths()
		delete(paths, m.Master.ID)
		if err := e.savePaths(paths); err != nil {
			return err
		}
		fmt.Fprintf(e.stdout, "✓ “%s” forgotten; its files were left alone\n", m.Master.Name)
		return nil
	}
	return fmt.Errorf("%w: “%s”", app.ErrMasterNotFound, fset.Arg(0))
}

// ---- where ----

func runWhere(ctx context.Context, args []string, e env) error {
	if len(args) != 1 {
		return fmt.Errorf("where expects an identifier or a slug: %w", errUsage)
	}
	client, err := e.client()
	if err != nil {
		return err
	}
	photo, d, err := client.FindSource(ctx, args[0])
	if errors.Is(err, app.ErrNoSource) {
		return fmt.Errorf("%w: it was uploaded from the browser, or before the places were recorded; run graphorama sync, or push it again", err)
	}
	if err != nil {
		return err
	}
	fmt.Fprintf(e.stdout, "“%s” (%s), pushed on %s\n", photo.Title, photo.Slug, localTime(d.PushedAt))
	paths := e.masterPaths()
	if d.OriginalIsExport() {
		fmt.Fprintln(e.stdout, "Original: the pushed file itself, no other one was found")
		writePlaces(e, d.Exports, paths)
		return nil
	}
	fmt.Fprintln(e.stdout, "Original")
	writePlaces(e, d.Originals, paths)
	fmt.Fprintln(e.stdout, "Export")
	writePlaces(e, d.Exports, paths)
	return nil
}

func writePlaces(e env, places []app.NamedLocation, paths map[domain.MasterFolderID]string) {
	if len(places) == 0 {
		fmt.Fprintln(e.stdout, "  no known place")
	}
	for _, l := range places {
		fmt.Fprintf(e.stdout, "  %s\n", describePlace(l.SourceLocation, l.MasterName))
		if dir := paths[l.Master]; l.Master != "" && pluggedIn(dir, l.Master) {
			path := filepath.Join(dir, filepath.FromSlash(l.Path))
			if _, err := os.Stat(path); err == nil {
				fmt.Fprintf(e.stdout, "    here: %s\n", path)
			} else {
				fmt.Fprintln(e.stdout, "    no longer there: moved, renamed or deleted")
			}
		}
		fmt.Fprintf(e.stdout, "    checked on %s\n", l.CheckedAt.Local().Format(time.DateOnly))
	}
}

func describePlace(l domain.SourceLocation, master string) string {
	if l.Master == "" {
		return l.Path + " (outside the master folders)"
	}
	return master + ": " + l.Path
}
