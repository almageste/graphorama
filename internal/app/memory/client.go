package memory

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"strings"
	"sync"

	"github.com/almageste/graphorama/internal/app"
	"github.com/almageste/graphorama/internal/domain"
)

// GalleryClient is an in-memory gallery seen by the CLI: the use cases of the admin API are called
// directly, without HTTP. It is used by the CLI tests.
type GalleryClient struct {
	Portfolio_ domain.Portfolio
	BaseURL    string
	Gallery    Gallery
	Web        *PublicFileStore
	Print      *PrivateFileStore
	// Suggestions receives the tag suggestions recorded by the CLI.
	Suggestions *TagSuggestionRepository
	IDs         app.IDGenerator
	Clock       app.Clock
	Backups     *BackupRunner
}

// NewGalleryClient creates an empty portfolio served at address baseURL.
func NewGalleryClient(p domain.Portfolio, baseURL string, clock app.Clock) *GalleryClient {
	g := NewGallery()
	return &GalleryClient{
		Portfolio_: p, BaseURL: baseURL, Gallery: g, Suggestions: &TagSuggestionRepository{Photos: g.Photos},
		Web: &PublicFileStore{}, Print: &PrivateFileStore{}, IDs: &IDGenerator{}, Clock: clock,
		Backups: &BackupRunner{Clock: clock},
	}
}

var _ app.GalleryClient = (*GalleryClient)(nil)

func (c *GalleryClient) gallery() app.Gallery {
	return app.Gallery{Photos: c.Gallery.Photos, Series: c.Gallery.Series, Tags: c.Gallery.Tags}
}

func (c *GalleryClient) Portfolio(ctx context.Context) (app.RemotePortfolio, error) {
	wm, err := c.Portfolio_.Settings.Watermark.Resolve(c.Portfolio_.Name)
	if err != nil {
		return app.RemotePortfolio{}, err
	}
	products, err := c.Gallery.Products.List(ctx, c.Portfolio_.ID)
	if err != nil {
		return app.RemotePortfolio{}, err
	}
	var labels []string
	for _, p := range products {
		labels = append(labels, p.Label)
	}
	return app.RemotePortfolio{Products: labels, Slug: c.Portfolio_.Slug, Name: c.Portfolio_.Name, URL: c.BaseURL,
		WebWidths: domain.WebWidths, Watermark: wm, Locale: c.Portfolio_.Settings.Locale, KeepsClean: true}, nil
}

func (c *GalleryClient) Presign(ctx context.Context, req app.UploadRequest) (app.UploadPlan, error) {
	return app.PresignUpload{Web: c.Web, Print: c.Print, IDs: c.IDs, Photos: c.Gallery.Photos}.Execute(ctx, c.Portfolio_.ID, req)
}

// Upload understands the “memory://web/<key>?upload” URLs produced by the in-memory stores.
func (c *GalleryClient) Upload(ctx context.Context, to app.SignedUpload, body []byte) error {
	rest, ok := strings.CutPrefix(to.URL, "memory://")
	if !ok || to.Method != "PUT" {
		return fmt.Errorf("upload URL %q: %w", to.URL, app.ErrInvalidUpload)
	}
	rest, _, _ = strings.Cut(rest, "?")
	area, key, _ := strings.Cut(rest, "/")
	opts := app.PutOptions{ContentType: to.Headers["Content-Type"], CacheControl: to.Headers["Cache-Control"]}
	switch area {
	case "web":
		return c.Web.Put(ctx, key, body, opts)
	case "print":
		return c.Print.Put(ctx, key, body, opts)
	}
	return fmt.Errorf("location %q: %w", area, app.ErrInvalidUpload)
}

func (c *GalleryClient) remote(ap app.AdminPhoto) app.RemotePhoto {
	p := ap.Photo
	return app.RemotePhoto{
		ID: string(p.ID), Slug: p.Slug, Title: p.Title, Status: p.Status, Featured: p.Featured,
		ForSale: p.PrintKey != "", SourceHash: p.SourceHash, Tags: tagLabels(ap.Tags), Series: seriesTitles(ap.Series),
		URL: c.BaseURL + "/photos/" + p.Slug, ImageURL: "memory://web/" + domain.WebKey(p.WebKeyPrefix, 1200), UpdatedAt: p.UpdatedAt,
	}
}

func tagLabels(tags []domain.Tag) []string {
	out := make([]string, 0, len(tags))
	for _, t := range tags {
		out = append(out, t.Label)
	}
	return out
}

func seriesTitles(series []domain.Series) []string {
	out := make([]string, 0, len(series))
	for _, s := range series {
		out = append(out, s.Title)
	}
	return out
}

func (c *GalleryClient) Publish(ctx context.Context, in app.PhotoInput) (app.RemotePhoto, bool, error) {
	g := c.gallery()
	res, err := app.PublishPhoto{Gallery: g, Products: c.Gallery.Products, WebFiles: c.Web, PrintFiles: c.Print,
		IDs: c.IDs, Clock: c.Clock}.Execute(ctx, c.Portfolio_.ID, in)
	if err != nil {
		return app.RemotePhoto{}, false, err
	}
	ap, err := app.FindPhoto{Gallery: g}.Execute(ctx, c.Portfolio_.ID, string(res.Photo.ID))
	if err != nil {
		return app.RemotePhoto{}, false, err
	}
	rp := c.remote(ap)
	rp.ImageReplaced = res.Replaced
	return rp, res.Created, nil
}

func (c *GalleryClient) Recognize(ctx context.Context, req app.RecognizeRequest) ([]app.RemoteMatch, error) {
	list, err := app.PublishPhoto{Gallery: c.gallery(), Products: c.Gallery.Products, WebFiles: c.Web, PrintFiles: c.Print,
		Sources: c.Gallery.Sources}.Recognize(ctx, c.Portfolio_.ID, req)
	var out []app.RemoteMatch
	for _, m := range list {
		out = append(out, app.RemoteMatch{Photo: c.remote(m.Photo), Reason: m.Reason, Certain: m.Certain, Unchanged: m.Unchanged})
	}
	return out, err
}

func (c *GalleryClient) Conflicts(ctx context.Context, in app.PhotoInput) ([]app.FieldChange, error) {
	return app.PublishPhoto{Gallery: c.gallery(), Products: c.Gallery.Products, IDs: c.IDs, Clock: c.Clock}.
		Conflicts(ctx, c.Portfolio_.ID, in)
}

func (c *GalleryClient) ListPhotos(ctx context.Context) ([]app.RemotePhoto, error) {
	list, err := app.ListPhotos{Gallery: c.gallery()}.Execute(ctx, c.Portfolio_.ID)
	if err != nil {
		return nil, err
	}
	out := make([]app.RemotePhoto, 0, len(list))
	for _, ap := range list {
		out = append(out, c.remote(ap))
	}
	return out, nil
}

func (c *GalleryClient) SetStatus(ctx context.Context, ref string, status domain.PhotoStatus) (app.RemotePhoto, error) {
	g := c.gallery()
	found, err := app.FindPhoto{Gallery: g}.Execute(ctx, c.Portfolio_.ID, ref)
	if err != nil {
		return app.RemotePhoto{}, err
	}
	ap, err := app.UpdatePhoto{Gallery: g, IDs: c.IDs, Clock: c.Clock}.
		Execute(ctx, c.Portfolio_.ID, found.Photo.ID, app.PhotoPatch{Status: &status})
	if err != nil {
		return app.RemotePhoto{}, err
	}
	return c.remote(ap), nil
}

func (c *GalleryClient) DeletePhoto(ctx context.Context, ref string) error {
	found, err := app.FindPhoto{Gallery: c.gallery()}.Execute(ctx, c.Portfolio_.ID, ref)
	if err != nil {
		return err
	}
	return app.DeletePhoto{Photos: c.Gallery.Photos, WebFiles: c.Web, PrintFiles: c.Print}.
		Execute(ctx, c.Portfolio_.ID, found.Photo.ID)
}

func (c *GalleryClient) Vocabulary(ctx context.Context) ([]string, error) {
	tags, err := app.ListVocabulary{Tags: c.Gallery.Tags}.Execute(ctx, c.Portfolio_.ID)
	return tagLabels(tags), err
}

func (c *GalleryClient) RecordSuggestions(ctx context.Context, ref string, s app.Suggestions, decided map[string]domain.SuggestionStatus) (int, error) {
	found, err := app.FindPhoto{Gallery: c.gallery()}.Execute(ctx, c.Portfolio_.ID, ref)
	if err != nil {
		return 0, err
	}
	in := make([]app.SuggestionInput, 0, len(s.Tags))
	for _, t := range s.Tags {
		in = append(in, app.SuggestionInput{Label: t.Label, Confidence: t.Confidence, Status: decided[t.Label]})
	}
	saved, err := app.RecordSuggestions{Gallery: c.gallery(), Suggestions: c.Suggestions, IDs: c.IDs, Clock: c.Clock}.
		Execute(ctx, c.Portfolio_.ID, found.Photo.ID, s.Provider, s.Model, in)
	return len(saved), err
}

func (c *GalleryClient) FetchImage(ctx context.Context, url string) ([]byte, error) {
	key, ok := strings.CutPrefix(url, "memory://web/")
	if !ok {
		return nil, fmt.Errorf("image %q: %w", url, app.ErrInvalidFileKey)
	}
	return c.Web.Get(ctx, key)
}

func (c *GalleryClient) sources() app.Sources {
	return app.Sources{Gallery: c.gallery(), Sources: c.Gallery.Sources, Clock: c.Clock}
}

func (c *GalleryClient) Masters(ctx context.Context) ([]app.MasterUsage, error) {
	return c.sources().Masters(ctx, c.Portfolio_.ID)
}

func (c *GalleryClient) SaveMaster(ctx context.Context, id domain.MasterFolderID, name string) error {
	_, err := c.sources().SaveMaster(ctx, c.Portfolio_.ID, id, name)
	return err
}

func (c *GalleryClient) DeleteMaster(ctx context.Context, id domain.MasterFolderID) error {
	return c.sources().DeleteMaster(ctx, c.Portfolio_.ID, id)
}

func (c *GalleryClient) RecordSource(ctx context.Context, ref string, s domain.PhotoSource) error {
	return c.sources().Record(ctx, c.Portfolio_.ID, ref, s)
}

func (c *GalleryClient) CorrectSources(ctx context.Context, list []domain.PhotoSource) (map[domain.PhotoID]error, error) {
	return c.sources().CorrectAll(ctx, c.Portfolio_.ID, list)
}

func (c *GalleryClient) ListSources(ctx context.Context, checkFiles bool) ([]app.RemoteSource, error) {
	var web app.PublicFileStore
	var print app.PrivateFileStore
	if checkFiles {
		web, print = c.Web, c.Print
	}
	list, err := c.sources().List(ctx, c.Portfolio_.ID, c.Gallery.Products, web, print)
	var out []app.RemoteSource
	for _, x := range list {
		p := x.Photo.Photo
		out = append(out, app.RemoteSource{Photo: c.remote(x.Photo), CaptionMD: p.CaptionMD, SourceDigest: p.SourceDigest, TakenAt: p.TakenAt,
			Camera: p.Technical.Camera, Products: x.Products, Source: x.Source, FilesMissing: x.FilesMissing})
	}
	return out, err
}

func (c *GalleryClient) FindSource(ctx context.Context, ref string) (app.RemotePhoto, app.SourceDetails, error) {
	found, err := app.FindPhoto{Gallery: c.gallery()}.Execute(ctx, c.Portfolio_.ID, ref)
	if err != nil {
		return app.RemotePhoto{}, app.SourceDetails{}, err
	}
	d, err := c.sources().Find(ctx, c.Portfolio_.ID, found.Photo.ID)
	return c.remote(found), d, err
}

func (c *GalleryClient) StartBackup(ctx context.Context) (app.BackupStatus, error) {
	return app.Backups{Runner: c.Backups, Clock: c.Clock}.Start(ctx)
}

func (c *GalleryClient) BackupStatus(ctx context.Context) (app.BackupStatus, error) {
	return app.Backups{Runner: c.Backups, Clock: c.Clock}.Status(ctx)
}

// ArchiveStore is an in-memory cold archive.
type ArchiveStore struct {
	mu    sync.Mutex
	files map[string][]byte
}

var _ app.ArchiveStore = (*ArchiveStore)(nil)

func (s *ArchiveStore) Stat(_ context.Context, key string) (app.ArchivedFile, bool, error) {
	if err := app.CheckFileKey(key); err != nil {
		return app.ArchivedFile{}, false, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	b, ok := s.files[key]
	if !ok {
		return app.ArchivedFile{}, false, nil
	}
	sum := sha256.Sum256(b)
	return app.ArchivedFile{Size: int64(len(b)), SHA256: hex.EncodeToString(sum[:])}, true, nil
}

func (s *ArchiveStore) Put(_ context.Context, key string, body io.Reader, size int64, _ string) error {
	if err := app.CheckFileKey(key); err != nil {
		return err
	}
	var buf bytes.Buffer
	n, err := io.Copy(&buf, body)
	if err != nil {
		return fmt.Errorf("archive %s: %w", key, err)
	}
	if n != size {
		return fmt.Errorf("archive %s: %d bytes read, %d announced", key, n, size)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.files == nil {
		s.files = map[string][]byte{}
	}
	s.files[key] = buf.Bytes()
	return nil
}

// Keys lists the archived keys (tests).
func (s *ArchiveStore) Keys() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]string, 0, len(s.files))
	for k := range s.files {
		out = append(out, k)
	}
	return out
}
