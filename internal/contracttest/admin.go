package contracttest

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/almageste/graphorama/internal/app"
	"github.com/almageste/graphorama/internal/domain"
)

// APITokens checks the contract of app.APITokenRepository (S-04). portfolios must contain
// portfolios a and b (required by the database foreign keys).
func APITokens(t *testing.T, newRepo func(t *testing.T) (app.APITokenRepository, domain.PortfolioID, domain.PortfolioID)) {
	ctx := context.Background()
	at := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	token := func(id string, pid domain.PortfolioID, hash string, created time.Time) domain.APIToken {
		return domain.APIToken{ID: domain.APITokenID("30000000-0000-4000-8000-00000000000" + id), PortfolioID: pid, Hash: hash, Label: "CLI " + id, CreatedAt: created}
	}

	t.Run("creates, finds by hash, lists and revokes", func(t *testing.T) {
		repo, a, b := newRepo(t)
		t1, t2, t3 := token("1", a, "h1", at), token("2", a, "h2", at.Add(time.Hour)), token("3", b, "h3", at)
		for _, tk := range []domain.APIToken{t1, t2, t3} {
			if err := repo.Create(ctx, tk); err != nil {
				t.Fatal(err)
			}
		}
		got, err := repo.FindByHash(ctx, "h3")
		if err != nil || got.ID != t3.ID || got.PortfolioID != b || !got.IsActive() || !got.CreatedAt.Equal(at) {
			t.Errorf("FindByHash: %+v, %v", got, err)
		}
		if _, err := repo.FindByHash(ctx, "unknown"); !errors.Is(err, app.ErrAPITokenNotFound) {
			t.Errorf("unknown hash: %v", err)
		}
		list, err := repo.List(ctx, a)
		if err != nil || len(list) != 2 || list[0].ID != t2.ID {
			t.Errorf("List: %+v, %v", list, err)
		}
		if err := repo.Revoke(ctx, b, t1.ID, at); !errors.Is(err, app.ErrAPITokenNotFound) {
			t.Errorf("revocation from another portfolio: %v", err)
		}
		if err := repo.Revoke(ctx, a, t1.ID, at.Add(2*time.Hour)); err != nil {
			t.Fatal(err)
		}
		// A second revocation keeps the first date.
		_ = repo.Revoke(ctx, a, t1.ID, at.Add(5*time.Hour))
		got, _ = repo.FindByHash(ctx, "h1")
		if got.IsActive() || !got.RevokedAt.Equal(at.Add(2*time.Hour)) {
			t.Errorf("revoked token: %+v", got)
		}
		if err := repo.Revoke(ctx, a, "not-a-uuid", at); !errors.Is(err, app.ErrAPITokenNotFound) {
			t.Errorf("malformed identifier: %v", err)
		}
	})

	t.Run("keeps the expiry and the last use", func(t *testing.T) {
		repo, a, _ := newRepo(t)
		exp := at.Add(90 * 24 * time.Hour)
		tk := token("4", a, "h4", at)
		tk.ExpiresAt = &exp
		if err := repo.Create(ctx, tk); err != nil {
			t.Fatal(err)
		}
		got, _ := repo.FindByHash(ctx, "h4")
		if got.ExpiresAt == nil || !got.ExpiresAt.Equal(exp) || got.LastUsedAt != nil {
			t.Fatalf("token created: %+v", got)
		}
		if err := repo.Touch(ctx, tk.ID, at.Add(time.Minute)); err != nil {
			t.Fatal(err)
		}
		if err := repo.Touch(ctx, "30000000-0000-4000-8000-0000000000ff", at); err != nil {
			t.Errorf("unknown token: %v", err)
		}
		got, _ = repo.FindByHash(ctx, "h4")
		if got.LastUsedAt == nil || !got.LastUsedAt.Equal(at.Add(time.Minute)) || got.IsExpiredAt(exp.Add(-time.Second)) || !got.IsExpiredAt(exp) {
			t.Errorf("after use: %+v", got)
		}
	})

	t.Run("refuses a duplicate hash", func(t *testing.T) {
		repo, a, _ := newRepo(t)
		_ = repo.Create(ctx, token("1", a, "same", at))
		if err := repo.Create(ctx, token("2", a, "same", at)); err == nil {
			t.Error("duplicate hash accepted")
		}
	})
}

// UploadSigner checks the contract of app.UploadSigner: keys and durations validated, URL and
// headers to send back as they are.
func UploadSigner(t *testing.T, newSigner func(t *testing.T) app.UploadSigner) {
	ctx := context.Background()
	opts := app.PutOptions{ContentType: "image/jpeg"}

	t.Run("signs a PUT with the content type", func(t *testing.T) {
		u, err := newSigner(t).SignedPutURL(ctx, "p1/abc/480.jpg", opts, 10*time.Minute)
		if err != nil {
			t.Fatal(err)
		}
		if u.Method != "PUT" || u.URL == "" || !strings.Contains(u.URL, "p1/abc/480.jpg") || u.Headers["Content-Type"] != "image/jpeg" {
			t.Errorf("signed upload: %+v", u)
		}
	})

	t.Run("refuses an invalid key or too long a duration (S-01)", func(t *testing.T) {
		s := newSigner(t)
		if _, err := s.SignedPutURL(ctx, "../evasion.jpg", opts, time.Minute); !errors.Is(err, app.ErrInvalidFileKey) {
			t.Errorf("invalid key: %v", err)
		}
		if _, err := s.SignedPutURL(ctx, "p1/a.jpg", opts, 16*time.Minute); !errors.Is(err, app.ErrSignedURLTTL) {
			t.Errorf("duration too long: %v", err)
		}
	})
}
