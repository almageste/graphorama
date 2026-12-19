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
	"github.com/almageste/graphorama/internal/domain"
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

	t.Run("gallery contract", func(t *testing.T) {
		contracttest.Gallery(t, func(t *testing.T) contracttest.GalleryRepos {
			reset(t)
			return contracttest.GalleryRepos{
				Portfolios: PortfolioRepository{Pool: pool}, Photos: PhotoRepository{Pool: pool},
				Series: SeriesRepository{Pool: pool}, Tags: TagRepository{Pool: pool}, Products: ProductRepository{Pool: pool},
			}
		})
	})

	t.Run("TagSuggestionRepository contract", func(t *testing.T) {
		contracttest.TagSuggestions(t, func(t *testing.T) (contracttest.GalleryRepos, app.TagSuggestionRepository) {
			reset(t)
			return contracttest.GalleryRepos{
				Portfolios: PortfolioRepository{Pool: pool}, Photos: PhotoRepository{Pool: pool},
				Series: SeriesRepository{Pool: pool}, Tags: TagRepository{Pool: pool}, Products: ProductRepository{Pool: pool},
			}, TagSuggestionRepository{Pool: pool}
		})
	})

	t.Run("APITokenRepository contract", func(t *testing.T) {
		contracttest.APITokens(t, func(t *testing.T) (app.APITokenRepository, domain.PortfolioID, domain.PortfolioID) {
			reset(t)
			var a, b domain.PortfolioID
			_ = pool.QueryRow(ctx, "INSERT INTO portfolios (slug, name) VALUES ('a', 'A') RETURNING id").Scan(&a)
			_ = pool.QueryRow(ctx, "INSERT INTO portfolios (slug, name) VALUES ('b', 'B') RETURNING id").Scan(&b)
			return APITokenRepository{Pool: pool}, a, b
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

	t.Run("refuses to attach a photo to another portfolio's series (F-51)", func(t *testing.T) {
		reset(t)
		var a, b, seriesB, photoA, photoB string
		must := func(err error) {
			t.Helper()
			if err != nil {
				t.Fatal(err)
			}
		}
		must(pool.QueryRow(ctx, "INSERT INTO portfolios (slug, name) VALUES ('a', 'A') RETURNING id").Scan(&a))
		must(pool.QueryRow(ctx, "INSERT INTO portfolios (slug, name) VALUES ('b', 'B') RETURNING id").Scan(&b))
		must(pool.QueryRow(ctx, "INSERT INTO series (portfolio_id, slug, title) VALUES ($1, 'mer', 'Mer') RETURNING id", b).Scan(&seriesB))
		photo := `INSERT INTO photos (portfolio_id, source_hash, slug, title, width, height, web_key_prefix)
		          VALUES ($1, gen_random_uuid()::text, gen_random_uuid()::text, 'Vague', 2000, 1333, 'web/x') RETURNING id`
		must(pool.QueryRow(ctx, photo, a).Scan(&photoA))
		must(pool.QueryRow(ctx, photo, b).Scan(&photoB))

		link := `INSERT INTO photo_series (portfolio_id, photo_id, series_id) VALUES ($1, $2, $3)`
		for _, pid := range []string{a, b} {
			if _, err := pool.Exec(ctx, link, pid, photoA, seriesB); err == nil {
				t.Errorf("the photo of portfolio A was attached to a series of portfolio B (portfolio_id %s)", pid)
			}
		}
		if _, err := pool.Exec(ctx, link, b, photoB, seriesB); err != nil {
			t.Errorf("a photo attached to a series of the same portfolio is refused: %v", err)
		}
	})

	t.Run("deleting a series removes the photo from that series only (F-10)", func(t *testing.T) {
		reset(t)
		var p, s1, s2, photo string
		_ = pool.QueryRow(ctx, "INSERT INTO portfolios (slug, name) VALUES ('p', 'P') RETURNING id").Scan(&p)
		_ = pool.QueryRow(ctx, "INSERT INTO series (portfolio_id, slug, title) VALUES ($1, 's1', 'S1') RETURNING id", p).Scan(&s1)
		_ = pool.QueryRow(ctx, "INSERT INTO series (portfolio_id, slug, title) VALUES ($1, 's2', 'S2') RETURNING id", p).Scan(&s2)
		err := pool.QueryRow(ctx, `INSERT INTO photos (portfolio_id, source_hash, slug, title, width, height, web_key_prefix)
		                           VALUES ($1, 'h', 'photo', 'Photo', 10, 10, 'web/p') RETURNING id`, p).Scan(&photo)
		if err != nil {
			t.Fatal(err)
		}
		for _, s := range []string{s1, s2} {
			if _, err := pool.Exec(ctx, "INSERT INTO photo_series (portfolio_id, photo_id, series_id) VALUES ($1, $2, $3)", p, photo, s); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := pool.Exec(ctx, "DELETE FROM series WHERE id = $1", s1); err != nil {
			t.Fatal(err)
		}
		var left []string
		rows, _ := pool.Query(ctx, "SELECT series_id::text FROM photo_series WHERE photo_id = $1", photo)
		left, err = pgx.CollectRows(rows, pgx.RowTo[string])
		var photos int
		_ = pool.QueryRow(ctx, "SELECT count(*) FROM photos WHERE id = $1 AND portfolio_id = $2", photo, p).Scan(&photos)
		if err != nil || len(left) != 1 || left[0] != s2 || photos != 1 {
			t.Errorf("remaining series %v (%v), photo present: %d", left, err, photos)
		}
	})
}

// Migration 0002 takes over the attachments of photos.series_id into photo_series (F-10).
func TestMigrationPhotoSeries(t *testing.T) {
	pool := startPostgres(t)
	ctx := context.Background()
	conn, err := pool.Acquire(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Release()
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := conn.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	file := func(name string) string {
		t.Helper()
		b, err := migrationFiles.ReadFile("migrations/" + name)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	// Separate schema, in the state before the migration.
	exec("CREATE SCHEMA avant")
	exec("SET search_path TO avant")
	defer conn.Exec(context.WithoutCancel(ctx), "SET search_path TO public") //nolint:errcheck
	exec(file("0001_initial.sql"))
	exec(`INSERT INTO portfolios (id, slug, name) VALUES ('00000000-0000-4000-8000-000000000001', 'p', 'P')`)
	exec(`INSERT INTO series (id, portfolio_id, slug, title) VALUES ('00000000-0000-4000-8000-000000000002', '00000000-0000-4000-8000-000000000001', 's', 'S')`)
	exec(`INSERT INTO photos (portfolio_id, source_hash, slug, title, width, height, web_key_prefix, series_id, position) VALUES
		('00000000-0000-4000-8000-000000000001', 'a', 'in-the-series', 'A', 10, 10, 'w/a', '00000000-0000-4000-8000-000000000002', 7),
		('00000000-0000-4000-8000-000000000001', 'b', 'hors-serie', 'B', 10, 10, 'w/b', NULL, 2)`)
	exec(file("0002_photo_series.sql"))

	var slug string
	var position int
	if err := conn.QueryRow(ctx, `SELECT p.slug, ps.position FROM photo_series ps JOIN photos p ON p.id = ps.photo_id`).Scan(&slug, &position); err != nil {
		t.Fatal(err)
	}
	var count int
	_ = conn.QueryRow(ctx, `SELECT count(*) FROM photo_series`).Scan(&count)
	if slug != "in-the-series" || position != 7 || count != 1 {
		t.Errorf("migrated membership: %s, rank %d, %d row(s)", slug, position, count)
	}
}
