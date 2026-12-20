package app

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/almageste/graphorama/internal/domain"
)

// Admin sign-in (F-30, S-03): password hashed with Argon2id, then a TOTP code. Both steps share the
// same attempt limit, counted in the database.

var (
	// ErrInvalidCredentials: address, password or code refused. The message never says which one,
	// so as not to reveal that an address has an account.
	ErrInvalidCredentials = errors.New("wrong credentials")
	// ErrTooManyAttempts: too many recent failures for this address or this machine.
	ErrTooManyAttempts = errors.New("too many attempts")
	// ErrTOTPNotEnrolled: the account has no TOTP code; an instance admin must create one.
	ErrTOTPNotEnrolled = errors.New("account without a one-time code")
)

// Attempt limits, over 15 minutes: 5 failures for an email address from one IP address, 20 for an
// IP address, and 50 for an email address from all machines together. Someone who knows the address
// therefore does not block its owner's sign-in from their own machine, while staying bounded; the
// TOTP code protects against a guessed password. Beyond the limit, sign-in is refused without even
// checking the password.
const (
	ThrottleWindow    = 15 * time.Minute
	MaxPairFailures   = 5
	MaxClientFailures = 20
	MaxEmailFailures  = 50
	// MaxPasswordChangeFailures bounds the tries at the current password in “My account”.
	MaxPasswordChangeFailures = 5
	// failureRetention: failures (which contain an IP address) are deleted after a day.
	failureRetention = 24 * time.Hour
)

// AdminIdentity is the signed-in account, in the portfolio of the request.
type AdminIdentity struct {
	User    domain.User
	Role    domain.Role
	Session domain.AdminSession
}

// Login runs both steps of the sign-in.
type Login struct {
	Users    UserRepository
	Sessions AdminSessionRepository
	Throttle LoginThrottle
	Hasher   PasswordHasher
	Clock    Clock
}

func emailKey(email string) string          { return "email:" + email }
func clientKey(client string) string        { return "client:" + client }
func pairKey(email, client string) string   { return "pair:" + email + "|" + client }
func passwordKey(user domain.UserID) string { return "password:" + string(user) }

type throttleCheck struct {
	key string
	max int
}

// reserve records the attempt under each key, then counts: simultaneous requests therefore see each
// other, and only the first max of them pass. Beyond a limit, the attempt is forgotten and
// ErrTooManyAttempts returned. Otherwise, the returned identifiers are to be forgotten if the
// attempt succeeds; if not, they remain as failures.
func reserve(ctx context.Context, t LoginThrottle, clock Clock, pid domain.PortfolioID, checks []throttleCheck) ([]int64, error) {
	now := clock.Now()
	since := now.Add(-ThrottleWindow)
	var ids []int64
	over := false
	for _, c := range checks {
		id, err := t.RecordFailure(ctx, pid, c.key, now)
		if err != nil {
			forget(ctx, t, pid, ids)
			return nil, err
		}
		ids = append(ids, id)
		n, err := t.CountFailures(ctx, pid, c.key, since)
		if err != nil {
			forget(ctx, t, pid, ids)
			return nil, err
		}
		if n > c.max {
			over = true
		}
	}
	if over {
		forget(ctx, t, pid, ids)
		return nil, ErrTooManyAttempts
	}
	return ids, nil
}

func forget(ctx context.Context, t LoginThrottle, pid domain.PortfolioID, ids []int64) {
	for _, id := range ids {
		_ = t.Forget(ctx, pid, id)
	}
}

func loginChecks(email, client string) []throttleCheck {
	checks := []throttleCheck{{pairKey(email, client), MaxPairFailures}, {emailKey(email), MaxEmailFailures}}
	if client != "" {
		checks = append(checks, throttleCheck{clientKey(client), MaxClientFailures})
	}
	return checks
}

// Password checks the address and the password. On success, it opens a session awaiting the TOTP
// code and returns its identifier (to put in the cookie). client identifies the machine (IP
// address) for the attempt limit; if empty, only the email address counts.
func (uc Login) Password(ctx context.Context, pid domain.PortfolioID, email, password, client string) (string, domain.AdminSession, error) {
	email, err := domain.NormalizeEmail(email)
	if err != nil {
		return "", domain.AdminSession{}, ErrInvalidCredentials
	}
	ids, err := reserve(ctx, uc.Throttle, uc.Clock, pid, loginChecks(email, client))
	if err != nil {
		return "", domain.AdminSession{}, err
	}
	// Any refusal of the password keeps the attempt as a failure; any other outcome forgets it.
	if len(password) > 4*domain.MaxPasswordLength {
		return "", domain.AdminSession{}, ErrInvalidCredentials
	}
	u, err := uc.Users.FindByEmail(ctx, email)
	if errors.Is(err, ErrUserNotFound) {
		// Same duration as a wrong password: the reply does not tell whether the address exists.
		_, _ = uc.Hasher.Hash(password)
		return "", domain.AdminSession{}, ErrInvalidCredentials
	}
	if err != nil {
		forget(ctx, uc.Throttle, pid, ids)
		return "", domain.AdminSession{}, err
	}
	ok, err := uc.Hasher.Verify(u.PasswordHash, password)
	if err != nil {
		forget(ctx, uc.Throttle, pid, ids)
		return "", domain.AdminSession{}, fmt.Errorf("account %s: %w", u.ID, err)
	}
	if !ok {
		return "", domain.AdminSession{}, ErrInvalidCredentials
	}
	if _, err := uc.Users.MembershipOf(ctx, pid, u.ID); errors.Is(err, ErrUserNotFound) {
		return "", domain.AdminSession{}, ErrInvalidCredentials
	} else if err != nil {
		forget(ctx, uc.Throttle, pid, ids)
		return "", domain.AdminSession{}, err
	}
	forget(ctx, uc.Throttle, pid, ids)
	if u.TOTPSecret == "" {
		return "", domain.AdminSession{}, ErrTOTPNotEnrolled
	}
	return uc.open(ctx, pid, u.ID, domain.SessionAwaitingTOTP, domain.SessionTOTPLifetime)
}

func (uc Login) open(ctx context.Context, pid domain.PortfolioID, user domain.UserID, state domain.SessionState, life time.Duration) (string, domain.AdminSession, error) {
	secret, csrf, err := domain.NewSessionSecret()
	if err != nil {
		return "", domain.AdminSession{}, err
	}
	now := uc.Clock.Now().UTC()
	s := domain.AdminSession{
		IDHash: domain.HashSessionSecret(secret), PortfolioID: pid, UserID: user, CSRFToken: csrf,
		State: state, CreatedAt: now, LastSeenAt: now, ExpiresAt: now.Add(life),
	}
	if err := uc.Sessions.Create(ctx, s); err != nil {
		return "", domain.AdminSession{}, err
	}
	return secret, s, nil
}

// Pending returns the session awaiting the code, or ErrSessionNotFound if it no longer exists.
func (uc Login) Pending(ctx context.Context, pid domain.PortfolioID, secret string) (domain.AdminSession, error) {
	if !domain.LooksLikeSessionSecret(secret) {
		return domain.AdminSession{}, ErrSessionNotFound
	}
	s, err := uc.Sessions.Find(ctx, domain.HashSessionSecret(secret))
	if err != nil {
		return domain.AdminSession{}, err
	}
	if s.PortfolioID != pid || s.State != domain.SessionAwaitingTOTP || !s.IsValidAt(uc.Clock.Now()) {
		return domain.AdminSession{}, ErrSessionNotFound
	}
	return s, nil
}

// TOTP checks the code of the pending session. On success, the pending session is replaced with an
// active session under a new identifier (no session fixation).
func (uc Login) TOTP(ctx context.Context, pid domain.PortfolioID, pendingSecret, code, client string) (string, domain.AdminSession, error) {
	pending, err := uc.Pending(ctx, pid, pendingSecret)
	if err != nil {
		return "", domain.AdminSession{}, err
	}
	u, err := uc.Users.FindByID(ctx, pending.UserID)
	if errors.Is(err, ErrUserNotFound) {
		_ = uc.Sessions.Delete(ctx, pending.IDHash)
		return "", domain.AdminSession{}, ErrSessionNotFound
	}
	if err != nil {
		return "", domain.AdminSession{}, err
	}
	ids, err := reserve(ctx, uc.Throttle, uc.Clock, pid, loginChecks(u.Email, client))
	if err != nil {
		if errors.Is(err, ErrTooManyAttempts) {
			// The password is no longer enough: it will have to be entered again once the limit has
			// passed.
			_ = uc.Sessions.Delete(ctx, pending.IDHash)
		}
		return "", domain.AdminSession{}, err
	}
	step, ok := domain.VerifyTOTP(u.TOTPSecret, code, uc.Clock.Now(), u.TOTPLastStep)
	if ok {
		if ok, err = uc.Users.UseTOTPStep(ctx, u.ID, step); err != nil {
			forget(ctx, uc.Throttle, pid, ids)
			return "", domain.AdminSession{}, err
		}
	}
	if !ok {
		return "", domain.AdminSession{}, ErrInvalidCredentials
	}
	forget(ctx, uc.Throttle, pid, ids)
	if err := uc.Sessions.Delete(ctx, pending.IDHash); err != nil {
		return "", domain.AdminSession{}, err
	}
	secret, s, err := uc.open(ctx, pid, u.ID, domain.SessionActive, domain.SessionLifetime)
	if err != nil {
		return "", domain.AdminSession{}, err
	}
	// Signed in: delete the failures of the address from this machine, and clean up old data.
	// Failures from elsewhere still count.
	_ = uc.Throttle.Clear(ctx, pid, pairKey(u.Email, client))
	_ = uc.Throttle.DeleteBefore(ctx, uc.Clock.Now().Add(-failureRetention))
	_ = uc.Sessions.DeleteExpired(ctx, uc.Clock.Now())
	return secret, s, nil
}

// touchEvery: the last activity is rewritten at most once a minute.
const touchEvery = time.Minute

// AuthenticateAdmin finds the signed-in account from the session identifier of the cookie. A
// session that belongs to another portfolio, awaits the code, has expired or whose account is no
// longer a member always gives ErrSessionNotFound.
type AuthenticateAdmin struct {
	Users    UserRepository
	Sessions AdminSessionRepository
	Clock    Clock
}

func (uc AuthenticateAdmin) Execute(ctx context.Context, pid domain.PortfolioID, secret string) (AdminIdentity, error) {
	if !domain.LooksLikeSessionSecret(secret) {
		return AdminIdentity{}, ErrSessionNotFound
	}
	s, err := uc.Sessions.Find(ctx, domain.HashSessionSecret(secret))
	if err != nil {
		return AdminIdentity{}, err
	}
	now := uc.Clock.Now()
	if s.PortfolioID != pid || s.State != domain.SessionActive || !s.IsValidAt(now) {
		return AdminIdentity{}, ErrSessionNotFound
	}
	m, err := uc.Users.MembershipOf(ctx, pid, s.UserID)
	if errors.Is(err, ErrUserNotFound) {
		return AdminIdentity{}, ErrSessionNotFound
	}
	if err != nil {
		return AdminIdentity{}, err
	}
	u, err := uc.Users.FindByID(ctx, s.UserID)
	if errors.Is(err, ErrUserNotFound) {
		return AdminIdentity{}, ErrSessionNotFound
	}
	if err != nil {
		return AdminIdentity{}, err
	}
	if now.Sub(s.LastSeenAt) >= touchEvery {
		if err := uc.Sessions.Touch(ctx, s.IDHash, now.UTC()); err != nil {
			return AdminIdentity{}, err
		}
		s.LastSeenAt = now.UTC()
	}
	return AdminIdentity{User: u, Role: m.Role, Session: s}, nil
}

// Logout closes the session.
type Logout struct{ Sessions AdminSessionRepository }

func (uc Logout) Execute(ctx context.Context, secret string) error {
	if !domain.LooksLikeSessionSecret(secret) {
		return nil
	}
	return uc.Sessions.Delete(ctx, domain.HashSessionSecret(secret))
}

// ChangePassword changes the password of the signed-in account, after checking the current one. The
// other sessions of the account are closed. Tries at the current password are limited as for
// sign-in (a stolen session does not allow guessing it).
type ChangePassword struct {
	Users    UserRepository
	Sessions AdminSessionRepository
	Hasher   PasswordHasher
	Throttle LoginThrottle
	Clock    Clock
}

func (uc ChangePassword) Execute(ctx context.Context, who AdminIdentity, current, next string) error {
	pid := who.Session.PortfolioID
	ids, err := reserve(ctx, uc.Throttle, uc.Clock, pid, []throttleCheck{{passwordKey(who.User.ID), MaxPasswordChangeFailures}})
	if err != nil {
		return err
	}
	ok, err := uc.Hasher.Verify(who.User.PasswordHash, current)
	if err != nil {
		forget(ctx, uc.Throttle, pid, ids)
		return err
	}
	if !ok {
		return ErrInvalidCredentials
	}
	forget(ctx, uc.Throttle, pid, ids)
	if err := domain.CheckPassword(next); err != nil {
		return err
	}
	hash, err := uc.Hasher.Hash(next)
	if err != nil {
		return err
	}
	if err := uc.Users.SetPassword(ctx, who.User.ID, hash); err != nil {
		return err
	}
	return uc.Sessions.DeleteForUser(ctx, who.User.ID, who.Session.IDHash)
}

// ---- Account management (graphorama-server user command) ----

// NewAdmin is an account just created or reset: its secrets are shown only once.
type NewAdmin struct {
	User       domain.User
	Password   string // empty if the password did not change
	TOTPSecret string
}

// CreateAdmin creates an admin account for a portfolio, with a password (drawn at random if empty)
// and a TOTP secret. If the address already has an account, it is added to the portfolio without
// changing its secrets.
type CreateAdmin struct {
	Users  UserRepository
	Hasher PasswordHasher
	IDs    IDGenerator
	Clock  Clock
}

func (uc CreateAdmin) Execute(ctx context.Context, pid domain.PortfolioID, email, password string, role domain.Role) (NewAdmin, bool, error) {
	email, err := domain.NormalizeEmail(email)
	if err != nil {
		return NewAdmin{}, false, err
	}
	switch role {
	case domain.RoleInstanceAdmin, domain.RolePortfolioAdmin:
	default:
		return NewAdmin{}, false, fmt.Errorf("%q: %w", role, domain.ErrInvalidRole)
	}
	if existing, err := uc.Users.FindByEmail(ctx, email); err == nil {
		err = uc.Users.AddMembership(ctx, domain.Membership{PortfolioID: pid, UserID: existing.ID, Role: role})
		return NewAdmin{User: existing}, false, err
	} else if !errors.Is(err, ErrUserNotFound) {
		return NewAdmin{}, false, err
	}
	if password == "" {
		if password, err = domain.NewPassword(); err != nil {
			return NewAdmin{}, false, err
		}
	} else if err := domain.CheckPassword(password); err != nil {
		return NewAdmin{}, false, err
	}
	hash, err := uc.Hasher.Hash(password)
	if err != nil {
		return NewAdmin{}, false, err
	}
	secret, err := domain.NewTOTPSecret()
	if err != nil {
		return NewAdmin{}, false, err
	}
	u := domain.User{ID: domain.UserID(uc.IDs.NewID()), Email: email, PasswordHash: hash, TOTPSecret: secret, CreatedAt: uc.Clock.Now().UTC()}
	if err := uc.Users.Create(ctx, u); err != nil {
		return NewAdmin{}, false, err
	}
	if err := uc.Users.AddMembership(ctx, domain.Membership{PortfolioID: pid, UserID: u.ID, Role: role}); err != nil {
		return NewAdmin{}, false, err
	}
	return NewAdmin{User: u, Password: password, TOTPSecret: secret}, true, nil
}

// ResetAdmin draws a new password and a new TOTP secret (lost phone, forgotten password) and closes
// every session of the account.
type ResetAdmin struct {
	Users    UserRepository
	Sessions AdminSessionRepository
	Hasher   PasswordHasher
}

func (uc ResetAdmin) Execute(ctx context.Context, email string) (NewAdmin, error) {
	email, err := domain.NormalizeEmail(email)
	if err != nil {
		return NewAdmin{}, err
	}
	u, err := uc.Users.FindByEmail(ctx, email)
	if err != nil {
		return NewAdmin{}, err
	}
	password, err := domain.NewPassword()
	if err != nil {
		return NewAdmin{}, err
	}
	hash, err := uc.Hasher.Hash(password)
	if err != nil {
		return NewAdmin{}, err
	}
	secret, err := domain.NewTOTPSecret()
	if err != nil {
		return NewAdmin{}, err
	}
	if err := uc.Users.SetPassword(ctx, u.ID, hash); err != nil {
		return NewAdmin{}, err
	}
	if err := uc.Users.SetTOTPSecret(ctx, u.ID, secret); err != nil {
		return NewAdmin{}, err
	}
	if err := uc.Sessions.DeleteForUser(ctx, u.ID, ""); err != nil {
		return NewAdmin{}, err
	}
	u.PasswordHash, u.TOTPSecret, u.TOTPLastStep = hash, secret, 0
	return NewAdmin{User: u, Password: password, TOTPSecret: secret}, nil
}
