// Command graphorama: publishes photos from the photographer's computer (F-20 to F-26).
//
//	graphorama push [--archive] [--logo logo.png] [--hidden] [--replace | --new] [--overwrite] photo.jpg… | folder
//	graphorama list
//	graphorama hide <id|slug>   graphorama show <id|slug>
//	graphorama delete [--yes] <id|slug>
//	graphorama where <id|slug>
//	graphorama sync [-n]
//	graphorama master add <name> <folder> | list | remove <name>
//	graphorama backup [--status]
//
// Configuration: GRAPHORAMA_URL and GRAPHORAMA_TOKEN, in the environment or in the file
// ~/.config/graphorama/env (see docs/cli.md).
package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/almageste/graphorama/internal/adapters/apiclient"
	"github.com/almageste/graphorama/internal/adapters/exif"
	"github.com/almageste/graphorama/internal/adapters/imaging"
	"github.com/almageste/graphorama/internal/adapters/localfs"
	"github.com/almageste/graphorama/internal/adapters/s3store"
	"github.com/almageste/graphorama/internal/adapters/system"
	"github.com/almageste/graphorama/internal/app"
	"github.com/almageste/graphorama/internal/config"
	"github.com/almageste/graphorama/internal/domain"
)

const usage = `graphorama: publish photos to a Graphorama gallery

Commands:
  push [options] <files or folders>       publish or update photos (JPEG, TIFF, PNG)
      --archive        also send the originals (RAW + XMP) to cold storage
      --logo <png>     image watermark instead of the text of the portfolio
      --hidden         publish the photos as hidden
      --review         review the tags suggested by AI before publishing
      --no-ai          no tag suggestions
      -n, --dry-run    show what would be done, change nothing
      --new            publish a second version of a photo already online
      --replace        replace the image of an existing photo (same id) even if it
                       looks like another photo (other shooting date, other framing)
      --overwrite      replace without asking what was changed in the admin since
                       the last push (title, caption, tags, series, products)
  push --changed                          send again the photos online whose export or
                                          description file changed on the disks plugged in
  push --missing                          publish again the photos that are no longer online,
                                          from the record kept in the master folders
      --from <url>     address of the former site, if it changed
      --yes            do not ask for confirmation
  suggest <id|slug>… | --all              run the suggestions again on online photos
  list                                    list the photos of the portfolio
  hide <id|slug>                          hide a photo
  show <id|slug>                          publish a hidden photo again
  delete [--yes] <id|slug>                delete a photo and its files
  where <id|slug>                         tell where the original of a photo is
  sync                                    compare the photos online with the master folders
                                          plugged in, and correct where their files are
      -n, --dry-run    show what would be corrected, change nothing
  master add <name> <folder>              declare a folder where you keep your originals
      --moved          known master folder, at a new path (do not ask)
      --copy           copy of a known master folder (do not ask)
  master list                             list the master folders
  master remove [--yes] <name>            forget a master folder; its files are left alone
  backup [--status]                       copy the whole server outside it now, and wait
                                          for the end; --status only shows the last copy

Configuration (environment or ~/.config/graphorama/env):
  GRAPHORAMA_URL     address of the gallery, for example https://photos.example.com
  GRAPHORAMA_TOKEN   API token (graphorama-server token create)
  GRAPHORAMA_ARCHIVE_DIR or GRAPHORAMA_ARCHIVE_BUCKET (+ _ENDPOINT, _REGION,
  _ACCESS_KEY_ID, _SECRET_ACCESS_KEY, _STORAGE_CLASS) for --archive
  GRAPHORAMA_AI_KEY  Scaleway Generative APIs key (tag suggestions); or
  GRAPHORAMA_AI_URL  other OpenAI-compatible provider (Ollama: http://localhost:11434/v1)
  GRAPHORAMA_AI_MODEL, GRAPHORAMA_AI_TIMEOUT (20s by default), GRAPHORAMA_AI=off
`

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	lookup, err := lookupWithConfigFile(os.Stderr)
	if err == nil {
		err = run(ctx, os.Args[1:], env{lookup: lookup, stdin: bufio.NewReader(os.Stdin), stdout: os.Stdout, stderr: os.Stderr, clock: system.Clock{}, configDir: configDir()})
	}
	if err != nil {
		if !errors.Is(err, flag.ErrHelp) {
			fmt.Fprintln(os.Stderr, "graphorama:", err)
		}
		if errors.Is(err, errUsage) {
			os.Exit(2)
		}
		os.Exit(1)
	}
}

// configDir is the folder of the configuration of the command; empty if the system has none.
func configDir() string {
	dir, err := os.UserConfigDir()
	if err != nil {
		return ""
	}
	return filepath.Join(dir, "graphorama")
}

func lookupWithConfigFile(stderr io.Writer) (config.Lookup, error) {
	dir := configDir()
	if dir == "" {
		return os.LookupEnv, nil
	}
	path := filepath.Join(dir, "env")
	warnIfShared(stderr, path)
	return config.WithDotEnv(os.LookupEnv, path)
}

// warnIfShared warns when the configuration file, which contains the API token, can be read by
// other accounts of the machine (S-04), as ssh does for its keys.
func warnIfShared(w io.Writer, path string) {
	if runtime.GOOS == "windows" {
		return // Unix permissions do not apply
	}
	info, err := os.Stat(path)
	if err != nil || info.Mode().Perm()&0o077 == 0 {
		return
	}
	fmt.Fprintf(w, "graphorama: warning, %s contains the API token and other accounts on this machine can read it;"+
		" fix it with: chmod 600 '%s'\n", path, path)
}

var errUsage = errors.New("incorrect usage (graphorama help)")

// env groups the inputs and outputs: tests provide dummy ones.
type env struct {
	lookup config.Lookup
	// stdin is shared: several questions in a row read the same buffer.
	stdin          *bufio.Reader
	stdout, stderr io.Writer
	clock          app.Clock
	// configDir remembers the paths of the master folders; empty: nothing is remembered.
	configDir string
}

func (e env) in() *bufio.Reader {
	if e.stdin == nil {
		return bufio.NewReader(strings.NewReader(""))
	}
	return e.stdin
}

func (e env) get(name string) string {
	v, _ := e.lookup(name)
	return strings.TrimSpace(v)
}

func run(ctx context.Context, args []string, e env) error {
	if len(args) == 0 {
		fmt.Fprint(e.stderr, usage)
		return errUsage
	}
	cmd, rest := args[0], args[1:]
	switch cmd {
	case "help", "-h", "--help":
		fmt.Fprint(e.stdout, usage)
		return nil
	case "push":
		return runPush(ctx, rest, e)
	case "list":
		return runList(ctx, rest, e)
	case "suggest":
		return runSuggest(ctx, rest, e)
	case "hide", "show":
		return runStatus(ctx, cmd, rest, e)
	case "delete":
		return runDelete(ctx, rest, e)
	case "where":
		return runWhere(ctx, rest, e)
	case "sync":
		return runSync(ctx, rest, e)
	case "master":
		return runMaster(ctx, rest, e)
	case "backup":
		return runBackup(ctx, rest, e)
	}
	return fmt.Errorf("unknown command %q: %w", cmd, errUsage)
}

func (e env) client() (app.GalleryClient, error) {
	url := e.get("GRAPHORAMA_URL")
	if url == "" {
		return nil, errors.New("GRAPHORAMA_URL is not set (address of the gallery)")
	}
	c, err := apiclient.New(url, e.get("GRAPHORAMA_TOKEN"), nil)
	if err != nil {
		return nil, err
	}
	c.OnWait = func(d time.Duration) {
		fmt.Fprintf(e.stderr, "  … the server asks to slow down: going on in %.0f s\n", d.Seconds())
	}
	return c, nil
}

// archive builds the cold storage of the CLI: a folder, or an S3 bucket with its own credentials
// (never those of the server). nil if nothing is configured.
func (e env) archive() (app.ArchiveStore, error) {
	if dir := e.get("GRAPHORAMA_ARCHIVE_DIR"); dir != "" {
		return localfs.NewArchiveStore(dir)
	}
	bucket := e.get("GRAPHORAMA_ARCHIVE_BUCKET")
	if bucket == "" {
		return nil, nil
	}
	key, secret := e.get("GRAPHORAMA_ARCHIVE_ACCESS_KEY_ID"), e.get("GRAPHORAMA_ARCHIVE_SECRET_ACCESS_KEY")
	if key == "" || secret == "" {
		return nil, errors.New("GRAPHORAMA_ARCHIVE_ACCESS_KEY_ID and GRAPHORAMA_ARCHIVE_SECRET_ACCESS_KEY are required with GRAPHORAMA_ARCHIVE_BUCKET")
	}
	region := e.get("GRAPHORAMA_ARCHIVE_REGION")
	if region == "" {
		region = "fr-par"
	}
	endpoint := e.get("GRAPHORAMA_ARCHIVE_ENDPOINT")
	if endpoint == "" && region == "fr-par" {
		endpoint = "https://s3.fr-par.scw.cloud"
	}
	client := s3store.NewClient(s3store.Options{Endpoint: endpoint, Region: region, AccessKeyID: key, SecretAccessKey: secret,
		UsePathStyle: e.get("GRAPHORAMA_ARCHIVE_FORCE_PATH_STYLE") == "true"})
	return s3store.NewArchiveStore(client, bucket, e.get("GRAPHORAMA_ARCHIVE_STORAGE_CLASS")), nil
}

// ---- push -------------------------------------------------------------------------------

func runPush(ctx context.Context, args []string, e env) error {
	fs := flag.NewFlagSet("push", flag.ContinueOnError)
	fs.SetOutput(e.stderr)
	archive := fs.Bool("archive", false, "also send the originals (RAW + XMP) to cold storage")
	logo := fs.String("logo", "", "PNG image to use as a watermark")
	hidden := fs.Bool("hidden", false, "publish the photos as hidden")
	review := fs.Bool("review", false, "review the suggested tags before publishing")
	noAI := fs.Bool("no-ai", false, "no tag suggestions")
	replace := fs.Bool("replace", false, "replace the image of an existing photo without asking, even if it looks like another photo")
	newVersion := fs.Bool("new", false, "publish a second version of a photo already online without asking")
	overwrite := fs.Bool("overwrite", false, "replace without asking what was changed in the admin since the last push")
	changed := fs.Bool("changed", false, "send again the photos online whose export or description file changed")
	missing := fs.Bool("missing", false, "publish again the photos of the record that are no longer online")
	from := fs.String("from", "", "with --missing: address of the former site, if it changed")
	yes := fs.Bool("yes", false, "with --missing: do not ask for confirmation")
	dry := dryRunFlag(fs)
	if err := fs.Parse(interspersed(args, "changed", "missing", "yes", "n", "dry-run", "archive", "hidden", "review", "no-ai", "replace", "new", "overwrite")); err != nil {
		return errUsage
	}
	if *replace && *newVersion {
		return fmt.Errorf("choose --replace or --new: %w", errUsage)
	}
	if *changed && *missing {
		return fmt.Errorf("choose --changed or --missing: %w", errUsage)
	}
	if (*from != "" || *yes) && !*missing {
		return fmt.Errorf("--from and --yes go with --missing: %w", errUsage)
	}
	fromRecord := *changed || *missing
	if fromRecord && (fs.NArg() > 0 || *newVersion) {
		return fmt.Errorf("--changed and --missing find the files by themselves: %w", errUsage)
	}
	if !fromRecord && fs.NArg() == 0 {
		return fmt.Errorf("no file to publish: %w", errUsage)
	}
	var files []string
	var err error
	if !fromRecord {
		if files, err = expandSources(fs.Args()); err != nil {
			return err
		}
	}
	var logoPNG []byte
	if *logo != "" {
		if logoPNG, err = os.ReadFile(*logo); err != nil {
			return fmt.Errorf("logo: %w", err)
		}
	}
	client, err := e.client()
	if err != nil {
		return err
	}
	uc := app.PushPhoto{Client: client, Exif: exif.Reader{}, Images: imaging.Processor{}, Clock: e.clock}
	if *archive {
		if uc.Archive, err = e.archive(); err != nil {
			return err
		}
		if uc.Archive == nil {
			return errors.New("--archive: set GRAPHORAMA_ARCHIVE_DIR or GRAPHORAMA_ARCHIVE_BUCKET")
		}
	}
	opts := app.PushOptions{WatermarkPNG: logoPNG, Archive: *archive, NoAI: *noAI, Replace: *replace,
		Overwrite: *overwrite, ConfirmOverwrite: e.confirmOverwrite,
		NewVersion: *newVersion, Duplicate: e.askDuplicate(), DryRun: *dry}
	if !*noAI {
		if uc.Suggester, uc.SuggestTimeout, err = e.suggester(); err != nil {
			return err
		}
	}
	portfolio, err := client.Portfolio(ctx)
	if err != nil {
		return err
	}
	fmt.Fprintf(e.stdout, "Portfolio “%s” (%s)\n", portfolio.Name, portfolio.URL)
	switch {
	case *noAI:
	case uc.Suggester == nil:
		fmt.Fprintln(e.stdout, "Tag suggestions disabled: GRAPHORAMA_AI_KEY is not set")
		if *review {
			return errors.New("--review requires an AI provider (GRAPHORAMA_AI_KEY or GRAPHORAMA_AI_URL)")
		}
	case *review:
		opts.Review = e.review
	}

	run := pushRun{uc: uc, client: client, portfolio: portfolio, hidden: *hidden, opts: opts, env: e, planned: &[]plannedPhoto{}}
	switch {
	case *changed:
		return run.changed(ctx)
	case *missing:
		return run.missing(ctx, *from, *yes)
	}
	run.masters, run.record = e.knownMasters(ctx, client)
	jobs := make([]pushJob, 0, len(files))
	for _, f := range files {
		jobs = append(jobs, pushJob{path: f})
	}
	return run.all(ctx, jobs)
}

// pushRun is a call to push: what is common to its files.
type pushRun struct {
	uc        app.PushPhoto
	client    app.GalleryClient
	portfolio app.RemotePortfolio
	hidden    bool
	opts      app.PushOptions
	masters   map[domain.MasterFolderID]string
	record    bool // where the files are is recorded
	env       env
	// planned are the photos a dry run would publish.
	planned *[]plannedPhoto
	// former is the record of the former address of the site (F-90).
	former *siteRecord
}

// pushJob is a file to push; prepare, if given, completes what was read next to it.
type pushJob struct {
	path    string
	load    loadOptions
	prepare func(src *app.PushSource) error
}

func (r pushRun) all(ctx context.Context, jobs []pushJob) error {
	var failed int
	for _, j := range jobs {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := r.one(ctx, j); err != nil {
			failed++
			fmt.Fprintf(r.env.stdout, "  ✗ %v\n", err)
		}
	}
	if r.opts.DryRun {
		fmt.Fprintln(r.env.stdout, "\nDry run: nothing was changed.")
	} else if r.record && failed < len(jobs) {
		r.env.keepRecord(ctx, r.client, r.portfolio.URL, r.env.disks(r.masters), r.former)
	}
	if failed > 0 {
		return fmt.Errorf("%d of %d photo(s) not published", failed, len(jobs))
	}
	return nil
}

func (r pushRun) one(ctx context.Context, j pushJob) error {
	uc, p, path, opts, masters, record, e := r.uc, r.portfolio, j.path, r.opts, r.masters, r.record, r.env
	fmt.Fprintf(e.stdout, "\n%s\n", path)
	src, err := loadSourceFor(path, j.load)
	if err != nil {
		return err
	}
	if r.hidden {
		src.Spec.Hidden = true
	}
	if record {
		if err := findPlaces(&src, path, masters, e.masterPaths()); err != nil {
			return err
		}
	}
	if j.prepare != nil {
		if err := j.prepare(&src); err != nil {
			return err
		}
	}
	res, err := uc.Execute(ctx, p, src, opts)
	if opts.DryRun {
		return r.describeDryRun(path, res, err)
	}
	if errors.Is(err, app.ErrImageChanged) {
		return fmt.Errorf("%w\n    nothing was sent; check the id in the description file, or run again with --replace to replace its image", err)
	}
	if de, ok := errors.AsType[*app.DuplicateError](err); ok {
		if opts.Replace && len(de.Matches) == 1 {
			return fmt.Errorf("%w\n    nothing was sent: it could be another shot, --replace cannot tell for sure; run again in a terminal to choose, or give the id of the photo in the description file", de)
		}
		if opts.Replace {
			return fmt.Errorf("%w\n    nothing was sent: --replace cannot choose between them; run again without it, or give the id of the right one in the description file", de)
		}
		return fmt.Errorf("%w\n    nothing was sent; run again with --replace to replace its image, or with --new to publish a second version", de)
	}
	if oe, ok := errors.AsType[*app.OverwriteError](err); ok && oe.Revision != 0 {
		// Changed in the admin between the check and the publication.
		writeChanges(e.stdout, oe.Changes)
	}
	if errors.Is(err, app.ErrWouldOverwrite) || errors.Is(err, errNoConfirmation) {
		return fmt.Errorf("%w\n    nothing was sent; run again with --overwrite to replace these values, or copy them into the description file", err)
	}
	if err != nil {
		return err
	}
	if !res.Unchanged {
		fmt.Fprintf(e.stdout, "  EXIF: %s\n", describeMeta(res.Metadata))
		if res.Metadata.HasGPS {
			fmt.Fprintln(e.stdout, "  GPS found in the source: never published, removed from the online files")
		}
		fmt.Fprintf(e.stdout, "  Processing: %d × %d, %d files without metadata in %s\n", res.Width, res.Height, res.Files, seconds(res.Processing))
		fmt.Fprintf(e.stdout, "  Upload: %s in %s\n", megabytes(res.Bytes), seconds(res.Uploading))
	}
	if record {
		describeOriginal(e, src, masters, res.SourceErr)
	}
	if opts.Archive {
		switch {
		case errors.Is(res.ArchiveErr, app.ErrNoOriginals):
			fmt.Fprintln(e.stdout, "  ⚠ Archive: no RAW with the same name next to the export, nothing to archive")
		case res.ArchiveErr != nil:
			fmt.Fprintf(e.stdout, "  ⚠ Archive: %v (the photo is published)\n", res.ArchiveErr)
		default:
			fmt.Fprintf(e.stdout, "  Archive: %d original(s) sent, %d already archived\n", len(res.Archived), len(res.AlreadyArchived))
			for _, k := range res.Archived {
				fmt.Fprintf(e.stdout, "    + %s\n", k)
			}
		}
	}
	switch {
	case opts.NoAI || uc.Suggester == nil || res.Unchanged:
	case res.AIErr != nil:
		fmt.Fprintf(e.stdout, "  ⚠ AI tags: %v (the photo is published)\n", res.AIErr)
	case opts.Review != nil && res.ReviewErr != nil:
		fmt.Fprintf(e.stdout, "  ⚠ AI tags: %v; %d suggestion(s) left pending review: %s\n", res.ReviewErr, res.Recorded, describeTags(res.Suggestions))
	case opts.Review != nil:
		fmt.Fprintf(e.stdout, "  AI tags: %d accepted and published, %d decision(s) saved in %s\n", len(res.Accepted), res.Recorded, seconds(res.Suggesting))
	default:
		fmt.Fprintf(e.stdout, "  AI tags: %d suggestion(s) pending review in %s; suggested: %s%s\n", res.Recorded, seconds(res.Suggesting),
			describeTags(res.Suggestions), alreadyJudged(res.Suggestions, res.Recorded))
	}
	if res.Unchanged {
		fmt.Fprintf(e.stdout, "  ✓ %s: already online, nothing to send (--replace sends it anyway): %s\n", res.Photo.Title, res.Photo.URL)
		return nil
	}
	if res.Match == app.MatchFile && src.Spec.ID != "" && res.Photo.SourceHash == app.SourceHashOf(src.Spec.ID, nil) {
		fmt.Fprintf(e.stdout, "  Identifier “%s” attached to the photo already online\n", src.Spec.ID)
	}
	verb := "updated"
	switch {
	case res.Created:
		verb = "created"
	case res.Replaced:
		verb = "updated, new image"
	}
	if res.Created && src.Spec.Title == "" {
		fmt.Fprintln(e.stdout, "  no title in a description file: taken from the file name")
	}
	state := ""
	if res.Photo.Status == domain.PhotoHidden {
		state = ", hidden"
	}
	fmt.Fprintf(e.stdout, "  ✓ %s (%s%s) in %s: %s\n", res.Photo.Title, verb, state, seconds(res.Total), res.Photo.URL)
	return nil
}

// plannedPhoto is a photo a dry run would publish: the next files of the batch are compared to it, as
// the server would do.
type plannedPhoto struct {
	path string
	res  app.PushResult
}

func (p plannedPhoto) sameAs(o plannedPhoto) string {
	a, b := p.res, o.res
	if a.ExportDigest == b.ExportDigest {
		return "nothing more to send: same file"
	}
	if a.OriginalDigest != "" && a.OriginalDigest == b.OriginalDigest {
		return "would ask what to do: same original"
	}
	ta, tb, camera := a.Metadata.TakenAt, b.Metadata.TakenAt, a.Metadata.Technical.Camera
	if ta != nil && tb != nil && camera != "" && camera == b.Metadata.Technical.Camera && ta.Truncate(time.Second).Equal(tb.Truncate(time.Second)) {
		if same, _ := domain.SameShotNumber([]string{p.path}, []string{o.path}); same {
			return "would ask what to do: same shot"
		}
	}
	return ""
}

// describeDryRun tells what a push would do; a question to answer is not a failure.
func (r pushRun) describeDryRun(path string, res app.PushResult, err error) error {
	e := r.env
	if de, ok := errors.AsType[*app.DuplicateError](err); ok {
		fmt.Fprintln(e.stdout, "  would ask what to do, this photo seems to be online already:")
		for _, m := range de.Matches {
			fmt.Fprintf(e.stdout, "    “%s” (%s): %s\n", m.Photo.Title, m.Photo.Slug, describeMatch(m))
		}
		return nil
	}
	switch {
	case err != nil:
		return err
	case res.Unchanged:
		fmt.Fprintf(e.stdout, "  nothing to send: “%s” is online as is\n", res.Photo.Title)
	case res.Unrecognized:
		fmt.Fprintln(e.stdout, "  would be sent; this server is too old to tell whether the photo is online already: update it")
	case res.Created:
		p := plannedPhoto{path, res}
		for _, o := range *r.planned {
			if what := p.sameAs(o); what != "" {
				fmt.Fprintf(e.stdout, "  %s as %s\n", what, o.path)
				return nil
			}
		}
		*r.planned = append(*r.planned, p)
		fmt.Fprintln(e.stdout, "  would publish a new photo")
	default:
		fmt.Fprintf(e.stdout, "  would update “%s” (%s)\n", res.Photo.Title, res.Photo.Slug)
		if len(res.Changes) > 0 {
			fmt.Fprintln(e.stdout, "  would ask before replacing what was changed in the admin:")
			writeChanges(e.stdout, res.Changes)
		}
	}
	return nil
}

// knownMasters lists the master folders of the portfolio, by identifier. Recording where the photos
// come from never prevents a push: false if the server does not do it.
func (e env) knownMasters(ctx context.Context, client app.GalleryClient) (map[domain.MasterFolderID]string, bool) {
	list, err := client.Masters(ctx)
	if err != nil {
		fmt.Fprintf(e.stdout, "⚠ The places of the files will not be recorded: %v\n", err)
		return nil, false
	}
	known := map[domain.MasterFolderID]string{}
	for _, m := range list {
		known[m.Master.ID] = m.Master.Name
	}
	return known, true
}

func describeOriginal(e env, src app.PushSource, masters map[domain.MasterFolderID]string, err error) {
	switch {
	case err != nil:
		fmt.Fprintf(e.stdout, "  ⚠ Place of the original not recorded: %v (the photo is published)\n", err)
	case src.Original == nil && src.Known != nil && !src.Known.OriginalIsExport():
		fmt.Fprintln(e.stdout, "  Original: not at hand, its last known place is kept")
	case src.Original == nil:
		fmt.Fprintf(e.stdout, "  Original: the pushed file itself, %s\n", describePlace(src.Place, masters[src.Place.Master]))
	default:
		fmt.Fprintf(e.stdout, "  Original: %s\n", describePlace(src.Original.Place, masters[src.Original.Place.Master]))
	}
}

// confirmOverwrite shows what the push would replace and asks for confirmation (F-31). Without a
// terminal, nothing is replaced: --overwrite is needed.
func (e env) confirmOverwrite(photo string, changes []app.FieldChange) (bool, error) {
	fmt.Fprintf(e.stdout, "  ⚠ “%s” was changed in the admin since the last push. This push would replace:\n", photo)
	writeChanges(e.stdout, changes)
	fmt.Fprint(e.stdout, "  Replace these values? [y/N] ")
	line, err := e.in().ReadString('\n')
	if err != nil && line == "" {
		fmt.Fprintln(e.stdout)
		return false, errNoConfirmation
	}
	switch strings.ToLower(strings.TrimSpace(line)) {
	case "y", "yes":
		return true, nil
	}
	return false, nil
}

// askDuplicate asks whether a file that looks like a photo already online replaces it (F-88). An
// answer can cover the rest of the batch, but not the uncertain cases: they are asked one by one.
func (e env) askDuplicate() app.DuplicateFunc {
	forAll := ""
	return func(matches []app.RemoteMatch) (*app.RemoteMatch, error) {
		single := len(matches) == 1 && matches[0].Certain
		if single {
			switch forAll {
			case "r":
				fmt.Fprintf(e.stdout, "  Replaces “%s” (%s)\n", matches[0].Photo.Title, describeMatch(matches[0]))
				return &matches[0], nil
			case "n":
				fmt.Fprintf(e.stdout, "  Second version of “%s” (%s)\n", matches[0].Photo.Title, describeMatch(matches[0]))
				return nil, nil
			}
		}
		fmt.Fprintln(e.stdout, "  ⚠ This photo seems to be online already:")
		for i, m := range matches {
			fmt.Fprintf(e.stdout, "    %d. “%s” (%s): %s\n", i+1, m.Photo.Title, m.Photo.Slug, describeMatch(m))
		}
		replace := "r"
		if len(matches) > 1 {
			replace = "its number"
		}
		fmt.Fprintf(e.stdout, "  %s: replace its image, n: publish a second version, s: skip", replace)
		if single {
			fmt.Fprint(e.stdout, " (ra or na: same answer for the rest)")
		}
		for range 3 {
			fmt.Fprint(e.stdout, "\n  Answer: ")
			line, err := e.in().ReadString('\n')
			if err != nil && line == "" {
				fmt.Fprintln(e.stdout)
				return nil, &app.DuplicateError{Matches: matches}
			}
			answer := strings.ToLower(strings.Join(strings.Fields(line), ""))
			if single && (answer == "ra" || answer == "na") {
				forAll = answer[:1]
				answer = forAll
			}
			switch answer {
			case "n":
				return nil, nil
			case "s":
				return nil, app.ErrDuplicateSkipped
			case "r":
				if len(matches) == 1 {
					return &matches[0], nil
				}
			}
			if i, err := strconv.Atoi(answer); err == nil && i >= 1 && i <= len(matches) {
				return &matches[i-1], nil
			}
			fmt.Fprint(e.stdout, "  This answer is not in the list.")
		}
		fmt.Fprintln(e.stdout)
		return nil, &app.DuplicateError{Matches: matches}
	}
}

func describeMatch(m app.RemoteMatch) string {
	switch {
	case m.Reason == app.MatchFile:
		return "same file, with another identifier"
	case m.Reason == app.MatchOriginal:
		return "same original"
	case m.Reason == app.MatchShot && m.Certain:
		return "same camera, same second, same file number"
	case m.Reason == app.MatchShot:
		return "same camera, same second; perhaps another shot of the same burst"
	case m.Certain:
		return "same place in the master folder, other content"
	}
	return "same place in the master folder, but another shooting date"
}

var errNoConfirmation = errors.New("overwrite not confirmed (no terminal)")

func writeChanges(w io.Writer, changes []app.FieldChange) {
	for _, c := range changes {
		fmt.Fprintf(w, "    %s: %s → %s\n", c.Field, orNone(c.Current), orNone(c.New))
	}
}

func orNone(s string) string {
	if s == "" {
		return "(empty)"
	}
	return "“" + s + "”"
}

func describeMeta(m app.PhotoMetadata) string {
	t := m.Technical
	var parts []string
	for _, s := range []string{t.Camera, t.Lens} {
		if s != "" {
			parts = append(parts, s)
		}
	}
	if t.FocalMM > 0 {
		parts = append(parts, strings.TrimSuffix(fmt.Sprintf("%.1f", t.FocalMM), ".0")+" mm")
	}
	if t.Aperture > 0 {
		parts = append(parts, strings.TrimSuffix(fmt.Sprintf("f/%.1f", t.Aperture), ".0"))
	}
	if t.Shutter != "" {
		parts = append(parts, t.Shutter+" s")
	}
	if t.ISO > 0 {
		parts = append(parts, fmt.Sprintf("ISO %d", t.ISO))
	}
	if m.TakenAt != nil {
		parts = append(parts, "taken on "+m.TakenAt.Format("2 January 2006 at 15:04"))
	}
	if len(parts) == 0 {
		return "no data"
	}
	return strings.Join(parts, ", ")
}

func seconds(d time.Duration) string {
	return fmt.Sprintf("%.1f s", d.Seconds())
}

func megabytes(n int) string {
	return fmt.Sprintf("%.1f MB", float64(n)/1e6)
}

// interspersed moves the options after the files to the front, to accept “push photo.jpg --archive”
// as well as “push --archive photo.jpg”. bools lists the options without a value.
func interspersed(args []string, bools ...string) []string {
	var flags, rest []string
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--" {
			rest = append(rest, args[i+1:]...)
			break
		}
		if !strings.HasPrefix(a, "-") || a == "-" {
			rest = append(rest, a)
			continue
		}
		flags = append(flags, a)
		name := strings.TrimLeft(a, "-")
		isBool := strings.Contains(name, "=") || name == "h" || name == "help"
		for _, b := range bools {
			isBool = isBool || name == b
		}
		if !isBool && i+1 < len(args) {
			flags = append(flags, args[i+1])
			i++
		}
	}
	return append(append(flags, "--"), rest...)
}

// ---- list, hide, show, delete -----------------------------------------------------------

func runList(ctx context.Context, args []string, e env) error {
	if len(args) > 0 {
		return fmt.Errorf("list takes no argument: %w", errUsage)
	}
	client, err := e.client()
	if err != nil {
		return err
	}
	photos, err := client.ListPhotos(ctx)
	if err != nil {
		return err
	}
	tw := tabwriter.NewWriter(e.stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintln(tw, "SLUG\tSTATUS\tTITLE\tTAGS\tSERIES\tID")
	for _, p := range photos {
		state := map[domain.PhotoStatus]string{domain.PhotoPublished: "published", domain.PhotoHidden: "hidden", domain.PhotoDraft: "draft"}[p.Status]
		if p.ForSale {
			state += ", for sale"
		}
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\n", p.Slug, state, p.Title, strings.Join(p.Tags, ", "), strings.Join(p.Series, ", "), p.ID)
	}
	if err := tw.Flush(); err != nil {
		return err
	}
	fmt.Fprintf(e.stdout, "%d photo(s)\n", len(photos))
	return nil
}

func runStatus(ctx context.Context, cmd string, args []string, e env) error {
	if len(args) != 1 {
		return fmt.Errorf("%s expects an identifier or a slug: %w", cmd, errUsage)
	}
	client, err := e.client()
	if err != nil {
		return err
	}
	status, verb := domain.PhotoHidden, "hidden"
	if cmd == "show" {
		status, verb = domain.PhotoPublished, "published again"
	}
	p, err := client.SetStatus(ctx, args[0], status)
	if err != nil {
		return err
	}
	fmt.Fprintf(e.stdout, "✓ “%s” %s\n", p.Title, verb)
	if status == domain.PhotoHidden {
		// Hiding removes the page, not the images: their address stays valid (F-26).
		fmt.Fprintln(e.stdout, "  the page is no longer shown, but its images stay online at their address;"+
			" to remove them: graphorama delete")
	}
	return nil
}

func runDelete(ctx context.Context, args []string, e env) error {
	fs := flag.NewFlagSet("delete", flag.ContinueOnError)
	fs.SetOutput(e.stderr)
	yes := fs.Bool("yes", false, "do not ask for confirmation")
	if err := fs.Parse(interspersed(args, "yes")); err != nil {
		return errUsage
	}
	if fs.NArg() != 1 {
		return fmt.Errorf("delete expects an identifier or a slug: %w", errUsage)
	}
	ref := fs.Arg(0)
	client, err := e.client()
	if err != nil {
		return err
	}
	if !*yes {
		fmt.Fprintf(e.stdout, "Permanently delete “%s” and its online files? [y/N] ", ref)
		answer, _ := e.in().ReadString('\n')
		if a := strings.ToLower(strings.TrimSpace(answer)); a != "y" && a != "yes" {
			fmt.Fprintln(e.stdout, "Cancelled: nothing was deleted.")
			return nil
		}
	}
	if err := client.DeletePhoto(ctx, ref); err != nil {
		return err
	}
	fmt.Fprintf(e.stdout, "✓ “%s” deleted, including web and print files\n", ref)
	return nil
}
