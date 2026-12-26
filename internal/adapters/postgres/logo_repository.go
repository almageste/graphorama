package postgres

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/almageste/graphorama/internal/app"
	"github.com/almageste/graphorama/internal/domain"
)

// LogoRepository implements app.LogoRepository.
type LogoRepository struct{ Pool *pgxpool.Pool }

var _ app.LogoRepository = LogoRepository{}

func (r LogoRepository) Save(ctx context.Context, pid domain.PortfolioID, f app.LogoFile) error {
	_, err := r.Pool.Exec(ctx, "INSERT INTO portfolio_logos (id, portfolio_id, png, width, height, created_at) VALUES ($1, $2, $3, $4, $5, $6)",
		f.Logo.ID, pid, f.PNG, f.Logo.Width, f.Logo.Height, f.CreatedAt)
	if isForeignKeyViolation(err) {
		return app.ErrPortfolioNotFound
	}
	return err
}

func (r LogoRepository) Find(ctx context.Context, pid domain.PortfolioID, id domain.LogoID) (app.LogoFile, error) {
	f := app.LogoFile{Logo: domain.Logo{ID: id}}
	// Compared as text: the identifier comes from an address and may be anything.
	err := r.Pool.QueryRow(ctx, "SELECT png, width, height, created_at FROM portfolio_logos WHERE portfolio_id = $1 AND id::text = $2", pid, id).
		Scan(&f.PNG, &f.Logo.Width, &f.Logo.Height, &f.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return f, app.ErrLogoNotFound
	}
	return f, err
}

func (r LogoRepository) DeleteUnused(ctx context.Context, pid domain.PortfolioID, keep []domain.LogoID, before time.Time) error {
	ids := make([]string, len(keep))
	for i, id := range keep {
		ids[i] = string(id)
	}
	_, err := r.Pool.Exec(ctx, "DELETE FROM portfolio_logos WHERE portfolio_id = $1 AND created_at < $2 AND id::text <> ALL($3)", pid, before, ids)
	return err
}
