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

// PortfolioRepository implements app.PortfolioRepository.
type PortfolioRepository struct{ Pool *pgxpool.Pool }

var _ app.PortfolioRepository = PortfolioRepository{}

const selectPortfolio = `SELECT id, slug, name, hostnames, settings, created_at FROM portfolios `

func (r PortfolioRepository) findOne(ctx context.Context, where string, args ...any) (domain.Portfolio, error) {
	return scanPortfolio(r.Pool.QueryRow(ctx, selectPortfolio+where, args...))
}

func scanPortfolio(row pgx.Row) (domain.Portfolio, error) {
	var p domain.Portfolio
	var settings []byte
	err := row.Scan(&p.ID, &p.Slug, &p.Name, &p.Hostnames, &settings, &p.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.Portfolio{}, app.ErrPortfolioNotFound
	}
	if err != nil {
		return domain.Portfolio{}, err
	}
	if err := json.Unmarshal(settings, &p.Settings); err != nil {
		return domain.Portfolio{}, fmt.Errorf("settings of portfolio %s: %w", p.Slug, err)
	}
	// Invalid settings in the database fall back to the default values rather than breaking the
	// site.
	if normalized, err := p.Settings.Normalize(); err == nil {
		p.Settings = normalized
	} else {
		p.Settings, _ = domain.PortfolioSettings{}.Normalize()
	}
	return p, nil
}

func (r PortfolioRepository) SaveSettings(ctx context.Context, id domain.PortfolioID, s domain.PortfolioSettings) error {
	data, err := json.Marshal(s)
	if err != nil {
		return err
	}
	tag, err := r.Pool.Exec(ctx, "UPDATE portfolios SET settings = $2 WHERE id = $1", id, data)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return app.ErrPortfolioNotFound
	}
	return nil
}

// SaveIdentity checks, with a lock held, that no other portfolio uses these hostnames, like Create.
func (r PortfolioRepository) SaveIdentity(ctx context.Context, id domain.PortfolioID, name string, hostnames []string) error {
	if hostnames == nil {
		hostnames = []string{}
	}
	return pgx.BeginFunc(ctx, r.Pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "LOCK TABLE portfolios IN SHARE ROW EXCLUSIVE MODE"); err != nil {
			return err
		}
		var taken bool
		err := tx.QueryRow(ctx, "SELECT EXISTS (SELECT 1 FROM portfolios WHERE id <> $1 AND hostnames && $2)", id, hostnames).Scan(&taken)
		if err != nil {
			return err
		}
		if taken {
			return fmt.Errorf("hostname already used: %w", app.ErrDuplicatePortfolio)
		}
		tag, err := tx.Exec(ctx, "UPDATE portfolios SET name = $2, hostnames = $3 WHERE id = $1", id, name, hostnames)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return app.ErrPortfolioNotFound
		}
		return nil
	})
}

func (r PortfolioRepository) FindByID(ctx context.Context, id domain.PortfolioID) (domain.Portfolio, error) {
	return r.findOne(ctx, "WHERE id = $1", id)
}

func (r PortfolioRepository) FindByHostname(ctx context.Context, hostname string) (domain.Portfolio, error) {
	return r.findOne(ctx, "WHERE hostnames @> ARRAY[$1]::text[] LIMIT 1", hostname)
}

func (r PortfolioRepository) FindBySlug(ctx context.Context, slug string) (domain.Portfolio, error) {
	return r.findOne(ctx, "WHERE slug = $1", slug)
}

func (r PortfolioRepository) Count(ctx context.Context) (int, error) {
	var n int
	err := r.Pool.QueryRow(ctx, "SELECT count(*) FROM portfolios").Scan(&n)
	return n, err
}

func (r PortfolioRepository) First(ctx context.Context) (domain.Portfolio, error) {
	return r.findOne(ctx, "ORDER BY created_at, id LIMIT 1")
}

func (r PortfolioRepository) List(ctx context.Context) ([]domain.Portfolio, error) {
	rows, err := r.Pool.Query(ctx, selectPortfolio+"ORDER BY created_at, id")
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (domain.Portfolio, error) { return scanPortfolio(row) })
}

func (r PortfolioRepository) Delete(ctx context.Context, id domain.PortfolioID) error {
	tag, err := r.Pool.Exec(ctx, "DELETE FROM portfolios WHERE id = $1", id)
	if isForeignKeyViolation(err) {
		return app.ErrPortfolioInUse
	}
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return app.ErrPortfolioNotFound
	}
	return nil
}

// Create checks, with a lock held, that no other portfolio uses its hostnames: a unique index does
// not apply to the elements of an array.
func (r PortfolioRepository) Create(ctx context.Context, p domain.Portfolio) error {
	return pgx.BeginFunc(ctx, r.Pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "LOCK TABLE portfolios IN SHARE ROW EXCLUSIVE MODE"); err != nil {
			return err
		}
		if len(p.Hostnames) > 0 {
			var taken bool
			err := tx.QueryRow(ctx, "SELECT EXISTS (SELECT 1 FROM portfolios WHERE hostnames && $1)", p.Hostnames).Scan(&taken)
			if err != nil {
				return err
			}
			if taken {
				return fmt.Errorf("hostname already used: %w", app.ErrDuplicatePortfolio)
			}
		}
		settings, err := json.Marshal(p.Settings)
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx,
			"INSERT INTO portfolios (id, slug, name, hostnames, settings, created_at) VALUES ($1, $2, $3, $4, $5, $6)",
			p.ID, p.Slug, p.Name, p.Hostnames, settings, p.CreatedAt)
		if isUniqueViolation(err) {
			return fmt.Errorf("%s: %w", p.Slug, app.ErrDuplicatePortfolio)
		}
		return err
	})
}
