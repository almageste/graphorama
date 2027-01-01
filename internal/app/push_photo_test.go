package app_test

import (
	"context"
	"errors"
	"io"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/almageste/graphorama/internal/app"
	"github.com/almageste/graphorama/internal/app/memory"
	"github.com/almageste/graphorama/internal/domain"
)

type fakeExif struct{ meta app.PhotoMetadata }

func (f fakeExif) Read([]byte) (app.PhotoMetadata, error) { return f.meta, nil }

// fakeWebFile is the web file of width w of the dummy source (3000 × 2000): a real JPEG, which the
// server accepts (it reads its header before publishing).
func fakeWebFile(w int) []byte {
	return memory.JPEG(w, domain.Photo{Width: 3000, Height: 2000}.HeightFor(w))
}

// fakeImages produces files marked by their role and remembers the options received.
type fakeImages struct{ got *app.ProcessOptions }

func (f fakeImages) Process(src []byte, o app.ProcessOptions) (app.Renditions, error) {
	if string(src) == "not an image" {
		return app.Renditions{}, app.ErrUnsupportedImage
	}
	*f.got = o
	r := app.Renditions{Width: 3000, Height: 2000, Web: map[int][]byte{}}
	for _, w := range o.Widths {
		r.Web[w] = fakeWebFile(w)
	}
	if o.Print {
		r.Print = []byte("print")
	}
	if o.Clean {
		r.Clean = fakeWebFile(2000)
	}
	if o.AIWidth > 0 {
		r.AICopy = []byte("ai-copy")
	}
	return r, nil
}

// failingClient makes sending the files fail.
type failingClient struct{ *memory.GalleryClient }

func (failingClient) Upload(context.Context, app.SignedUpload, []byte) error {
	return errors.New("network down")
}

type pushFixture struct {
	uc      app.PushPhoto
	client  *memory.GalleryClient
	archive *memory.ArchiveStore
	opts    *app.ProcessOptions
	p       app.RemotePortfolio
}

func newPush(t *testing.T) pushFixture {
	t.Helper()
	at := time.Date(2026, 12, 17, 10, 0, 0, 0, time.UTC)
	p, err := domain.NewPortfolio("p1", "alex", "Photos d'Alex", nil, at)
	if err != nil {
		t.Fatal(err)
	}
	c := memory.NewGalleryClient(p, "https://alex.test", memory.NewClock(at))
	_ = c.Gallery.Products.Save(context.Background(), domain.Product{ID: "pr1", PortfolioID: "p1", Kind: domain.ProductPrint,
		Label: "Tirage A4", PriceCents: 4000, Currency: "EUR", Active: true})
	taken := time.Date(2026, 10, 12, 8, 30, 0, 0, time.UTC)
	f := pushFixture{client: c, archive: &memory.ArchiveStore{}, opts: &app.ProcessOptions{}}
	f.uc = app.PushPhoto{
		Client: c, Archive: f.archive, Clock: memory.NewClock(at),
		Exif: fakeExif{app.PhotoMetadata{TakenAt: &taken, Orientation: 6, HasGPS: true,
			Technical: domain.TechnicalData{Camera: "Panasonic DC-G9", ISO: 200}}},
		Images: fakeImages{f.opts},
	}
	if f.p, err = c.Portfolio(context.Background()); err != nil {
		t.Fatal(err)
	}
	return f
}

func original(name, content string) app.OriginalFile {
	return app.OriginalFile{Name: name, Size: int64(len(content)),
		Open: func() (io.ReadCloser, error) { return io.NopCloser(strings.NewReader(content)), nil }}
}

func TestPushPublishesAndIsIdempotent(t *testing.T) {
	ctx := context.Background()
	f := newPush(t)
	src := app.PushSource{Name: "exports/lac_d-automne.jpg", Data: []byte("jpeg"), Spec: app.PhotoSpec{Tags: []string{"Lac"}}}
	res, err := f.uc.Execute(ctx, f.p, src, app.PushOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if !res.Created || res.Photo.Title != "lac d automne" || res.Photo.Status != domain.PhotoPublished || res.Photo.ForSale ||
		!strings.HasPrefix(res.Photo.SourceHash, "sha256:") || res.Files != 4 || !res.Metadata.HasGPS {
		t.Errorf("first push: %+v", res)
	}
	// The watermark of the portfolio and the EXIF orientation are passed to the processing; no
	// print file.
	if f.opts.Watermark.Text != "© Photos d'Alex" || f.opts.Orientation != 6 || f.opts.Print || !slices.Equal(f.opts.Widths, domain.WebWidths) {
		t.Errorf("processing options: %+v", *f.opts)
	}
	ph, err := f.client.Gallery.Photos.FindByID(ctx, "p1", domain.PhotoID(res.Photo.ID))
	if err != nil || ph.Technical.Camera != "Panasonic DC-G9" || ph.TakenAt == nil || ph.Width != 3000 {
		t.Errorf("stored photo: %+v, %v", ph, err)
	}

	// Same file, put up for sale: updated without a duplicate, print file sent.
	src.Spec.Products = []string{"Tirage A4"}
	again, err := f.uc.Execute(ctx, f.p, src, app.PushOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if again.Created || again.Photo.ID != res.Photo.ID || !again.Photo.ForSale || again.Files != 5 || !f.opts.Print {
		t.Errorf("second push: %+v", again)
	}
	if list, _ := f.client.ListPhotos(ctx); len(list) != 1 {
		t.Errorf("duplicate: %d photos", len(list))
	}
}

// F-93: the server receives a private copy without a watermark, except with a logo, which it could not
// put back, and for a server that does not know this copy.
func TestPushSendsCleanCopy(t *testing.T) {
	ctx := context.Background()
	f := newPush(t)
	cleanKey := func() string {
		t.Helper()
		all, err := f.client.Gallery.Photos.ListAll(ctx, "p1")
		if err != nil || len(all) != 1 {
			t.Fatal(all, err)
		}
		return all[0].CleanKey
	}
	src := app.PushSource{Name: "a.jpg", Data: []byte("jpeg")}
	if _, err := f.uc.Execute(ctx, f.p, src, app.PushOptions{}); err != nil {
		t.Fatal(err)
	}
	first := cleanKey()
	if ok, _ := f.client.Print.Exists(ctx, first); !ok || !strings.HasPrefix(first, "p1/") {
		t.Errorf("copy without a watermark: %q", first)
	}
	if _, err := f.uc.Execute(ctx, f.p, src, app.PushOptions{WatermarkPNG: []byte("png")}); err != nil {
		t.Fatal(err)
	}
	if ok, _ := f.client.Print.Exists(ctx, first); ok || cleanKey() != "" {
		t.Error("with a logo, the former copy without a watermark must go")
	}
	old := f.p
	old.KeepsClean = false
	if _, err := f.uc.Execute(ctx, old, src, app.PushOptions{Replace: true}); err != nil || f.opts.Clean || cleanKey() != "" {
		t.Errorf("older server: %v", err)
	}
}

func TestPushIdentityFromSpec(t *testing.T) {
	ctx := context.Background()
	f := newPush(t)
	spec := app.PhotoSpec{ID: "lac-2026", Title: "Lac", Hidden: true}
	res, err := f.uc.Execute(ctx, f.p, app.PushSource{Name: "a.jpg", Data: []byte("v1"), Spec: spec}, app.PushOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if res.Photo.SourceHash != "id:lac-2026" || res.Photo.Status != domain.PhotoHidden {
		t.Errorf("%+v", res.Photo)
	}
	// A new export (other content) with the same identifier updates the same photo.
	res2, err := f.uc.Execute(ctx, f.p, app.PushSource{Name: "a.jpg", Data: []byte("v2"), Spec: spec}, app.PushOptions{})
	if err != nil || res2.Created || res2.Photo.ID != res.Photo.ID {
		t.Errorf("new export: %+v, %v", res2, err)
	}
}

func TestPushArchivesOriginals(t *testing.T) {
	ctx := context.Background()
	f := newPush(t)
	src := app.PushSource{Name: "P1010234.jpg", Data: []byte("jpeg"),
		Originals: []app.OriginalFile{original("P1010234.RW2", "raw"), original("P1010234.RW2.xmp", "xmp")}}
	res, err := f.uc.Execute(ctx, f.p, src, app.PushOptions{Archive: true})
	if err != nil || res.ArchiveErr != nil {
		t.Fatal(err, res.ArchiveErr)
	}
	want := []string{"alex/2026/10/P1010234.RW2", "alex/2026/10/P1010234.RW2.xmp"}
	if !slices.Equal(res.Archived, want) {
		t.Errorf("archived: %v", res.Archived)
	}
	again, _ := f.uc.Execute(ctx, f.p, src, app.PushOptions{Archive: true})
	if len(again.Archived) != 0 || !slices.Equal(again.AlreadyArchived, want) {
		t.Errorf("second archiving: %v / %v", again.Archived, again.AlreadyArchived)
	}
	// Defect M6: an edited XMP of the same size is archived again.
	src.Originals[1] = original("P1010234.RW2.xmp", "XMP")
	third, _ := f.uc.Execute(ctx, f.p, src, app.PushOptions{Archive: true})
	if !slices.Equal(third.Archived, want[1:]) || !slices.Equal(third.AlreadyArchived, want[:1]) {
		t.Errorf("changed XMP: %v / %v", third.Archived, third.AlreadyArchived)
	}
}

func TestPushRefusals(t *testing.T) {
	ctx := context.Background()
	f := newPush(t)
	src := app.PushSource{Name: "a.jpg", Data: []byte("jpeg")}
	// Without an original, the photo is published and the archiving issue reported.
	if res, err := f.uc.Execute(ctx, f.p, src, app.PushOptions{Archive: true}); err != nil || !errors.Is(res.ArchiveErr, app.ErrNoOriginals) || !res.Created {
		t.Errorf("without an original: %+v, %v", res, err)
	}
	src.Data = []byte("other")
	noArchive := f.uc
	noArchive.Archive = nil
	if _, err := noArchive.Execute(ctx, f.p, src, app.PushOptions{Archive: true}); !errors.Is(err, app.ErrNoArchive) {
		t.Errorf("without an archive: %v", err)
	}
	if _, err := f.uc.Execute(ctx, f.p, app.PushSource{Name: "a.txt", Data: []byte("not an image")}, app.PushOptions{NewVersion: true}); !errors.Is(err, app.ErrUnsupportedImage) {
		t.Errorf("unknown format: %v", err)
	}
	broken := f.uc
	broken.Client = failingClient{f.client}
	if _, err := broken.Execute(ctx, f.p, src, app.PushOptions{NewVersion: true}); err == nil || !strings.Contains(err.Error(), "network down") {
		t.Errorf("failed upload: %v", err)
	}
	if list, _ := f.client.ListPhotos(ctx); len(list) != 1 {
		t.Errorf("photo published despite the failed upload: %+v", list)
	}
}

func TestArchiveKey(t *testing.T) {
	at := time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		name string
		at   *time.Time
		want string
	}{
		{"P1010234.RW2", &at, "alex/2026/03/P1010234.RW2"},
		{"../../etc/passwd", &at, "alex/2026/03/passwd"},
		{`C:\photos\Été à Lyon (1).dng`, nil, "alex/undated/Ete-a-Lyon-1.dng"},
		{".cache", nil, "alex/undated/cache"},
	} {
		if got := app.ArchiveKey("alex", tc.at, tc.name); got != tc.want {
			t.Errorf("%q: %q, want %q", tc.name, got, tc.want)
		}
		if err := app.CheckFileKey(app.ArchiveKey("alex", tc.at, tc.name)); err != nil {
			t.Errorf("%q: %v", tc.name, err)
		}
	}
}

func aiResult() app.Suggestions {
	return app.Suggestions{Provider: "fake", Model: "m", Tags: []app.SuggestedTag{
		{Label: "lac", Confidence: 0.9}, {Label: "Brume", Confidence: 0.8}, {Label: "Reflet", Confidence: 0.4}}}
}

func TestPushRecordsPendingSuggestions(t *testing.T) {
	ctx := context.Background()
	f := newPush(t)
	ai := &memory.TagSuggester{Result: aiResult()}
	f.uc.Suggester = ai
	// “Lac” already exists in the vocabulary thanks to a first photo.
	if _, err := f.uc.Execute(ctx, f.p, app.PushSource{Name: "a.jpg", Data: []byte("a"), Spec: app.PhotoSpec{Tags: []string{"Lac"}}}, app.PushOptions{NoAI: true}); err != nil {
		t.Fatal(err)
	}
	if ai.Calls != 0 {
		t.Fatalf("--no-ai: %d calls", ai.Calls)
	}
	res, err := f.uc.Execute(ctx, f.p, app.PushSource{Name: "b.jpg", Data: []byte("b"), Spec: app.PhotoSpec{Tags: []string{"Automne"}}}, app.PushOptions{NewVersion: true})
	if err != nil || res.AIErr != nil {
		t.Fatal(err, res.AIErr)
	}
	// The model received the copy without a watermark, the vocabulary and the focal length (S-09,
	// F-27).
	if string(ai.Last.Image) != "ai-copy" || !slices.Contains(ai.Last.Vocabulary, "Lac") || f.opts.AIWidth != 1200 {
		t.Errorf("request: %+v / %+v", ai.Last, *f.opts)
	}
	// Published with only the tags of the YAML; 3 pending suggestions, “lac” attached to “Lac”.
	if !slices.Equal(res.Photo.Tags, []string{"Automne"}) || res.Recorded != 3 {
		t.Errorf("publication: %+v, %d recorded", res.Photo.Tags, res.Recorded)
	}
	list, _ := f.client.Suggestions.ListByPhoto(ctx, "p1", domain.PhotoID(res.Photo.ID))
	if len(list) != 3 || list[0].Label != "Lac" || list[0].ExistingTagID == "" || list[0].Status != domain.SuggestionPending {
		t.Errorf("suggestions: %+v", list)
	}
}

func TestPushReview(t *testing.T) {
	ctx := context.Background()
	f := newPush(t)
	f.uc.Suggester = &memory.TagSuggester{Result: aiResult()}
	var shown app.Suggestions
	review := func(s app.Suggestions, current []string) ([]string, error) {
		shown = s
		return []string{"Brume", "Coucher de soleil"}, nil // one suggestion and one tag added by hand
	}
	res, err := f.uc.Execute(ctx, f.p, app.PushSource{Name: "b.jpg", Data: []byte("b"), Spec: app.PhotoSpec{Tags: []string{"Automne"}}},
		app.PushOptions{Review: review})
	if err != nil || res.AIErr != nil || len(shown.Tags) != 3 {
		t.Fatal(err, res.AIErr, shown)
	}
	if !slices.Equal(res.Photo.Tags, []string{"Automne", "Brume", "Coucher de soleil"}) {
		t.Errorf("published tags: %v", res.Photo.Tags)
	}
	list, _ := f.client.Suggestions.ListByPhoto(ctx, "p1", domain.PhotoID(res.Photo.ID))
	status := map[string]domain.SuggestionStatus{}
	for _, s := range list {
		status[s.Label] = s.Status
	}
	if status["Brume"] != domain.SuggestionAccepted || status["lac"] != domain.SuggestionRejected || status["Reflet"] != domain.SuggestionRejected {
		t.Errorf("statuses: %v", status)
	}
}

// J2 criterion: a failure or slowness of the provider does not prevent publishing (F-29).
func TestPushPublishesWhenAIFails(t *testing.T) {
	ctx := context.Background()
	for name, ai := range map[string]*memory.TagSuggester{
		"outage":        {Err: errors.New("connection refused")},
		"slowness":      {Delay: func(ctx context.Context) error { <-ctx.Done(); return ctx.Err() }},
		"invalid reply": {Result: app.Suggestions{Provider: "fake", Model: "m", Tags: []app.SuggestedTag{{Label: "!!!", Confidence: 2}}}},
	} {
		t.Run(name, func(t *testing.T) {
			f := newPush(t)
			f.uc.Suggester, f.uc.SuggestTimeout = ai, 50*time.Millisecond
			reviewed := false
			res, err := f.uc.Execute(ctx, f.p, app.PushSource{Name: "b.jpg", Data: []byte("b"), Spec: app.PhotoSpec{Title: "Lac"}},
				app.PushOptions{Review: func(app.Suggestions, []string) ([]string, error) { reviewed = true; return nil, nil }})
			if err != nil || !res.Created || res.Photo.Status != domain.PhotoPublished {
				t.Fatalf("publishing blocked: %+v, %v", res, err)
			}
			if !errors.Is(res.AIErr, app.ErrSuggesterUnavailable) && !errors.Is(res.AIErr, app.ErrInvalidSuggestions) {
				t.Errorf("AI error: %v", res.AIErr)
			}
			if reviewed || res.Recorded != 0 {
				t.Errorf("review or recording despite the failure")
			}
		})
	}
}
