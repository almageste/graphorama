package memory

import (
	"cmp"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/almageste/graphorama/internal/app"
	"github.com/almageste/graphorama/internal/domain"
)

// ---- Accounts ----

// UserRepository keeps accounts and memberships in memory. Deleting an account closes
// its sessions in Sessions, if set (like the cascade of the database).
type UserRepository struct {
	mu          sync.Mutex
	users       map[domain.UserID]domain.User
	memberships map[domain.PortfolioID]map[domain.UserID]domain.Role
	rescue      map[domain.UserID]rescueCode
	Sessions    *AdminSessionRepository
}

type rescueCode struct {
	hash    string
	expires time.Time
	tries   int
}

var _ app.UserRepository = (*UserRepository)(nil)

func NewUserRepository() *UserRepository {
	return &UserRepository{users: map[domain.UserID]domain.User{}, memberships: map[domain.PortfolioID]map[domain.UserID]domain.Role{},
		rescue: map[domain.UserID]rescueCode{}}
}

func (r *UserRepository) Create(_ context.Context, u domain.User) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, other := range r.users {
		if other.Email == u.Email {
			return fmt.Errorf("%s: %w", u.Email, app.ErrDuplicateUser)
		}
	}
	r.users[u.ID] = u
	return nil
}

func (r *UserRepository) FindByEmail(_ context.Context, email string) (domain.User, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, u := range r.users {
		if u.Email == email {
			return u, nil
		}
	}
	return domain.User{}, app.ErrUserNotFound
}

func (r *UserRepository) FindByID(_ context.Context, id domain.UserID) (domain.User, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if u, ok := r.users[id]; ok {
		return u, nil
	}
	return domain.User{}, app.ErrUserNotFound
}

func (r *UserRepository) update(id domain.UserID, f func(*domain.User) bool) (bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	u, ok := r.users[id]
	if !ok {
		return false, app.ErrUserNotFound
	}
	changed := f(&u)
	r.users[id] = u
	return changed, nil
}

func (r *UserRepository) SetPassword(_ context.Context, id domain.UserID, hash string) error {
	_, err := r.update(id, func(u *domain.User) bool { u.PasswordHash = hash; return true })
	return err
}

func (r *UserRepository) TOTPSecrets(context.Context) (map[domain.UserID]string, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := map[domain.UserID]string{}
	for id, u := range r.users {
		if u.TOTPSecret != "" {
			out[id] = u.TOTPSecret
		}
	}
	return out, nil
}

func (r *UserRepository) ReplaceTOTPSecret(_ context.Context, id domain.UserID, old, value string) error {
	_, err := r.update(id, func(u *domain.User) bool {
		if u.TOTPSecret != old {
			return false
		}
		u.TOTPSecret = value
		return true
	})
	if errors.Is(err, app.ErrUserNotFound) {
		return nil
	}
	return err
}

func (r *UserRepository) SetTOTPSecret(_ context.Context, id domain.UserID, secret string) error {
	_, err := r.update(id, func(u *domain.User) bool {
		u.TOTPSecret, u.TOTPLastStep = secret, 0
		delete(r.rescue, id)
		return true
	})
	return err
}

func (r *UserRepository) SetRescueCode(_ context.Context, id domain.UserID, hash string, expires time.Time) error {
	_, err := r.update(id, func(*domain.User) bool { r.rescue[id] = rescueCode{hash: hash, expires: expires}; return true })
	return err
}

func (r *UserRepository) TryRescueCode(_ context.Context, id domain.UserID, now time.Time, maxTries int) (string, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	c, ok := r.rescue[id]
	if !ok || !now.Before(c.expires) || c.tries >= maxTries {
		return "", nil
	}
	c.tries++
	r.rescue[id] = c
	return c.hash, nil
}

func (r *UserRepository) UseRescueCode(_ context.Context, id domain.UserID, hash string) (bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if c, ok := r.rescue[id]; !ok || c.hash != hash {
		return false, nil
	}
	delete(r.rescue, id)
	return true, nil
}

func (r *UserRepository) UseTOTPStep(_ context.Context, id domain.UserID, step int64) (bool, error) {
	return r.update(id, func(u *domain.User) bool {
		if step <= u.TOTPLastStep {
			return false
		}
		u.TOTPLastStep = step
		return true
	})
}

func (r *UserRepository) Delete(ctx context.Context, id domain.UserID) error {
	r.mu.Lock()
	if _, ok := r.users[id]; !ok {
		r.mu.Unlock()
		return app.ErrUserNotFound
	}
	delete(r.users, id)
	for _, m := range r.memberships {
		delete(m, id)
	}
	r.mu.Unlock()
	if r.Sessions != nil {
		return r.Sessions.DeleteForUser(ctx, id, "")
	}
	return nil
}

func (r *UserRepository) AddMembership(_ context.Context, m domain.Membership) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, ok := r.users[m.UserID]; !ok {
		return app.ErrUserNotFound
	}
	if r.memberships[m.PortfolioID] == nil {
		r.memberships[m.PortfolioID] = map[domain.UserID]domain.Role{}
	}
	r.memberships[m.PortfolioID][m.UserID] = m.Role
	return nil
}

func (r *UserRepository) RemoveMembership(_ context.Context, pid domain.PortfolioID, user domain.UserID) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, ok := r.memberships[pid][user]; !ok {
		return app.ErrUserNotFound
	}
	delete(r.memberships[pid], user)
	return nil
}

func (r *UserRepository) Memberships(_ context.Context, user domain.UserID) ([]domain.Membership, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := []domain.Membership{}
	for pid, members := range r.memberships {
		if role, ok := members[user]; ok {
			out = append(out, domain.Membership{PortfolioID: pid, UserID: user, Role: role})
		}
	}
	return out, nil
}

func (r *UserRepository) MembershipOf(_ context.Context, pid domain.PortfolioID, user domain.UserID) (domain.Membership, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	role, ok := r.memberships[pid][user]
	if !ok {
		return domain.Membership{}, app.ErrUserNotFound
	}
	return domain.Membership{PortfolioID: pid, UserID: user, Role: role}, nil
}

func (r *UserRepository) ListMembers(_ context.Context, pid domain.PortfolioID) ([]domain.User, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := []domain.User{}
	for id := range r.memberships[pid] {
		out = append(out, r.users[id])
	}
	slices.SortFunc(out, func(a, b domain.User) int { return cmp.Compare(a.Email, b.Email) })
	return out, nil
}

// ---- Sessions ---------------------------------------------------------------------------

type AdminSessionRepository struct {
	mu       sync.Mutex
	sessions map[string]domain.AdminSession
}

var _ app.AdminSessionRepository = (*AdminSessionRepository)(nil)

func NewAdminSessionRepository() *AdminSessionRepository {
	return &AdminSessionRepository{sessions: map[string]domain.AdminSession{}}
}

func (r *AdminSessionRepository) Create(_ context.Context, s domain.AdminSession) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, dup := r.sessions[s.IDHash]; dup {
		return errors.New("session already exists")
	}
	r.sessions[s.IDHash] = s
	return nil
}

func (r *AdminSessionRepository) Find(_ context.Context, idHash string) (domain.AdminSession, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if s, ok := r.sessions[idHash]; ok {
		return s, nil
	}
	return domain.AdminSession{}, app.ErrSessionNotFound
}

func (r *AdminSessionRepository) Touch(_ context.Context, idHash string, at time.Time) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if s, ok := r.sessions[idHash]; ok {
		s.LastSeenAt = at
		r.sessions[idHash] = s
	}
	return nil
}

func (r *AdminSessionRepository) Delete(_ context.Context, idHash string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(r.sessions, idHash)
	return nil
}

func (r *AdminSessionRepository) DeleteForUser(_ context.Context, user domain.UserID, keep string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	for h, s := range r.sessions {
		if s.UserID == user && h != keep {
			delete(r.sessions, h)
		}
	}
	return nil
}

func (r *AdminSessionRepository) DeleteExpired(_ context.Context, before time.Time) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	for h, s := range r.sessions {
		if !s.ExpiresAt.After(before) {
			delete(r.sessions, h)
		}
	}
	return nil
}

// Len returns the number of sessions (tests).
func (r *AdminSessionRepository) Len() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.sessions)
}

// ---- Attempt limit ----

type LoginThrottle struct {
	mu       sync.Mutex
	failures map[string][]attempt
	next     int64
}

type attempt struct {
	id int64
	at time.Time
}

var _ app.LoginThrottle = (*LoginThrottle)(nil)

func NewLoginThrottle() *LoginThrottle { return &LoginThrottle{failures: map[string][]attempt{}} }

func throttleKey(pid domain.PortfolioID, key string) string { return string(pid) + "\x00" + key }

func (r *LoginThrottle) RecordFailure(_ context.Context, pid domain.PortfolioID, key string, at time.Time) (int64, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	k := throttleKey(pid, key)
	r.next++
	r.failures[k] = append(r.failures[k], attempt{r.next, at})
	return r.next, nil
}

func (r *LoginThrottle) Forget(_ context.Context, pid domain.PortfolioID, id int64) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	prefix := string(pid) + "\x00"
	for k, list := range r.failures {
		if strings.HasPrefix(k, prefix) {
			r.failures[k] = slices.DeleteFunc(list, func(a attempt) bool { return a.id == id })
		}
	}
	return nil
}

func (r *LoginThrottle) CountFailures(_ context.Context, pid domain.PortfolioID, key string, since time.Time) (int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	n := 0
	for _, a := range r.failures[throttleKey(pid, key)] {
		if a.at.After(since) {
			n++
		}
	}
	return n, nil
}

func (r *LoginThrottle) Clear(_ context.Context, pid domain.PortfolioID, key string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(r.failures, throttleKey(pid, key))
	return nil
}

func (r *LoginThrottle) DeleteBefore(_ context.Context, before time.Time) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	for k, list := range r.failures {
		list = slices.DeleteFunc(list, func(a attempt) bool { return a.at.Before(before) })
		if len(list) == 0 {
			delete(r.failures, k)
		} else {
			r.failures[k] = list
		}
	}
	return nil
}

// ---- Password hashing ----

// PasswordHasher is a fast hash (salted SHA-256), for tests only: the server uses the argon2id
// adapter.
type PasswordHasher struct{}

var _ app.PasswordHasher = PasswordHasher{}

func (PasswordHasher) Hash(password string) (string, error) {
	salt := rand.Text()
	sum := sha256.Sum256([]byte(salt + password))
	return "$memory$" + salt + "$" + hex.EncodeToString(sum[:]), nil
}

func (PasswordHasher) Verify(hash, password string) (bool, error) {
	parts := strings.Split(hash, "$")
	if len(parts) != 4 || parts[1] != "memory" {
		return false, errors.New("unreadable password hash")
	}
	sum := sha256.Sum256([]byte(parts[2] + password))
	return subtle.ConstantTimeCompare([]byte(hex.EncodeToString(sum[:])), []byte(parts[3])) == 1, nil
}
