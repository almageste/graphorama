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
		_ = f.users.AddMembership(ctx, domain.Membership{PortfolioID: pidA, UserID: f.admin.User.ID, Role: domain.RolePortfolioAdmin})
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

	t.Run("wrong passwords from many networks do not block the owner", func(t *testing.T) {
		f := newAuthFixture(t)
		for i := range 200 {
			_, _, _ = f.login.Password(ctx, pidA, "alex@example.com", "wrong", fmt.Sprintf("203.0.113.%d", i))
		}
		if _, _, err := f.login.Password(ctx, pidA, "alex@example.com", f.admin.Password, "198.51.100.10"); err != nil {
			t.Errorf("owner blocked: %v", err)
		}
	})

	t.Run("wrong codes are bounded for the account, from all networks together", func(t *testing.T) {
		f := newAuthFixture(t)
		bad := "000000"
		if bad == f.code(t, 0) || bad == f.code(t, -1) || bad == f.code(t, 1) {
			bad = "111111"
		}
		try := func(i int, code string) error {
			client := fmt.Sprintf("203.0.113.%d", i)
			pending, _, err := f.login.Password(ctx, pidA, "alex@example.com", f.admin.Password, client)
			if err != nil {
				t.Fatalf("password %d: %v", i, err)
			}
			_, _, err = f.login.TOTP(ctx, pidA, pending, code, client)
			return err
		}
		for i := range app.MaxCodeFailures {
			if err := try(i, bad); !errors.Is(err, app.ErrInvalidCredentials) {
				t.Fatalf("wrong code %d: %v", i, err)
			}
		}
		if err := try(100, f.code(t, 0)); !errors.Is(err, app.ErrTooManyAttempts) {
			t.Errorf("cap per account: %v", err)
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
		// Tries that arrive together may refuse each other before the limit: the ones that are left are
		// used up one by one, and the total never exceeds it.
		checked := results[app.ErrInvalidCredentials]
		for {
			_, _, err := f.login.Password(ctx, pidA, "alex@example.com", "wrong", "203.0.113.7")
			if errors.Is(err, app.ErrTooManyAttempts) {
				break
			}
			if checked++; checked > app.MaxPairFailures {
				t.Fatalf("%d passwords checked (limit %d): %v", checked, app.MaxPairFailures, err)
			}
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

	tokens := memory.NewAPITokenRepository()
	create := app.APITokens{Tokens: tokens, IDs: &memory.IDGenerator{}, Clock: f.clock}
	_, own, _ := create.Create(ctx, pidA, f.admin.User.ID, "Laptop", 0)
	_, server, _ := create.Create(ctx, pidA, "", "Server", 0)
	reset, err := app.ResetAdmin{Users: f.users, Sessions: f.sessions, Tokens: tokens, Hasher: memory.PasswordHasher{}, Clock: f.clock}.Execute(ctx, "alex@example.com")
	if err != nil || reset.Password == "" || reset.TOTPSecret == f.admin.TOTPSecret {
		t.Fatalf("%+v, %v", reset, err)
	}
	if f.sessions.Len() != 0 {
		t.Errorf("%d sessions still open after the reset", f.sessions.Len())
	}
	auth := app.AuthenticateAPIToken{Tokens: tokens, Users: f.users, Clock: f.clock}
	if _, err := auth.Execute(ctx, own); !errors.Is(err, domain.ErrInvalidToken) {
		t.Errorf("token of the account after the reset: %v", err)
	}
	if _, err := auth.Execute(ctx, server); err != nil {
		t.Errorf("token created on the server: %v", err)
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

// Running "user create" again without a role keeps the role of the account (JT acceptance test).
func TestCreateAdminKeepsRole(t *testing.T) {
	ctx := context.Background()
	f := newAuthFixture(t)
	portfolios := &memory.PortfolioRepository{}
	if err := portfolios.Create(ctx, domain.Portfolio{ID: pidB, Slug: "b"}); err != nil {
		t.Fatal(err)
	}
	uc := app.CreateAdmin{Portfolios: portfolios, Users: f.users, Hasher: memory.PasswordHasher{}, IDs: &fixedID{"other"}, Clock: f.clock}
	// Someone else keeps the role that is taken back below.
	if _, _, err := uc.Execute(ctx, pidB, "other@example.com", "", domain.RoleInstanceAdmin); err != nil {
		t.Fatal(err)
	}
	for _, step := range []struct {
		pid        domain.PortfolioID
		role, want domain.Role
	}{
		{pidB, "", domain.RolePortfolioAdmin}, // new member: smallest role
		{pidB, domain.RoleInstanceAdmin, domain.RoleInstanceAdmin},
		{pidB, "", domain.RoleInstanceAdmin},
		{pidB, domain.RolePortfolioAdmin, domain.RolePortfolioAdmin}, // asked for explicitly
	} {
		got, created, err := uc.Execute(ctx, step.pid, "alex@example.com", "", step.role)
		if err != nil || created || got.Role != step.want {
			t.Fatalf("role %q: %+v %v %v", step.role, got, created, err)
		}
		if m, err := f.users.MembershipOf(ctx, step.pid, f.admin.User.ID); err != nil || m.Role != step.want {
			t.Errorf("role %q: saved %+v %v, want %q", step.role, m, err, step.want)
		}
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

// An instance admin opens every portfolio; a portfolio admin, only their own (F-52).
func TestInstanceAdminOpensEveryPortfolio(t *testing.T) {
	ctx := context.Background()
	f := newAuthFixture(t)
	create := app.CreateAdmin{Users: f.users, Hasher: memory.PasswordHasher{}, IDs: &fixedID{"club"}, Clock: f.clock}
	club, _, err := create.Execute(ctx, pidB, "club@example.com", "", domain.RolePortfolioAdmin)
	if err != nil {
		t.Fatal(err)
	}
	secret, _, err := f.login.Password(ctx, pidB, "alex@example.com", f.admin.Password, "")
	if err != nil {
		t.Fatalf("instance admin refused: %v", err)
	}
	if secret, _, err = f.login.TOTP(ctx, pidB, secret, f.code(t, 0), ""); err != nil {
		t.Fatal(err)
	}
	if who, err := f.auth.Execute(ctx, pidB, secret); err != nil || who.Role != domain.RoleInstanceAdmin {
		t.Errorf("%+v %v", who, err)
	}
	// The session stays tied to its portfolio.
	if _, err := f.auth.Execute(ctx, pidA, secret); !errors.Is(err, app.ErrSessionNotFound) {
		t.Errorf("session of another portfolio accepted: %v", err)
	}
	if _, _, err := f.login.Password(ctx, pidA, "club@example.com", club.Password, ""); !errors.Is(err, app.ErrInvalidCredentials) {
		t.Errorf("portfolio admin signed in elsewhere: %v", err)
	}
	// Losing the role closes the other portfolios at once.
	if err := f.users.AddMembership(ctx, domain.Membership{PortfolioID: pidA, UserID: f.admin.User.ID, Role: domain.RolePortfolioAdmin}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.auth.Execute(ctx, pidB, secret); !errors.Is(err, app.ErrSessionNotFound) {
		t.Errorf("session kept without the role: %v", err)
	}
}

type fixedID struct{ id string }

func (f *fixedID) NewID() string { return f.id }

func TestRescueCode(t *testing.T) {
	ctx := context.Background()
	f := newAuthFixture(t)
	unlock := func(newPassword bool) app.UnlockedAdmin {
		t.Helper()
		ua, err := app.UnlockAdmin{Users: f.users, Sessions: f.sessions, Hasher: memory.PasswordHasher{}, Clock: f.clock}.Execute(ctx, "alex@example.com", newPassword)
		if err != nil || len(ua.Code) != 6 {
			t.Fatalf("%+v %v", ua, err)
		}
		return ua
	}
	pending := func() string {
		t.Helper()
		s, _, err := f.login.Password(ctx, pidA, "alex@example.com", f.admin.Password, "192.0.2.1")
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	try := func(pending, code, client string) (domain.SessionState, error) {
		_, s, err := f.login.TOTP(ctx, pidA, pending, code, client)
		return s.State, err
	}
	wrong := func(code string) string { return code[:5] + string('0'+(code[5]-'0'+1)%10) }

	// The code never replaces the password.
	ua := unlock(false)
	if _, _, err := f.login.Password(ctx, pidA, "alex@example.com", ua.Code, "192.0.2.9"); !errors.Is(err, app.ErrInvalidCredentials) {
		t.Errorf("rescue code as a password: %v", err)
	}
	// Once only, even with two sign-ins at the same time.
	sessions := []string{pending(), pending()}
	var wg sync.WaitGroup
	results := make([]error, 2)
	for i, s := range sessions {
		wg.Go(func() { _, results[i] = try(s, ua.Code, "192.0.2.1") })
	}
	wg.Wait()
	if (results[0] == nil) == (results[1] == nil) {
		t.Errorf("used together: %v, %v", results[0], results[1])
	}
	if _, err := try(pending(), ua.Code, "192.0.2.2"); !errors.Is(err, app.ErrInvalidCredentials) {
		t.Errorf("used again: %v", err)
	}
	// The app still works while a code is waiting, and the code opens only the set-up.
	ua = unlock(false)
	if st, err := try(pending(), f.code(t, 0), "192.0.2.3"); err != nil || st != domain.SessionActive {
		t.Errorf("app: %v %v", st, err)
	}
	if st, err := try(pending(), ua.Code, "192.0.2.3"); err != nil || st != domain.SessionEnrolling {
		t.Errorf("rescue code: %v %v", st, err)
	}
	// It dies after 5 wrong tries, whatever the machine.
	ua = unlock(false)
	for i := range domain.RescueCodeTries {
		if _, err := try(pending(), wrong(ua.Code), fmt.Sprintf("198.51.100.%d", i)); !errors.Is(err, app.ErrInvalidCredentials) {
			t.Errorf("try %d: %v", i, err)
		}
	}
	if _, err := try(pending(), ua.Code, "198.51.100.99"); !errors.Is(err, app.ErrInvalidCredentials) {
		t.Errorf("after too many tries: %v", err)
	}
	// It expires.
	ua = unlock(false)
	f.clock.Advance(domain.RescueCodeLifetime)
	if _, err := try(pending(), ua.Code, "203.0.113.1"); !errors.Is(err, app.ErrInvalidCredentials) {
		t.Errorf("expired: %v", err)
	}
	// With a new password, the sessions are closed and the old password no longer works.
	open := f.signIn(t)
	ua = unlock(true)
	if _, err := f.auth.Execute(ctx, pidA, open); !errors.Is(err, app.ErrSessionNotFound) {
		t.Errorf("session after a new password: %v", err)
	}
	if _, _, err := f.login.Password(ctx, pidA, "alex@example.com", f.admin.Password, "203.0.113.2"); !errors.Is(err, app.ErrInvalidCredentials) {
		t.Errorf("old password: %v", err)
	}
	f.admin.Password = ua.Password
	if st, err := try(pending(), ua.Code, "203.0.113.2"); err != nil || st != domain.SessionEnrolling {
		t.Errorf("new password and code: %v %v", st, err)
	}
}
