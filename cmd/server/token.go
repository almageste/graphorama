package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"strings"
	"text/tabwriter"

	"github.com/almageste/graphorama/internal/adapters/postgres"
	"github.com/almageste/graphorama/internal/adapters/secretbox"
	"github.com/almageste/graphorama/internal/adapters/system"
	"github.com/almageste/graphorama/internal/app"
	"github.com/almageste/graphorama/internal/config"
	"github.com/almageste/graphorama/internal/domain"
)

// openUsers returns the accounts of the database, whose TOTP secrets are encrypted if SECRETS_KEY is
// set (S-07).
func openUsers(lookup config.Lookup, pool *postgres.Pool) (app.SealedUsers, error) {
	key, err := config.SecretsKey(lookup)
	if err != nil {
		return app.SealedUsers{}, err
	}
	box, err := secretbox.New(key)
	return app.SealedUsers{UserRepository: postgres.UserRepository{Pool: pool}, Box: box}, err
}

// openPortfolio opens the database (migrations applied) and returns the portfolio with the given
// slug, or the first one of the instance. Administration commands only read DATABASE_URL and SECRETS_KEY.
func openPortfolio(ctx context.Context, lookup config.Lookup, slug string) (*postgres.Pool, domain.Portfolio, error) {
	dsn, _ := lookup("DATABASE_URL")
	if strings.TrimSpace(dsn) == "" {
		return nil, domain.Portfolio{}, errors.New("DATABASE_URL is required")
	}
	pool, err := postgres.Connect(ctx, dsn)
	if err != nil {
		return nil, domain.Portfolio{}, err
	}
	if _, err := postgres.Migrate(ctx, pool); err != nil {
		pool.Close()
		return nil, domain.Portfolio{}, err
	}
	portfolios := postgres.PortfolioRepository{Pool: pool}
	var p domain.Portfolio
	if slug != "" {
		p, err = portfolios.FindBySlug(ctx, slug)
	} else {
		p, err = portfolios.First(ctx)
	}
	if err != nil {
		pool.Close()
		return nil, domain.Portfolio{}, fmt.Errorf("portfolio: %w (start the server once first)", err)
	}
	return pool, p, nil
}

// runToken manages the CLI API tokens (S-04) until the web admin does (J3). It only reads
// DATABASE_URL: the storage configuration is not needed.
func runToken(ctx context.Context, lookup config.Lookup, args []string) error {
	if len(args) == 0 {
		return errors.New("subcommand expected: token create | list | revoke")
	}
	cmd := args[0]
	fs := flag.NewFlagSet("token "+cmd, flag.ContinueOnError)
	slug := fs.String("portfolio", "", "portfolio slug (default: the first portfolio of the instance)")
	if err := fs.Parse(args[1:]); err != nil {
		return err
	}
	pool, p, err := openPortfolio(ctx, lookup, *slug)
	if err != nil {
		return err
	}
	defer pool.Close()
	tokens := postgres.APITokenRepository{Pool: pool}
	clock := system.Clock{}

	switch cmd {
	case "create":
		label := strings.Join(fs.Args(), " ")
		t, secret, err := app.CreateAPIToken{Tokens: tokens, IDs: system.UUIDGenerator{}, Clock: clock}.Execute(ctx, p.ID, label)
		if err != nil {
			return err
		}
		fmt.Fprintf(os.Stderr, "Token “%s” created for portfolio %s (id %s).\n", t.Label, p.Slug, t.ID)
		fmt.Fprintln(os.Stderr, "Copy it now: it will never be shown again. CLI variable: GRAPHORAMA_TOKEN")
		fmt.Println(secret)
	case "list":
		list, err := tokens.List(ctx, p.ID)
		if err != nil {
			return err
		}
		w := tabwriter.NewWriter(os.Stdout, 0, 4, 2, ' ', 0)
		fmt.Fprintln(w, "ID\tLABEL\tCREATED IN\tCREATED ON\tSTATUS")
		for _, t := range list {
			state := "active"
			if !t.IsActive() {
				state = "revoked on " + t.RevokedAt.Format("2006-01-02")
			}
			// No email address here: this list also shows in the logs of the deployment workflows.
			from := "server"
			if t.UserID != "" {
				from = "admin"
			}
			fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\n", t.ID, t.Label, from, t.CreatedAt.Format("2006-01-02 15:04"), state)
		}
		return w.Flush()
	case "revoke":
		if fs.NArg() != 1 {
			return errors.New("usage : token revoke <id>")
		}
		if err := (app.RevokeAPIToken{Tokens: tokens, Clock: clock}).Execute(ctx, p.ID, domain.APITokenID(fs.Arg(0))); err != nil {
			return err
		}
		fmt.Fprintln(os.Stderr, "Token revoked.")
	default:
		return fmt.Errorf("unknown subcommand %q: create | list | revoke", cmd)
	}
	return nil
}
