package postgres

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"regexp"
	"strings"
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
// repository. TEST_POSTGRES_IMAGE picks another version: error codes differ between versions.
func startPostgres(t *testing.T) *pgxpool.Pool {
	t.Helper()
	if testing.Short() {
		t.Skip("integration test (Docker) skipped with -short")
	}
	ctx := context.Background()
	image := os.Getenv("TEST_POSTGRES_IMAGE")
	if image == "" {
		image = "postgres:17-alpine"
	}
	ctr, err := tcpostgres.Run(ctx, image, tcpostgres.BasicWaitStrategies())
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

	t.Run("appearance contract (F-65)", func(t *testing.T) {
		contracttest.Appearances(t, func(t *testing.T) (app.PortfolioRepository, app.AppearanceRepository) {
			reset(t)
			return PortfolioRepository{Pool: pool}, AppearanceRepository{Pool: pool}
		})
	})

	t.Run("logos contract (F-67)", func(t *testing.T) {
		contracttest.Logos(t, func(t *testing.T) (app.PortfolioRepository, app.LogoRepository) {
			reset(t)
			return PortfolioRepository{Pool: pool}, LogoRepository{Pool: pool}
		})
	})

	t.Run("series and tags contract (F-32)", func(t *testing.T) {
		contracttest.Taxonomy(t, func(t *testing.T) contracttest.GalleryRepos {
			reset(t)
			return contracttest.GalleryRepos{Portfolios: PortfolioRepository{Pool: pool}, Photos: PhotoRepository{Pool: pool},
				Series: SeriesRepository{Pool: pool}, Tags: TagRepository{Pool: pool}, Products: ProductRepository{Pool: pool}, Artists: ArtistRepository{Pool: pool}}
		})
	})

	t.Run("catalog contract (F-33)", func(t *testing.T) {
		contracttest.Catalog(t, func(t *testing.T) contracttest.GalleryRepos {
			reset(t)
			return contracttest.GalleryRepos{Portfolios: PortfolioRepository{Pool: pool}, Photos: PhotoRepository{Pool: pool},
				Series: SeriesRepository{Pool: pool}, Tags: TagRepository{Pool: pool}, Products: ProductRepository{Pool: pool}, Artists: ArtistRepository{Pool: pool}}
		})
	})

	t.Run("payment accounts contract (F-47)", func(t *testing.T) {
		contracttest.PaymentAccounts(t, func(t *testing.T) (app.PortfolioRepository, app.PaymentAccountRepository) {
			reset(t)
			return PortfolioRepository{Pool: pool}, PaymentAccountRepository{Pool: pool}
		})
	})

	t.Run("printing contract (F-43)", func(t *testing.T) {
		contracttest.Printing(t, func(t *testing.T) (contracttest.GalleryRepos, app.OrderRepository, app.PrintAccountRepository, app.PrintRecordRepository) {
			reset(t)
			return contracttest.GalleryRepos{Portfolios: PortfolioRepository{Pool: pool}, Photos: PhotoRepository{Pool: pool},
					Series: SeriesRepository{Pool: pool}, Tags: TagRepository{Pool: pool}, Products: ProductRepository{Pool: pool}, Artists: ArtistRepository{Pool: pool}},
				OrderRepository{Pool: pool}, PrintAccountRepository{Pool: pool}, PrintRecordRepository{Pool: pool}
		})
	})

	t.Run("orders contract (F-35)", func(t *testing.T) {
		contracttest.Orders(t, func(t *testing.T) (contracttest.GalleryRepos, app.OrderRepository) {
			reset(t)
			return contracttest.GalleryRepos{Portfolios: PortfolioRepository{Pool: pool}, Photos: PhotoRepository{Pool: pool},
				Series: SeriesRepository{Pool: pool}, Tags: TagRepository{Pool: pool}, Products: ProductRepository{Pool: pool}, Artists: ArtistRepository{Pool: pool}}, OrderRepository{Pool: pool}
		})
	})

	t.Run("editions contract (F-70, F-73)", func(t *testing.T) {
		contracttest.Editions(t, func(t *testing.T) (contracttest.GalleryRepos, app.OrderRepository, app.EditionRepository) {
			reset(t)
			return contracttest.GalleryRepos{Portfolios: PortfolioRepository{Pool: pool}, Photos: PhotoRepository{Pool: pool},
				Series: SeriesRepository{Pool: pool}, Tags: TagRepository{Pool: pool}, Products: ProductRepository{Pool: pool}, Artists: ArtistRepository{Pool: pool}}, OrderRepository{Pool: pool}, EditionRepository{Pool: pool}
		})
	})

	t.Run("books contract (F-44)", func(t *testing.T) {
		contracttest.Books(t, func(t *testing.T) (contracttest.GalleryRepos, app.BookRepository, app.OrderRepository) {
			reset(t)
			return contracttest.GalleryRepos{Portfolios: PortfolioRepository{Pool: pool}, Photos: PhotoRepository{Pool: pool},
				Series: SeriesRepository{Pool: pool}, Tags: TagRepository{Pool: pool}, Products: ProductRepository{Pool: pool}, Artists: ArtistRepository{Pool: pool}}, BookRepository{Pool: pool}, OrderRepository{Pool: pool}
		})
	})

	t.Run("artists contract (F-76)", func(t *testing.T) {
		contracttest.Artists(t, func(t *testing.T) (contracttest.GalleryRepos, app.ArtistRepository) {
			reset(t)
			return contracttest.GalleryRepos{Portfolios: PortfolioRepository{Pool: pool}, Photos: PhotoRepository{Pool: pool},
				Series: SeriesRepository{Pool: pool}, Tags: TagRepository{Pool: pool}, Products: ProductRepository{Pool: pool}, Artists: ArtistRepository{Pool: pool}}, ArtistRepository{Pool: pool}
		})
	})

	t.Run("sources contract (F-86, F-87)", func(t *testing.T) {
		contracttest.Sources(t, func(t *testing.T) (contracttest.GalleryRepos, app.SourceRepository) {
			reset(t)
			return contracttest.GalleryRepos{Portfolios: PortfolioRepository{Pool: pool}, Photos: PhotoRepository{Pool: pool},
				Series: SeriesRepository{Pool: pool}, Tags: TagRepository{Pool: pool}, Products: ProductRepository{Pool: pool}, Artists: ArtistRepository{Pool: pool}}, SourceRepository{Pool: pool}
		})
	})

	t.Run("shipping contract (F-80)", func(t *testing.T) {
		contracttest.ShippingGroups(t, func(t *testing.T) (contracttest.GalleryRepos, app.BookRepository, app.ShippingGroupRepository) {
			reset(t)
			return contracttest.GalleryRepos{Portfolios: PortfolioRepository{Pool: pool}, Photos: PhotoRepository{Pool: pool},
				Series: SeriesRepository{Pool: pool}, Tags: TagRepository{Pool: pool}, Products: ProductRepository{Pool: pool}, Artists: ArtistRepository{Pool: pool}}, BookRepository{Pool: pool}, ShippingGroupRepository{Pool: pool}
		})
	})

	t.Run("an ordered product cannot be deleted (F-33)", func(t *testing.T) {
		reset(t)
		ctx := context.Background()
		var pid, photo, product string
		err := pool.QueryRow(ctx, `WITH p AS (INSERT INTO portfolios (slug, name) VALUES ('cmd', 'P') RETURNING id),
			ph AS (INSERT INTO photos (portfolio_id, source_hash, slug, title, width, height, web_key_prefix, status)
				SELECT id, 'h', 'x', 'X', 10, 10, 'k', 'published' FROM p RETURNING id, portfolio_id),
			pr AS (INSERT INTO products (portfolio_id, kind, label, price_cents) SELECT id, 'print', 'A3', 6500 FROM p RETURNING id)
			SELECT ph.portfolio_id, ph.id, pr.id FROM ph, pr`).Scan(&pid, &photo, &product)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := pool.Exec(ctx, `WITH o AS (INSERT INTO orders (portfolio_id, number, amount_cents, currency, payment_provider,
			payment_ref, customer_name, customer_email, shipping_address) VALUES ($1, 1, 6500, 'EUR', 'stripe', 'cs_1', 'A', 'a@b.fr', '{}') RETURNING id)
			INSERT INTO order_items (portfolio_id, order_id, position, photo_id, product_id, quantity, unit_amount_cents, photo_title, product_label)
			SELECT $1, o.id, 0, $2, $3, 1, 6500, 'X', 'A3' FROM o`,
			pid, photo, product); err != nil {
			t.Fatal(err)
		}
		if err := (ProductRepository{Pool: pool}).Delete(ctx, domain.PortfolioID(pid), domain.ProductID(product)); !errors.Is(err, app.ErrProductHasOrders) {
			t.Errorf("deletion of an ordered product: %v", err)
		}
		if err := (PortfolioRepository{Pool: pool}).Delete(ctx, domain.PortfolioID(pid)); !errors.Is(err, app.ErrPortfolioInUse) {
			t.Errorf("deletion of a portfolio with an order: %v", err)
		}
	})

	t.Run("accounts and sessions contract", func(t *testing.T) {
		contracttest.Accounts(t, func(t *testing.T) contracttest.AccountRepos {
			reset(t)
			return contracttest.AccountRepos{Portfolios: PortfolioRepository{Pool: pool}, Users: UserRepository{Pool: pool},
				Sessions: AdminSessionRepository{Pool: pool}, Throttle: LoginThrottle{Pool: pool}, Tokens: APITokenRepository{Pool: pool}}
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

// Migration 0007 numbers the orders already there, by portfolio and by date.
func TestMigrationOrderNumbers(t *testing.T) {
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
	exec("CREATE SCHEMA avant_0007")
	exec("SET search_path TO avant_0007")
	defer conn.Exec(context.WithoutCancel(ctx), "SET search_path TO public") //nolint:errcheck
	names, err := migrationFiles.ReadDir("migrations")
	if err != nil {
		t.Fatal(err)
	}
	for _, n := range names {
		if n.Name() >= "0007" {
			break
		}
		b, _ := migrationFiles.ReadFile("migrations/" + n.Name())
		exec(string(b))
	}
	exec(`INSERT INTO portfolios (id, slug, name) VALUES ('00000000-0000-4000-8000-000000000001', 'p', 'P'), ('00000000-0000-4000-8000-000000000002', 'q', 'Q')`)
	exec(`INSERT INTO photos (id, portfolio_id, source_hash, slug, title, width, height, web_key_prefix) VALUES
		('00000000-0000-4000-8000-000000000011', '00000000-0000-4000-8000-000000000001', 'a', 'a', 'A', 10, 10, 'w/a'),
		('00000000-0000-4000-8000-000000000012', '00000000-0000-4000-8000-000000000002', 'b', 'b', 'B', 10, 10, 'w/b')`)
	exec(`INSERT INTO products (id, portfolio_id, kind, label, price_cents) VALUES
		('00000000-0000-4000-8000-000000000021', '00000000-0000-4000-8000-000000000001', 'print', 'A3', 1),
		('00000000-0000-4000-8000-000000000022', '00000000-0000-4000-8000-000000000002', 'print', 'A3', 1)`)
	for i, c := range []struct{ p, ph, pr, at string }{
		{"1", "11", "21", "2026-12-02"}, {"1", "11", "21", "2026-12-01"}, {"2", "12", "22", "2026-12-03"},
	} {
		exec(`INSERT INTO orders (portfolio_id, photo_id, product_id, amount_cents, currency, payment_provider, payment_ref,
			customer_name, customer_email, shipping_address, created_at)
			VALUES ('00000000-0000-4000-8000-00000000000`+c.p+`', '00000000-0000-4000-8000-0000000000`+c.ph+`',
			'00000000-0000-4000-8000-0000000000`+c.pr+`', 1, 'EUR', 'stripe', $1, 'A', 'a@b.fr', '{}', $2)`, fmt.Sprint("cs_", i), c.at)
	}
	b, _ := migrationFiles.ReadFile("migrations/0007_order_tracking.sql")
	exec(string(b))
	rows, err := conn.Query(ctx, `SELECT portfolio_id::text, number, created_at::date::text FROM orders ORDER BY portfolio_id, number`)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for rows.Next() {
		var p, d string
		var n int
		_ = rows.Scan(&p, &n, &d)
		got = append(got, fmt.Sprintf("%s:%d:%s", p[len(p)-1:], n, d))
	}
	if want := "1:1:2026-12-01 1:2:2026-12-02 2:1:2026-12-03"; strings.Join(got, " ") != want {
		t.Errorf("numbers: %v, want %s", got, want)
	}
}

// Serverless databases (Scaleway) refuse temporary tables: a migration that needs one would only
// fail when deploying.
func TestMigrationsWithoutTemporaryTables(t *testing.T) {
	names, err := fs.Glob(migrationFiles, "migrations/*.sql")
	if err != nil || len(names) == 0 {
		t.Fatalf("%d migrations, %v", len(names), err)
	}
	temporary := regexp.MustCompile(`(?i)create\s+(temp|temporary)\b`)
	for _, name := range names {
		b, err := migrationFiles.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		if temporary.Match(b) {
			t.Errorf("%s creates a temporary table", name)
		}
	}
}

// Migration 0015 replaces the fonts that the default theme no longer offers, and sets apart those of
// the site name and of the photo titles (F-65).
func TestMigrationAppearanceFonts(t *testing.T) {
	pool := startPostgres(t)
	ctx := context.Background()
	b, err := migrationFiles.ReadFile("migrations/0015_appearance_versions.sql")
	if err != nil {
		t.Fatal(err)
	}
	const id = "00000000-0000-4000-8000-00000000000"
	if _, err := pool.Exec(ctx, `DROP TABLE portfolio_appearances;
		INSERT INTO portfolios (id, slug, name, settings) VALUES
		('`+id+`1', 'p', 'P', '{"tagline": "T", "tokens": {"--color-text": "#111111", "--font-headings": "georgia", "--font-body": "system"}}'),
		('`+id+`2', 'q', 'Q', '{"tagline": "Untouched"}'),
		('`+id+`3', 'r', 'R', '{"theme": "sepia", "tokens": {"--font-headings": "georgia"}}'),
		('`+id+`4', 's', 'S', '{"tokens": {}}')`); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, string(b)); err != nil {
		t.Fatal(err)
	}
	for i, want := range []map[string]string{
		{"--color-text": "#111111", "--font-headings": "eb-garamond", "--font-site-name": "eb-garamond", "--font-photo-title": "eb-garamond", "--font-body": "instrument-sans"},
		nil, {"--font-headings": "georgia"}, nil,
	} {
		p, err := PortfolioRepository{Pool: pool}.FindByID(ctx, domain.PortfolioID(fmt.Sprint(id, i+1)))
		if err != nil {
			t.Fatal(err)
		}
		if !maps.Equal(p.Settings.Tokens, want) {
			t.Errorf("portfolio %d: %v, want %v", i+1, p.Settings.Tokens, want)
		}
	}
}

// Migration 0014 renames the design tokens and the font keys in saved appearances (F-62).
func TestMigrationEnglishTokens(t *testing.T) {
	pool := startPostgres(t)
	ctx := context.Background()
	b, err := migrationFiles.ReadFile("migrations/0014_english_design_tokens.sql")
	if err != nil {
		t.Fatal(err)
	}
	const id = "00000000-0000-4000-8000-000000000001"
	if _, err := pool.Exec(ctx, `INSERT INTO portfolios (id, slug, name, settings) VALUES ($1, 'p', 'P', $2),
		('00000000-0000-4000-8000-000000000002', 'q', 'Q', '{"tagline": "Untouched"}')`, id, `{"tagline": "--couleur-fond",
		"tokens": {"--couleur-fond": "#eeece6", "--police-titres": "systeme", "--police": "chasse-fixe", "--other": "georgia"},
		"custom_css": ":root { --couleur-texte-doux: #333; --couleur-texte: #111; }\n.x { color: var(--couleur-texte); --police-x: 1; }\n#achat, #contenu a, #achats { margin: 0; }"}`); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, string(b)); err != nil {
		t.Fatal(err)
	}
	p, err := PortfolioRepository{Pool: pool}.FindByID(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{"--color-background": "#eeece6", "--font-headings": "system", "--font-body": "monospace", "--other": "georgia"}
	if !maps.Equal(p.Settings.Tokens, want) {
		t.Errorf("tokens: %v", p.Settings.Tokens)
	}
	if css := ":root { --color-text-soft: #333; --color-text: #111; }\n.x { color: var(--color-text); --police-x: 1; }\n#purchase, #content a, #achats { margin: 0; }"; p.Settings.CustomCSS != css {
		t.Errorf("custom CSS: %q", p.Settings.CustomCSS)
	}
	if p.Settings.Tagline != "--couleur-fond" {
		t.Errorf("text typed by the photographer changed: %q", p.Settings.Tagline)
	}
}
