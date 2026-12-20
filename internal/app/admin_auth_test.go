package app_test

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/almageste/graphorama/internal/app"
	"github.com/almageste/graphorama/internal/app/memory"
	"github.com/almageste/graphorama/internal/domain"
)

type authFixture struct {
	clock    *memory.Clock
	users    *memory.UserRepository
	sessions *memory.AdminSessionRepository
	throttle *memory.LoginThrottle
	login    app.Login
	auth     app.AuthenticateAdmin
	admin    app.NewAdmin
}

const (
	pidA = domain.PortfolioID("a")
	pidB = domain.PortfolioID("b")
)

func newAuthFixture(t *testing.T) *authFixture {
	t.Helper()
	f := &authFixture{
		clock:    memory.NewClock(time.Date(2026, 12, 19, 18, 0, 5, 0, time.UTC)),
		users:    memory.NewUserRepository(),
		sessions: memory.NewAdminSessionRepository(),
		throttle: memory.NewLoginThrottle(),
	}
	f.users.Sessions = f.sessions
	f.login = app.Login{Users: f.users, Sessions: f.sessions, Throttle: f.throttle, Hasher: memory.PasswordHasher{}, Clock: f.clock}
	f.auth = app.AuthenticateAdmin{Users: f.users, Sessions: f.sessions, Clock: f.clock}
	var err error
	f.admin, _, err = app.CreateAdmin{Users: f.users, Hasher: memory.PasswordHasher{}, IDs: &memory.IDGenerator{}, Clock: f.clock}.
		Execute(context.Background(), pidA, "Alex@Example.com", "", domain.RoleInstanceAdmin)
	if err != nil {
		t.Fatal(err)
	}
	return f
}

func (f *authFixture) code(t *testing.T, offset int64) string {
	t.Helper()
	c, err := domain.TOTPCode(f.admin.TOTPSecret, domain.TOTPStep(f.clock.Now())+offset)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// signIn runs both steps and returns the identifier of the active session.
func (f *authFixture) signIn(t *testing.T) string {
	t.Helper()
	ctx := context.Background()
	pending, _, err := f.login.Password(ctx, pidA, "alex@example.com", f.admin.Password, "192.0.2.1")
	if err != nil {
		t.Fatal(err)
	}
	secret, _, err := f.login.TOTP(ctx, pidA, pending, f.code(t, 0), "192.0.2.1")
	if err != nil {
		t.Fatal(err)
	}
	return secret
}

func TestLogin(t *testing.T) {
	ctx := context.Background()

	t.Run("password then code: active session, new identifier", func(t *testing.T) {
		f := newAuthFixture(t)
		if len(f.admin.Password) != 29 || f.admin.TOTPSecret == "" {
			t.Fatalf("created account: %+v", f.admin)
		}
		pending, s, err := f.login.Password(ctx, pidA, " ALEX@example.com ", f.admin.Password, "192.0.2.1")
		if err != nil || s.State != domain.SessionAwaitingTOTP {
			t.Fatalf("%+v, %v", s, err)
		}
		// The password alone does not open the admin.
		if _, err := f.auth.Execute(ctx, pidA, pending); !errors.Is(err, app.ErrSessionNotFound) {
			t.Fatalf("pending session accepted: %v", err)
		}
		active, s, err := f.login.TOTP(ctx, pidA, pending, f.code(t, 0), "192.0.2.1")
		if err != nil || s.State != domain.SessionActive || active == pending {
			t.Fatalf("%+v, %v", s, err)
		}
		if _, err := f.login.Pending(ctx, pidA, pending); !errors.Is(err, app.ErrSessionNotFound) {
			t.Error("the pending session must disappear")
		}
		who, err := f.auth.Execute(ctx, pidA, active)
		if err != nil || who.User.Email != "alex@example.com" || who.Role != domain.RoleInstanceAdmin || who.Session.CSRFToken == "" {
			t.Fatalf("%+v, %v", who, err)
		}
	})

	t.Run("same message for an unknown address and a wrong password", func(t *testing.T) {
		f := newAuthFixture(t)
		for _, c := range []struct{ email, pw string }{
			{"unknown@example.com", f.admin.Password}, {"alex@example.com", "wrong password"}, {"not an address", "x"},
		} {
			if _, _, err := f.login.Password(ctx, pidA, c.email, c.pw, ""); !errors.Is(err, app.ErrInvalidCredentials) {
				t.Errorf("%s: %v", c.email, err)
			}
		}
	})

	t.Run("an account only enters its own portfolios", func(t *testing.T) {
		f := newAuthFixture(t)
		if _, _, err := f.login.Password(ctx, pidB, "alex@example.com", f.admin.Password, ""); !errors.Is(err, app.ErrInvalidCredentials) {
			t.Errorf("other portfolio: %v", err)
		}
		active := f.signIn(t)
		if _, err := f.auth.Execute(ctx, pidB, active); !errors.Is(err, app.ErrSessionNotFound) {
			t.Errorf("session of a accepted on b: %v", err)
		}
	})

	t.Run("5 failures from a machine block the address on that machine only (M3)", func(t *testing.T) {
		f := newAuthFixture(t)
		for i := range app.MaxPairFailures {
			if _, _, err := f.login.Password(ctx, pidA, "alex@example.com", "wrong", "203.0.113.66"); !errors.Is(err, app.ErrInvalidCredentials) {
				t.Fatalf("failure %d: %v", i, err)
			}
		}
		if _, _, err := f.login.Password(ctx, pidA, "alex@example.com", f.admin.Password, "203.0.113.66"); !errors.Is(err, app.ErrTooManyAttempts) {
			t.Fatalf("6th try from the same machine: %v", err)
		}
		// Alex, on their own machine, is not blocked by the attacker.
		if _, _, err := f.login.Password(ctx, pidA, "alex@example.com", f.admin.Password, "198.51.100.10"); err != nil {
			t.Fatalf("Alex blocked by someone else: %v", err)
		}
		f.clock.Advance(app.ThrottleWindow)
		if _, _, err := f.login.Password(ctx, pidA, "alex@example.com", f.admin.Password, "203.0.113.66"); err != nil {
			t.Fatalf("after 15 min: %v", err)
		}
	})

	t.Run("50 failures for an address, from all machines together, block it", func(t *testing.T) {
		f := newAuthFixture(t)
		for i := range app.MaxEmailFailures {
			_, _, _ = f.login.Password(ctx, pidA, "alex@example.com", "wrong", fmt.Sprintf("203.0.%d.%d", i/200, i%200))
		}
		if _, _, err := f.login.Password(ctx, pidA, "alex@example.com", f.admin.Password, "198.51.100.10"); !errors.Is(err, app.ErrTooManyAttempts) {
			t.Errorf("cap per address: %v", err)
		}
	})

	t.Run("simultaneous tries do not exceed the limit (M1)", func(t *testing.T) {
		f := newAuthFixture(t)
		var wg sync.WaitGroup
		var mu sync.Mutex
		results := map[error]int{}
		for range 50 {
			wg.Add(1)
			go func() {
				defer wg.Done()
				_, _, err := f.login.Password(ctx, pidA, "alex@example.com", "wrong", "203.0.113.7")
				mu.Lock()
				results[err]++
				mu.Unlock()
			}()
		}
		wg.Wait()
		if results[app.ErrInvalidCredentials] > app.MaxPairFailures || results[app.ErrInvalidCredentials]+results[app.ErrTooManyAttempts] != 50 {
			t.Errorf("passwords checked: %d (limit %d), %v", results[app.ErrInvalidCredentials], app.MaxPairFailures, results)
		}
		if _, _, err := f.login.Password(ctx, pidA, "alex@example.com", f.admin.Password, "203.0.113.7"); !errors.Is(err, app.ErrTooManyAttempts) {
			t.Errorf("after the burst: %v", err)
		}
	})

	t.Run("20 failures from a machine block it, whatever the address", func(t *testing.T) {
		f := newAuthFixture(t)
		for i := range app.MaxClientFailures {
			_, _, _ = f.login.Password(ctx, pidA, "try"+string(rune('a'+i))+"@example.com", "x", "203.0.113.7")
		}
		if _, _, err := f.login.Password(ctx, pidA, "alex@example.com", f.admin.Password, "203.0.113.7"); !errors.Is(err, app.ErrTooManyAttempts) {
			t.Errorf("machine not blocked: %v", err)
		}
		if _, _, err := f.login.Password(ctx, pidA, "alex@example.com", f.admin.Password, "192.0.2.1"); err != nil {
			t.Errorf("other machine blocked: %v", err)
		}
	})

	t.Run("a wrong code counts as a failure and ends up closing the pending session", func(t *testing.T) {
		f := newAuthFixture(t)
		pending, _, _ := f.login.Password(ctx, pidA, "alex@example.com", f.admin.Password, "")
		bad := "000000"
		if bad == f.code(t, 0) || bad == f.code(t, -1) || bad == f.code(t, 1) {
			bad = "111111"
		}
		for i := range app.MaxPairFailures {
			if _, _, err := f.login.TOTP(ctx, pidA, pending, bad, ""); !errors.Is(err, app.ErrInvalidCredentials) {
				t.Fatalf("wrong code %d: %v", i, err)
			}
		}
		if _, _, err := f.login.TOTP(ctx, pidA, pending, f.code(t, 0), ""); !errors.Is(err, app.ErrTooManyAttempts) {
			t.Fatalf("after 5 failures: %v", err)
		}
		if _, err := f.login.Pending(ctx, pidA, pending); !errors.Is(err, app.ErrSessionNotFound) {
			t.Error("the pending session must be closed")
		}
	})

	t.Run("a code works only once", func(t *testing.T) {
		f := newAuthFixture(t)
		code := f.code(t, 0)
		p1, _, _ := f.login.Password(ctx, pidA, "alex@example.com", f.admin.Password, "")
		if _, _, err := f.login.TOTP(ctx, pidA, p1, code, ""); err != nil {
			t.Fatal(err)
		}
		p2, _, _ := f.login.Password(ctx, pidA, "alex@example.com", f.admin.Password, "")
		if _, _, err := f.login.TOTP(ctx, pidA, p2, code, ""); !errors.Is(err, app.ErrInvalidCredentials) {
			t.Errorf("replay: %v", err)
		}
	})

	t.Run("the pending session expires after 5 minutes", func(t *testing.T) {
		f := newAuthFixture(t)
		pending, _, _ := f.login.Password(ctx, pidA, "alex@example.com", f.admin.Password, "")
		f.clock.Advance(domain.SessionTOTPLifetime)
		if _, _, err := f.login.TOTP(ctx, pidA, pending, f.code(t, 0), ""); !errors.Is(err, app.ErrSessionNotFound) {
			t.Errorf("%v", err)
		}
	})

	t.Run("the session expires after 2 h of inactivity, not before", func(t *testing.T) {
		f := newAuthFixture(t)
		active := f.signIn(t)
		for range 5 {
			f.clock.Advance(time.Hour + 50*time.Minute)
			if _, err := f.auth.Execute(ctx, pidA, active); err != nil {
				t.Fatalf("active session refused: %v", err)
			}
		}
		f.clock.Advance(domain.SessionIdleTimeout)
		if _, err := f.auth.Execute(ctx, pidA, active); !errors.Is(err, app.ErrSessionNotFound) {
			t.Errorf("idle session accepted: %v", err)
		}
	})

	t.Run("sign-out and account removed from the portfolio", func(t *testing.T) {
		f := newAuthFixture(t)
		s1, s2 := f.signIn(t), ""
		f.clock.Advance(time.Minute)
		s2 = f.signIn(t)
		if err := (app.Logout{Sessions: f.sessions}).Execute(ctx, s1); err != nil {
			t.Fatal(err)
		}
		if _, err := f.auth.Execute(ctx, pidA, s1); !errors.Is(err, app.ErrSessionNotFound) {
			t.Errorf("closed session accepted: %v", err)
		}
		if err := f.users.Delete(ctx, f.admin.User.ID); err != nil {
			t.Fatal(err)
		}
		if _, err := f.auth.Execute(ctx, pidA, s2); !errors.Is(err, app.ErrSessionNotFound) {
			t.Errorf("session of a deleted account accepted: %v", err)
		}
	})

	t.Run("account without a code: explicit refusal", func(t *testing.T) {
		f := newAuthFixture(t)
		_ = f.users.SetTOTPSecret(ctx, f.admin.User.ID, "")
		if _, _, err := f.login.Password(ctx, pidA, "alex@example.com", f.admin.Password, ""); !errors.Is(err, app.ErrTOTPNotEnrolled) {
			t.Errorf("%v", err)
		}
	})
}

func TestChangePasswordAndReset(t *testing.T) {
	ctx := context.Background()
	f := newAuthFixture(t)
	keep := f.signIn(t)
	f.clock.Advance(time.Minute)
	other := f.signIn(t)
	who, _ := f.auth.Execute(ctx, pidA, keep)
	uc := app.ChangePassword{Users: f.users, Sessions: f.sessions, Hasher: memory.PasswordHasher{}, Throttle: f.throttle, Clock: f.clock}
	if err := uc.Execute(ctx, who, "fake", "new passphrase"); !errors.Is(err, app.ErrInvalidCredentials) {
		t.Errorf("wrong current password: %v", err)
	}
	if err := uc.Execute(ctx, who, f.admin.Password, "court"); !errors.Is(err, domain.ErrWeakPassword) {
		t.Errorf("too short: %v", err)
	}
	if err := uc.Execute(ctx, who, f.admin.Password, "new passphrase"); err != nil {
		t.Fatal(err)
	}
	if _, err := f.auth.Execute(ctx, pidA, keep); err != nil {
		t.Errorf("the current session must stay open: %v", err)
	}
	if _, err := f.auth.Execute(ctx, pidA, other); !errors.Is(err, app.ErrSessionNotFound) {
		t.Errorf("the other sessions must be closed: %v", err)
	}
	if _, _, err := f.login.Password(ctx, pidA, "alex@example.com", "new passphrase", ""); err != nil {
		t.Errorf("new password refused: %v", err)
	}

	reset, err := app.ResetAdmin{Users: f.users, Sessions: f.sessions, Hasher: memory.PasswordHasher{}}.Execute(ctx, "alex@example.com")
	if err != nil || reset.Password == "" || reset.TOTPSecret == f.admin.TOTPSecret {
		t.Fatalf("%+v, %v", reset, err)
	}
	if f.sessions.Len() != 0 {
		t.Errorf("%d sessions still open after the reset", f.sessions.Len())
	}
}

func TestCreateAdminExistingAccount(t *testing.T) {
	ctx := context.Background()
	f := newAuthFixture(t)
	uc := app.CreateAdmin{Users: f.users, Hasher: memory.PasswordHasher{}, IDs: &memory.IDGenerator{}, Clock: f.clock}
	got, created, err := uc.Execute(ctx, pidB, "alex@example.com", "", domain.RolePortfolioAdmin)
	if err != nil || created || got.Password != "" || got.User.ID != f.admin.User.ID {
		t.Fatalf("%+v %v %v", got, created, err)
	}
	if m, err := f.users.MembershipOf(ctx, pidB, f.admin.User.ID); err != nil || m.Role != domain.RolePortfolioAdmin {
		t.Errorf("%+v %v", m, err)
	}
	if _, _, err := uc.Execute(ctx, pidA, "x@example.com", "court", domain.RolePortfolioAdmin); !errors.Is(err, domain.ErrWeakPassword) {
		t.Errorf("password too short: %v", err)
	}
	if _, _, err := uc.Execute(ctx, pidA, "x@example.com", "", "chef"); !errors.Is(err, domain.ErrInvalidRole) {
		t.Errorf("unknown role: %v", err)
	}
}

// B3 of the J3 acceptance test: a stolen session does not allow guessing the current password.
func TestChangePasswordThrottled(t *testing.T) {
	ctx := context.Background()
	f := newAuthFixture(t)
	who, _ := f.auth.Execute(ctx, pidA, f.signIn(t))
	uc := app.ChangePassword{Users: f.users, Sessions: f.sessions, Hasher: memory.PasswordHasher{}, Throttle: f.throttle, Clock: f.clock}
	for i := range app.MaxPasswordChangeFailures {
		if err := uc.Execute(ctx, who, fmt.Sprintf("attempt %d", i), "new passphrase"); !errors.Is(err, app.ErrInvalidCredentials) {
			t.Fatalf("attempt %d: %v", i, err)
		}
	}
	if err := uc.Execute(ctx, who, f.admin.Password, "new passphrase"); !errors.Is(err, app.ErrTooManyAttempts) {
		t.Fatalf("after %d failures: %v", app.MaxPasswordChangeFailures, err)
	}
	f.clock.Advance(app.ThrottleWindow)
	if err := uc.Execute(ctx, who, f.admin.Password, "new passphrase"); err != nil {
		t.Errorf("after 15 min: %v", err)
	}
}
