package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/binary"
	"image"
	"image/color"
	"image/jpeg"
	"io/fs"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/almageste/graphorama/internal/adapters/imaging"
	"github.com/almageste/graphorama/internal/adapters/localfs"
	"github.com/almageste/graphorama/internal/adapters/markdown"
	"github.com/almageste/graphorama/internal/adapters/system"
	"github.com/almageste/graphorama/internal/app"
	"github.com/almageste/graphorama/internal/app/memory"
	"github.com/almageste/graphorama/internal/config"
	"github.com/almageste/graphorama/internal/domain"
	"github.com/almageste/graphorama/internal/web"
	"github.com/almageste/graphorama/themes"
)

// ---- Files ----

func touch(t *testing.T, paths ...string) {
	t.Helper()
	for _, p := range paths {
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(filepath.Base(p)), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func TestFindOriginals(t *testing.T) {
	d := t.TempDir()
	j := func(p ...string) string { return filepath.Join(append([]string{d}, p...)...) }
	touch(t, j("P1010234.RW2"), j("P1010234.RW2.xmp"), j("P1010234.RW2_01.xmp"), j("P1010235.RW2"), j("P1010235.RW2.xmp"),
		j("darktable_exported", "P1010234.jpg"), j("darktable_exported", "P1010234_01.jpg"),
		j("IMG_1.CR3"), j("IMG_1.xmp"), j("IMG_1.jpg"), j("alone.jpg"))
	for _, tc := range []struct {
		export string
		want   []string
	}{
		{j("darktable_exported", "P1010234.jpg"), []string{j("P1010234.RW2"), j("P1010234.RW2.xmp"), j("P1010234.RW2_01.xmp")}},
		{j("darktable_exported", "P1010234_01.jpg"), []string{j("P1010234.RW2"), j("P1010234.RW2.xmp"), j("P1010234.RW2_01.xmp")}},
		{j("IMG_1.jpg"), []string{j("IMG_1.CR3"), j("IMG_1.xmp")}},
		{j("alone.jpg"), nil},
	} {
		if got := findOriginals(tc.export); !slices.Equal(got, tc.want) {
			t.Errorf("%s :\n %v\nattendu\n %v", tc.export, got, tc.want)
		}
	}
}

func TestFindSidecarAndExpand(t *testing.T) {
	d := t.TempDir()
	touch(t, filepath.Join(d, "a.jpg"), filepath.Join(d, "a.yaml"), filepath.Join(d, "b.tif"), filepath.Join(d, "b.tif.yml"),
		filepath.Join(d, "c.png"), filepath.Join(d, "notes.txt"), filepath.Join(d, ".cache.jpg"), filepath.Join(d, "sous", "d.jpg"))
	if got := findSidecar(filepath.Join(d, "a.jpg")); got != filepath.Join(d, "a.yaml") {
		t.Errorf("a: %q", got)
	}
	if got := findSidecar(filepath.Join(d, "b.tif")); got != filepath.Join(d, "b.tif.yml") {
		t.Errorf("b: %q", got)
	}
	if got := findSidecar(filepath.Join(d, "c.png")); got != "" {
		t.Errorf("c: %q", got)
	}
	files, err := expandSources([]string{d})
	if err != nil || len(files) != 3 {
		t.Errorf("folder: %v, %v", files, err)
	}
	if _, err := expandSources([]string{filepath.Join(d, "notes.txt")}); err == nil {
		t.Error("text file accepted")
	}
}

func TestInterspersed(t *testing.T) {
	got := interspersed([]string{"a.jpg", "--archive", "b.jpg", "--logo", "l.png", "--hidden=true", "--", "-c.jpg"}, "archive", "hidden")
	want := []string{"--archive", "--logo", "l.png", "--hidden=true", "--", "a.jpg", "b.jpg", "-c.jpg"}
	if !slices.Equal(got, want) {
		t.Errorf("%q", got)
	}
}

// ---- End to end --------------------------------------------------------------------

const secret = "0123456789abcdef0123456789abcdef"

type galleryServer struct {
	url, token string
	webDir     string
	gallery    memory.Gallery
	backups    *memory.BackupRunner
}

// startGallery starts a real server (admin API, local storage with direct upload).
func startGallery(t *testing.T) galleryServer {
	t.Helper()
	ctx := context.Background()
	clock, ids := system.Clock{}, &memory.IDGenerator{}
	portfolios := &memory.PortfolioRepository{}
	p, _ := domain.NewPortfolio("p1", "alex", "Photos d'Alex", nil, time.Now())
	if err := portfolios.Create(ctx, p); err != nil {
		t.Fatal(err)
	}
	g := memory.NewGallery()
	_ = g.Products.Save(ctx, domain.Product{ID: "pr1", PortfolioID: "p1", Kind: domain.ProductPrint, Label: "Tirage A4",
		PriceCents: 4000, Currency: "EUR", Active: true})
	tokens := memory.NewAPITokenRepository()
	_, token, err := app.CreateAPIToken{Tokens: tokens, IDs: ids, Clock: clock}.Execute(ctx, "p1", "CLI")
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(nil)
	t.Cleanup(srv.Close)
	dir := t.TempDir()
	pub, _ := localfs.NewPublicStore(filepath.Join(dir, "web"), "/media")
	pub, _ = pub.EnableUploads("/uploads", secret, clock)
	priv, _ := localfs.NewPrivateStore(filepath.Join(dir, "print"), "/files", secret, clock)
	priv, _ = priv.EnableUploads("/uploads")
	gallery := app.Gallery{Photos: g.Photos, Series: g.Series, Tags: g.Tags}
	suggestions := &memory.TagSuggestionRepository{Photos: g.Photos}
	backups := &memory.BackupRunner{Clock: clock}
	h, err := web.NewHandler(web.Options{
		Theme: themes.Default(), Portfolios: app.ResolvePortfolio{Portfolios: portfolios}, Gallery: gallery,
		Images: pub, PublicFiles: pub, PrivateFiles: priv, Markdown: markdown.New(), PublicBaseURL: srv.URL,
		Uploads: map[string]web.UploadReceiver{"web": pub, "print": priv},
		API: &web.API{
			Authenticate: app.AuthenticateAPIToken{Tokens: tokens, Clock: clock},
			Presign:      app.PresignUpload{Web: pub, Print: priv, IDs: ids, Photos: gallery.Photos},
			Publish:      app.PublishPhoto{Gallery: gallery, Products: g.Products, WebFiles: pub, PrintFiles: priv, IDs: ids, Clock: clock, Sources: g.Sources},
			List:         app.ListPhotos{Gallery: gallery},
			Find:         app.FindPhoto{Gallery: gallery},
			Update:       app.UpdatePhoto{Gallery: gallery, IDs: ids, Clock: clock},
			Delete:       app.DeletePhoto{Photos: g.Photos, WebFiles: pub, PrintFiles: priv},
			Vocabulary:   app.ListVocabulary{Tags: g.Tags},
			Suggestions:  app.RecordSuggestions{Gallery: gallery, Suggestions: suggestions, IDs: ids, Clock: clock},
			ListSuggest:  app.ListSuggestions{Suggestions: suggestions},
			Backups:      &app.Backups{Runner: backups, Clock: clock},
			Sources:      &app.Sources{Gallery: gallery, Sources: g.Sources, Clock: clock},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	srv.Config.Handler = h
	return galleryServer{url: srv.URL, token: token, webDir: filepath.Join(dir, "web"), gallery: g, backups: backups}
}

// photoWithGPS is a 1600 × 1000 JPEG with an EXIF block (camera, orientation, GPS).
func photoWithGPS(t *testing.T) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 1600, 1000))
	for y := range 1000 {
		for x := range 1600 {
			img.Set(x, y, color.RGBA{uint8(x / 8), uint8(y / 5), 120, 255})
		}
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 90}); err != nil {
		t.Fatal(err)
	}
	le := binary.LittleEndian
	b := []byte("Exif\x00\x00II*\x00\x08\x00\x00\x00")
	b = le.AppendUint16(b, 2)
	b = append(b, le.AppendUint16(le.AppendUint16(nil, 0x010F), 2)...) // Make (ASCII), pointer to the text
	b = le.AppendUint32(b, 10)
	b = le.AppendUint32(b, 8+2+24+4)
	b = append(b, le.AppendUint16(le.AppendUint16(nil, 0x8825), 4)...) // GPS pointer
	b = le.AppendUint32(b, 1)
	b = le.AppendUint32(b, 8+2+24+4+10)
	b = le.AppendUint32(b, 0)
	b = append(b, "Panasonic\x00"...)
	b = le.AppendUint16(b, 1)
	b = append(b, le.AppendUint16(le.AppendUint16(nil, 0x0001), 2)...)
	b = le.AppendUint32(b, 2)
	b = append(b, 'N', 0, 0, 0)
	b = le.AppendUint32(b, 0)
	jpg := buf.Bytes()
	seg := append([]byte{0xFF, 0xE1, byte((len(b) + 2) >> 8), byte(len(b) + 2)}, b...)
	return append(append(append([]byte{}, jpg[:2]...), seg...), jpg[2:]...)
}

func cli(t *testing.T, s galleryServer, extra map[string]string, stdin string, args ...string) (string, error) {
	t.Helper()
	vars := map[string]string{"GRAPHORAMA_URL": s.url, "GRAPHORAMA_TOKEN": s.token}
	for k, v := range extra {
		vars[k] = v
	}
	var out bytes.Buffer
	err := run(context.Background(), args, env{
		lookup: config.Lookup(func(k string) (string, bool) { v, ok := vars[k]; return v, ok }),
		stdin:  bufio.NewReader(strings.NewReader(stdin)), stdout: &out, stderr: &out, clock: system.Clock{},
	})
	return out.String(), err
}

func TestPushListHideDelete(t *testing.T) {
	s := startGallery(t)
	dir := t.TempDir()
	export := filepath.Join(dir, "darktable_exported", "P1010234.jpg")
	touch(t, filepath.Join(dir, "P1010234.RW2"), filepath.Join(dir, "P1010234.RW2.xmp"), export)
	if err := os.WriteFile(export, photoWithGPS(t), 0o644); err != nil {
		t.Fatal(err)
	}
	yaml := "id: lac-2026\ntitle: Lac d'automne\ntags: [lac, brume]\nseries: [Alpes, Forêts]\nproducts: Tirage A4\n"
	if err := os.WriteFile(filepath.Join(dir, "darktable_exported", "P1010234.yaml"), []byte(yaml), 0o644); err != nil {
		t.Fatal(err)
	}
	archive := t.TempDir()

	out, err := cli(t, s, map[string]string{"GRAPHORAMA_ARCHIVE_DIR": archive}, "", "push", export, "--archive")
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	for _, want := range []string{"Portfolio “Photos d'Alex”", "EXIF: Panasonic", "GPS found in the source",
		"1600 × 1000, 4 files", "Archive: 2 original(s) sent", "✓ Lac d'automne (created)", "/photos/lac-d-automne"} {
		if !strings.Contains(out, want) {
			t.Errorf("output without %q:\n%s", want, out)
		}
	}
	// Archive: RAW and XMP without a date (EXIF without a shooting date).
	for _, k := range []string{"alex/undated/P1010234.RW2", "alex/undated/P1010234.RW2.xmp"} {
		if _, err := os.Stat(filepath.Join(archive, k)); err != nil {
			t.Errorf("archive: %v", err)
		}
	}
	// The web files sent have no metadata (S-02).
	var webFiles int
	_ = filepath.WalkDir(s.webDir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		webFiles++
		b, _ := os.ReadFile(p)
		if segs, err := imaging.MetadataSegments(b); err != nil || len(segs) > 0 || bytes.Contains(b, []byte("Panasonic")) {
			t.Errorf("%s: metadata %v, %v", p, segs, err)
		}
		return nil
	})
	if webFiles != 3 {
		t.Errorf("%d web files", webFiles)
	}

	// Pushing the same photo again sends nothing (F-88), and does not archive twice.
	out, err = cli(t, s, map[string]string{"GRAPHORAMA_ARCHIVE_DIR": archive}, "", "push", "--archive", filepath.Join(dir, "darktable_exported"))
	if err != nil || !strings.Contains(out, "nothing to send") || !strings.Contains(out, "0 original(s) sent, 2 already archived") {
		t.Errorf("second push: %v\n%s", err, out)
	}

	out, err = cli(t, s, nil, "", "list")
	if err != nil || !strings.Contains(out, "lac-d-automne") || !strings.Contains(out, "published, for sale") || !strings.Contains(out, "1 photo(s)") {
		t.Errorf("list: %v\n%s", err, out)
	}
	if out, err = cli(t, s, nil, "", "hide", "lac-d-automne"); err != nil || !strings.Contains(out, "hidden") ||
		!strings.Contains(out, "stay online") {
		t.Errorf("hide: %v\n%s", err, out)
	}
	if out, err = cli(t, s, nil, "non\n", "delete", "lac-d-automne"); err != nil || !strings.Contains(out, "nothing was deleted") {
		t.Errorf("delete refused: %v\n%s", err, out)
	}
	if out, err = cli(t, s, nil, "y\n", "delete", "lac-d-automne"); err != nil || !strings.Contains(out, "deleted") {
		t.Errorf("delete: %v\n%s", err, out)
	}
	if out, _ = cli(t, s, nil, "", "list"); !strings.Contains(out, "0 photo(s)") {
		t.Errorf("after deletion:\n%s", out)
	}
	if _, err = cli(t, s, nil, "", "delete", "--yes", "lac-d-automne"); err == nil {
		t.Error("deletion of a missing photo accepted")
	}
}

func TestPushErrors(t *testing.T) {
	s := startGallery(t)
	dir := t.TempDir()
	good := filepath.Join(dir, "good.jpg")
	_ = os.WriteFile(good, photoWithGPS(t), 0o644)
	bad := filepath.Join(dir, "broken.jpg")
	_ = os.WriteFile(bad, []byte("not a jpeg"), 0o644)

	// An unreadable photo does not stop the others.
	out, err := cli(t, s, nil, "", "push", bad, good)
	if err == nil || !strings.Contains(out, "✗") || !strings.Contains(out, "✓ good") || !strings.Contains(err.Error(), "1 of 2 photo(s)") {
		t.Errorf("partial batch: %v\n%s", err, out)
	}
	if _, err := cli(t, s, map[string]string{"GRAPHORAMA_TOKEN": "gra_" + strings.Repeat("A", 43)}, "", "list"); err == nil ||
		!strings.Contains(err.Error(), "token") {
		t.Errorf("token refused: %v", err)
	}
	if _, err := cli(t, s, nil, "", "push", "--archive", good); err == nil || !strings.Contains(err.Error(), "GRAPHORAMA_ARCHIVE") {
		t.Errorf("archive not configured: %v", err)
	}
	if _, err := cli(t, s, map[string]string{"GRAPHORAMA_URL": ""}, "", "list"); err == nil {
		t.Error("missing address accepted")
	}
	_ = os.WriteFile(filepath.Join(dir, "good.yaml"), []byte("tag: mistake\n"), 0o644)
	if out, err := cli(t, s, nil, "", "push", good); err == nil || !strings.Contains(out, "good.yaml") {
		t.Errorf("invalid description: %v\n%s", err, out)
	}
	if _, err := cli(t, s, nil, "", "inconnue"); err == nil {
		t.Error("unknown command accepted")
	}
}

func plainJPEG(t *testing.T, w, h int, shade uint8) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			img.Set(x, y, color.RGBA{uint8(x / 8), uint8(y / 8), shade, 255})
		}
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 85}); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func countFiles(t *testing.T, dir string) int {
	t.Helper()
	n := 0
	_ = filepath.WalkDir(dir, func(_ string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			n++
		}
		return err
	})
	return n
}

// F-24: a description file copied with its id does not replace another photo without --replace; a
// new export of the same photo is reported as a new image.
func TestPushReusedID(t *testing.T) {
	s := startGallery(t)
	dir := t.TempDir()
	write := func(name string, data []byte) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, data, 0o644); err != nil {
			t.Fatal(err)
		}
		return p
	}
	lac := write("lac.jpg", plainJPEG(t, 1500, 1000, 100))
	write("lac.yaml", []byte("id: lac-automne\ntitle: Lac d'automne\n"))
	if out, err := cli(t, s, nil, "", "push", lac); err != nil || !strings.Contains(out, "(created)") {
		t.Fatalf("%v\n%s", err, out)
	}
	files := countFiles(t, s.webDir)

	// Other photo (portrait), description copied without changing the id: refused, nothing is sent.
	tour := write("tour.jpg", plainJPEG(t, 1000, 1500, 30))
	write("tour.yaml", []byte("id: lac-automne\ntitle: Usurpe\n"))
	out, err := cli(t, s, nil, "", "push", tour)
	if err == nil || !strings.Contains(out, "already designates another photo") || !strings.Contains(out, "1500 × 1000") || !strings.Contains(out, "--replace") {
		t.Errorf("reused id accepted: %v\n%s", err, out)
	}
	if n := countFiles(t, s.webDir); n != files {
		t.Errorf("%d web files sent despite the refusal", n-files)
	}
	if out, _ := cli(t, s, nil, "", "list"); !strings.Contains(out, "Lac d'automne") || strings.Contains(out, "Usurpe") {
		t.Errorf("original photo changed:\n%s", out)
	}

	// New retouched export of the same photo: updated and reported.
	write("lac.jpg", plainJPEG(t, 1500, 1000, 140))
	if out, err := cli(t, s, nil, "", "push", lac); err != nil || !strings.Contains(out, "(updated, new image)") {
		t.Errorf("new export: %v\n%s", err, out)
	}
	// Intended replacement.
	if out, err := cli(t, s, nil, "", "push", "--replace", tour); err != nil || !strings.Contains(out, "✓ Usurpe (updated, new image)") {
		t.Errorf("--replace: %v\n%s", err, out)
	}
}

// The configuration file contains the token: the command warns if other accounts can read it
// (S-04).
func TestWarnsAboutSharedConfigFile(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("droits Unix")
	}
	path := filepath.Join(t.TempDir(), "env")
	if err := os.WriteFile(path, []byte("GRAPHORAMA_TOKEN=gra_x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	var out strings.Builder
	warnIfShared(&out, path)
	if !strings.Contains(out.String(), "chmod 600") {
		t.Errorf("no warning for a 0644 file: %q", out.String())
	}
	if err := os.Chmod(path, 0o600); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	warnIfShared(&out, path)
	warnIfShared(&out, filepath.Join(t.TempDir(), "absent"))
	if out.Len() != 0 {
		t.Errorf("needless warning: %q", out.String())
	}
}

// F-31: a push does not replace what was changed in the admin since the last push without saying
// so. The changes are listed before the files are sent; y confirms, and without a terminal
// --overwrite is needed.
func TestPushOverwriteConfirmation(t *testing.T) {
	s := startGallery(t)
	dir := t.TempDir()
	lac := filepath.Join(dir, "lac.jpg")
	if err := os.WriteFile(lac, plainJPEG(t, 1500, 1000, 100), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "lac.yaml"), []byte("id: lac\ntitle: Lac gelé\ntags: [Eau]\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if out, err := cli(t, s, nil, "", "push", "--no-ai", lac); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	// Two pushes in a row: no question.
	if out, err := cli(t, s, nil, "", "push", "--no-ai", lac); err != nil || strings.Contains(out, "⚠") {
		t.Fatalf("second push: %v\n%s", err, out)
	}
	// The admin corrects the title.
	ctx := context.Background()
	p, err := s.gallery.Photos.FindBySourceHash(ctx, "p1", "id:lac")
	if err != nil {
		t.Fatal(err)
	}
	title, rev := "Lac de Gaube", p.Revision
	update := app.UpdatePhoto{Gallery: app.Gallery{Photos: s.gallery.Photos, Series: s.gallery.Series, Tags: s.gallery.Tags},
		IDs: &memory.IDGenerator{}, Clock: system.Clock{}}
	if _, err := update.Execute(ctx, "p1", p.ID, app.PhotoPatch{Title: &title, IfRevision: &rev}); err != nil {
		t.Fatal(err)
	}
	files := countFiles(t, s.webDir)
	titleOf := func() string {
		p, _ := s.gallery.Photos.FindBySourceHash(ctx, "p1", "id:lac")
		return p.Title
	}

	for _, c := range []struct{ name, stdin, want string }{
		{"without terminal", "", "--overwrite"},
		{"refused", "n\n", "changes made in the admin are kept"},
	} {
		out, err := cli(t, s, nil, c.stdin, "push", "--no-ai", lac)
		if err == nil || !strings.Contains(out, "Title: “Lac de Gaube” → “Lac gelé”") || !strings.Contains(out, c.want) {
			t.Errorf("%s: %v\n%s", c.name, err, out)
		}
		if titleOf() != "Lac de Gaube" || countFiles(t, s.webDir) != files {
			t.Errorf("%s: title %q, files sent despite the refusal", c.name, titleOf())
		}
	}
	if out, err := cli(t, s, nil, "y\n", "push", "--no-ai", lac); err != nil || titleOf() != "Lac gelé" {
		t.Errorf("confirmation: %v\n%s", err, out)
	}
	// Another edit in the admin, then --overwrite without a question.
	p, _ = s.gallery.Photos.FindBySourceHash(ctx, "p1", "id:lac")
	rev = p.Revision
	if _, err := update.Execute(ctx, "p1", p.ID, app.PhotoPatch{Title: &title, IfRevision: &rev}); err != nil {
		t.Fatal(err)
	}
	if out, err := cli(t, s, nil, "", "push", "--no-ai", "--overwrite", lac); err != nil || strings.Contains(out, "⚠") || titleOf() != "Lac gelé" {
		t.Errorf("--overwrite: %v\n%s", err, out)
	}
}
