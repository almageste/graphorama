package app_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/almageste/graphorama/internal/app"
	"github.com/almageste/graphorama/internal/app/memory"
	"github.com/almageste/graphorama/internal/domain"
)

func newPublisher() (app.PublishPhoto, memory.Gallery, *memory.PublicFileStore) {
	g := memory.NewGallery()
	web := &memory.PublicFileStore{}
	uc := app.PublishPhoto{
		Gallery:  app.Gallery{Photos: g.Photos, Series: g.Series, Tags: g.Tags},
		Products: g.Products, WebFiles: web, PrintFiles: &memory.PrivateFileStore{},
		IDs: &memory.IDGenerator{}, Clock: memory.NewClock(time.Date(2026, 12, 17, 0, 0, 0, 0, time.UTC)),
	}
	return uc, g, web
}

// putWebFiles writes the three web sizes of a w × h px photo, as the CLI would.
func putWebFiles(t *testing.T, web *memory.PublicFileStore, prefix string, w, h int) {
	t.Helper()
	p := domain.Photo{Width: w, Height: h}
	for _, width := range domain.WebWidths {
		file := memory.JPEG(p.DisplayWidth(width), p.HeightFor(width))
		if err := web.Put(context.Background(), domain.WebKey(prefix, width), file, app.PutOptions{}); err != nil {
			t.Fatal(err)
		}
	}
}

// The server does not take the client's word for it (S-01, S-02): a web file larger than its size,
// or carrying metadata, prevents publishing.
func TestPublishPhotoChecksWebFiles(t *testing.T) {
	ctx := context.Background()
	withExif := func(b []byte) []byte {
		return slices.Concat(b[:2], []byte{0xFF, 0xE1, 0x00, 0x08, 'E', 'x', 'i', 'f', 0, 0}, b[2:])
	}
	cases := map[string]struct {
		w, h, width int
		file        []byte
	}{
		"original in the 2000 size":                        {3000, 2000, 2000, memory.JPEG(3000, 2000)},
		"original in a size that is not displayed":         {900, 600, 2000, memory.JPEG(3000, 2000)},
		"EXIF and GPS in the 480 size":                     {3000, 2000, 480, withExif(memory.JPEG(480, 320))},
		"something other than a JPEG":                      {3000, 2000, 1200, []byte("<html><script>alert(1)</script>")},
		"proportions that differ from the rest of the set": {3000, 2000, 1200, memory.JPEG(1200, 1200)},
	}
	for name, c := range cases {
		uc, g, web := newPublisher()
		putWebFiles(t, web, "p1/u1", c.w, c.h)
		_ = web.Put(ctx, domain.WebKey("p1/u1", c.width), c.file, app.PutOptions{})
		_, err := uc.Execute(ctx, "p1", app.PhotoInput{SourceHash: "a", Title: "Lac", Width: c.w, Height: c.h, WebKeyPrefix: "p1/u1"})
		if !errors.Is(err, domain.ErrInvalidWebFile) {
			t.Errorf("%s: %v, want ErrInvalidWebFile", name, err)
		}
		if _, err := g.Photos.FindBySourceHash(ctx, "p1", "a"); !errors.Is(err, app.ErrPhotoNotFound) {
			t.Errorf("%s: photo created despite the refusal (%v)", name, err)
		}
	}
	// A photo narrower than 2,000 px: its copies at its own width are accepted.
	uc, _, web := newPublisher()
	putWebFiles(t, web, "p1/u1", 900, 600)
	if _, err := uc.Execute(ctx, "p1", app.PhotoInput{SourceHash: "a", Title: "Lac", Width: 900, Height: 600, WebKeyPrefix: "p1/u1"}); err != nil {
		t.Errorf("narrow photo refused: %v", err)
	}
}

// F-93: the private copy is checked like a web file, and must be as wide as the largest one.
func TestPublishPhotoChecksCleanCopy(t *testing.T) {
	ctx := context.Background()
	for name, c := range map[string]struct {
		file []byte
		want error
	}{
		"as wide as the largest size": {memory.JPEG(2000, 1333), nil},
		"narrower":                    {memory.JPEG(1200, 800), domain.ErrInvalidWebFile},
		"original":                    {memory.JPEG(3000, 2000), domain.ErrInvalidWebFile},
		"missing":                     {nil, app.ErrMissingFile},
	} {
		uc, _, web := newPublisher()
		private := uc.PrintFiles.(*memory.PrivateFileStore)
		putWebFiles(t, web, "uploads/p1/u1", 3000, 2000)
		if c.file != nil {
			_ = private.Put(ctx, "uploads/p1/u2/clean.jpg", c.file, app.PutOptions{})
		}
		res, err := uc.Execute(ctx, "p1", app.PhotoInput{SourceHash: "a", Title: "Lac", Width: 3000, Height: 2000,
			WebKeyPrefix: "uploads/p1/u1", CleanKey: "uploads/p1/u2/clean.jpg"})
		if !errors.Is(err, c.want) {
			t.Errorf("%s: %v, want %v", name, err, c.want)
		}
		if ok, _ := private.Exists(ctx, "uploads/p1/u2/clean.jpg"); ok {
			t.Errorf("%s: the file sent is still under its upload key", name)
		}
		if err != nil {
			continue
		}
		if ok, _ := private.Exists(ctx, res.Photo.CleanKey); !ok || !strings.HasPrefix(res.Photo.CleanKey, "p1/") {
			t.Errorf("%s: kept under %q", name, res.Photo.CleanKey)
		}
		if err := (app.DeletePhoto{Photos: uc.Photos, WebFiles: web, PrintFiles: private}).Execute(ctx, "p1", res.Photo.ID); err != nil {
			t.Fatal(err)
		}
		if ok, _ := private.Exists(ctx, res.Photo.CleanKey); ok {
			t.Errorf("%s: copy left after the deletion of the photo", name)
		}
	}
	uc, _, web := newPublisher()
	putWebFiles(t, web, "p1/u1", 900, 600)
	if _, err := uc.Execute(ctx, "p1", app.PhotoInput{SourceHash: "a", Title: "Lac", Width: 900, Height: 600, WebKeyPrefix: "p1/u1", CleanKey: "p2/x/clean.jpg"}); !errors.Is(err, app.ErrInvalidUpload) {
		t.Errorf("copy of another portfolio: %v", err)
	}
}

// An upload URL works for 15 minutes: it must not reach the files of a published photo, and a refused
// file must not stay readable (S-01, S-02).
func TestPublishPhotoLeavesUploadKeys(t *testing.T) {
	ctx := context.Background()
	uc, g, web := newPublisher()
	private := uc.PrintFiles.(*memory.PrivateFileStore)
	plan, err := app.PresignUpload{Web: web, Print: private, IDs: uc.IDs}.Execute(ctx, "p1", app.UploadRequest{Widths: domain.WebWidths, Print: true})
	if err != nil || !strings.HasPrefix(plan.WebKeyPrefix, "uploads/p1/") || !strings.HasPrefix(plan.PrintKey, "uploads/p1/") {
		t.Fatalf("%+v, %v", plan, err)
	}
	send := func() app.PhotoInput {
		putWebFiles(t, web, plan.WebKeyPrefix, 3000, 2000)
		_ = private.Put(ctx, plan.PrintKey, []byte("print"), app.PutOptions{})
		return app.PhotoInput{SourceHash: "a", Title: "Lac", Width: 3000, Height: 2000, WebKeyPrefix: plan.WebKeyPrefix, PrintKey: plan.PrintKey}
	}
	res, err := uc.Execute(ctx, "p1", send())
	if err != nil {
		t.Fatal(err)
	}
	p := res.Photo
	if !strings.HasPrefix(p.WebKeyPrefix, "p1/") || !strings.HasPrefix(p.PrintKey, "p1/") {
		t.Errorf("final keys: %q, %q", p.WebKeyPrefix, p.PrintKey)
	}
	remaining := func() (left []string) {
		for _, w := range domain.WebWidths {
			if ok, _ := web.Exists(ctx, domain.WebKey(plan.WebKeyPrefix, w)); ok {
				left = append(left, domain.WebKey(plan.WebKeyPrefix, w))
			}
		}
		if ok, _ := private.Exists(ctx, plan.PrintKey); ok {
			left = append(left, plan.PrintKey)
		}
		return left
	}
	if left := remaining(); len(left) > 0 {
		t.Errorf("uploads kept after the publication: %v", left)
	}

	// The same URLs are used again, with an original this time: refused, and deleted.
	in := send()
	_ = web.Put(ctx, domain.WebKey(plan.WebKeyPrefix, 2000), memory.JPEG(3000, 2000), app.PutOptions{})
	if _, err := uc.Execute(ctx, "p1", in); !errors.Is(err, domain.ErrInvalidWebFile) {
		t.Errorf("original accepted: %v", err)
	}
	if left := remaining(); len(left) > 0 {
		t.Errorf("refused files kept: %v", left)
	}
	got, _ := g.Photos.FindByID(ctx, "p1", p.ID)
	if file, err := web.Get(ctx, domain.WebKey(got.WebKeyPrefix, 2000)); err != nil || got.WebKeyPrefix != p.WebKeyPrefix ||
		string(file) != string(memory.JPEG(2000, 1333)) {
		t.Errorf("published photo changed: %+v, %v", got, err)
	}
	if file, err := private.Get(ctx, got.PrintKey); err != nil || string(file) != "print" {
		t.Errorf("print file: %q, %v", file, err)
	}

	// The upload of another portfolio stays out of reach.
	in.WebKeyPrefix = "uploads/p2/x"
	if _, err := uc.Execute(ctx, "p1", in); !errors.Is(err, app.ErrInvalidUpload) {
		t.Errorf("upload of another portfolio: %v", err)
	}
}

func TestPublishPhotoKeepsIdentityAndRanks(t *testing.T) {
	ctx := context.Background()
	uc, g, web := newPublisher()
	in := func(hash, prefix string, series ...string) app.PhotoInput {
		putWebFiles(t, web, prefix, 3000, 2000)
		return app.PhotoInput{SourceHash: hash, Title: "Lac", Width: 3000, Height: 2000, WebKeyPrefix: prefix, Series: series}
	}
	first, err := uc.Execute(ctx, "p1", in("a", "p1/u1", "Alpes"))
	if err != nil || !first.Created {
		t.Fatal(first, err)
	}
	second, _ := uc.Execute(ctx, "p1", in("b", "p1/u2", "Alpes"))
	if second.Photo.Slug != "lac-2" || second.Photo.Series[0].Position != 1 {
		t.Errorf("second photo: %+v", second.Photo)
	}
	// Pushing the first one again, with one more series: same identity, same slug, same rank in
	// Alpes, and last place in Lacs.
	again, err := uc.Execute(ctx, "p1", in("a", "p1/u3", "Lacs", "Alpes"))
	if err != nil || again.Created || again.Photo.ID != first.Photo.ID || again.Photo.Slug != "lac" {
		t.Fatalf("second push: %+v, %v", again, err)
	}
	got, _ := g.Photos.FindByID(ctx, "p1", first.Photo.ID)
	alpes, _ := g.Series.FindBySlug(ctx, "p1", "alpes")
	lacs, _ := g.Series.FindBySlug(ctx, "p1", "lacs")
	want := map[domain.SeriesID]int{alpes.ID: 0, lacs.ID: 0}
	for _, m := range got.Series {
		if want[m.SeriesID] != m.Position {
			t.Errorf("rank in %s: %d", m.SeriesID, m.Position)
		}
	}
	if len(got.Series) != 2 || lacs.Title != "Lacs" || lacs.Position != 1 {
		t.Errorf("series: %+v / %+v", got.Series, lacs)
	}
	if ok, _ := web.Exists(ctx, "p1/u1/480.jpg"); ok {
		t.Error("old web files kept")
	}
	// An explicit slug already taken by another photo gets a suffix.
	in2 := in("a", "p1/u4")
	in2.Slug = "lac-2"
	res, _ := uc.Execute(ctx, "p1", in2)
	if res.Photo.Slug != "lac-2-2" {
		t.Errorf("explicit slug taken: %s", res.Photo.Slug)
	}
}

// A series renamed in the admin keeps its address: pushing its new title, or its former one, must
// neither create a second series nor change the rank of the photo.
func TestPublishPhotoRenamedSeries(t *testing.T) {
	ctx := context.Background()
	uc, g, web := newPublisher()
	push := func(hash, prefix, series string) domain.Photo {
		t.Helper()
		putWebFiles(t, web, prefix, 3000, 2000)
		res, err := uc.Execute(ctx, "p1", app.PhotoInput{SourceHash: hash, Title: "Lake", Width: 3000, Height: 2000, WebKeyPrefix: prefix, Series: []string{series}})
		if err != nil {
			t.Fatal(err)
		}
		return res.Photo
	}
	push("a", "p1/u1", "Budapest")
	before := push("b", "p1/u2", "Budapest")
	s, err := g.Series.FindBySlug(ctx, "p1", "budapest")
	if err != nil {
		t.Fatal(err)
	}
	s.Title = "Budapest — 2018"
	if err := g.Series.Save(ctx, s); err != nil {
		t.Fatal(err)
	}
	for i, label := range []string{"Budapest — 2018", "Budapest"} {
		after := push("b", "p1/u"+string(rune('3'+i)), label)
		if len(after.Series) != 1 || after.Series[0] != before.Series[0] {
			t.Errorf("%s: %+v, want %+v", label, after.Series, before.Series)
		}
	}
	if all, _ := g.Series.List(ctx, "p1"); len(all) != 1 || all[0].Title != "Budapest — 2018" {
		t.Errorf("series: %+v", all)
	}
}

func TestPublishPhotoMissingFiles(t *testing.T) {
	uc, _, _ := newPublisher()
	_, err := uc.Execute(context.Background(), "p1", app.PhotoInput{SourceHash: "a", Title: "Lac", Width: 3000, Height: 2000, WebKeyPrefix: "p1/u1"})
	if !errors.Is(err, app.ErrMissingFile) {
		t.Errorf("missing files: %v", err)
	}
}

func TestAPITokens(t *testing.T) {
	ctx := context.Background()
	tokens := memory.NewAPITokenRepository()
	clock := memory.NewClock(time.Now())
	tk, secret, err := app.CreateAPIToken{Tokens: tokens, IDs: &memory.IDGenerator{}, Clock: clock}.Execute(ctx, "p1", " CLI ")
	if err != nil || tk.Label != "CLI" || tk.Hash == secret || !domain.LooksLikeAPIToken(secret) {
		t.Fatalf("%+v %q %v", tk, secret, err)
	}
	auth := app.AuthenticateAPIToken{Tokens: tokens, Clock: clock}
	if pid, err := auth.Execute(ctx, secret); err != nil || pid != "p1" {
		t.Errorf("authentication: %s %v", pid, err)
	}
	_ = app.RevokeAPIToken{Tokens: tokens, Clock: clock}.Execute(ctx, "p1", tk.ID)
	if _, err := auth.Execute(ctx, secret); !errors.Is(err, domain.ErrInvalidToken) {
		t.Errorf("revoked token: %v", err)
	}
	if _, _, err := (app.CreateAPIToken{Tokens: tokens, IDs: &memory.IDGenerator{}, Clock: clock}).Execute(ctx, "p1", " "); !errors.Is(err, domain.ErrEmptyLabel) {
		t.Errorf("empty label: %v", err)
	}
}

// F-24: an id reused for another photo (other shot, other proportions) is refused, both before
// sending and when publishing; a new export of the same photo goes through and is reported.
func TestPublishPhotoDetectsAnotherImage(t *testing.T) {
	ctx := context.Background()
	uc, g, web := newPublisher()
	presign := app.PresignUpload{Web: web, Print: &memory.PrivateFileStore{}, IDs: &memory.IDGenerator{}, Photos: g.Photos}
	shot := time.Date(2026, 10, 12, 8, 30, 0, 0, time.FixedZone("+02:00", 7200))
	other := shot.Add(48 * time.Hour)
	n := 0
	in := func(digest string, taken *time.Time, w, h int, replace bool) app.PhotoInput {
		n++
		prefix := "p1/u" + string(rune('0'+n))
		putWebFiles(t, web, prefix, w, h)
		return app.PhotoInput{SourceHash: "id:lac", SourceDigest: digest, TakenAt: taken, Title: "Lac",
			Width: w, Height: h, WebKeyPrefix: prefix, Replace: replace}
	}
	check := func(digest string, taken *time.Time, w, h int, replace bool) error {
		_, err := presign.Execute(ctx, "p1", app.UploadRequest{Widths: []int{480}, Replace: replace,
			Image: &app.ImageIdentity{SourceHash: "id:lac", Digest: digest, TakenAt: taken, Width: w, Height: h}})
		return err
	}

	first, err := uc.Execute(ctx, "p1", in("sha256:1", &shot, 3000, 2000, false))
	if err != nil || !first.Created || first.Replaced {
		t.Fatal(first, err)
	}
	same, err := uc.Execute(ctx, "p1", in("sha256:1", &shot, 3000, 2000, false))
	if err != nil || same.Replaced {
		t.Errorf("same file: %+v, %v", same, err)
	}
	// New retouched export of the same shot, barely cropped: accepted, reported.
	retouch, err := uc.Execute(ctx, "p1", in("sha256:2", &shot, 2990, 2000, false))
	if err != nil || !retouch.Replaced || retouch.Photo.ID != first.Photo.ID {
		t.Errorf("new export: %+v, %v", retouch, err)
	}

	refused := []struct {
		name  string
		taken *time.Time
		w, h  int
		want  string
	}{
		{"other shot", &other, 3000, 2000, "14/10/2026"},
		{"other proportions", &shot, 2000, 3000, "2000 × 3000"},
	}
	for _, c := range refused {
		if err := check("sha256:3", c.taken, c.w, c.h, false); !errors.Is(err, app.ErrImageChanged) || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s, before sending: %v", c.name, err)
		}
		if _, err := uc.Execute(ctx, "p1", in("sha256:3", c.taken, c.w, c.h, false)); !errors.Is(err, app.ErrImageChanged) {
			t.Errorf("%s, when publishing: %v", c.name, err)
		}
		if err := check("sha256:3", c.taken, c.w, c.h, true); err != nil {
			t.Errorf("%s with --replace, before sending: %v", c.name, err)
		}
	}
	if got, _ := g.Photos.FindByID(ctx, "p1", first.Photo.ID); got.SourceDigest != "sha256:2" || got.Width != 2990 {
		t.Errorf("the photo changed despite the refusal: %+v", got)
	}
	forced, err := uc.Execute(ctx, "p1", in("sha256:3", &other, 2000, 3000, true))
	if err != nil || !forced.Replaced || forced.Photo.ID != first.Photo.ID || !forced.Photo.TakenAt.Equal(other) {
		t.Errorf("--replace: %+v, %v", forced, err)
	}
	// A photo published before hashes existed (empty) is updated without refusal or report.
	legacy := forced.Photo
	legacy.SourceDigest = ""
	_ = g.Photos.Save(ctx, legacy)
	res, err := uc.Execute(ctx, "p1", in("sha256:4", &other, 2000, 3000, false))
	if err != nil || res.Replaced {
		t.Errorf("photo without a hash: %+v, %v", res, err)
	}
}
