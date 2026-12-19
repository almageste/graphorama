package postgres

import (
	"context"
	"errors"
	"fmt"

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
