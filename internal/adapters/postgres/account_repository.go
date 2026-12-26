package postgres

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/almageste/graphorama/internal/app"
	"github.com/almageste/graphorama/internal/domain"
)

// UserRepository stores the admin accounts and their memberships (F-30).
type UserRepository struct{ Pool *pgxpool.Pool }

var _ app.UserRepository = UserRepository{}

const selectUser = `SELECT id, email, password_hash, coalesce(totp_secret, ''), totp_last_step, created_at FROM users `

func scanUser(row pgx.Row) (domain.User, error) {
	var u domain.User
	err := row.Scan(&u.ID, &u.Email, &u.PasswordHash, &u.TOTPSecret, &u.TOTPLastStep, &u.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.User{}, app.ErrUserNotFound
	}
	u.CreatedAt = u.CreatedAt.UTC()
	return u, err
}

func (r UserRepository) Create(ctx context.Context, u domain.User) error {
	_, err := r.Pool.Exec(ctx, `INSERT INTO users (id, email, password_hash, totp_secret, created_at) VALUES ($1, $2, $3, nullif($4, ''), $5)`,
		u.ID, u.Email, u.PasswordHash, u.TOTPSecret, u.CreatedAt)
	if isUniqueViolation(err) {
		return fmt.Errorf("%s: %w", u.Email, app.ErrDuplicateUser)
	}
	return err
}

func (r UserRepository) FindByEmail(ctx context.Context, email string) (domain.User, error) {
	return scanUser(r.Pool.QueryRow(ctx, selectUser+`WHERE email = $1`, email))
}

func (r UserRepository) FindByID(ctx context.Context, id domain.UserID) (domain.User, error) {
	if !isUUID(string(id)) {
		return domain.User{}, app.ErrUserNotFound
	}
	return scanUser(r.Pool.QueryRow(ctx, selectUser+`WHERE id = $1`, id))
}

func (r UserRepository) exec(ctx context.Context, id domain.UserID, sql string, args ...any) error {
	if !isUUID(string(id)) {
		return app.ErrUserNotFound
	}
	tag, err := r.Pool.Exec(ctx, sql, append([]any{id}, args...)...)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return app.ErrUserNotFound
	}
	return nil
}

func (r UserRepository) SetPassword(ctx context.Context, id domain.UserID, hash string) error {
	return r.exec(ctx, id, `UPDATE users SET password_hash = $2 WHERE id = $1`, hash)
}

func (r UserRepository) SetTOTPSecret(ctx context.Context, id domain.UserID, secret string) error {
	return r.exec(ctx, id, `UPDATE users SET totp_secret = nullif($2, ''), totp_last_step = 0,
		rescue_code_hash = NULL, rescue_expires_at = NULL WHERE id = $1`, secret)
}

func (r UserRepository) TOTPSecrets(ctx context.Context) (map[domain.UserID]string, error) {
	rows, err := r.Pool.Query(ctx, `SELECT id, totp_secret FROM users WHERE totp_secret IS NOT NULL`)
	if err != nil {
		return nil, err
	}
	out := map[domain.UserID]string{}
	var id, secret string
	_, err = pgx.ForEachRow(rows, []any{&id, &secret}, func() error {
		out[domain.UserID(id)] = secret
		return nil
	})
	return out, err
}

func (r UserRepository) ReplaceTOTPSecret(ctx context.Context, id domain.UserID, old, value string) error {
	if !isUUID(string(id)) {
		return nil
	}
	_, err := r.Pool.Exec(ctx, `UPDATE users SET totp_secret = $3 WHERE id = $1 AND totp_secret = $2`, id, old, value)
	return err
}

func (r UserRepository) UseTOTPStep(ctx context.Context, id domain.UserID, step int64) (bool, error) {
	if !isUUID(string(id)) {
		return false, app.ErrUserNotFound
	}
	// Condition within the update: two simultaneous sign-ins with the same code cannot both
	// succeed.
	tag, err := r.Pool.Exec(ctx, `UPDATE users SET totp_last_step = $2 WHERE id = $1 AND totp_last_step < $2`, id, step)
	if err != nil {
		return false, err
	}
	return tag.RowsAffected() == 1, nil
}

func (r UserRepository) SetRescueCode(ctx context.Context, id domain.UserID, hash string, expires time.Time) error {
	return r.exec(ctx, id, `UPDATE users SET rescue_code_hash = $2, rescue_expires_at = $3, rescue_tries = 0 WHERE id = $1`, hash, expires)
}

func (r UserRepository) TryRescueCode(ctx context.Context, id domain.UserID, now time.Time, maxTries int) (string, error) {
	if !isUUID(string(id)) {
		return "", nil
	}
	// Condition within the update: simultaneous tries are counted one by one.
	var hash string
	err := r.Pool.QueryRow(ctx, `UPDATE users SET rescue_tries = rescue_tries + 1
		WHERE id = $1 AND rescue_code_hash IS NOT NULL AND rescue_expires_at > $2 AND rescue_tries < $3
		RETURNING rescue_code_hash`, id, now, maxTries).Scan(&hash)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil
	}
	return hash, err
}

func (r UserRepository) UseRescueCode(ctx context.Context, id domain.UserID, hash string) (bool, error) {
	if !isUUID(string(id)) {
		return false, nil
	}
	tag, err := r.Pool.Exec(ctx, `UPDATE users SET rescue_code_hash = NULL, rescue_expires_at = NULL WHERE id = $1 AND rescue_code_hash = $2`, id, hash)
	if err != nil {
		return false, err
	}
	return tag.RowsAffected() == 1, nil
}

func (r UserRepository) Delete(ctx context.Context, id domain.UserID) error {
	return r.exec(ctx, id, `DELETE FROM users WHERE id = $1`)
}

func (r UserRepository) AddMembership(ctx context.Context, m domain.Membership) error {
	_, err := r.Pool.Exec(ctx, `INSERT INTO memberships (portfolio_id, user_id, role) VALUES ($1, $2, $3)
		ON CONFLICT (portfolio_id, user_id) DO UPDATE SET role = excluded.role`, m.PortfolioID, m.UserID, m.Role)
	if isForeignKeyViolation(err) {
		return fmt.Errorf("membership: %w", app.ErrUserNotFound)
	}
	return err
}

func (r UserRepository) RemoveMembership(ctx context.Context, pid domain.PortfolioID, user domain.UserID) error {
	return r.exec(ctx, user, `DELETE FROM memberships WHERE user_id = $1 AND portfolio_id = $2`, pid)
}

func (r UserRepository) Memberships(ctx context.Context, user domain.UserID) ([]domain.Membership, error) {
	if !isUUID(string(user)) {
		return []domain.Membership{}, nil
	}
	rows, err := r.Pool.Query(ctx, `SELECT portfolio_id, user_id, role FROM memberships WHERE user_id = $1`, user)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (domain.Membership, error) {
		var m domain.Membership
		err := row.Scan(&m.PortfolioID, &m.UserID, &m.Role)
		return m, err
	})
}

func (r UserRepository) MembershipOf(ctx context.Context, pid domain.PortfolioID, user domain.UserID) (domain.Membership, error) {
	if !isUUID(string(user)) {
		return domain.Membership{}, app.ErrUserNotFound
	}
	m := domain.Membership{PortfolioID: pid, UserID: user}
	err := r.Pool.QueryRow(ctx, `SELECT role FROM memberships WHERE portfolio_id = $1 AND user_id = $2`, pid, user).Scan(&m.Role)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.Membership{}, app.ErrUserNotFound
	}
	return m, err
}

func (r UserRepository) ListMembers(ctx context.Context, pid domain.PortfolioID) ([]domain.User, error) {
	rows, err := r.Pool.Query(ctx, `SELECT u.id, u.email, u.password_hash, coalesce(u.totp_secret, ''), u.totp_last_step, u.created_at
		FROM users u JOIN memberships m ON m.user_id = u.id WHERE m.portfolio_id = $1 ORDER BY u.email`, pid)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.User{}
	for rows.Next() {
		u, err := scanUser(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, u)
	}
	return out, rows.Err()
}

// AdminSessionRepository stores the admin sessions (S-03).
type AdminSessionRepository struct{ Pool *pgxpool.Pool }

var _ app.AdminSessionRepository = AdminSessionRepository{}

func (r AdminSessionRepository) Create(ctx context.Context, s domain.AdminSession) error {
	_, err := r.Pool.Exec(ctx, `INSERT INTO admin_sessions (id_hash, portfolio_id, user_id, csrf_token, state, created_at, last_seen_at, expires_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8)`,
		s.IDHash, s.PortfolioID, s.UserID, s.CSRFToken, s.State, s.CreatedAt, s.LastSeenAt, s.ExpiresAt)
	if isForeignKeyViolation(err) {
		return fmt.Errorf("session: %w", app.ErrUserNotFound)
	}
	return err
}

func (r AdminSessionRepository) Find(ctx context.Context, idHash string) (domain.AdminSession, error) {
	var s domain.AdminSession
	err := r.Pool.QueryRow(ctx, `SELECT id_hash, portfolio_id, user_id, csrf_token, state, created_at, last_seen_at, expires_at
		FROM admin_sessions WHERE id_hash = $1`, idHash).
		Scan(&s.IDHash, &s.PortfolioID, &s.UserID, &s.CSRFToken, &s.State, &s.CreatedAt, &s.LastSeenAt, &s.ExpiresAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.AdminSession{}, app.ErrSessionNotFound
	}
	s.CreatedAt, s.LastSeenAt, s.ExpiresAt = s.CreatedAt.UTC(), s.LastSeenAt.UTC(), s.ExpiresAt.UTC()
	return s, err
}

func (r AdminSessionRepository) Touch(ctx context.Context, idHash string, at time.Time) error {
	_, err := r.Pool.Exec(ctx, `UPDATE admin_sessions SET last_seen_at = $2 WHERE id_hash = $1`, idHash, at)
	return err
}

func (r AdminSessionRepository) Delete(ctx context.Context, idHash string) error {
	_, err := r.Pool.Exec(ctx, `DELETE FROM admin_sessions WHERE id_hash = $1`, idHash)
	return err
}

func (r AdminSessionRepository) DeleteForUser(ctx context.Context, user domain.UserID, keep string) error {
	if !isUUID(string(user)) {
		return nil
	}
	_, err := r.Pool.Exec(ctx, `DELETE FROM admin_sessions WHERE user_id = $1 AND id_hash <> $2`, user, keep)
	return err
}

func (r AdminSessionRepository) DeleteExpired(ctx context.Context, before time.Time) error {
	_, err := r.Pool.Exec(ctx, `DELETE FROM admin_sessions WHERE expires_at <= $1`, before)
	return err
}

// LoginThrottle counts sign-in failures in the database.
type LoginThrottle struct{ Pool *pgxpool.Pool }

var _ app.LoginThrottle = LoginThrottle{}

func (r LoginThrottle) RecordFailure(ctx context.Context, pid domain.PortfolioID, key string, at time.Time) (int64, error) {
	var id int64
	err := r.Pool.QueryRow(ctx, `INSERT INTO login_failures (portfolio_id, key, at) VALUES ($1, $2, $3) RETURNING id`, pid, key, at).Scan(&id)
	return id, err
}

func (r LoginThrottle) Forget(ctx context.Context, pid domain.PortfolioID, id int64) error {
	_, err := r.Pool.Exec(ctx, `DELETE FROM login_failures WHERE portfolio_id = $1 AND id = $2`, pid, id)
	return err
}

func (r LoginThrottle) CountFailures(ctx context.Context, pid domain.PortfolioID, key string, since time.Time) (int, error) {
	var n int
	err := r.Pool.QueryRow(ctx, `SELECT count(*) FROM login_failures WHERE portfolio_id = $1 AND key = $2 AND at > $3`, pid, key, since).Scan(&n)
	return n, err
}

func (r LoginThrottle) Clear(ctx context.Context, pid domain.PortfolioID, key string) error {
	_, err := r.Pool.Exec(ctx, `DELETE FROM login_failures WHERE portfolio_id = $1 AND key = $2`, pid, key)
	return err
}

func (r LoginThrottle) DeleteBefore(ctx context.Context, before time.Time) error {
	_, err := r.Pool.Exec(ctx, `DELETE FROM login_failures WHERE at < $1`, before)
	return err
}
