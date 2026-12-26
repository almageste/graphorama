package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/almageste/graphorama/internal/app"
	"github.com/almageste/graphorama/internal/domain"
)

// AppearanceRepository implements app.AppearanceRepository.
type AppearanceRepository struct{ Pool *pgxpool.Pool }

var _ app.AppearanceRepository = AppearanceRepository{}

func (r AppearanceRepository) Versions(ctx context.Context, pid domain.PortfolioID) (domain.AppearanceVersions, error) {
	var v domain.AppearanceVersions
	var draft, previous []byte
	err := r.Pool.QueryRow(ctx, "SELECT draft, previous FROM portfolio_appearances WHERE portfolio_id = $1", pid).Scan(&draft, &previous)
	if errors.Is(err, pgx.ErrNoRows) {
		return v, nil
	}
	if err != nil {
		return v, err
	}
	for _, x := range []struct {
		data []byte
		to   **domain.Appearance
	}{{draft, &v.Draft}, {previous, &v.Previous}} {
		if x.data == nil {
			continue
		}
		if err := json.Unmarshal(x.data, x.to); err != nil {
			return v, fmt.Errorf("appearance of portfolio %s: %w", pid, err)
		}
	}
	return v, nil
}

func (r AppearanceRepository) SaveDraft(ctx context.Context, pid domain.PortfolioID, draft *domain.Appearance) error {
	var data []byte
	if draft != nil {
		var err error
		if data, err = json.Marshal(draft); err != nil {
			return err
		}
	}
	_, err := r.Pool.Exec(ctx, `INSERT INTO portfolio_appearances (portfolio_id, draft) VALUES ($1, $2)
		ON CONFLICT (portfolio_id) DO UPDATE SET draft = EXCLUDED.draft, updated_at = now()`, pid, data)
	if isForeignKeyViolation(err) {
		return app.ErrPortfolioNotFound
	}
	return err
}

func (r AppearanceRepository) Publish(ctx context.Context, p domain.Portfolio, previous domain.Appearance, draft *domain.Appearance) error {
	settings, err := json.Marshal(p.Settings)
	if err != nil {
		return err
	}
	old, err := json.Marshal(previous)
	if err != nil {
		return err
	}
	var next []byte
	if draft != nil {
		if next, err = json.Marshal(draft); err != nil {
			return err
		}
	}
	return pgx.BeginFunc(ctx, r.Pool, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, "UPDATE portfolios SET name = $2, settings = $3 WHERE id = $1", p.ID, p.Name, settings)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return app.ErrPortfolioNotFound
		}
		_, err = tx.Exec(ctx, `INSERT INTO portfolio_appearances (portfolio_id, previous, draft) VALUES ($1, $2, $3)
			ON CONFLICT (portfolio_id) DO UPDATE SET draft = EXCLUDED.draft, previous = EXCLUDED.previous, updated_at = now()`, p.ID, old, next)
		return err
	})
}
