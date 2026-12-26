// Package postgres implements the repositories of the application on PostgreSQL, with pgx and
// handwritten SQL.
package postgres

import (
	"context"
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

//go:embed migrations/*.sql
var migrationFiles embed.FS

// Pool is the connection pool, named here so that the composition root can pass it around without
// importing pgx (architecture rule).
type Pool = pgxpool.Pool

// Connect opens a connection pool and checks that the database replies.
func Connect(ctx context.Context, url string) (*pgxpool.Pool, error) {
	pool, err := pgxpool.New(ctx, url)
	if err != nil {
		return nil, fmt.Errorf("PostgreSQL connection: %w", err)
	}
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("PostgreSQL connection: %w", err)
	}
	return pool, nil
}

// migrationLockID identifies the advisory lock that prevents two instances from migrating at the
// same time.
const migrationLockID = 4_707_011_812

// Migrate applies, in order and each in its own transaction, the embedded migrations that have not
// been applied yet. It is safe to call on every start. Returns the names of the migrations applied.
func Migrate(ctx context.Context, pool *pgxpool.Pool) ([]string, error) {
	conn, err := pool.Acquire(ctx)
	if err != nil {
		return nil, err
	}
	defer conn.Release()

	if _, err := conn.Exec(ctx, "SELECT pg_advisory_lock($1)", migrationLockID); err != nil {
		return nil, fmt.Errorf("migration lock: %w", err)
	}
	defer func() { _, _ = conn.Exec(context.WithoutCancel(ctx), "SELECT pg_advisory_unlock($1)", migrationLockID) }()

	if _, err := conn.Exec(ctx, `CREATE TABLE IF NOT EXISTS schema_migrations (
		name       text PRIMARY KEY,
		applied_at timestamptz NOT NULL DEFAULT now())`); err != nil {
		return nil, fmt.Errorf("table schema_migrations: %w", err)
	}

	rows, _ := conn.Query(ctx, "SELECT name FROM schema_migrations")
	done, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return nil, err
	}

	names, err := fs.Glob(migrationFiles, "migrations/*.sql")
	if err != nil {
		return nil, err
	}
	slices.Sort(names)

	var applied []string
	for _, path := range names {
		name := strings.TrimPrefix(path, "migrations/")
		if slices.Contains(done, name) {
			continue
		}
		sql, err := migrationFiles.ReadFile(path)
		if err != nil {
			return applied, err
		}
		err = pgx.BeginFunc(ctx, conn, func(tx pgx.Tx) error {
			if _, err := tx.Exec(ctx, string(sql)); err != nil {
				return err
			}
			_, err := tx.Exec(ctx, "INSERT INTO schema_migrations (name) VALUES ($1)", name)
			return err
		})
		if err != nil {
			return applied, fmt.Errorf("migration %s: %w", name, err)
		}
		applied = append(applied, name)
	}
	return applied, nil
}

// HealthProbe checks that the database replies.
type HealthProbe struct{ Pool *pgxpool.Pool }

func (HealthProbe) Name() string { return "database" }

func (p HealthProbe) Check(ctx context.Context) error { return p.Pool.Ping(ctx) }

func isUniqueViolation(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23505"
}

// uniqueConstraint returns the name of the violated unique constraint, if there is one.
func uniqueConstraint(err error) (string, bool) {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" {
		return pgErr.ConstraintName, true
	}
	return "", false
}

// isForeignKeyViolation: a missing reference, or a row still referenced. For ON DELETE RESTRICT,
// PostgreSQL 18 reports the latter as restrict_violation (23001) instead of 23503.
func isForeignKeyViolation(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && (pgErr.Code == "23503" || pgErr.Code == "23001")
}

// foreignKeyConstraint returns the name of the violated foreign key, empty otherwise.
func foreignKeyConstraint(err error) string {
	var pgErr *pgconn.PgError
	if isForeignKeyViolation(err) && errors.As(err, &pgErr) {
		return pgErr.ConstraintName
	}
	return ""
}

// heldByCheckout: the deletion runs into an open payment (checkout_holds table).
func heldByCheckout(err error) bool {
	return strings.HasPrefix(foreignKeyConstraint(err), "checkout_holds_")
}
