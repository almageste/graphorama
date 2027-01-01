package contracttest

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"image"
	"image/jpeg"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/almageste/graphorama/internal/app"
	"github.com/almageste/graphorama/internal/domain"
)

// ArchiveStore checks the contract of app.ArchiveStore (F-25). newStore returns an empty archive;
// keys are unique so that a shared bucket works.
func ArchiveStore(t *testing.T, newStore func(t *testing.T) app.ArchiveStore) {
	ctx := context.Background()

	t.Run("archives, then finds the size and the hash", func(t *testing.T) {
		s := newStore(t)
		key := uniqueKey("alex/2026/10", ".RW2")
		if _, found, err := s.Stat(ctx, key); err != nil || found {
			t.Fatalf("before sending: found=%v, %v", found, err)
		}
		body := bytes.Repeat([]byte("raw!"), 4096)
		if err := s.Put(ctx, key, bytes.NewReader(body), int64(len(body)), sha256Hex(body)); err != nil {
			t.Fatal(err)
		}
		got, found, err := s.Stat(ctx, key)
		if err != nil || !found || got != (app.ArchivedFile{Size: int64(len(body)), SHA256: sha256Hex(body)}) {
			t.Errorf("after sending: %+v, %v, %v", got, found, err)
		}
		// A second send replaces the file and its hash (F-25: edited XMP).
		xmp := []byte("xmp")
		if err := s.Put(ctx, key, bytes.NewReader(xmp), 3, sha256Hex(xmp)); err != nil {
			t.Fatal(err)
		}
		if got, _, _ := s.Stat(ctx, key); got != (app.ArchivedFile{Size: 3, SHA256: sha256Hex(xmp)}) {
			t.Errorf("after replacement: %+v", got)
		}
	})

	t.Run("refuses an invalid key", func(t *testing.T) {
		s := newStore(t)
		if err := s.Put(ctx, "../evasion.RW2", strings.NewReader("x"), 1, sha256Hex([]byte("x"))); !errors.Is(err, app.ErrInvalidFileKey) {
			t.Errorf("Put: %v", err)
		}
		if _, _, err := s.Stat(ctx, "/absolute"); !errors.Is(err, app.ErrInvalidFileKey) {
			t.Errorf("Stat: %v", err)
		}
	})
}

// webJPEG returns a plain JPEG of w × h px, without metadata: a valid web file.
func webJPEG(t *testing.T, w, h int) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, image.NewGray(image.Rect(0, 0, w, h)), &jpeg.Options{Quality: 10}); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func sha256Hex(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

// GalleryClient checks the contract of app.GalleryClient. newClient returns a client to an empty
// portfolio whose catalog contains the product “Tirage A4”.
func GalleryClient(t *testing.T, newClient func(t *testing.T) app.GalleryClient) {
	ctx := context.Background()
	// Web files of a 2000 × 1333 px photo: real JPEGs, because the server reads their header.
	photo := domain.Photo{Width: 2000, Height: 1333}
	webFiles := map[int][]byte{}
	for _, w := range domain.WebWidths {
		webFiles[w] = webJPEG(t, photo.DisplayWidth(w), photo.HeightFor(w))
	}
	printFile := []byte("\xff\xd8 test file \xff\xd9")

	// upload sends every planned size and returns the publication input.
	upload := func(t *testing.T, c app.GalleryClient, hash string, print bool) app.PhotoInput {
		t.Helper()
		plan, err := c.Presign(ctx, app.UploadRequest{Widths: domain.WebWidths, Print: print, Clean: true})
		if err != nil {
			t.Fatal(err)
		}
		for _, w := range domain.WebWidths {
			if err := c.Upload(ctx, plan.Web[w], webFiles[w]); err != nil {
				t.Fatalf("upload %d: %v", w, err)
			}
		}
		in := app.PhotoInput{SourceHash: hash, Title: "Lac d'automne", Width: 2000, Height: 1333,
			WebKeyPrefix: plan.WebKeyPrefix, Tags: []string{"Lac", "Automne"}, Series: []string{"Alpes"}}
		if plan.Clean == nil {
			t.Fatal("no URL for the copy without a watermark")
		}
		if err := c.Upload(ctx, *plan.Clean, webFiles[2000]); err != nil {
			t.Fatal(err)
		}
		in.CleanKey = plan.CleanKey
		if print {
			if plan.Print == nil {
				t.Fatal("no URL for the print file")
			}
			if err := c.Upload(ctx, *plan.Print, printFile); err != nil {
				t.Fatal(err)
			}
			in.PrintKey, in.Products = plan.PrintKey, []string{"Tirage A4"}
		}
		return in
	}

	t.Run("describes the portfolio and its watermark", func(t *testing.T) {
		p, err := newClient(t).Portfolio(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if p.Slug == "" || p.Name == "" || !strings.HasPrefix(p.URL, "http") || !slices.Equal(p.WebWidths, domain.WebWidths) {
			t.Errorf("portfolio: %+v", p)
		}
		if p.Locale == "" {
			t.Error("portfolio without a language")
		}
		if p.Watermark.Text == "" || p.Watermark.Position == "" || p.Watermark.Opacity == 0 || p.Watermark.Size == 0 || !p.KeepsClean {
			t.Errorf("watermark not resolved: %+v", p.Watermark)
		}
	})

	t.Run("no copy outside the server (F-69)", func(t *testing.T) {
		c := newClient(t)
		if _, err := c.BackupStatus(ctx); !errors.Is(err, app.ErrNoBackup) {
			t.Errorf("BackupStatus: %v", err)
		}
		if _, err := c.StartBackup(ctx); !errors.Is(err, app.ErrNoBackup) {
			t.Errorf("StartBackup: %v", err)
		}
	})

	t.Run("publishes, then updates without a duplicate (F-23, F-24)", func(t *testing.T) {
		c := newClient(t)
		ph, created, err := c.Publish(ctx, upload(t, c, "sha256:aa", false))
		if err != nil {
			t.Fatal(err)
		}
		if !created || ph.ID == "" || ph.Slug != "lac-d-automne" || ph.Status != domain.PhotoPublished || ph.ForSale ||
			!strings.HasSuffix(ph.URL, "/photos/lac-d-automne") || !slices.Equal(ph.Tags, []string{"Automne", "Lac"}) ||
			!slices.Equal(ph.Series, []string{"Alpes"}) || ph.SourceHash != "sha256:aa" {
			t.Errorf("creation: created=%v %+v", created, ph)
		}
		again, created, err := c.Publish(ctx, upload(t, c, "sha256:aa", true))
		if err != nil {
			t.Fatal(err)
		}
		if created || again.ID != ph.ID || again.Slug != ph.Slug || !again.ForSale {
			t.Errorf("update: created=%v %+v", created, again)
		}
		list, err := c.ListPhotos(ctx)
		if err != nil || len(list) != 1 || list[0].ID != ph.ID {
			t.Errorf("list: %+v, %v", list, err)
		}
	})

	t.Run("asks for confirmation before replacing a change made elsewhere (F-31)", func(t *testing.T) {
		c := newClient(t)
		in := upload(t, c, "sha256:cc", false)
		in.Status = domain.PhotoPublished
		ph, _, err := c.Publish(ctx, in)
		if err != nil {
			t.Fatal(err)
		}
		if changes, err := c.Conflicts(ctx, in); err != nil || len(changes) != 0 {
			t.Fatalf("no change elsewhere: %v, %v", changes, err)
		}
		if _, err := c.SetStatus(ctx, ph.ID, domain.PhotoHidden); err != nil {
			t.Fatal(err)
		}
		want := app.FieldChange{Field: app.FieldVisibility, Current: "hidden", New: "published"}
		if changes, err := c.Conflicts(ctx, in); err != nil || len(changes) != 1 || changes[0] != want {
			t.Fatalf("Conflicts: %v, %v", changes, err)
		}
		// The files of the first push are no longer waiting: each push sends its own (S-01).
		sent := upload(t, c, "sha256:cc", false)
		in.WebKeyPrefix, in.CleanKey = sent.WebKeyPrefix, sent.CleanKey
		_, _, err = c.Publish(ctx, in)
		oe, ok := errors.AsType[*app.OverwriteError](err)
		if !ok || !errors.Is(err, app.ErrWouldOverwrite) || len(oe.Changes) != 1 || oe.Changes[0] != want || oe.Photo != "Lac d'automne" {
			t.Fatalf("publication without confirmation: %v", err)
		}
		in.Overwrite = true
		if again, _, err := c.Publish(ctx, in); err != nil || again.Status != domain.PhotoPublished {
			t.Fatalf("confirmed publication: %+v, %v", again, err)
		}
		in.Overwrite = false
		if changes, err := c.Conflicts(ctx, in); err != nil || len(changes) != 0 {
			t.Errorf("after a confirmed push: %v, %v", changes, err)
		}
	})

	t.Run("refuses a publication whose files have not been uploaded", func(t *testing.T) {
		c := newClient(t)
		plan, err := c.Presign(ctx, app.UploadRequest{Widths: domain.WebWidths})
		if err != nil {
			t.Fatal(err)
		}
		if _, _, err := c.Publish(ctx, app.PhotoInput{SourceHash: "sha256:bb", Title: "Without files", Width: 10, Height: 10,
			WebKeyPrefix: plan.WebKeyPrefix}); err == nil {
			t.Error("publication accepted without files")
		}
	})

	t.Run("hides, republishes and deletes by slug or identifier (F-26)", func(t *testing.T) {
		c := newClient(t)
		ph, _, err := c.Publish(ctx, upload(t, c, "id:lac", false))
		if err != nil {
			t.Fatal(err)
		}
		hidden, err := c.SetStatus(ctx, ph.Slug, domain.PhotoHidden)
		if err != nil || hidden.Status != domain.PhotoHidden || hidden.ID != ph.ID {
			t.Errorf("hiding: %+v, %v", hidden, err)
		}
		shown, err := c.SetStatus(ctx, ph.ID, domain.PhotoPublished)
		if err != nil || shown.Status != domain.PhotoPublished {
			t.Errorf("republishing: %+v, %v", shown, err)
		}
		if err := c.DeletePhoto(ctx, ph.ID); err != nil {
			t.Fatal(err)
		}
		if list, _ := c.ListPhotos(ctx); len(list) != 0 {
			t.Errorf("after deletion: %+v", list)
		}
		if err := c.DeletePhoto(ctx, ph.ID); !errors.Is(err, app.ErrPhotoNotFound) {
			t.Errorf("second deletion: %v", err)
		}
		if _, err := c.SetStatus(ctx, "unknown", domain.PhotoHidden); !errors.Is(err, app.ErrPhotoNotFound) {
			t.Errorf("unknown photo: %v", err)
		}
	})

	t.Run("master folders and where a photo comes from (F-86, F-87)", func(t *testing.T) {
		c := newClient(t)
		ph, _, err := c.Publish(ctx, upload(t, c, "id:lac", false))
		if err != nil {
			t.Fatal(err)
		}
		if _, _, err := c.FindSource(ctx, ph.Slug); !errors.Is(err, app.ErrNoSource) {
			t.Errorf("without a record: %v", err)
		}
		if _, _, err := c.FindSource(ctx, "unknown"); !errors.Is(err, app.ErrPhotoNotFound) {
			t.Errorf("unknown photo: %v", err)
		}
		const disk, nas = domain.MasterFolderID("a0000000-0000-4000-8000-000000000001"), domain.MasterFolderID("a0000000-0000-4000-8000-000000000002")
		if err := c.SaveMaster(ctx, disk, "Disk 1"); err != nil {
			t.Fatal(err)
		}
		if err := c.SaveMaster(ctx, nas, "disk 1"); !errors.Is(err, app.ErrDuplicateMaster) {
			t.Errorf("name already used: %v", err)
		}
		raw, jpg := "sha256:"+strings.Repeat("b", 64), "sha256:"+strings.Repeat("a", 64)
		src := domain.PhotoSource{ExportDigest: jpg, OriginalDigest: raw, Locations: []domain.SourceLocation{
			{Kind: domain.SourceExport, Path: "/home/lou/lac.jpg"}, {Kind: domain.SourceOriginal, Master: disk, Path: "2026/lac d'été.rw2"}}}
		if err := c.RecordSource(ctx, ph.ID, src); err != nil {
			t.Fatal(err)
		}
		found, d, err := c.FindSource(ctx, ph.Slug)
		if err != nil || found.ID != ph.ID || d.OriginalDigest != raw || d.ExportDigest != jpg || d.PushedAt.IsZero() ||
			len(d.Originals) != 1 || d.Originals[0].MasterName != "Disk 1" || d.Originals[0].Path != "2026/lac d'été.rw2" || d.Originals[0].CheckedAt.IsZero() ||
			len(d.Exports) != 1 || d.Exports[0].MasterName != "" || d.Exports[0].Path != "/home/lou/lac.jpg" {
			t.Errorf("record: %+v, %+v, %v", found, d, err)
		}
		if list, err := c.Masters(ctx); err != nil || len(list) != 1 || list[0].Master.ID != disk || list[0].Master.Name != "Disk 1" || list[0].Photos != 1 {
			t.Errorf("master folders: %+v, %v", list, err)
		}
		// F-88: another export of the same original is recognized before it is sent.
		req := app.RecognizeRequest{Photo: app.PhotoInput{SourceHash: "new", SourceDigest: "sha256:" + strings.Repeat("c", 64), Title: "Lac"}, OriginalDigest: raw}
		if got, err := c.Recognize(ctx, req); err != nil || len(got) != 1 || got[0].Photo.ID != ph.ID || got[0].Reason != app.MatchOriginal || !got[0].Certain || got[0].Unchanged {
			t.Errorf("same original: %+v, %v", got, err)
		}
		req.OriginalDigest = "sha256:" + strings.Repeat("d", 64)
		if got, err := c.Recognize(ctx, req); err != nil || len(got) != 0 {
			t.Errorf("other photo: %+v, %v", got, err)
		}
		req.Place = domain.SourceLocation{Path: "/home/lou/lac.jpg"} // outside the master folders: no clue
		if got, err := c.Recognize(ctx, req); err != nil || len(got) != 0 {
			t.Errorf("same path outside the master folders: %+v, %v", got, err)
		}
		// F-90: a rebuild gives the date of the former push, never a date to come.
		former := time.Date(2026, 5, 1, 10, 0, 0, 0, time.UTC)
		src.PushedAt = former
		if err := c.RecordSource(ctx, ph.ID, src); err != nil {
			t.Fatal(err)
		}
		if _, d, err := c.FindSource(ctx, ph.ID); err != nil || !d.PushedAt.Equal(former) {
			t.Errorf("date of the former push: %v, %v", d.PushedAt, err)
		}
		// Nor a date that is before year 1 once in UTC: it could not be read again.
		for _, wrong := range []time.Time{former.AddDate(1000, 0, 0), time.Date(0, 1, 1, 0, 0, 0, 0, time.FixedZone("", 5*3600))} {
			src.PushedAt = wrong
			if err := c.RecordSource(ctx, ph.ID, src); err != nil {
				t.Fatal(err)
			}
			if _, d, err := c.FindSource(ctx, ph.ID); err != nil || d.PushedAt.Equal(wrong) {
				t.Errorf("pushed on %v: %v, %v", wrong, d.PushedAt, err)
			}
		}
		src.PushedAt = time.Time{}
		// F-89: a check replaces the places, but not the record of another push.
		src.SpecDigest = "sha256:" + strings.Repeat("e", 64)
		if err := c.RecordSource(ctx, ph.ID, src); err != nil {
			t.Fatal(err)
		}
		all, err := c.ListSources(ctx, true)
		if err != nil || len(all) != 1 || all[0].Photo.ID != ph.ID || all[0].FilesMissing || all[0].Source == nil || len(all[0].Source.Locations) != 2 || all[0].Source.SpecDigest != src.SpecDigest {
			t.Fatalf("photos with their record: %+v, %v", all, err)
		}
		moved := *all[0].Source
		moved.Locations = []domain.SourceLocation{{Kind: domain.SourceExport, Path: "/home/lou/lac.jpg"}, {Kind: domain.SourceOriginal, Master: disk, Path: "sorted/lac.rw2", CheckedAt: time.Now()}}
		moved.PhotoID = domain.PhotoID(ph.ID)
		// A photo that cannot be corrected does not stop the others.
		outside, unknown := moved, moved
		outside.PhotoID, unknown.PhotoID = moved.PhotoID, "00000000-0000-4000-8000-000000000000"
		outside.Locations = []domain.SourceLocation{{Kind: domain.SourceExport, Master: disk, Path: "a\nb.jpg"}}
		if failed, err := c.CorrectSources(ctx, []domain.PhotoSource{unknown, outside}); err != nil || !errors.Is(failed[unknown.PhotoID], app.ErrPhotoNotFound) || !errors.Is(failed[moved.PhotoID], domain.ErrInvalidSource) {
			t.Errorf("photos that cannot be corrected: %v, %v", failed, err)
		}
		if failed, err := c.CorrectSources(ctx, []domain.PhotoSource{unknown, moved}); err != nil || len(failed) != 1 {
			t.Fatalf("correction: %v, %v", failed, err)
		}
		if _, d, err := c.FindSource(ctx, ph.ID); err != nil || len(d.Originals) != 1 || d.Originals[0].Path != "sorted/lac.rw2" || len(d.Exports) != 1 || !d.Exports[0].CheckedAt.Equal(all[0].Source.Of(domain.SourceExport)[0].CheckedAt) {
			t.Errorf("after a check: %+v, %v", d, err)
		}
		moved.ExportDigest = "sha256:" + strings.Repeat("f", 64)
		if failed, err := c.CorrectSources(ctx, []domain.PhotoSource{moved}); err != nil || !errors.Is(failed[moved.PhotoID], app.ErrSourceChanged) {
			t.Errorf("record of another push: %v, %v", failed, err)
		}
		src.Locations[1].Master = nas
		if err := c.RecordSource(ctx, ph.ID, src); !errors.Is(err, app.ErrMasterNotFound) {
			t.Errorf("unknown master folder: %v", err)
		}
		if err := c.DeleteMaster(ctx, disk); err != nil {
			t.Error(err)
		}
		if err := c.DeleteMaster(ctx, disk); !errors.Is(err, app.ErrMasterNotFound) {
			t.Errorf("second removal: %v", err)
		}
	})

	t.Run("vocabulary, suggestions and online image (F-27, F-29)", func(t *testing.T) {
		c := newClient(t)
		ph, _, err := c.Publish(ctx, upload(t, c, "id:lac", false))
		if err != nil {
			t.Fatal(err)
		}
		vocab, err := c.Vocabulary(ctx)
		if err != nil || !slices.Contains(vocab, "Lac") || !slices.Contains(vocab, "Automne") {
			t.Errorf("vocabulary: %v, %v", vocab, err)
		}
		s := app.Suggestions{Provider: "scaleway", Model: "m1", Tags: []app.SuggestedTag{
			{Label: "Brume", Confidence: 0.8}, {Label: "lac", Confidence: 0.9}, {Label: "Nuit", Confidence: 0.3}}}
		// “lac” is already on the photo: only Brume and Nuit are kept.
		n, err := c.RecordSuggestions(ctx, ph.Slug, s, map[string]domain.SuggestionStatus{"Nuit": domain.SuggestionRejected})
		if err != nil || n != 2 {
			t.Errorf("suggestions: %d, %v", n, err)
		}
		// Rejected, Nuit is no longer suggested; pending, Brume is updated.
		if n, err := c.RecordSuggestions(ctx, ph.ID, s, nil); err != nil || n != 1 {
			t.Errorf("second run: %d, %v", n, err)
		}
		if _, err := c.RecordSuggestions(ctx, "unknown", s, nil); !errors.Is(err, app.ErrPhotoNotFound) {
			t.Errorf("unknown photo: %v", err)
		}
		// Published tags do not change.
		list, _ := c.ListPhotos(ctx)
		if len(list) != 1 || !slices.Equal(list[0].Tags, []string{"Automne", "Lac"}) {
			t.Errorf("published tags changed: %+v", list)
		}
		img, err := c.FetchImage(ctx, list[0].ImageURL)
		if err != nil || !bytes.Equal(img, webFiles[1200]) {
			t.Errorf("online image: %d bytes, %v", len(img), err)
		}
	})
}

// SuggesterBehavior is the behavior asked of the AI provider in the contract.
type SuggesterBehavior int

const (
	SuggesterWorks SuggesterBehavior = iota // answers normally
	SuggesterFails                          // provider error (outage)
	SuggesterHangs                          // does not answer before the context deadline
)

// TagSuggester checks the contract of app.TagSuggester (F-27, F-29): a valid answer, and an outage
// or slowness always reported as ErrSuggesterUnavailable.
func TagSuggester(t *testing.T, newSuggester func(t *testing.T, b SuggesterBehavior) app.TagSuggester) {
	req := app.SuggestRequest{Image: []byte("\xff\xd8 1200 copy \xff\xd9"), Vocabulary: []string{"Lac", "Montagne"}, FocalMM: 25}

	t.Run("returns tags with a confidence and the origin", func(t *testing.T) {
		s, err := newSuggester(t, SuggesterWorks).Suggest(context.Background(), req)
		if err != nil {
			t.Fatal(err)
		}
		if len(s.Tags) < 3 || s.Provider == "" || s.Model == "" {
			t.Errorf("%+v", s)
		}
		for _, tg := range s.Tags {
			if strings.TrimSpace(tg.Label) == "" || tg.Confidence < 0 || tg.Confidence > 1 {
				t.Errorf("invalid tag: %+v", tg)
			}
		}
	})

	t.Run("reports an outage", func(t *testing.T) {
		if _, err := newSuggester(t, SuggesterFails).Suggest(context.Background(), req); !errors.Is(err, app.ErrSuggesterUnavailable) {
			t.Errorf("outage: %v", err)
		}
	})

	t.Run("gives up at the context deadline", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(context.Background(), 150*time.Millisecond)
		defer cancel()
		start := time.Now()
		_, err := newSuggester(t, SuggesterHangs).Suggest(ctx, req)
		if !errors.Is(err, app.ErrSuggesterUnavailable) || time.Since(start) > 3*time.Second {
			t.Errorf("slowness: %v after %s", err, time.Since(start))
		}
	})
}
