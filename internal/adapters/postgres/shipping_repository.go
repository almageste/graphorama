package postgres

import (
	"context"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/almageste/graphorama/internal/app"
	"github.com/almageste/graphorama/internal/domain"
)

// ShippingGroupRepository stores the shipping groups (shipping_groups table, F-80).
type ShippingGroupRepository struct{ Pool *pgxpool.Pool }

var _ app.ShippingGroupRepository = ShippingGroupRepository{}

func (r ShippingGroupRepository) Save(ctx context.Context, g domain.ShippingGroup) error {
	ct, err := r.Pool.Exec(ctx, `INSERT INTO shipping_groups (id, portfolio_id, name, first_cents, extra_cents, from_cents, from_price_cents)
		VALUES ($1, $2, $3, $4, $5, $6, $7)
		ON CONFLICT (id) DO UPDATE SET name = EXCLUDED.name, first_cents = EXCLUDED.first_cents, extra_cents = EXCLUDED.extra_cents,
			from_cents = EXCLUDED.from_cents, from_price_cents = EXCLUDED.from_price_cents
		WHERE shipping_groups.portfolio_id = EXCLUDED.portfolio_id`,
		g.ID, g.PortfolioID, g.Name, g.Rate.FirstCents, g.Rate.ExtraCents, g.FromCents, g.FromPriceCents)
	if err == nil && ct.RowsAffected() == 0 {
		// The identifier already exists in another portfolio.
		return app.ErrShippingGroupNotFound
	}
	return err
}

func (r ShippingGroupRepository) List(ctx context.Context, pid domain.PortfolioID) ([]app.ShippingGroupUsage, error) {
	rows, err := r.Pool.Query(ctx, `SELECT g.id, g.portfolio_id, g.name, g.first_cents, g.extra_cents, g.from_cents, g.from_price_cents,
			(SELECT count(*) FROM products p WHERE p.portfolio_id = g.portfolio_id AND p.shipping_group_id = g.id)
		FROM shipping_groups g WHERE g.portfolio_id = $1 ORDER BY g.name, g.id`, pid)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (app.ShippingGroupUsage, error) {
		var u app.ShippingGroupUsage
		g := &u.Group
		err := row.Scan(&g.ID, &g.PortfolioID, &g.Name, &g.Rate.FirstCents, &g.Rate.ExtraCents, &g.FromCents, &g.FromPriceCents, &u.Products)
		return u, err
	})
}

func (r ShippingGroupRepository) Delete(ctx context.Context, pid domain.PortfolioID, id domain.ShippingGroupID) error {
	if !isUUID(string(id)) {
		return app.ErrShippingGroupNotFound
	}
	ct, err := r.Pool.Exec(ctx, `DELETE FROM shipping_groups WHERE portfolio_id = $1 AND id = $2`, pid, id)
	switch {
	case isForeignKeyViolation(err):
		return app.ErrShippingGroupUsed
	case err != nil:
		return err
	case ct.RowsAffected() == 0:
		return app.ErrShippingGroupNotFound
	}
	return nil
}
