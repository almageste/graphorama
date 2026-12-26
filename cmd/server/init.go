package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"strings"

	"github.com/almageste/graphorama/internal/adapters/argon2id"
	"github.com/almageste/graphorama/internal/adapters/postgres"
	"github.com/almageste/graphorama/internal/adapters/qrcode"
	"github.com/almageste/graphorama/internal/adapters/system"
	"github.com/almageste/graphorama/internal/app"
	"github.com/almageste/graphorama/internal/config"
	"github.com/almageste/graphorama/internal/domain"
)

// runInit creates the first portfolio and the first account of a new instance (F-53). It only needs
// DATABASE_URL, SECRETS_KEY if there is one, and PUBLIC_BASE_URL and BASE_PATH to show the sign-in
// address.
func runInit(ctx context.Context, lookup config.Lookup, args []string, stdout io.Writer) error {
	fs := flag.NewFlagSet("init", flag.ContinueOnError)
	name := fs.String("name", "", "name of the site, for example “Lou Martin · Photographs” (required)")
	email := fs.String("email", "", "email address of the first account (required)")
	language := fs.String("language", string(domain.LocaleEnglish), "language of the gallery and the administration: en or fr")
	hostname := fs.String("hostname", "", "domain name of the site (optional: a single portfolio answers on every address)")
	slug := fs.String("slug", "portfolio", "short identifier of the portfolio, used by the commands")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() > 0 || *name == "" || *email == "" {
		return errors.New("usage: init -name <site name> -email <address> [-language en|fr] [-hostname <domain>] [-slug <identifier>]")
	}
	dsn, _ := lookup("DATABASE_URL")
	if strings.TrimSpace(dsn) == "" {
		return errors.New("DATABASE_URL is required")
	}
	pool, err := postgres.Connect(ctx, dsn)
	if err != nil {
		return err
	}
	defer pool.Close()
	if _, err := postgres.Migrate(ctx, pool); err != nil {
		return err
	}
	users, err := openUsers(lookup, pool)
	if err != nil {
		return err
	}
	in := app.InitInput{Slug: *slug, Name: *name, Locale: domain.Locale(*language), Email: *email}
	if *hostname != "" {
		in.Hostnames = []string{*hostname}
	}
	res, err := app.InitInstance{Portfolios: postgres.PortfolioRepository{Pool: pool}, Users: users,
		Hasher: argon2id.New(), IDs: system.UUIDGenerator{}, Clock: system.Clock{}}.Execute(ctx, in)
	if err != nil {
		return err
	}
	return printInit(stdout, res, signInURL(lookup))
}

// signInURL returns the address of the administration, or "" without PUBLIC_BASE_URL.
func signInURL(lookup config.Lookup) string {
	site, _ := lookup("PUBLIC_BASE_URL")
	if site = strings.TrimSuffix(strings.TrimSpace(site), "/"); site == "" {
		return ""
	}
	base, _ := lookup("BASE_PATH")
	return site + strings.TrimSuffix(strings.TrimSpace(base), "/") + "/admin"
}

func printInit(w io.Writer, res app.InitResult, signIn string) error {
	if res.PortfolioCreated {
		fmt.Fprintf(w, "Site “%s” created.\n", res.Portfolio.Name)
	} else {
		fmt.Fprintf(w, "The site “%s” already exists: nothing changed.\n", res.Portfolio.Name)
	}
	if !res.AdminCreated {
		if res.Admin.User.ID != "" {
			fmt.Fprintf(w, "The account %s already existed: it now manages this site, with its usual password.\n", res.Admin.User.Email)
		} else {
			fmt.Fprintln(w, "It already has an account. Lost phone: graphorama-server user unlock <email address> (add -new-password if the password is lost too)")
		}
		return nil
	}
	if signIn == "" {
		signIn = "<address of the site>/admin"
	}
	uri := domain.TOTPURI(res.Admin.TOTPSecret, "Graphorama", res.Portfolio.Name+" · "+res.Admin.User.Email)
	fmt.Fprintf(w, `
Your account. Write this down now: it is shown only once.

  Sign in at   %s
  Email        %s
  Password     %s

On your phone, open an authenticator app (Aegis, FreeOTP, Google Authenticator, 1Password...),
add an account and scan this code. The app then shows the 6-digit code asked at each sign-in.

`, signIn, res.Admin.User.Email, res.Admin.Password)
	if err := qrcode.Terminal(w, uri); err != nil {
		return err
	}
	_, err := fmt.Fprintf(w, "\nNo camera? Enter this key in the app instead: %s\n", res.Admin.TOTPSecret)
	return err
}
