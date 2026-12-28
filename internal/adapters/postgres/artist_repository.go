package postgres

import (
	"context"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/almageste/graphorama/internal/app"
	"github.com/almageste/graphorama/internal/domain"
)

// ArtistRepository stores the artists (artists table, F-76).
type ArtistRepository struct{ Pool *pgxpool.Pool }

var _ app.ArtistRepository = ArtistRepository{}

func (r ArtistRepository) Save(ctx context.Context, a domain.Artist) error {
	return pgx.BeginFunc(ctx, r.Pool, func(tx pgx.Tx) error {
		if a.Default {
			if _, err := tx.Exec(ctx, `UPDATE artists SET is_default = false WHERE portfolio_id = $1 AND is_default AND id <> $2`, a.PortfolioID, a.ID); err != nil {
				return err
			}
		}
		ct, err := tx.Exec(ctx, `INSERT INTO artists (id, portfolio_id, name, address, is_default) VALUES ($1, $2, $3, $4, $5)
			ON CONFLICT (id) DO UPDATE SET name = EXCLUDED.name, address = EXCLUDED.address, is_default = EXCLUDED.is_default
			WHERE artists.portfolio_id = EXCLUDED.portfolio_id`, a.ID, a.PortfolioID, a.Name, a.Address, a.Default)
		if err == nil && ct.RowsAffected() == 0 {
			// The identifier already exists in another portfolio.
			return app.ErrArtistNotFound
		}
		return err
	})
}

func (r ArtistRepository) List(ctx context.Context, pid domain.PortfolioID) ([]app.ArtistUsage, error) {
	rows, err := r.Pool.Query(ctx, `SELECT a.id, a.portfolio_id, a.name, a.address, a.is_default,
			(SELECT count(*) FROM photos p WHERE p.portfolio_id = a.portfolio_id AND p.artist_id = a.id)
		FROM artists a WHERE a.portfolio_id = $1 ORDER BY a.is_default DESC, a.name, a.id`, pid)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (app.ArtistUsage, error) {
		var u app.ArtistUsage
		a := &u.Artist
		err := row.Scan(&a.ID, &a.PortfolioID, &a.Name, &a.Address, &a.Default, &u.Photos)
		return u, err
	})
}

func (r ArtistRepository) Delete(ctx context.Context, pid domain.PortfolioID, id domain.ArtistID) error {
	if !isUUID(string(id)) {
		return app.ErrArtistNotFound
	}
	ct, err := r.Pool.Exec(ctx, `DELETE FROM artists WHERE portfolio_id = $1 AND id = $2`, pid, id)
	switch {
	case isForeignKeyViolation(err):
		return app.ErrArtistHasPhotos
	case err != nil:
		return err
	case ct.RowsAffected() == 0:
		return app.ErrArtistNotFound
	}
	return nil
}
