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

// APITokenRepository stores the API tokens (S-04): hash only.
type APITokenRepository struct{ Pool *pgxpool.Pool }

var _ app.APITokenRepository = APITokenRepository{}

const selectToken = `SELECT id, portfolio_id, coalesce(user_id::text, ''), hash, label, created_at, revoked_at, expires_at, last_used_at FROM api_tokens `

func scanToken(row pgx.Row) (domain.APIToken, error) {
	var t domain.APIToken
	err := row.Scan(&t.ID, &t.PortfolioID, &t.UserID, &t.Hash, &t.Label, &t.CreatedAt, &t.RevokedAt, &t.ExpiresAt, &t.LastUsedAt)
	t.CreatedAt = t.CreatedAt.UTC()
	t.RevokedAt, t.ExpiresAt, t.LastUsedAt = utcPtr(t.RevokedAt), utcPtr(t.ExpiresAt), utcPtr(t.LastUsedAt)
	return t, err
}

func (r APITokenRepository) Create(ctx context.Context, t domain.APIToken) error {
	_, err := r.Pool.Exec(ctx, `INSERT INTO api_tokens (id, portfolio_id, user_id, hash, label, created_at, expires_at) VALUES ($1, $2, nullif($3, '')::uuid, $4, $5, $6, $7)`,
		t.ID, t.PortfolioID, string(t.UserID), t.Hash, t.Label, t.CreatedAt, t.ExpiresAt)
	if isForeignKeyViolation(err) {
		if foreignKeyConstraint(err) == "api_tokens_user_id_fkey" {
			return fmt.Errorf("token %s: %w", t.ID, app.ErrUserNotFound)
		}
		return fmt.Errorf("token %s: %w", t.ID, app.ErrPortfolioNotFound)
	}
	return err
}

func (r APITokenRepository) FindByHash(ctx context.Context, hash string) (domain.APIToken, error) {
	t, err := scanToken(r.Pool.QueryRow(ctx, selectToken+`WHERE hash = $1`, hash))
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.APIToken{}, app.ErrAPITokenNotFound
	}
	return t, err
}

func (r APITokenRepository) List(ctx context.Context, pid domain.PortfolioID) ([]domain.APIToken, error) {
	rows, err := r.Pool.Query(ctx, selectToken+`WHERE portfolio_id = $1 ORDER BY created_at DESC, id`, pid)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.APIToken{}
	for rows.Next() {
		t, err := scanToken(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

func (r APITokenRepository) Revoke(ctx context.Context, pid domain.PortfolioID, id domain.APITokenID, at time.Time) error {
	if !isUUID(string(id)) {
		return app.ErrAPITokenNotFound
	}
	tag, err := r.Pool.Exec(ctx, `UPDATE api_tokens SET revoked_at = coalesce(revoked_at, $3) WHERE portfolio_id = $1 AND id = $2`, pid, id, at)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return app.ErrAPITokenNotFound
	}
	return nil
}

func (r APITokenRepository) RevokeForUser(ctx context.Context, user domain.UserID, pid domain.PortfolioID, at time.Time) error {
	if !isUUID(string(user)) || (pid != "" && !isUUID(string(pid))) {
		return nil
	}
	_, err := r.Pool.Exec(ctx, `UPDATE api_tokens SET revoked_at = $3
		WHERE user_id = $1 AND ($2 = '' OR portfolio_id::text = $2) AND revoked_at IS NULL`, user, string(pid), at)
	return err
}

func (r APITokenRepository) Touch(ctx context.Context, id domain.APITokenID, at time.Time) error {
	if !isUUID(string(id)) {
		return nil
	}
	_, err := r.Pool.Exec(ctx, `UPDATE api_tokens SET last_used_at = $2 WHERE id = $1`, id, at)
	return err
}
