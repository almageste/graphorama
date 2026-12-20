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

// AccountRepos groups the account repositories: they share their data (a session belongs to an
// account that is a member of a portfolio).
type AccountRepos struct {
	Portfolios app.PortfolioRepository
	Users      app.UserRepository
	Sessions   app.AdminSessionRepository
	Throttle   app.LoginThrottle
}

// Accounts checks the contracts of UserRepository, AdminSessionRepository and LoginThrottle (F-30,
// S-03). newRepos returns empty repositories.
func Accounts(t *testing.T, newRepos func(t *testing.T) AccountRepos) {
	ctx := context.Background()
	at := time.Date(2026, 12, 19, 10, 0, 0, 0, time.UTC)
	const (
		a     = domain.PortfolioID("10000000-0000-4000-8000-0000000000a1")
		b     = domain.PortfolioID("10000000-0000-4000-8000-0000000000b2")
		alex  = domain.UserID("50000000-0000-4000-8000-000000000001")
		camil = domain.UserID("50000000-0000-4000-8000-000000000002")
	)
	setup := func(t *testing.T) AccountRepos {
		t.Helper()
		r := newRepos(t)
		for i, pid := range []domain.PortfolioID{a, b} {
			p, _ := domain.NewPortfolio(pid, []string{"alpha", "beta"}[i], "P", nil, at)
			if err := r.Portfolios.Create(ctx, p); err != nil {
				t.Fatal(err)
			}
		}
		for _, u := range []domain.User{
			{ID: alex, Email: "alex@example.com", PasswordHash: "h1", TOTPSecret: "S1", CreatedAt: at},
			{ID: camil, Email: "camil@example.com", PasswordHash: "h2", CreatedAt: at},
		} {
			if err := r.Users.Create(ctx, u); err != nil {
				t.Fatal(err)
			}
		}
		if err := r.Users.AddMembership(ctx, domain.Membership{PortfolioID: a, UserID: alex, Role: domain.RoleInstanceAdmin}); err != nil {
			t.Fatal(err)
		}
		return r
	}
	session := func(hash string, pid domain.PortfolioID, user domain.UserID, expires time.Time) domain.AdminSession {
		return domain.AdminSession{IDHash: hash, PortfolioID: pid, UserID: user, CSRFToken: "csrf-" + hash,
			State: domain.SessionActive, CreatedAt: at, LastSeenAt: at, ExpiresAt: expires}
	}

	t.Run("accounts: creation, lookup, duplicate", func(t *testing.T) {
		r := setup(t)
		u, err := r.Users.FindByEmail(ctx, "alex@example.com")
		if err != nil || u.ID != alex || u.PasswordHash != "h1" || u.TOTPSecret != "S1" || !u.CreatedAt.Equal(at) {
			t.Fatalf("FindByEmail: %+v, %v", u, err)
		}
		if u, err := r.Users.FindByID(ctx, camil); err != nil || u.Email != "camil@example.com" || u.TOTPSecret != "" {
			t.Fatalf("FindByID: %+v, %v", u, err)
		}
		if _, err := r.Users.FindByEmail(ctx, "unknown@example.com"); !errors.Is(err, app.ErrUserNotFound) {
			t.Errorf("unknown address: %v", err)
		}
		if _, err := r.Users.FindByID(ctx, "50000000-0000-4000-8000-000000000009"); !errors.Is(err, app.ErrUserNotFound) {
			t.Errorf("unknown id: %v", err)
		}
		dup := domain.User{ID: "50000000-0000-4000-8000-000000000003", Email: "alex@example.com", PasswordHash: "x", CreatedAt: at}
		if err := r.Users.Create(ctx, dup); !errors.Is(err, app.ErrDuplicateUser) {
			t.Errorf("duplicate: %v", err)
		}
	})

	t.Run("accounts: password, TOTP secret and used step", func(t *testing.T) {
		r := setup(t)
		if err := r.Users.SetPassword(ctx, alex, "h9"); err != nil {
			t.Fatal(err)
		}
		if ok, err := r.Users.UseTOTPStep(ctx, alex, 100); err != nil || !ok {
			t.Fatalf("first step: %v, %v", ok, err)
		}
		for _, step := range []int64{100, 99} {
			if ok, err := r.Users.UseTOTPStep(ctx, alex, step); err != nil || ok {
				t.Errorf("step %d reused: %v, %v", step, ok, err)
			}
		}
		u, _ := r.Users.FindByID(ctx, alex)
		if u.PasswordHash != "h9" || u.TOTPLastStep != 100 {
			t.Errorf("read back: %+v", u)
		}
		if err := r.Users.SetTOTPSecret(ctx, alex, "S2"); err != nil {
			t.Fatal(err)
		}
		if u, _ := r.Users.FindByID(ctx, alex); u.TOTPSecret != "S2" || u.TOTPLastStep != 0 {
			t.Errorf("new secret: %+v", u)
		}
		if err := r.Users.SetPassword(ctx, "50000000-0000-4000-8000-000000000009", "h"); !errors.Is(err, app.ErrUserNotFound) {
			t.Errorf("unknown account: %v", err)
		}
	})

	t.Run("memberships: per portfolio, role replacement", func(t *testing.T) {
		r := setup(t)
		if m, err := r.Users.MembershipOf(ctx, a, alex); err != nil || m.Role != domain.RoleInstanceAdmin {
			t.Fatalf("membership: %+v, %v", m, err)
		}
		if _, err := r.Users.MembershipOf(ctx, b, alex); !errors.Is(err, app.ErrUserNotFound) {
			t.Errorf("other portfolio: %v", err)
		}
		if err := r.Users.AddMembership(ctx, domain.Membership{PortfolioID: a, UserID: alex, Role: domain.RolePortfolioAdmin}); err != nil {
			t.Fatal(err)
		}
		if m, _ := r.Users.MembershipOf(ctx, a, alex); m.Role != domain.RolePortfolioAdmin {
			t.Errorf("role not replaced: %+v", m)
		}
		_ = r.Users.AddMembership(ctx, domain.Membership{PortfolioID: a, UserID: camil, Role: domain.RolePortfolioAdmin})
		list, err := r.Users.ListMembers(ctx, a)
		if err != nil || len(list) != 2 || list[0].Email != "alex@example.com" || list[1].Email != "camil@example.com" {
			t.Errorf("members: %+v, %v", list, err)
		}
		if list, _ := r.Users.ListMembers(ctx, b); len(list) != 0 {
			t.Errorf("members of b: %+v", list)
		}
	})

	t.Run("sessions: creation, reading, activity, deletion", func(t *testing.T) {
		r := setup(t)
		s := session("h-1", a, alex, at.Add(time.Hour))
		s.State = domain.SessionAwaitingTOTP
		if err := r.Sessions.Create(ctx, s); err != nil {
			t.Fatal(err)
		}
		got, err := r.Sessions.Find(ctx, "h-1")
		if err != nil || got.PortfolioID != a || got.UserID != alex || got.CSRFToken != "csrf-h-1" || got.State != domain.SessionAwaitingTOTP ||
			!got.ExpiresAt.Equal(at.Add(time.Hour)) || !got.CreatedAt.Equal(at) {
			t.Fatalf("Find: %+v, %v", got, err)
		}
		if err := r.Sessions.Touch(ctx, "h-1", at.Add(10*time.Minute)); err != nil {
			t.Fatal(err)
		}
		if got, _ := r.Sessions.Find(ctx, "h-1"); !got.LastSeenAt.Equal(at.Add(10 * time.Minute)) {
			t.Errorf("Touch: %v", got.LastSeenAt)
		}
		if err := r.Sessions.Delete(ctx, "h-1"); err != nil {
			t.Fatal(err)
		}
		if _, err := r.Sessions.Find(ctx, "h-1"); !errors.Is(err, app.ErrSessionNotFound) {
			t.Errorf("after Delete: %v", err)
		}
		if err := r.Sessions.Delete(ctx, "h-1"); err != nil {
			t.Errorf("Delete of a missing session: %v", err)
		}
	})

	t.Run("sessions: closing by account and cleanup", func(t *testing.T) {
		r := setup(t)
		_ = r.Users.AddMembership(ctx, domain.Membership{PortfolioID: a, UserID: camil, Role: domain.RolePortfolioAdmin})
		for _, s := range []domain.AdminSession{
			session("h-1", a, alex, at.Add(time.Hour)), session("h-2", a, alex, at.Add(time.Hour)),
			session("h-3", a, camil, at.Add(time.Hour)), session("h-4", a, camil, at.Add(-time.Minute)),
		} {
			if err := r.Sessions.Create(ctx, s); err != nil {
				t.Fatal(err)
			}
		}
		if err := r.Sessions.DeleteForUser(ctx, alex, "h-2"); err != nil {
			t.Fatal(err)
		}
		if _, err := r.Sessions.Find(ctx, "h-1"); !errors.Is(err, app.ErrSessionNotFound) {
			t.Errorf("h-1 still open: %v", err)
		}
		if _, err := r.Sessions.Find(ctx, "h-2"); err != nil {
			t.Errorf("h-2 kept: %v", err)
		}
		if err := r.Sessions.DeleteExpired(ctx, at); err != nil {
			t.Fatal(err)
		}
		if _, err := r.Sessions.Find(ctx, "h-4"); !errors.Is(err, app.ErrSessionNotFound) {
			t.Errorf("expired session kept: %v", err)
		}
		if _, err := r.Sessions.Find(ctx, "h-3"); err != nil {
			t.Errorf("valid session deleted: %v", err)
		}
	})

	t.Run("deleting an account closes its sessions", func(t *testing.T) {
		r := setup(t)
		if err := r.Sessions.Create(ctx, session("h-1", a, alex, at.Add(time.Hour))); err != nil {
			t.Fatal(err)
		}
		if err := r.Users.Delete(ctx, alex); err != nil {
			t.Fatal(err)
		}
		if _, err := r.Users.FindByID(ctx, alex); !errors.Is(err, app.ErrUserNotFound) {
			t.Errorf("account kept: %v", err)
		}
		if _, err := r.Sessions.Find(ctx, "h-1"); !errors.Is(err, app.ErrSessionNotFound) {
			t.Errorf("session kept: %v", err)
		}
		if _, err := r.Users.MembershipOf(ctx, a, alex); !errors.Is(err, app.ErrUserNotFound) {
			t.Errorf("membership kept: %v", err)
		}
		if err := r.Users.Delete(ctx, alex); !errors.Is(err, app.ErrUserNotFound) {
			t.Errorf("second deletion: %v", err)
		}
	})

	t.Run("sign-in failures: counted per portfolio and per key", func(t *testing.T) {
		r := setup(t)
		for i := range 3 {
			if _, err := r.Throttle.RecordFailure(ctx, a, "email:alex@example.com", at.Add(time.Duration(i)*time.Minute)); err != nil {
				t.Fatal(err)
			}
		}
		_, _ = r.Throttle.RecordFailure(ctx, b, "email:alex@example.com", at)
		_, _ = r.Throttle.RecordFailure(ctx, a, "client:192.0.2.1", at)
		count := func(pid domain.PortfolioID, key string, since time.Time) int {
			n, err := r.Throttle.CountFailures(ctx, pid, key, since)
			if err != nil {
				t.Fatal(err)
			}
			return n
		}
		if n := count(a, "email:alex@example.com", at.Add(-time.Second)); n != 3 {
			t.Errorf("a: %d", n)
		}
		if n := count(a, "email:alex@example.com", at.Add(time.Minute)); n != 1 {
			t.Errorf("since +90 s: %d", n)
		}
		if n := count(b, "email:alex@example.com", at.Add(-time.Second)); n != 1 {
			t.Errorf("b: %d", n)
		}
		// Forget deletes one attempt, and only in its portfolio.
		id, _ := r.Throttle.RecordFailure(ctx, a, "pair:x", at)
		if err := r.Throttle.Forget(ctx, b, id); err != nil {
			t.Fatal(err)
		}
		if n := count(a, "pair:x", at.Add(-time.Second)); n != 1 {
			t.Errorf("forget from another portfolio: %d", n)
		}
		_ = r.Throttle.Forget(ctx, a, id)
		if n := count(a, "pair:x", at.Add(-time.Second)); n != 0 {
			t.Errorf("after Forget: %d", n)
		}
		if err := r.Throttle.Forget(ctx, a, id); err != nil {
			t.Errorf("second forget: %v", err)
		}
		if err := r.Throttle.Clear(ctx, a, "email:alex@example.com"); err != nil {
			t.Fatal(err)
		}
		if n := count(a, "email:alex@example.com", at.Add(-time.Second)); n != 0 {
			t.Errorf("after Clear: %d", n)
		}
		if n := count(a, "client:192.0.2.1", at.Add(-time.Second)); n != 1 {
			t.Errorf("other key deleted: %d", n)
		}
		if err := r.Throttle.DeleteBefore(ctx, at.Add(time.Second)); err != nil {
			t.Fatal(err)
		}
		if n := count(b, "email:alex@example.com", at.Add(-time.Hour)); n != 0 {
			t.Errorf("after DeleteBefore: %d", n)
		}
	})
}

// PasswordHasher checks the contract of app.PasswordHasher.
func PasswordHasher(t *testing.T, h app.PasswordHasher) {
	t.Run("accepts the right password and refuses the others", func(t *testing.T) {
		hash, err := h.Hash("correct horse battery")
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(hash, "correct horse battery") {
			t.Fatal("the password appears in the hash")
		}
		for pw, want := range map[string]bool{
			"correct horse battery": true, "correct horse batterY": false, "": false, "correct horse battery ": false,
		} {
			if ok, err := h.Verify(hash, pw); err != nil || ok != want {
				t.Errorf("Verify(%q) = %v, %v", pw, ok, err)
			}
		}
	})
	t.Run("salts every hash", func(t *testing.T) {
		h1, _ := h.Hash("same password")
		h2, _ := h.Hash("same password")
		if h1 == h2 {
			t.Error("two identical hashes: no salt")
		}
	})
	t.Run("an unreadable hash is an error", func(t *testing.T) {
		for _, bad := range []string{"", "h1", "$argon2id$v=19$m=1,t=1,p=1$$", "$memory$x"} {
			if ok, err := h.Verify(bad, "x"); err == nil || ok {
				t.Errorf("Verify(%q) = %v, %v", bad, ok, err)
			}
		}
	})
}
