package postgres

import (
	"context"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/testcontainers/testcontainers-go"
	tcpostgres "github.com/testcontainers/testcontainers-go/modules/postgres"

	"github.com/almageste/graphorama/internal/app"
	"github.com/almageste/graphorama/internal/contracttest"
)

// Integration tests on a real PostgreSQL started by testcontainers-go, with the migrations of the
// repository.
func startPostgres(t *testing.T) *pgxpool.Pool {
	t.Helper()
	if testing.Short() {
		t.Skip("integration test (Docker) skipped with -short")
	}
	ctx := context.Background()
	ctr, err := tcpostgres.Run(ctx, "postgres:17-alpine", tcpostgres.BasicWaitStrategies())
	testcontainers.CleanupContainer(t, ctr)
	if err != nil {
		t.Fatal(err)
	}
	url, err := ctr.ConnectionString(ctx, "sslmode=disable")
	if err != nil {
		t.Fatal(err)
	}
	pool, err := Connect(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	if _, err := Migrate(ctx, pool); err != nil {
		t.Fatal(err)
	}
	return pool
}

func TestPostgres(t *testing.T) {
	pool := startPostgres(t)
	ctx := context.Background()
	reset := func(t *testing.T) {
		t.Helper()
		if _, err := pool.Exec(ctx, "TRUNCATE portfolios, users CASCADE"); err != nil {
			t.Fatal(err)
		}
	}

	t.Run("PortfolioRepository contract", func(t *testing.T) {
		contracttest.PortfolioRepository(t, func(t *testing.T) app.PortfolioRepository {
			reset(t)
			return PortfolioRepository{Pool: pool}
		})
	})

	t.Run("migrations are idempotent", func(t *testing.T) {
		applied, err := Migrate(ctx, pool)
		if err != nil || len(applied) != 0 {
			t.Errorf("second run: %v, %v", applied, err)
		}
	})

	t.Run("the health probe replies", func(t *testing.T) {
		if err := (HealthProbe{Pool: pool}).Check(ctx); err != nil {
			t.Error(err)
		}
	})

	t.Run("every business table carries portfolio_id (F-51)", func(t *testing.T) {
		rows, _ := pool.Query(ctx, `
			SELECT t.table_name FROM information_schema.tables t
			WHERE t.table_schema = 'public' AND t.table_type = 'BASE TABLE'
			  AND t.table_name NOT IN ('portfolios', 'users', 'schema_migrations')
			  AND NOT EXISTS (SELECT 1 FROM information_schema.columns c
			                  WHERE c.table_name = t.table_name AND c.column_name = 'portfolio_id')`)
		missing, err := pgx.CollectRows(rows, pgx.RowTo[string])
		if err != nil || len(missing) > 0 {
			t.Errorf("tables without portfolio_id: %v (%v)", missing, err)
		}
	})
}
