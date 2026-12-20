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

// TagSuggestionRepository stores the AI tag suggestions (tag_suggestions table).
type TagSuggestionRepository struct{ Pool *pgxpool.Pool }

var _ app.TagSuggestionRepository = TagSuggestionRepository{}

const suggestionColumns = `id, portfolio_id, photo_id, label, COALESCE(existing_tag_id::text, ''), confidence::float8,
	provider, model, status, created_at, decided_at`

func scanSuggestion(row pgx.Row) (domain.TagSuggestion, error) {
	var s domain.TagSuggestion
	err := row.Scan(&s.ID, &s.PortfolioID, &s.PhotoID, &s.Label, &s.ExistingTagID, &s.Confidence,
		&s.Provider, &s.Model, &s.Status, &s.CreatedAt, &s.DecidedAt)
	s.CreatedAt = s.CreatedAt.UTC()
	if s.DecidedAt != nil {
		at := s.DecidedAt.UTC()
		s.DecidedAt = &at
	}
	return s, err
}

func nilIfEmpty(s string) any {
	if s == "" {
		return nil
	}
	return s
}

// Record inserts or updates each suggestion. The WHERE clause of the upsert protects the
// suggestions already reviewed: they never go back to pending (F-37).
func (r TagSuggestionRepository) Record(ctx context.Context, pid domain.PortfolioID, in []domain.TagSuggestion) ([]domain.TagSuggestion, error) {
	tx, err := r.Pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx) //nolint:errcheck // no effect after Commit
	var out []domain.TagSuggestion
	for _, s := range in {
		if s.PortfolioID != pid || !isUUID(string(s.PhotoID)) {
			return nil, fmt.Errorf("photo %s: %w", s.PhotoID, app.ErrPhotoNotFound)
		}
		saved, err := scanSuggestion(tx.QueryRow(ctx, `
			INSERT INTO tag_suggestions (id, portfolio_id, photo_id, label, existing_tag_id, confidence, provider, model,
				status, created_at, decided_at)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11)
			ON CONFLICT (portfolio_id, photo_id, label) DO UPDATE SET
				existing_tag_id = EXCLUDED.existing_tag_id, confidence = EXCLUDED.confidence,
				provider = EXCLUDED.provider, model = EXCLUDED.model, status = EXCLUDED.status,
				decided_at = EXCLUDED.decided_at
			WHERE tag_suggestions.status = 'pending'
			RETURNING `+suggestionColumns,
			s.ID, pid, s.PhotoID, s.Label, nilIfEmpty(string(s.ExistingTagID)), s.Confidence, s.Provider, s.Model,
			s.Status, s.CreatedAt, s.DecidedAt))
		switch {
		case errors.Is(err, pgx.ErrNoRows):
			continue // already reviewed
		case isForeignKeyViolation(err):
			return nil, fmt.Errorf("photo %s: %w", s.PhotoID, app.ErrPhotoNotFound)
		case err != nil:
			return nil, err
		}
		out = append(out, saved)
	}
	return out, tx.Commit(ctx)
}

func (r TagSuggestionRepository) ListByPhoto(ctx context.Context, pid domain.PortfolioID, photo domain.PhotoID) ([]domain.TagSuggestion, error) {
	if !isUUID(string(photo)) {
		return nil, nil
	}
	rows, err := r.Pool.Query(ctx, `SELECT `+suggestionColumns+` FROM tag_suggestions
		WHERE portfolio_id = $1 AND photo_id = $2 ORDER BY confidence DESC, label`, pid, photo)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []domain.TagSuggestion
	for rows.Next() {
		s, err := scanSuggestion(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

func (r TagSuggestionRepository) list(ctx context.Context, sql string, args ...any) ([]domain.TagSuggestion, error) {
	rows, err := r.Pool.Query(ctx, sql, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []domain.TagSuggestion
	for rows.Next() {
		s, err := scanSuggestion(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

func (r TagSuggestionRepository) ListPending(ctx context.Context, pid domain.PortfolioID) ([]domain.TagSuggestion, error) {
	return r.list(ctx, `SELECT `+suggestionColumns+` FROM tag_suggestions
		WHERE portfolio_id = $1 AND status = 'pending' ORDER BY photo_id, confidence DESC, label`, pid)
}

func (r TagSuggestionRepository) FindByID(ctx context.Context, pid domain.PortfolioID, id domain.TagSuggestionID) (domain.TagSuggestion, error) {
	if !isUUID(string(id)) {
		return domain.TagSuggestion{}, app.ErrSuggestionNotFound
	}
	s, err := scanSuggestion(r.Pool.QueryRow(ctx, `SELECT `+suggestionColumns+` FROM tag_suggestions
		WHERE portfolio_id = $1 AND id = $2`, pid, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.TagSuggestion{}, app.ErrSuggestionNotFound
	}
	return s, err
}

// Decide only touches a pending suggestion: two simultaneous reviews do not overwrite each other.
func (r TagSuggestionRepository) Decide(ctx context.Context, pid domain.PortfolioID, id domain.TagSuggestionID, status domain.SuggestionStatus, tag domain.TagID, at time.Time) error {
	if status != domain.SuggestionAccepted && status != domain.SuggestionRejected {
		return fmt.Errorf("status %q: %w", status, domain.ErrInvalidSuggestion)
	}
	if !isUUID(string(id)) {
		return app.ErrSuggestionNotFound
	}
	tagArg := nilIfEmpty(string(tag))
	if tagArg != nil && !isUUID(string(tag)) {
		return app.ErrTagNotFound
	}
	ct, err := r.Pool.Exec(ctx, `UPDATE tag_suggestions SET status = $3, decided_at = $4,
			existing_tag_id = COALESCE($5::uuid, existing_tag_id)
		WHERE portfolio_id = $1 AND id = $2 AND status = 'pending'`, pid, id, status, at, tagArg)
	if err != nil {
		return err
	}
	if ct.RowsAffected() == 0 {
		return app.ErrSuggestionNotFound
	}
	return nil
}

func (r TagSuggestionRepository) RetargetTag(ctx context.Context, pid domain.PortfolioID, from, into domain.TagID) error {
	if !isUUID(string(from)) || !isUUID(string(into)) {
		return nil
	}
	_, err := r.Pool.Exec(ctx, `UPDATE tag_suggestions SET existing_tag_id = $3
		WHERE portfolio_id = $1 AND existing_tag_id = $2`, pid, from, into)
	return err
}

func (r TagSuggestionRepository) Stats(ctx context.Context, pid domain.PortfolioID) ([]app.SuggestionStats, error) {
	rows, err := r.Pool.Query(ctx, `SELECT provider, model,
			count(*) FILTER (WHERE status = 'pending'), count(*) FILTER (WHERE status = 'accepted'),
			count(*) FILTER (WHERE status = 'rejected')
		FROM tag_suggestions WHERE portfolio_id = $1 GROUP BY provider, model ORDER BY provider, model`, pid)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []app.SuggestionStats
	for rows.Next() {
		var s app.SuggestionStats
		if err := rows.Scan(&s.Provider, &s.Model, &s.Pending, &s.Accepted, &s.Rejected); err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}
