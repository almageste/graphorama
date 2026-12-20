package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/almageste/graphorama/internal/app"
	"github.com/almageste/graphorama/internal/domain"
)

// OrderRepository stores the orders (orders table, F-35).
type OrderRepository struct{ Pool *pgxpool.Pool }

var _ app.OrderRepository = OrderRepository{}

const orderColumns = `id, portfolio_id, number, photo_id, product_id, quantity, amount_cents, currency, status,
	payment_provider, payment_ref, customer_name, customer_email, shipping_address, coalesce(print_provider_ref, ''),
	created_at, sent_to_lab_at, shipped_at, cancelled_at`

func utcPtr(t *time.Time) *time.Time {
	if t == nil {
		return nil
	}
	u := t.UTC()
	return &u
}

func scanOrder(row pgx.Row) (domain.Order, error) {
	var o domain.Order
	var addr []byte
	err := row.Scan(&o.ID, &o.PortfolioID, &o.Number, &o.PhotoID, &o.ProductID, &o.Quantity, &o.AmountCents, &o.Currency, &o.Status,
		&o.PaymentProvider, &o.PaymentRef, &o.CustomerName, &o.CustomerEmail, &addr, &o.PrintProviderRef,
		&o.CreatedAt, &o.SentToLabAt, &o.ShippedAt, &o.CancelledAt)
	if err != nil {
		return o, err
	}
	if len(addr) > 0 {
		if err := json.Unmarshal(addr, &o.Shipping); err != nil {
			return o, fmt.Errorf("address of order %s: %w", o.ID, err)
		}
	}
	o.CreatedAt = o.CreatedAt.UTC()
	o.SentToLabAt, o.ShippedAt, o.CancelledAt = utcPtr(o.SentToLabAt), utcPtr(o.ShippedAt), utcPtr(o.CancelledAt)
	return o, nil
}

// Create numbers the order under an advisory lock specific to the portfolio: two simultaneous
// payments do not get the same number.
func (r OrderRepository) Create(ctx context.Context, o domain.Order) (domain.Order, error) {
	addr, err := json.Marshal(o.Shipping)
	if err != nil {
		return o, err
	}
	var saved domain.Order
	err = pgx.BeginFunc(ctx, r.Pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('orders:' || $1::text, 0))`, o.PortfolioID); err != nil {
			return err
		}
		saved, err = scanOrder(tx.QueryRow(ctx, `
			INSERT INTO orders (id, portfolio_id, number, photo_id, product_id, quantity, amount_cents, currency, status,
				payment_provider, payment_ref, customer_name, customer_email, shipping_address, print_provider_ref, created_at)
			VALUES ($1, $2, (SELECT coalesce(max(number), 0) + 1 FROM orders WHERE portfolio_id = $2), $3, $4, $5, $6, $7, $8,
				$9, $10, $11, $12, $13, $14, $15)
			RETURNING `+orderColumns,
			o.ID, o.PortfolioID, o.PhotoID, o.ProductID, o.Quantity, o.AmountCents, o.Currency, o.Status,
			o.PaymentProvider, o.PaymentRef, o.CustomerName, o.CustomerEmail, addr, nullIfZero(o.PrintProviderRef), o.CreatedAt))
		return err
	})
	switch {
	case isUniqueViolation(err):
		return o, fmt.Errorf("%s %s: %w", o.PaymentProvider, o.PaymentRef, app.ErrDuplicateOrder)
	case isForeignKeyViolation(err):
		return o, fmt.Errorf("order: %w", app.ErrPhotoNotFound)
	}
	return saved, err
}

func (r OrderRepository) List(ctx context.Context, pid domain.PortfolioID) ([]domain.Order, error) {
	rows, err := r.Pool.Query(ctx, `SELECT `+orderColumns+` FROM orders WHERE portfolio_id = $1 ORDER BY created_at DESC, number DESC`, pid)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []domain.Order
	for rows.Next() {
		o, err := scanOrder(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, o)
	}
	return out, rows.Err()
}

func (r OrderRepository) FindByID(ctx context.Context, pid domain.PortfolioID, id domain.OrderID) (domain.Order, error) {
	if !isUUID(string(id)) {
		return domain.Order{}, app.ErrOrderNotFound
	}
	o, err := scanOrder(r.Pool.QueryRow(ctx, `SELECT `+orderColumns+` FROM orders WHERE portfolio_id = $1 AND id = $2`, pid, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.Order{}, app.ErrOrderNotFound
	}
	return o, err
}

func (r OrderRepository) UpdateStatus(ctx context.Context, o domain.Order, from domain.OrderStatus) error {
	if !isUUID(string(o.ID)) {
		return app.ErrOrderNotFound
	}
	ct, err := r.Pool.Exec(ctx, `UPDATE orders SET status = $3, sent_to_lab_at = $4, shipped_at = $5, cancelled_at = $6
		WHERE portfolio_id = $1 AND id = $2 AND status = $7`,
		o.PortfolioID, o.ID, o.Status, o.SentToLabAt, o.ShippedAt, o.CancelledAt, from)
	if err != nil {
		return err
	}
	if ct.RowsAffected() == 0 {
		if _, err := r.FindByID(ctx, o.PortfolioID, o.ID); err != nil {
			return err
		}
		return app.ErrOrderChanged
	}
	return nil
}
