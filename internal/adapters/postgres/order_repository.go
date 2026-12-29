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

const orderColumns = `id, portfolio_id, number, amount_cents, currency, status,
	payment_provider, payment_ref, customer_name, customer_email, shipping_address, coalesce(print_provider_ref, ''),
	created_at, sent_to_lab_at, shipped_at, cancelled_at, admin_notified_at, customer_notified_at, tracking_token, test, shipping_cents`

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
	err := row.Scan(&o.ID, &o.PortfolioID, &o.Number, &o.AmountCents, &o.Currency, &o.Status,
		&o.PaymentProvider, &o.PaymentRef, &o.CustomerName, &o.CustomerEmail, &addr, &o.PrintProviderRef,
		&o.CreatedAt, &o.SentToLabAt, &o.ShippedAt, &o.CancelledAt, &o.AdminNotifiedAt, &o.CustomerNotifiedAt, &o.TrackingToken, &o.Test, &o.ShippingCents)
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
	o.AdminNotifiedAt, o.CustomerNotifiedAt = utcPtr(o.AdminNotifiedAt), utcPtr(o.CustomerNotifiedAt)
	return o, nil
}

// Create numbers the order under an advisory lock specific to the portfolio: two simultaneous
// payments do not get the same number.
func (r OrderRepository) Create(ctx context.Context, o domain.Order) (domain.Order, error) {
	if len(o.Items) == 0 {
		return o, domain.ErrEmptyOrder
	}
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
			INSERT INTO orders (id, portfolio_id, number, amount_cents, currency, status,
				payment_provider, payment_ref, customer_name, customer_email, shipping_address, print_provider_ref, created_at,
				admin_notified_at, customer_notified_at, test, shipping_cents)
			VALUES ($1, $2, (SELECT coalesce(max(number), 0) + 1 FROM orders WHERE portfolio_id = $2), $3, $4, $5,
				$6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16)
			RETURNING `+orderColumns,
			o.ID, o.PortfolioID, o.AmountCents, o.Currency, o.Status,
			o.PaymentProvider, o.PaymentRef, o.CustomerName, o.CustomerEmail, addr, nullIfZero(o.PrintProviderRef), o.CreatedAt,
			o.AdminNotifiedAt, o.CustomerNotifiedAt, o.Test, o.ShippingCents))
		if err != nil {
			return err
		}
		saved.Items = append([]domain.OrderItem(nil), o.Items...)
		for i := range saved.Items {
			it := &saved.Items[i]
			var edition, number, size, artist any
			if it.Edition != nil {
				// The number is given in the same transaction: never a paid order that lost its print.
				e := *it.Edition
				if _, err := changeEdition(ctx, tx, o.PortfolioID, e.ID, func(r *domain.EditionRegister) error { return e.Take(r, o) }); err != nil {
					return err
				}
				it.Edition, edition, number, size, artist = &e, e.ID, nullIfZero(e.Number), e.Size, nullIfZero(e.ArtistID)
			}
			if _, err := tx.Exec(ctx, `INSERT INTO order_items (portfolio_id, order_id, position, photo_id, product_id, quantity,
				unit_amount_cents, photo_title, product_label, edition_id, edition_number, edition_size, artist_id)
				VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13)`,
				o.PortfolioID, o.ID, i, nullIfZero(it.PhotoID), it.ProductID, it.Quantity, it.UnitAmountCents, it.PhotoTitle, it.ProductLabel, edition, number, size, artist); err != nil {
				return err
			}
		}
		return nil
	})
	switch {
	case isUniqueViolation(err):
		return o, fmt.Errorf("%s %s: %w", o.PaymentProvider, o.PaymentRef, app.ErrDuplicateOrder)
	case isForeignKeyViolation(err):
		return o, fmt.Errorf("order: %w", app.ErrPhotoNotFound)
	}
	return saved, err
}

// withItems completes the orders with their items, in one query.
func (r OrderRepository) withItems(ctx context.Context, pid domain.PortfolioID, orders []domain.Order) ([]domain.Order, error) {
	if len(orders) == 0 {
		return orders, nil
	}
	ids := make([]string, len(orders))
	index := map[domain.OrderID]int{}
	for i, o := range orders {
		ids[i], index[o.ID] = string(o.ID), i
	}
	rows, err := r.Pool.Query(ctx, `SELECT order_id, coalesce(photo_id::text, ''), product_id, quantity, unit_amount_cents, photo_title, product_label,
		coalesce(edition_id::text, ''), coalesce(edition_number, 0), coalesce(edition_size, 0), coalesce(artist_id::text, '')
		FROM order_items WHERE portfolio_id = $1 AND order_id = ANY($2::uuid[]) ORDER BY order_id, position`, pid, ids)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id domain.OrderID
		var it domain.OrderItem
		var e domain.OrderEdition
		if err := rows.Scan(&id, &it.PhotoID, &it.ProductID, &it.Quantity, &it.UnitAmountCents, &it.PhotoTitle, &it.ProductLabel,
			&e.ID, &e.Number, &e.Size, &e.ArtistID); err != nil {
			return nil, err
		}
		if e.ID != "" {
			it.Edition = &e
		}
		if i, ok := index[id]; ok {
			orders[i].Items = append(orders[i].Items, it)
		}
	}
	return orders, rows.Err()
}

func (r OrderRepository) one(ctx context.Context, pid domain.PortfolioID, o domain.Order, err error) (domain.Order, error) {
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.Order{}, app.ErrOrderNotFound
	}
	if err != nil {
		return o, err
	}
	out, err := r.withItems(ctx, pid, []domain.Order{o})
	if err != nil {
		return o, err
	}
	return out[0], nil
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
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rows.Close()
	return r.withItems(ctx, pid, out)
}

func (r OrderRepository) FindByID(ctx context.Context, pid domain.PortfolioID, id domain.OrderID) (domain.Order, error) {
	if !isUUID(string(id)) {
		return domain.Order{}, app.ErrOrderNotFound
	}
	o, err := scanOrder(r.Pool.QueryRow(ctx, `SELECT `+orderColumns+` FROM orders WHERE portfolio_id = $1 AND id = $2`, pid, id))
	return r.one(ctx, pid, o, err)
}

func (r OrderRepository) FindByPayment(ctx context.Context, pid domain.PortfolioID, provider, ref string) (domain.Order, error) {
	if !isUUID(string(pid)) {
		return domain.Order{}, app.ErrOrderNotFound
	}
	o, err := scanOrder(r.Pool.QueryRow(ctx, `SELECT `+orderColumns+` FROM orders
		WHERE portfolio_id = $1 AND payment_provider = $2 AND payment_ref = $3`, pid, provider, ref))
	return r.one(ctx, pid, o, err)
}

func (r OrderRepository) FindByTracking(ctx context.Context, pid domain.PortfolioID, token string) (domain.Order, error) {
	if !isUUID(string(pid)) || token == "" {
		return domain.Order{}, app.ErrOrderNotFound
	}
	o, err := scanOrder(r.Pool.QueryRow(ctx, `SELECT `+orderColumns+` FROM orders WHERE portfolio_id = $1 AND tracking_token = $2`, pid, token))
	return r.one(ctx, pid, o, err)
}

func (r OrderRepository) MarkNotified(ctx context.Context, pid domain.PortfolioID, id domain.OrderID, to domain.OrderRecipient, at time.Time) error {
	if !isUUID(string(pid)) || !isUUID(string(id)) {
		return app.ErrOrderNotFound
	}
	column := "customer_notified_at"
	if to == domain.RecipientAdmin {
		column = "admin_notified_at"
	}
	ct, err := r.Pool.Exec(ctx, `UPDATE orders SET `+column+` = $3 WHERE portfolio_id = $1 AND id = $2`, pid, id, at.UTC())
	if err == nil && ct.RowsAffected() == 0 {
		err = app.ErrOrderNotFound
	}
	return err
}

func notifyColumns(to domain.OrderRecipient) (sent, claimed string) {
	if to == domain.RecipientAdmin {
		return "admin_notified_at", "admin_notify_claimed_at"
	}
	return "customer_notified_at", "customer_notify_claimed_at"
}

func (r OrderRepository) ClaimNotification(ctx context.Context, pid domain.PortfolioID, id domain.OrderID, to domain.OrderRecipient, at, staleBefore time.Time) (bool, error) {
	if !isUUID(string(pid)) || !isUUID(string(id)) {
		return false, app.ErrOrderNotFound
	}
	sent, claimed := notifyColumns(to)
	// A single statement: PostgreSQL locks the row, the second simultaneous query reads the updated
	// row again and does not claim it.
	ct, err := r.Pool.Exec(ctx, `UPDATE orders SET `+claimed+` = $3
		WHERE portfolio_id = $1 AND id = $2 AND `+sent+` IS NULL AND (`+claimed+` IS NULL OR `+claimed+` < $4)`,
		pid, id, at.UTC(), staleBefore.UTC())
	if err != nil {
		return false, err
	}
	if ct.RowsAffected() == 1 {
		return true, nil
	}
	if _, err := r.FindByID(ctx, pid, id); err != nil {
		return false, err
	}
	return false, nil
}

func (r OrderRepository) HoldForCheckout(ctx context.Context, pid domain.PortfolioID, photo domain.PhotoID, product domain.ProductID, until time.Time) error {
	if photo != "" && !isUUID(string(photo)) {
		return app.ErrPhotoNotFound
	}
	if !isUUID(string(product)) {
		return app.ErrProductNotFound
	}
	_, err := r.Pool.Exec(ctx, `INSERT INTO checkout_holds (portfolio_id, photo_id, product_id, expires_at) VALUES ($1, $2, $3, $4)
		ON CONFLICT (portfolio_id, photo_id, product_id) DO UPDATE SET expires_at = greatest(checkout_holds.expires_at, excluded.expires_at)`,
		pid, nullIfZero(photo), product, until.UTC())
	if isForeignKeyViolation(err) {
		if c := foreignKeyConstraint(err); c == "checkout_holds_product_id_portfolio_id_fkey" {
			return app.ErrProductNotFound
		}
		return app.ErrPhotoNotFound
	}
	return err
}

func (r OrderRepository) ReleaseNotification(ctx context.Context, pid domain.PortfolioID, id domain.OrderID, to domain.OrderRecipient) error {
	if !isUUID(string(pid)) || !isUUID(string(id)) {
		return app.ErrOrderNotFound
	}
	sent, claimed := notifyColumns(to)
	ct, err := r.Pool.Exec(ctx, `UPDATE orders SET `+claimed+` = NULL WHERE portfolio_id = $1 AND id = $2 AND `+sent+` IS NULL`, pid, id)
	if err != nil {
		return err
	}
	if ct.RowsAffected() == 0 {
		_, err = r.FindByID(ctx, pid, id)
	}
	return err
}

func (r OrderRepository) UpdateShipping(ctx context.Context, pid domain.PortfolioID, id domain.OrderID, a domain.Address) error {
	if !isUUID(string(pid)) || !isUUID(string(id)) {
		return app.ErrOrderNotFound
	}
	ct, err := r.Pool.Exec(ctx, `UPDATE orders SET shipping_address = $3 WHERE portfolio_id = $1 AND id = $2 AND status = 'paid'`, pid, id, a)
	if err != nil {
		return err
	}
	if ct.RowsAffected() == 0 {
		if _, err := r.FindByID(ctx, pid, id); err != nil {
			return err
		}
		return app.ErrOrderChanged
	}
	return nil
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
