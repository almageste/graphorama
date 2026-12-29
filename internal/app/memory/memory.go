// Package memory provides in-memory adapters for every port of the application. They are used by
// the use case tests and pass the same contract tests as the real ones.
package memory

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"sync"
	"time"

	"github.com/almageste/graphorama/internal/app"
	"github.com/almageste/graphorama/internal/domain"
)

// ---- Portfolios -------------------------------------------------------------------------

type PortfolioRepository struct {
	mu    sync.Mutex
	items []domain.Portfolio
}

var _ app.PortfolioRepository = (*PortfolioRepository)(nil)

func (r *PortfolioRepository) find(match func(domain.Portfolio) bool) (domain.Portfolio, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, p := range r.items {
		if match(p) {
			return p, nil
		}
	}
	return domain.Portfolio{}, app.ErrPortfolioNotFound
}

func (r *PortfolioRepository) FindByID(_ context.Context, id domain.PortfolioID) (domain.Portfolio, error) {
	return r.find(func(p domain.Portfolio) bool { return p.ID == id })
}

func (r *PortfolioRepository) FindByHostname(_ context.Context, hostname string) (domain.Portfolio, error) {
	return r.find(func(p domain.Portfolio) bool { return p.ServesHost(hostname) })
}

func (r *PortfolioRepository) FindBySlug(_ context.Context, slug string) (domain.Portfolio, error) {
	return r.find(func(p domain.Portfolio) bool { return p.Slug == slug })
}

func (r *PortfolioRepository) Count(context.Context) (int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.items), nil
}

func (r *PortfolioRepository) First(context.Context) (domain.Portfolio, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(r.items) == 0 {
		return domain.Portfolio{}, app.ErrPortfolioNotFound
	}
	return slices.MinFunc(r.items, func(a, b domain.Portfolio) int { return a.CreatedAt.Compare(b.CreatedAt) }), nil
}

func (r *PortfolioRepository) List(context.Context) ([]domain.Portfolio, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := slices.Clone(r.items)
	slices.SortStableFunc(out, func(a, b domain.Portfolio) int { return a.CreatedAt.Compare(b.CreatedAt) })
	return out, nil
}

func (r *PortfolioRepository) Create(_ context.Context, p domain.Portfolio) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, other := range r.items {
		if other.ID == p.ID || other.Slug == p.Slug {
			return fmt.Errorf("%s: %w", p.Slug, app.ErrDuplicatePortfolio)
		}
		for _, h := range p.Hostnames {
			if other.ServesHost(h) {
				return fmt.Errorf("%s: %w", h, app.ErrDuplicatePortfolio)
			}
		}
	}
	r.items = append(r.items, p)
	return nil
}

func (r *PortfolioRepository) SaveSettings(_ context.Context, id domain.PortfolioID, settings domain.PortfolioSettings) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	for i := range r.items {
		if r.items[i].ID == id {
			settings.Tokens = maps.Clone(settings.Tokens)
			r.items[i].Settings = settings
			return nil
		}
	}
	return app.ErrPortfolioNotFound
}

func (r *PortfolioRepository) SaveIdentity(_ context.Context, id domain.PortfolioID, name string, hostnames []string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	idx := -1
	for i, other := range r.items {
		if other.ID == id {
			idx = i
			continue
		}
		for _, h := range hostnames {
			if other.ServesHost(h) {
				return fmt.Errorf("%s: %w", h, app.ErrDuplicatePortfolio)
			}
		}
	}
	if idx < 0 {
		return app.ErrPortfolioNotFound
	}
	r.items[idx].Name = name
	r.items[idx].Hostnames = slices.Clone(hostnames)
	return nil
}

func (r *PortfolioRepository) Delete(_ context.Context, id domain.PortfolioID) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	n := len(r.items)
	r.items = slices.DeleteFunc(r.items, func(p domain.Portfolio) bool { return p.ID == id })
	if len(r.items) == n {
		return app.ErrPortfolioNotFound
	}
	return nil
}

// saveName only changes the name: the publication of an appearance leaves the hostnames alone.
func (r *PortfolioRepository) saveName(id domain.PortfolioID, name string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	for i := range r.items {
		if r.items[i].ID == id {
			r.items[i].Name = name
			return nil
		}
	}
	return app.ErrPortfolioNotFound
}

// ---- Files ----

type fileStore struct {
	mu    sync.Mutex
	files map[string][]byte
}

func (s *fileStore) Put(_ context.Context, key string, body []byte, _ app.PutOptions) error {
	if err := app.CheckFileKey(key); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.files == nil {
		s.files = map[string][]byte{}
	}
	s.files[key] = slices.Clone(body)
	return nil
}

func (s *fileStore) Get(_ context.Context, key string) ([]byte, error) {
	if err := app.CheckFileKey(key); err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	body, ok := s.files[key]
	if !ok {
		return nil, app.ErrFileNotFound
	}
	return slices.Clone(body), nil
}

func (s *fileStore) GetFirstBytes(ctx context.Context, key string, n int) ([]byte, error) {
	body, err := s.Get(ctx, key)
	if err != nil {
		return nil, err
	}
	return body[:min(len(body), max(n, 0))], nil
}

func (s *fileStore) Size(ctx context.Context, key string) (int64, error) {
	body, err := s.Get(ctx, key)
	return int64(len(body)), err
}

func (s *fileStore) ReadRange(ctx context.Context, key string, offset int64, n int) ([]byte, error) {
	body, err := s.Get(ctx, key)
	if err != nil {
		return nil, err
	}
	from := min(max(offset, 0), int64(len(body)))
	return body[from:min(from+int64(max(n, 0)), int64(len(body)))], nil
}

func (s *fileStore) Copy(_ context.Context, from, to string) error {
	for _, key := range []string{from, to} {
		if err := app.CheckFileKey(key); err != nil {
			return err
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	body, ok := s.files[from]
	if !ok {
		return fmt.Errorf("%s: %w", from, app.ErrFileNotFound)
	}
	s.files[to] = body
	return nil
}

func (s *fileStore) Exists(_ context.Context, key string) (bool, error) {
	if err := app.CheckFileKey(key); err != nil {
		return false, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	_, ok := s.files[key]
	return ok, nil
}

func (s *fileStore) Delete(_ context.Context, key string) error {
	if err := app.CheckFileKey(key); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.files, key)
	return nil
}

// SignedPutURL returns a dummy “memory://” URL: tests then write the file with Put, as the client
// would.
func (s *fileStore) signedPut(area, key string, opts app.PutOptions, ttl time.Duration) (app.SignedUpload, error) {
	if err := app.CheckFileKey(key); err != nil {
		return app.SignedUpload{}, err
	}
	if err := app.CheckSignedURLTTL(ttl); err != nil {
		return app.SignedUpload{}, err
	}
	h := map[string]string{"Content-Type": opts.ContentType}
	if opts.CacheControl != "" {
		h["Cache-Control"] = opts.CacheControl
	}
	return app.SignedUpload{URL: fmt.Sprintf("memory://%s/%s?upload", area, key), Method: "PUT", Headers: h}, nil
}

type PublicFileStore struct{ fileStore }

var _ app.UploadSigner = (*PublicFileStore)(nil)

func (s *PublicFileStore) SignedPutURL(_ context.Context, key string, opts app.PutOptions, ttl time.Duration) (app.SignedUpload, error) {
	return s.signedPut("web", key, opts, ttl)
}

var _ app.PublicFileStore = (*PublicFileStore)(nil)

func (s *PublicFileStore) PublicURL(key string) (string, error) {
	if err := app.CheckFileKey(key); err != nil {
		return "", err
	}
	return "memory://web/" + key, nil
}

type PrivateFileStore struct{ fileStore }

var _ app.UploadSigner = (*PrivateFileStore)(nil)

func (s *PrivateFileStore) SignedPutURL(_ context.Context, key string, opts app.PutOptions, ttl time.Duration) (app.SignedUpload, error) {
	return s.signedPut("print", key, opts, ttl)
}

var _ app.PrivateFileStore = (*PrivateFileStore)(nil)

func (s *PrivateFileStore) SignedGetURL(_ context.Context, key string, ttl time.Duration) (string, error) {
	if err := app.CheckFileKey(key); err != nil {
		return "", err
	}
	if err := app.CheckSignedURLTTL(ttl); err != nil {
		return "", err
	}
	return fmt.Sprintf("memory://print/%s?expires-in=%d", key, int(ttl.Seconds())), nil
}

// ---- System ----

// Clock is a fixed clock that tests move forward.
type Clock struct {
	mu  sync.Mutex
	now time.Time
}

func NewClock(t time.Time) *Clock { return &Clock{now: t} }

func (c *Clock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *Clock) Advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(d)
}

// IDGenerator produces predictable UUIDs: 00000000-0000-4000-8000-000000000001, …
type IDGenerator struct {
	mu sync.Mutex
	n  int
}

func (g *IDGenerator) NewID() string {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.n++
	return fmt.Sprintf("00000000-0000-4000-8000-%012x", g.n)
}

// HealthProbe always replies the same thing.
type HealthProbe struct {
	ProbeName string
	Healthy   bool
}

func (p HealthProbe) Name() string { return p.ProbeName }

func (p HealthProbe) Check(context.Context) error {
	if !p.Healthy {
		return fmt.Errorf("%s unavailable", p.ProbeName)
	}
	return nil
}
