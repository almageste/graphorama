// Package contracttest contains one test suite per port. Every adapter, including the in-memory
// one, must pass it: this is what makes adapters interchangeable.
package contracttest

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/almageste/graphorama/internal/app"
	"github.com/almageste/graphorama/internal/domain"
)

func uniqueKey(prefix, ext string) string {
	return fmt.Sprintf("%s/%s%s", prefix, rand.Text(), ext)
}

// PortfolioRepository checks the contract of app.PortfolioRepository. newRepo must return an empty
// repository on each call.
func PortfolioRepository(t *testing.T, newRepo func(t *testing.T) app.PortfolioRepository) {
	ctx := context.Background()
	seq := 0
	newPortfolio := func(t *testing.T, slug string, createdAt time.Time, hosts ...string) domain.Portfolio {
		t.Helper()
		seq++
		id := domain.PortfolioID(fmt.Sprintf("00000000-0000-4000-8000-%012x", seq))
		p, err := domain.NewPortfolio(id, slug, "Portfolio "+slug, hosts, createdAt)
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	jan := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)

	t.Run("is empty at first", func(t *testing.T) {
		repo := newRepo(t)
		if n, err := repo.Count(ctx); err != nil || n != 0 {
			t.Fatalf("Count = %d, %v", n, err)
		}
		if _, err := repo.First(ctx); !errors.Is(err, app.ErrPortfolioNotFound) {
			t.Fatalf("First on an empty repository: %v", err)
		}
	})

	t.Run("reads a portfolio by id, slug and host name", func(t *testing.T) {
		repo := newRepo(t)
		p := newPortfolio(t, "alex", jan, "photos.alex.example", "www.alex.example")
		if err := repo.Create(ctx, p); err != nil {
			t.Fatal(err)
		}
		for name, find := range map[string]func() (domain.Portfolio, error){
			"FindByID":       func() (domain.Portfolio, error) { return repo.FindByID(ctx, p.ID) },
			"FindBySlug":     func() (domain.Portfolio, error) { return repo.FindBySlug(ctx, "alex") },
			"FindByHostname": func() (domain.Portfolio, error) { return repo.FindByHostname(ctx, "www.alex.example") },
		} {
			got, err := find()
			if err != nil || got.ID != p.ID || got.Name != p.Name || len(got.Hostnames) != 2 || !got.CreatedAt.Equal(p.CreatedAt) {
				t.Errorf("%s: %+v, %v", name, got, err)
			}
		}
		if _, err := repo.FindByHostname(ctx, "inconnu.fr"); !errors.Is(err, app.ErrPortfolioNotFound) {
			t.Errorf("unknown host: %v", err)
		}
	})

	t.Run("First returns the oldest one", func(t *testing.T) {
		repo := newRepo(t)
		_ = repo.Create(ctx, newPortfolio(t, "recent", jan.AddDate(0, 5, 0)))
		_ = repo.Create(ctx, newPortfolio(t, "old", jan))
		if p, err := repo.First(ctx); err != nil || p.Slug != "old" {
			t.Errorf("First = %q, %v", p.Slug, err)
		}
	})

	t.Run("lists the portfolios, the oldest first", func(t *testing.T) {
		repo := newRepo(t)
		if list, err := repo.List(ctx); err != nil || len(list) != 0 {
			t.Fatalf("empty instance: %+v, %v", list, err)
		}
		_ = repo.Create(ctx, newPortfolio(t, "recent", jan.AddDate(0, 5, 0), "recent.test"))
		_ = repo.Create(ctx, newPortfolio(t, "old", jan))
		list, err := repo.List(ctx)
		if err != nil || len(list) != 2 || list[0].Slug != "old" || list[1].Slug != "recent" || !list[1].ServesHost("recent.test") {
			t.Errorf("List = %+v, %v", list, err)
		}
	})

	t.Run("deletes a portfolio", func(t *testing.T) {
		repo := newRepo(t)
		kept, deleted := newPortfolio(t, "kept", jan, "kept.test"), newPortfolio(t, "deleted", jan, "deleted.test")
		for _, p := range []domain.Portfolio{kept, deleted} {
			if err := repo.Create(ctx, p); err != nil {
				t.Fatal(err)
			}
		}
		if err := repo.Delete(ctx, deleted.ID); err != nil {
			t.Fatal(err)
		}
		if list, _ := repo.List(ctx); len(list) != 1 || list[0].ID != kept.ID {
			t.Errorf("after the deletion: %+v", list)
		}
		if err := repo.Delete(ctx, deleted.ID); !errors.Is(err, app.ErrPortfolioNotFound) {
			t.Errorf("deleted twice: %v", err)
		}
	})

	t.Run("saves the settings", func(t *testing.T) {
		repo := newRepo(t)
		p := newPortfolio(t, "settings", jan)
		if err := repo.Create(ctx, p); err != nil {
			t.Fatal(err)
		}
		if got, _ := repo.FindByID(ctx, p.ID); got.Settings.GalleryLayout != domain.LayoutGrid {
			t.Errorf("default settings: %+v", got.Settings)
		}
		want := domain.PortfolioSettings{Locale: domain.LocaleEnglish, Tagline: "Photos", AboutMD: "# Moi", ContactMD: "Écrivez-moi", GalleryLayout: domain.LayoutMasonry, PhotoLayout: domain.PhotoFullscreen,
			Friends:     []domain.Friend{{ID: "f1", Name: "Lou", URL: "https://lou.example", Note: "Sea"}, {ID: "f2", Name: "Zoe", URL: "https://zoe.example"}},
			NotifyEmail: "alex@example.com", Watermark: domain.Watermark{Text: "© Alex", Position: domain.WatermarkCenter, Opacity: 0.3},
			Theme: "sepia", Tokens: map[string]string{"--color-accent": "#1f5f8b", "--font-headings": "georgia"}, CustomCSS: ".a {\n  color: red;\n}"}
		if err := repo.SaveSettings(ctx, p.ID, want); err != nil {
			t.Fatal(err)
		}
		if got, _ := repo.FindBySlug(ctx, "settings"); !reflect.DeepEqual(got.Settings, want) {
			t.Errorf("settings read back: %+v", got.Settings)
		}
		if err := repo.SaveSettings(ctx, "00000000-0000-4000-8000-ffffffffffff", want); !errors.Is(err, app.ErrPortfolioNotFound) {
			t.Errorf("unknown portfolio: %v", err)
		}
	})

	t.Run("renames and changes the host names (F-34)", func(t *testing.T) {
		repo := newRepo(t)
		p := newPortfolio(t, "alex", jan, "photos.alex.example")
		other := newPortfolio(t, "asso", jan, "asso.example")
		_ = repo.Create(ctx, p)
		_ = repo.Create(ctx, other)
		if err := repo.SaveIdentity(ctx, p.ID, "Alex · Photographies", []string{"alex.example", "www.alex.example"}); err != nil {
			t.Fatal(err)
		}
		got, err := repo.FindByHostname(ctx, "www.alex.example")
		if err != nil || got.ID != p.ID || got.Name != "Alex · Photographies" || len(got.Hostnames) != 2 {
			t.Errorf("after change: %+v, %v", got, err)
		}
		if _, err := repo.FindByHostname(ctx, "photos.alex.example"); !errors.Is(err, app.ErrPortfolioNotFound) {
			t.Errorf("old host name still served: %v", err)
		}
		if err := repo.SaveIdentity(ctx, p.ID, "Alex", []string{"alex.example", "asso.example"}); !errors.Is(err, app.ErrDuplicatePortfolio) {
			t.Errorf("host name of another portfolio accepted: %v", err)
		}
		if got, _ := repo.FindByID(ctx, p.ID); got.Name != "Alex · Photographies" {
			t.Errorf("refusal partly applied: %+v", got)
		}
		if err := repo.SaveIdentity(ctx, p.ID, "Alex", nil); err != nil {
			t.Fatalf("without host name: %v", err)
		}
		if got, _ := repo.FindByID(ctx, p.ID); len(got.Hostnames) != 0 {
			t.Errorf("host names: %v", got.Hostnames)
		}
		if err := repo.SaveIdentity(ctx, "00000000-0000-4000-8000-ffffffffffff", "x", nil); !errors.Is(err, app.ErrPortfolioNotFound) {
			t.Errorf("unknown portfolio: %v", err)
		}
	})

	t.Run("refuses a slug already taken", func(t *testing.T) {
		repo := newRepo(t)
		_ = repo.Create(ctx, newPortfolio(t, "alex", jan))
		if err := repo.Create(ctx, newPortfolio(t, "alex", jan)); !errors.Is(err, app.ErrDuplicatePortfolio) {
			t.Errorf("duplicate accepted: %v", err)
		}
	})

	t.Run("refuses a host name already taken", func(t *testing.T) {
		repo := newRepo(t)
		_ = repo.Create(ctx, newPortfolio(t, "alex", jan, "photos.alex.example"))
		if err := repo.Create(ctx, newPortfolio(t, "asso", jan, "photos.alex.example")); !errors.Is(err, app.ErrDuplicatePortfolio) {
			t.Errorf("duplicate host name accepted: %v", err)
		}
	})
}

func fileStoreCommon(t *testing.T, newStore func(t *testing.T) app.FileStore) {
	ctx := context.Background()

	t.Run("writes, reads back, tests and deletes", func(t *testing.T) {
		s := newStore(t)
		key := uniqueKey("tests", "/photo-1200.jpg")
		if ok, err := s.Exists(ctx, key); err != nil || ok {
			t.Fatalf("Exists before writing: %v, %v", ok, err)
		}
		if _, err := s.Get(ctx, key); !errors.Is(err, app.ErrFileNotFound) {
			t.Fatalf("Get before writing: %v", err)
		}
		if err := s.Put(ctx, key, []byte("content"), app.PutOptions{ContentType: "image/jpeg"}); err != nil {
			t.Fatal(err)
		}
		if ok, _ := s.Exists(ctx, key); !ok {
			t.Error("the written file does not exist")
		}
		if body, err := s.Get(ctx, key); err != nil || string(body) != "content" {
			t.Errorf("Get = %q, %v", body, err)
		}
		if err := s.Delete(ctx, key); err != nil {
			t.Fatal(err)
		}
		if ok, _ := s.Exists(ctx, key); ok {
			t.Error("the deleted file still exists")
		}
	})

	t.Run("reads the start of a file", func(t *testing.T) {
		s := newStore(t)
		key := uniqueKey("tests", ".jpg")
		if _, err := s.GetFirstBytes(ctx, key, 4); !errors.Is(err, app.ErrFileNotFound) {
			t.Errorf("missing file: %v, want ErrFileNotFound", err)
		}
		if err := s.Put(ctx, key, []byte("content"), app.PutOptions{ContentType: "image/jpeg"}); err != nil {
			t.Fatal(err)
		}
		for _, c := range []struct {
			n    int
			want string
		}{{3, "con"}, {7, "content"}, {100, "content"}} {
			if got, err := s.GetFirstBytes(ctx, key, c.n); err != nil || string(got) != c.want {
				t.Errorf("GetFirstBytes(%d) = %q, %v; want %q", c.n, got, err, c.want)
			}
		}
		empty := uniqueKey("tests", ".jpg")
		if err := s.Put(ctx, empty, nil, app.PutOptions{ContentType: "image/jpeg"}); err != nil {
			t.Fatal(err)
		}
		if got, err := s.GetFirstBytes(ctx, empty, 4); err != nil || len(got) != 0 {
			t.Errorf("empty file: %q, %v", got, err)
		}
		if _, err := s.GetFirstBytes(ctx, "../secret", 4); !errors.Is(err, app.ErrInvalidFileKey) {
			t.Errorf("dangerous key accepted: %v", err)
		}
	})

	t.Run("copies a file under another key", func(t *testing.T) {
		s := newStore(t)
		from, to := uniqueKey("uploads", ".jpg"), uniqueKey("tests", ".jpg")
		if err := s.Copy(ctx, from, to); !errors.Is(err, app.ErrFileNotFound) {
			t.Errorf("missing source: %v, want ErrFileNotFound", err)
		}
		_ = s.Put(ctx, from, []byte("first"), app.PutOptions{ContentType: "image/jpeg"})
		if err := s.Copy(ctx, from, to); err != nil {
			t.Fatal(err)
		}
		// Two independent files from then on.
		_ = s.Put(ctx, from, []byte("second"), app.PutOptions{ContentType: "image/jpeg"})
		if body, err := s.Get(ctx, to); err != nil || string(body) != "first" {
			t.Errorf("copy = %q, %v", body, err)
		}
		for _, keys := range [][2]string{{"../secret", to}, {from, "../secret"}} {
			if err := s.Copy(ctx, keys[0], keys[1]); !errors.Is(err, app.ErrInvalidFileKey) {
				t.Errorf("Copy(%q, %q): %v", keys[0], keys[1], err)
			}
		}
	})

	t.Run("overwrites an existing file", func(t *testing.T) {
		s := newStore(t)
		key := uniqueKey("tests", ".txt")
		_ = s.Put(ctx, key, []byte("v1"), app.PutOptions{ContentType: "text/plain"})
		_ = s.Put(ctx, key, []byte("v2"), app.PutOptions{ContentType: "text/plain"})
		if body, _ := s.Get(ctx, key); string(body) != "v2" {
			t.Errorf("Get = %q", body)
		}
	})

	t.Run("ignores the deletion of a missing file", func(t *testing.T) {
		if err := newStore(t).Delete(ctx, uniqueKey("tests", "")); err != nil {
			t.Error(err)
		}
	})

	t.Run("refuses dangerous keys", func(t *testing.T) {
		s := newStore(t)
		for _, key := range []string{"../secret", "/absolute", "a//b", "a/./b", ""} {
			if err := s.Put(ctx, key, []byte("x"), app.PutOptions{ContentType: "text/plain"}); !errors.Is(err, app.ErrInvalidFileKey) {
				t.Errorf("key %q accepted: %v", key, err)
			}
		}
	})
}

// PublicFileStore checks the contract of app.PublicFileStore.
func PublicFileStore(t *testing.T, newStore func(t *testing.T) app.PublicFileStore) {
	fileStoreCommon(t, func(t *testing.T) app.FileStore { return newStore(t) })

	t.Run("gives a public URL that ends with the key", func(t *testing.T) {
		url, err := newStore(t).PublicURL("web/abc/1200.jpg")
		if err != nil || !strings.HasSuffix(url, "/web/abc/1200.jpg") {
			t.Errorf("PublicURL = %q, %v", url, err)
		}
	})

	// A public store that also signed reads could be mistaken for the private store: the wiring
	// could swap them without a compile error (S-01).
	t.Run("signs no read URL", func(t *testing.T) {
		if _, ok := any(newStore(t)).(interface {
			SignedGetURL(context.Context, string, time.Duration) (string, error)
		}); ok {
			t.Error("a public store must not offer SignedGetURL")
		}
	})
}

// PrivateFileStore checks the contract of app.PrivateFileStore.
func PrivateFileStore(t *testing.T, newStore func(t *testing.T) app.PrivateFileStore) {
	fileStoreCommon(t, func(t *testing.T) app.FileStore { return newStore(t) })
	ctx := context.Background()

	t.Run("signs a URL within the 15-minute limit (S-01)", func(t *testing.T) {
		url, err := newStore(t).SignedGetURL(ctx, "print/abc.jpg", app.MaxSignedURLTTL)
		if err != nil || !strings.Contains(url, "abc.jpg") {
			t.Errorf("SignedGetURL = %q, %v", url, err)
		}
	})

	t.Run("refuses a duration out of bounds", func(t *testing.T) {
		s := newStore(t)
		for _, ttl := range []time.Duration{0, -time.Second, app.MaxSignedURLTTL + time.Second, 24 * time.Hour} {
			if _, err := s.SignedGetURL(ctx, "print/abc.jpg", ttl); !errors.Is(err, app.ErrSignedURLTTL) {
				t.Errorf("duration %s accepted: %v", ttl, err)
			}
		}
	})

	t.Run("gives the size of a file and reads it by pieces (F-44)", func(t *testing.T) {
		s := newStore(t)
		key := uniqueKey("tests", "/book.pdf")
		if _, err := s.Size(ctx, key); !errors.Is(err, app.ErrFileNotFound) {
			t.Errorf("size of a missing file: %v, want ErrFileNotFound", err)
		}
		if _, err := s.ReadRange(ctx, key, 0, 4); !errors.Is(err, app.ErrFileNotFound) {
			t.Errorf("piece of a missing file: %v, want ErrFileNotFound", err)
		}
		if err := s.Put(ctx, key, []byte("content"), app.PutOptions{ContentType: "application/pdf"}); err != nil {
			t.Fatal(err)
		}
		if n, err := s.Size(ctx, key); err != nil || n != 7 {
			t.Errorf("Size = %d, %v", n, err)
		}
		for _, c := range []struct {
			offset int64
			n      int
			want   string
		}{{0, 3, "con"}, {3, 2, "te"}, {5, 100, "nt"}, {7, 4, ""}, {50, 4, ""}, {2, 0, ""}} {
			if got, err := s.ReadRange(ctx, key, c.offset, c.n); err != nil || string(got) != c.want {
				t.Errorf("ReadRange(%d, %d) = %q, %v; want %q", c.offset, c.n, got, err, c.want)
			}
		}
		if _, err := s.Size(ctx, "../secret"); !errors.Is(err, app.ErrInvalidFileKey) {
			t.Errorf("size of a dangerous key: %v", err)
		}
		if _, err := s.ReadRange(ctx, "../secret", 0, 4); !errors.Is(err, app.ErrInvalidFileKey) {
			t.Errorf("piece of a dangerous key: %v", err)
		}
	})

	t.Run("exposes no public URL", func(t *testing.T) {
		if _, ok := any(newStore(t)).(interface{ PublicURL(string) (string, error) }); ok {
			t.Error("a private store must not offer PublicURL")
		}
	})
}
