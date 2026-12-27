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

// PaymentAccountRepository stores the payment accounts (payment_accounts table, F-47).
type PaymentAccountRepository struct{ Pool *pgxpool.Pool }

var _ app.PaymentAccountRepository = PaymentAccountRepository{}

const paymentAccountColumns = `id, portfolio_id, provider, secret_key, webhook_secret, endpoint_ref, key_hint, test_mode, created_at, retired_at`

func scanPaymentAccount(row pgx.Row) (app.PaymentAccount, error) {
	var a app.PaymentAccount
	err := row.Scan(&a.ID, &a.PortfolioID, &a.Provider, &a.SecretKey, &a.WebhookSecret, &a.EndpointRef, &a.KeyHint, &a.TestMode, &a.CreatedAt, &a.RetiredAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return a, app.ErrNoPaymentAccount
	}
	a.CreatedAt, a.RetiredAt = a.CreatedAt.UTC(), utcPtr(a.RetiredAt)
	return a, err
}

const retirePaymentAccount = `UPDATE payment_accounts SET retired_at = $2, secret_key = '' WHERE portfolio_id = $1 AND retired_at IS NULL`

// Activate locks the row of the portfolio: two simultaneous saves follow one another.
func (r PaymentAccountRepository) Activate(ctx context.Context, a app.PaymentAccount) error {
	return pgx.BeginFunc(ctx, r.Pool, func(tx pgx.Tx) error {
		var id string
		err := tx.QueryRow(ctx, `SELECT id FROM portfolios WHERE id = $1 FOR UPDATE`, a.PortfolioID).Scan(&id)
		if errors.Is(err, pgx.ErrNoRows) {
			return app.ErrPortfolioNotFound
		}
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, retirePaymentAccount, a.PortfolioID, a.CreatedAt); err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `INSERT INTO payment_accounts (`+paymentAccountColumns+`) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)`,
			a.ID, a.PortfolioID, a.Provider, a.SecretKey, a.WebhookSecret, a.EndpointRef, a.KeyHint, a.TestMode, a.CreatedAt, a.RetiredAt)
		return err
	})
}

func (r PaymentAccountRepository) Active(ctx context.Context, pid domain.PortfolioID) (app.PaymentAccount, error) {
	if !isUUID(string(pid)) {
		return app.PaymentAccount{}, app.ErrNoPaymentAccount
	}
	return scanPaymentAccount(r.Pool.QueryRow(ctx, `SELECT `+paymentAccountColumns+` FROM payment_accounts WHERE portfolio_id = $1 AND retired_at IS NULL`, pid))
}

func (r PaymentAccountRepository) Find(ctx context.Context, pid domain.PortfolioID, id domain.PaymentAccountID) (app.PaymentAccount, error) {
	if !isUUID(string(pid)) || !isUUID(string(id)) {
		return app.PaymentAccount{}, app.ErrNoPaymentAccount
	}
	return scanPaymentAccount(r.Pool.QueryRow(ctx, `SELECT `+paymentAccountColumns+` FROM payment_accounts WHERE portfolio_id = $1 AND id = $2`, pid, id))
}

func (r PaymentAccountRepository) ReplaceKey(ctx context.Context, pid domain.PortfolioID, id domain.PaymentAccountID, secretKey, hint string) error {
	if !isUUID(string(pid)) || !isUUID(string(id)) {
		return app.ErrNoPaymentAccount
	}
	tag, err := r.Pool.Exec(ctx, `UPDATE payment_accounts SET secret_key = $3, key_hint = $4 WHERE portfolio_id = $1 AND id = $2 AND retired_at IS NULL`,
		pid, id, secretKey, hint)
	if err == nil && tag.RowsAffected() == 0 {
		return app.ErrNoPaymentAccount
	}
	return err
}

func (r PaymentAccountRepository) Retire(ctx context.Context, pid domain.PortfolioID, at time.Time) error {
	if !isUUID(string(pid)) {
		return app.ErrNoPaymentAccount
	}
	tag, err := r.Pool.Exec(ctx, retirePaymentAccount, pid, at)
	if err == nil && tag.RowsAffected() == 0 {
		return app.ErrNoPaymentAccount
	}
	return err
}
