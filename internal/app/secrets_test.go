package app_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/almageste/graphorama/internal/app"
	"github.com/almageste/graphorama/internal/app/memory"
)

// An account created before SECRETS_KEY is encrypted at the next start, and signs in as before.
func TestSealTOTPSecrets(t *testing.T) {
	ctx := context.Background()
	f := newAuthFixture(t) // clear secret
	stored := func() string {
		u, _ := f.users.FindByID(ctx, f.admin.User.ID)
		return u.TOTPSecret
	}

	off := app.SealedUsers{UserRepository: f.users, Box: &memory.SecretBox{Off: true}}
	if n, bad, err := (app.SealTOTPSecrets{Users: off}).Execute(ctx); n != 0 || len(bad) != 0 || err != nil {
		t.Errorf("without a key: %d, %v, %v", n, bad, err)
	}
	if u, err := off.FindByEmail(ctx, "alex@example.com"); err != nil || u.TOTPSecret != f.admin.TOTPSecret {
		t.Errorf("without a key, the clear secret must be read: %+v, %v", u, err)
	}

	users := app.SealedUsers{UserRepository: f.users, Box: &memory.SecretBox{}}
	seal := app.SealTOTPSecrets{Users: users}
	if n, bad, err := seal.Execute(ctx); n != 1 || len(bad) != 0 || err != nil {
		t.Fatalf("first start with a key: %d, %v, %v", n, bad, err)
	}
	if n, _, _ := seal.Execute(ctx); n != 0 {
		t.Errorf("second start: %d encrypted again", n)
	}
	if !app.IsSealed(stored()) || strings.Contains(stored(), f.admin.TOTPSecret) {
		t.Errorf("stored in clear: %q", stored())
	}
	f.login.Users, f.auth.Users = users, users
	f.signIn(t)

	// New secrets are encrypted from the start.
	na, err := app.ResetAdmin{Users: users, Sessions: f.sessions, Tokens: memory.NewAPITokenRepository(), Hasher: memory.PasswordHasher{}, Clock: f.clock}.
		Execute(ctx, "alex@example.com")
	if err != nil || !app.IsSealed(stored()) {
		t.Errorf("reset: %q, %v", stored(), err)
	}
	if u, _ := users.FindByID(ctx, f.admin.User.ID); u.TOTPSecret != na.TOTPSecret {
		t.Errorf("read back: %+v", u)
	}

	// Lost key: reported at the start, sign-in refused, and a reset repairs the account.
	lost := app.SealedUsers{UserRepository: f.users, Box: &memory.SecretBox{}}
	if _, bad, err := (app.SealTOTPSecrets{Users: lost}).Execute(ctx); err != nil || len(bad) != 1 {
		t.Errorf("lost key: %v, %v", bad, err)
	}
	f.login.Users = lost
	if _, _, err := f.login.Password(ctx, pidA, "alex@example.com", na.Password, ""); !errors.Is(err, app.ErrTOTPNotEnrolled) {
		t.Errorf("sign-in with a lost key: %v", err)
	}
	if _, err := (app.ResetAdmin{Users: lost, Sessions: f.sessions, Tokens: memory.NewAPITokenRepository(), Hasher: memory.PasswordHasher{}, Clock: f.clock}).
		Execute(ctx, "alex@example.com"); err != nil {
		t.Errorf("reset with a lost key: %v", err)
	}
}
