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

// Attempt limits, over 15 minutes: 5 failures for an email address from one network, and 20 for a
// network whatever the address. Nothing bounds the wrong passwords of an address from all networks
// together: that limit would let anyone who knows the address block its owner. The TOTP code
// protects against a guessed password, and its wrong codes are bounded for the whole account (20):
// only someone who already has the password can reach that limit. Beyond a limit, sign-in is refused
// without even checking the password or the code.
const (
	ThrottleWindow    = 15 * time.Minute
	MaxPairFailures   = 5
	MaxClientFailures = 20
	MaxCodeFailures   = 20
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

func codeKey(email string) string           { return "code:" + email }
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
	checks := []throttleCheck{{pairKey(email, client), MaxPairFailures}}
	if client != "" {
		checks = append(checks, throttleCheck{clientKey(client), MaxClientFailures})
	}
	return checks
}

// Password checks the address and the password. On success, it opens a session awaiting the TOTP
// code and returns its identifier (to put in the cookie). client identifies the network (IPv4 address
// or IPv6 /64) for the attempt limit; if empty, only the email address counts.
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
	if _, err := adminRole(ctx, uc.Users, pid, u.ID); errors.Is(err, ErrUserNotFound) {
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
// active session under a new identifier (no session fixation). A rescue code is accepted instead,
// once: the new session then only opens the page that sets up a new authenticator app
// (SessionEnrolling).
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
	ids, err := reserve(ctx, uc.Throttle, uc.Clock, pid,
		append(loginChecks(u.Email, client), throttleCheck{codeKey(u.Email), MaxCodeFailures}))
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
	state, life := domain.SessionActive, domain.SessionLifetime
	if !ok {
		if ok, err = uc.rescue(ctx, u.ID, code); err != nil {
			forget(ctx, uc.Throttle, pid, ids)
			return "", domain.AdminSession{}, err
		}
		state, life = domain.SessionEnrolling, domain.SessionEnrollLifetime
	}
	if !ok {
		return "", domain.AdminSession{}, ErrInvalidCredentials
	}
	forget(ctx, uc.Throttle, pid, ids)
	if err := uc.Sessions.Delete(ctx, pending.IDHash); err != nil {
		return "", domain.AdminSession{}, err
	}
	secret, s, err := uc.open(ctx, pid, u.ID, state, life)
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

// rescue tells whether code is the rescue code of the account, and consumes it.
func (uc Login) rescue(ctx context.Context, id domain.UserID, code string) (bool, error) {
	code, ok := domain.CleanCode(code)
	if !ok {
		return false, nil
	}
	hash, err := uc.Users.TryRescueCode(ctx, id, uc.Clock.Now().UTC(), domain.RescueCodeTries)
	if err != nil || hash == "" {
		return false, err
	}
	if ok, err = uc.Hasher.Verify(hash, code); err != nil || !ok {
		return false, err
	}
	return uc.Users.UseRescueCode(ctx, id, hash)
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
	role, err := adminRole(ctx, uc.Users, pid, s.UserID)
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
	return AdminIdentity{User: u, Role: role, Session: s}, nil
}

// Logout closes the session.
type Logout struct{ Sessions AdminSessionRepository }

func (uc Logout) Execute(ctx context.Context, secret string) error {
	if !domain.LooksLikeSessionSecret(secret) {
		return nil
	}
	return uc.Sessions.Delete(ctx, domain.HashSessionSecret(secret))
}

// ConfirmPassword checks the password of the signed-in account again, before a sensitive change: a
// session left open is not enough. Its tries are limited like those of ChangePassword.
type ConfirmPassword struct {
	Hasher   PasswordHasher
	Throttle LoginThrottle
	Clock    Clock
}

// Execute returns ErrInvalidCredentials or ErrTooManyAttempts if the password is refused.
func (uc ConfirmPassword) Execute(ctx context.Context, who AdminIdentity, password string) error {
	pid := who.Session.PortfolioID
	ids, err := reserve(ctx, uc.Throttle, uc.Clock, pid, []throttleCheck{{passwordKey(who.User.ID), MaxPasswordChangeFailures}})
	if err != nil {
		return err
	}
	ok, err := uc.Hasher.Verify(who.User.PasswordHash, password)
	if err == nil && !ok {
		return ErrInvalidCredentials
	}
	forget(ctx, uc.Throttle, pid, ids)
	return err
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
	if err := (ConfirmPassword{Hasher: uc.Hasher, Throttle: uc.Throttle, Clock: uc.Clock}).Execute(ctx, who, current); err != nil {
		return err
	}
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

// EnrollTOTP sets up a new authenticator app (S-03), after a sign-in with a rescue code or from “My
// account”. The secret is always a new one: the one in use is never shown again.
type EnrollTOTP struct {
	Login Login
}

// Start opens the page from “My account”: the current password is required again, so that a session
// left open is not enough to replace the app. The current session is replaced.
func (uc EnrollTOTP) Start(ctx context.Context, who AdminIdentity, password string) (string, domain.AdminSession, error) {
	pid := who.Session.PortfolioID
	if err := (ConfirmPassword{Hasher: uc.Login.Hasher, Throttle: uc.Login.Throttle, Clock: uc.Login.Clock}).Execute(ctx, who, password); err != nil {
		return "", domain.AdminSession{}, err
	}
	if err := uc.Login.Sessions.Delete(ctx, who.Session.IDHash); err != nil {
		return "", domain.AdminSession{}, err
	}
	return uc.Login.open(ctx, pid, who.User.ID, domain.SessionEnrolling, domain.SessionEnrollLifetime)
}

// Session returns the account that is setting up its app, or ErrSessionNotFound.
func (uc EnrollTOTP) Session(ctx context.Context, pid domain.PortfolioID, secret string) (AdminIdentity, error) {
	if !domain.LooksLikeSessionSecret(secret) {
		return AdminIdentity{}, ErrSessionNotFound
	}
	s, err := uc.Login.Sessions.Find(ctx, domain.HashSessionSecret(secret))
	if err != nil {
		return AdminIdentity{}, err
	}
	if s.PortfolioID != pid || s.State != domain.SessionEnrolling || !s.IsValidAt(uc.Login.Clock.Now()) {
		return AdminIdentity{}, ErrSessionNotFound
	}
	role, err := adminRole(ctx, uc.Login.Users, pid, s.UserID)
	if err == nil {
		var u domain.User
		if u, err = uc.Login.Users.FindByID(ctx, s.UserID); err == nil {
			return AdminIdentity{User: u, Role: role, Session: s}, nil
		}
	}
	if errors.Is(err, ErrUserNotFound) {
		err = ErrSessionNotFound
	}
	return AdminIdentity{}, err
}

// Confirm keeps the new secret once the app gives a right code for it, closes every session of the
// account, and signs it in.
func (uc EnrollTOTP) Confirm(ctx context.Context, who AdminIdentity, totpSecret, code string) (string, domain.AdminSession, error) {
	if !domain.IsTOTPSecret(totpSecret) {
		return "", domain.AdminSession{}, ErrInvalidCredentials
	}
	step, ok := domain.VerifyTOTP(totpSecret, code, uc.Login.Clock.Now(), 0)
	if !ok {
		return "", domain.AdminSession{}, ErrInvalidCredentials
	}
	if err := uc.Login.Users.SetTOTPSecret(ctx, who.User.ID, totpSecret); err != nil {
		return "", domain.AdminSession{}, err
	}
	if _, err := uc.Login.Users.UseTOTPStep(ctx, who.User.ID, step); err != nil {
		return "", domain.AdminSession{}, err
	}
	if err := uc.Login.Sessions.DeleteForUser(ctx, who.User.ID, ""); err != nil {
		return "", domain.AdminSession{}, err
	}
	return uc.Login.open(ctx, who.Session.PortfolioID, who.User.ID, domain.SessionActive, domain.SessionLifetime)
}

// ---- Account management (graphorama-server user command) ----

// NewAdmin is an account just created or reset: its secrets are shown only once.
type NewAdmin struct {
	User       domain.User
	Role       domain.Role // role in the portfolio (creation only)
	Password   string      // empty if the password did not change
	TOTPSecret string
}

// CreateAdmin creates an admin account for a portfolio, with a password (drawn at random if empty)
// and a TOTP secret. If the address already has an account, it is added to the portfolio without
// changing its secrets. Without a role, a new member is a portfolio admin and an existing member keeps
// its role: running the command again never downgrades anyone by accident.
type CreateAdmin struct {
	Portfolios PortfolioRepository
	Users      UserRepository
	Hasher     PasswordHasher
	IDs        IDGenerator
	Clock      Clock
}

func (uc CreateAdmin) Execute(ctx context.Context, pid domain.PortfolioID, email, password string, role domain.Role) (NewAdmin, bool, error) {
	email, err := domain.NormalizeEmail(email)
	if err != nil {
		return NewAdmin{}, false, err
	}
	switch role {
	case domain.RoleInstanceAdmin, domain.RolePortfolioAdmin, "":
	default:
		return NewAdmin{}, false, fmt.Errorf("%q: %w", role, domain.ErrInvalidRole)
	}
	if existing, err := uc.Users.FindByEmail(ctx, email); err == nil {
		m, err := uc.Users.MembershipOf(ctx, pid, existing.ID)
		switch {
		case err != nil && !errors.Is(err, ErrUserNotFound):
			return NewAdmin{}, false, err
		case err == nil && role == "":
			return NewAdmin{User: existing, Role: m.Role}, false, nil
		case err == nil && m.Role == domain.RoleInstanceAdmin && role != domain.RoleInstanceAdmin:
			if err := checkInstanceAdminLeft(ctx, uc.Portfolios, uc.Users, existing.ID, pid); err != nil {
				return NewAdmin{}, false, err
			}
		case role == "":
			role = domain.RolePortfolioAdmin
		}
		err = uc.Users.AddMembership(ctx, domain.Membership{PortfolioID: pid, UserID: existing.ID, Role: role})
		return NewAdmin{User: existing, Role: role}, false, err
	} else if !errors.Is(err, ErrUserNotFound) {
		return NewAdmin{}, false, err
	}
	if role == "" {
		role = domain.RolePortfolioAdmin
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
	return NewAdmin{User: u, Role: role, Password: password, TOTPSecret: secret}, true, nil
}

// ResetAdmin draws a new password and a new TOTP secret (lost phone, forgotten password) and closes
// every session of the account.
type ResetAdmin struct {
	Users    UserRepository
	Sessions AdminSessionRepository
	Tokens   APITokenRepository
	Hasher   PasswordHasher
	Clock    Clock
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
	if err := uc.Tokens.RevokeForUser(ctx, u.ID, "", uc.Clock.Now().UTC()); err != nil {
		return NewAdmin{}, err
	}
	u.PasswordHash, u.TOTPSecret, u.TOTPLastStep = hash, secret, 0
	return NewAdmin{User: u, Password: password, TOTPSecret: secret}, nil
}

// UnlockedAdmin is an account that received a rescue code, shown only once.
type UnlockedAdmin struct {
	User domain.User
	// Password is the new password; empty if it did not change.
	Password string
	Code     string
	Expires  time.Time
}

// UnlockAdmin gives an account a rescue code (S-03): with its password, it signs in once and sets up
// a new authenticator app in the admin. With newPassword, a forgotten password is replaced too, and
// the sessions of the account are closed. The old app keeps working until the new one is set up.
type UnlockAdmin struct {
	Users    UserRepository
	Sessions AdminSessionRepository
	Hasher   PasswordHasher
	Clock    Clock
}

func (uc UnlockAdmin) Execute(ctx context.Context, email string, newPassword bool) (UnlockedAdmin, error) {
	email, err := domain.NormalizeEmail(email)
	if err != nil {
		return UnlockedAdmin{}, err
	}
	u, err := uc.Users.FindByEmail(ctx, email)
	if err != nil {
		return UnlockedAdmin{}, err
	}
	out := UnlockedAdmin{User: u, Expires: uc.Clock.Now().UTC().Add(domain.RescueCodeLifetime)}
	if out.Code, err = domain.NewRescueCode(); err != nil {
		return UnlockedAdmin{}, err
	}
	codeHash, err := uc.Hasher.Hash(out.Code)
	if err != nil {
		return UnlockedAdmin{}, err
	}
	if newPassword {
		if out.Password, err = domain.NewPassword(); err != nil {
			return UnlockedAdmin{}, err
		}
		hash, err := uc.Hasher.Hash(out.Password)
		if err != nil {
			return UnlockedAdmin{}, err
		}
		if err := uc.Users.SetPassword(ctx, u.ID, hash); err != nil {
			return UnlockedAdmin{}, err
		}
		if err := uc.Sessions.DeleteForUser(ctx, u.ID, ""); err != nil {
			return UnlockedAdmin{}, err
		}
	}
	return out, uc.Users.SetRescueCode(ctx, u.ID, codeHash, out.Expires)
}
