package postgres

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/almageste/graphorama/internal/app"
	"github.com/almageste/graphorama/internal/domain"
)

// PrintAccountRepository stores the print accounts (print_accounts table, F-43).
type PrintAccountRepository struct{ Pool *pgxpool.Pool }

// PrintRecordRepository stores the printing of the orders (print_jobs table, F-43).
type PrintRecordRepository struct{ Pool *pgxpool.Pool }

var (
	_ app.PrintAccountRepository = PrintAccountRepository{}
	_ app.PrintRecordRepository  = PrintRecordRepository{}
)

// missingParent tells whether a row was refused because the one it refers to does not exist.
func missingParent(err error) bool {
	var e *pgconn.PgError
	return errors.As(err, &e) && e.Code == "23503"
}

func (r PrintAccountRepository) Save(ctx context.Context, a app.PrintAccount) error {
	if !isUUID(string(a.PortfolioID)) {
		return app.ErrPortfolioNotFound
	}
	_, err := r.Pool.Exec(ctx, `INSERT INTO print_accounts (portfolio_id, provider, api_key, webhook_secret, key_hint, draft, created_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7)
		ON CONFLICT (portfolio_id, provider) DO UPDATE SET api_key = excluded.api_key, webhook_secret = excluded.webhook_secret,
			key_hint = excluded.key_hint, draft = excluded.draft`,
		a.PortfolioID, a.Provider, a.APIKey, a.WebhookSecret, a.KeyHint, a.Draft, a.CreatedAt.UTC())
	if missingParent(err) {
		return app.ErrPortfolioNotFound
	}
	return err
}

func (r PrintAccountRepository) Find(ctx context.Context, pid domain.PortfolioID, provider string) (app.PrintAccount, error) {
	a := app.PrintAccount{}
	if !isUUID(string(pid)) {
		return a, app.ErrNoPrintAccount
	}
	err := r.Pool.QueryRow(ctx, `SELECT portfolio_id, provider, api_key, webhook_secret, key_hint, draft, created_at
		FROM print_accounts WHERE portfolio_id = $1 AND provider = $2`, pid, provider).
		Scan(&a.PortfolioID, &a.Provider, &a.APIKey, &a.WebhookSecret, &a.KeyHint, &a.Draft, &a.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return a, app.ErrNoPrintAccount
	}
	a.CreatedAt = a.CreatedAt.UTC()
	return a, err
}

func (r PrintAccountRepository) Delete(ctx context.Context, pid domain.PortfolioID, provider string) error {
	if !isUUID(string(pid)) {
		return nil
	}
	_, err := r.Pool.Exec(ctx, `DELETE FROM print_accounts WHERE portfolio_id = $1 AND provider = $2`, pid, provider)
	return err
}

const printRecordColumns = `portfolio_id, order_id, provider, provider_ref, state, provider_state, shipments, problem, attempts, claimed_at, updated_at, key_hint, coalesce(artist_id::text, ''), country`

func scanPrintRecord(row pgx.Row) (app.PrintRecord, error) {
	var x app.PrintRecord
	err := row.Scan(&x.PortfolioID, &x.OrderID, &x.Provider, &x.Ref, &x.State, &x.ProviderState, &x.Shipments, &x.Problem, &x.Attempts, &x.ClaimedAt, &x.UpdatedAt, &x.KeyHint, &x.ArtistID, &x.Country)
	if errors.Is(err, pgx.ErrNoRows) {
		return x, app.ErrNoPrintRecord
	}
	if len(x.Shipments) == 0 {
		x.Shipments = nil
	}
	x.ClaimedAt, x.UpdatedAt = utcPtr(x.ClaimedAt), x.UpdatedAt.UTC()
	return x, err
}

// Claim is a single statement: PostgreSQL locks the row, and of two simultaneous sendings the second
// one finds it claimed.
func (r PrintRecordRepository) Claim(ctx context.Context, pid domain.PortfolioID, order domain.OrderID, artist domain.ArtistID, provider string, at, staleBefore time.Time) (app.PrintRecord, bool, error) {
	if !isUUID(string(pid)) || !isUUID(string(order)) || (artist != "" && !isUUID(string(artist))) {
		return app.PrintRecord{}, false, app.ErrOrderNotFound
	}
	x, err := scanPrintRecord(r.Pool.QueryRow(ctx, `INSERT INTO print_jobs AS j (portfolio_id, order_id, provider, claimed_at, updated_at, artist_id)
		VALUES ($1, $2, $3, $4, $4, $6)
		ON CONFLICT (portfolio_id, order_id, provider, coalesce(artist_id::text, '')) DO UPDATE SET claimed_at = $4, attempts = j.attempts + 1
			WHERE j.provider_ref = '' AND j.state <> 'cancelled' AND (j.claimed_at IS NULL OR j.claimed_at < $5)
		RETURNING `+printRecordColumns, pid, order, provider, at.UTC(), staleBefore.UTC(), nullIfZero(artist)))
	switch {
	case errors.Is(err, app.ErrNoPrintRecord):
		return app.PrintRecord{}, false, nil
	case missingParent(err):
		return app.PrintRecord{}, false, app.ErrOrderNotFound
	}
	return x, err == nil, err
}

func (r PrintRecordRepository) Sending(ctx context.Context, x app.PrintRecord) error {
	ct, err := r.Pool.Exec(ctx, `UPDATE print_jobs SET key_hint = $5, problem = '', country = $7
		WHERE portfolio_id = $1 AND order_id = $2 AND provider = $3 AND coalesce(artist_id::text, '') = $6 AND claimed_at = $4`,
		x.PortfolioID, x.OrderID, x.Provider, x.ClaimedAt, x.KeyHint, x.ArtistID, x.Country)
	if err == nil && ct.RowsAffected() == 0 {
		return app.ErrOrderChanged
	}
	return err
}

func (r PrintRecordRepository) Save(ctx context.Context, x app.PrintRecord) error {
	if x.Shipments == nil {
		x.Shipments = []domain.Shipment{}
	}
	ct, err := r.Pool.Exec(ctx, `UPDATE print_jobs SET provider_ref = $4, state = $5, provider_state = $6, shipments = $7, problem = $8,
			updated_at = $9, key_hint = $10, country = $12, claimed_at = NULL
		WHERE portfolio_id = $1 AND order_id = $2 AND provider = $3 AND coalesce(artist_id::text, '') = $11`,
		x.PortfolioID, x.OrderID, x.Provider, x.Ref, x.State, x.ProviderState, x.Shipments, x.Problem, x.UpdatedAt.UTC(), x.KeyHint, x.ArtistID, x.Country)
	if err == nil && ct.RowsAffected() == 0 {
		return app.ErrNoPrintRecord
	}
	return err
}

func (r PrintRecordRepository) Follow(ctx context.Context, x, seen app.PrintRecord) (bool, error) {
	list := func(s []domain.Shipment) []domain.Shipment {
		if s == nil {
			return []domain.Shipment{}
		}
		return s
	}
	ct, err := r.Pool.Exec(ctx, `UPDATE print_jobs SET provider_ref = $4, state = $5, provider_state = $6, shipments = $7, problem = $8, updated_at = $9
		WHERE portfolio_id = $1 AND order_id = $2 AND provider = $3 AND coalesce(artist_id::text, '') = $14
			AND provider_ref = $10 AND state = $11 AND provider_state = $12 AND shipments = $13`,
		x.PortfolioID, x.OrderID, x.Provider, x.Ref, x.State, x.ProviderState, list(x.Shipments), x.Problem, x.UpdatedAt.UTC(),
		seen.Ref, seen.State, seen.ProviderState, list(seen.Shipments), x.ArtistID)
	return err == nil && ct.RowsAffected() == 1, err
}

func (r PrintRecordRepository) Find(ctx context.Context, pid domain.PortfolioID, order domain.OrderID, artist domain.ArtistID, provider string) (app.PrintRecord, error) {
	if !isUUID(string(pid)) || !isUUID(string(order)) {
		return app.PrintRecord{}, app.ErrNoPrintRecord
	}
	return scanPrintRecord(r.Pool.QueryRow(ctx, `SELECT `+printRecordColumns+` FROM print_jobs WHERE portfolio_id = $1 AND order_id = $2 AND provider = $3 AND coalesce(artist_id::text, '') = $4`, pid, order, provider, artist))
}

func (r PrintRecordRepository) List(ctx context.Context, pid domain.PortfolioID, order domain.OrderID, provider string) ([]app.PrintRecord, error) {
	if !isUUID(string(pid)) || !isUUID(string(order)) {
		return nil, nil
	}
	rows, err := r.Pool.Query(ctx, `SELECT `+printRecordColumns+` FROM print_jobs WHERE portfolio_id = $1 AND order_id = $2 AND provider = $3
		ORDER BY coalesce(artist_id::text, '')`, pid, order, provider)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (app.PrintRecord, error) { return scanPrintRecord(row) })
}
