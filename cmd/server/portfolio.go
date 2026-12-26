package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/url"
	"strings"
	"text/tabwriter"

	"github.com/almageste/graphorama/internal/adapters/argon2id"
	"github.com/almageste/graphorama/internal/adapters/postgres"
	"github.com/almageste/graphorama/internal/adapters/system"
	"github.com/almageste/graphorama/internal/app"
	"github.com/almageste/graphorama/internal/config"
	"github.com/almageste/graphorama/internal/domain"
)

// runPortfolio manages the portfolios of a shared instance (F-52): list, creation, domain names,
// deletion.
func runPortfolio(ctx context.Context, lookup config.Lookup, args []string, stdout io.Writer) error {
	if len(args) == 0 {
		return errors.New("subcommand expected: portfolio create | domain | list | delete")
	}
	cmd := args[0]
	fs := flag.NewFlagSet("portfolio "+cmd, flag.ContinueOnError)
	name := fs.String("name", "", "name of the site (create)")
	hostname := fs.String("hostname", "", "domain name of the site (create)")
	email := fs.String("email", "", "email address of its first account (create)")
	language := fs.String("language", string(domain.LocaleEnglish), "language of the gallery and the administration: en or fr (create)")
	slug := fs.String("slug", "", "short identifier used by the commands; made from the domain name if empty (create)")
	if err := fs.Parse(args[1:]); err != nil {
		return err
	}
	switch {
	case cmd == "create" && (fs.NArg() > 0 || *name == "" || *hostname == "" || *email == ""):
		return errors.New("usage: portfolio create -name <site name> -hostname <domain> -email <address> [-language en|fr] [-slug <identifier>]")
	case cmd == "domain" && fs.NArg() < 2:
		return errors.New("usage: portfolio domain <slug> <domain> [<other domain>...]")
	case cmd == "delete" && fs.NArg() != 1:
		return errors.New("usage: portfolio delete <slug>")
	case cmd != "create" && cmd != "domain" && cmd != "list" && cmd != "delete":
		return fmt.Errorf("unknown subcommand %q: create | domain | list | delete", cmd)
	}
	pool, _, err := openPortfolio(ctx, lookup, "")
	if err != nil {
		return err
	}
	defer pool.Close()
	users, err := openUsers(lookup, pool)
	if err != nil {
		return err
	}
	portfolios := postgres.PortfolioRepository{Pool: pool}

	switch cmd {
	case "create":
		res, err := app.AddPortfolio{Portfolios: portfolios, Users: users,
			Hasher: argon2id.New(), IDs: system.UUIDGenerator{}, Clock: system.Clock{}}.
			Execute(ctx, app.AddPortfolioInput{Slug: *slug, Name: *name, Hostnames: []string{*hostname}, Locale: domain.Locale(*language), Email: *email})
		if errors.Is(err, app.ErrPortfolioWithoutHostname) {
			return fmt.Errorf("%w. With a second portfolio, it could no longer be reached.\nGive it one first: graphorama-server portfolio domain <slug> <domain>", err)
		}
		if err != nil {
			return err
		}
		if err := printInit(stdout, res, portfolioSignInURL(lookup, res.Portfolio)); err != nil {
			return err
		}
		_, err = fmt.Fprintf(stdout, "\nIdentifier for the commands: -portfolio %s\nThe domain name %s must point to this server.\n", res.Portfolio.Slug, res.Portfolio.Hostnames[0])
		return err
	case "domain":
		p, err := app.SetHostnames{Portfolios: portfolios}.Execute(ctx, fs.Arg(0), fs.Args()[1:])
		if err != nil {
			return err
		}
		_, err = fmt.Fprintf(stdout, "“%s” answers on: %s\n", p.Name, strings.Join(p.Hostnames, ", "))
		return err
	case "delete":
		p, err := app.DeletePortfolio{Portfolios: portfolios, Photos: postgres.PhotoRepository{Pool: pool}, Users: users}.
			Execute(ctx, fs.Arg(0))
		if errors.Is(err, app.ErrPortfolioInUse) {
			return fmt.Errorf("%w.\nNothing changed. Delete its photos first, in its administration. A site with orders cannot be deleted", err)
		}
		if err != nil {
			return err
		}
		_, err = fmt.Fprintf(stdout, "Site “%s” deleted. Its accounts remain: graphorama-server user delete <email address> removes one.\n", p.Name)
		return err
	default:
		list, err := portfolios.List(ctx)
		if err != nil {
			return err
		}
		w := tabwriter.NewWriter(stdout, 0, 4, 2, ' ', 0)
		fmt.Fprintln(w, "IDENTIFIER\tNAME\tDOMAIN NAMES\tCREATED ON")
		for _, p := range list {
			hosts := strings.Join(p.Hostnames, ", ")
			if hosts == "" {
				hosts = "(none: answers on every address)"
			}
			fmt.Fprintf(w, "%s\t%s\t%s\t%s\n", p.Slug, p.Name, hosts, p.CreatedAt.Format("2006-01-02"))
		}
		return w.Flush()
	}
}

// portfolioSignInURL is signInURL on the domain name of the portfolio.
func portfolioSignInURL(lookup config.Lookup, p domain.Portfolio) string {
	u, err := url.Parse(signInURL(lookup))
	if err != nil || u.Host == "" {
		return "https://" + p.Hostnames[0] + "/admin"
	}
	host := p.Hostnames[0]
	if port := u.Port(); port != "" {
		host += ":" + port
	}
	u.Host = host
	return u.String()
}
