package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
	"text/tabwriter"

	"github.com/almageste/graphorama/internal/adapters/argon2id"
	"github.com/almageste/graphorama/internal/adapters/postgres"
	"github.com/almageste/graphorama/internal/adapters/system"
	"github.com/almageste/graphorama/internal/app"
	"github.com/almageste/graphorama/internal/config"
	"github.com/almageste/graphorama/internal/domain"
)

// runUser manages the web admin accounts (F-30, S-03): creation, reset (lost password and TOTP
// code), list and deletion. Secrets are shown only once, on standard output.
func runUser(ctx context.Context, lookup config.Lookup, args []string, stdin io.Reader, stdout io.Writer) error {
	if len(args) == 0 {
		return errors.New("subcommand expected: user create | reset | list | delete")
	}
	cmd := args[0]
	fs := flag.NewFlagSet("user "+cmd, flag.ContinueOnError)
	slug := fs.String("portfolio", "", "portfolio slug (default: the first portfolio of the instance)")
	role := fs.String("role", string(domain.RolePortfolioAdmin), "role: portfolio_admin or instance_admin (create)")
	fromStdin := fs.Bool("password-stdin", false, "read the password from standard input instead of generating one (create)")
	if err := fs.Parse(args[1:]); err != nil {
		return err
	}
	pool, p, err := openPortfolio(ctx, lookup, *slug)
	if err != nil {
		return err
	}
	defer pool.Close()
	users := postgres.UserRepository{Pool: pool}
	sessions := postgres.AdminSessionRepository{Pool: pool}
	hasher := argon2id.New()

	switch cmd {
	case "create":
		if fs.NArg() != 1 {
			return errors.New("usage: user create [-portfolio <slug>] [-role <role>] [-password-stdin] <email address>")
		}
		password := ""
		if *fromStdin {
			line, err := bufio.NewReader(stdin).ReadString('\n')
			if err != nil && !errors.Is(err, io.EOF) {
				return err
			}
			if password = strings.TrimRight(line, "\r\n"); password == "" {
				return errors.New("empty password on standard input")
			}
		}
		na, created, err := app.CreateAdmin{Users: users, Hasher: hasher, IDs: system.UUIDGenerator{}, Clock: system.Clock{}}.
			Execute(ctx, p.ID, fs.Arg(0), password, domain.Role(*role))
		if err != nil {
			return err
		}
		if !created {
			fmt.Fprintf(os.Stderr, "Account %s already existed: it now also manages portfolio %s (role %s). Its secrets have not changed.\n", na.User.Email, p.Slug, *role)
			return nil
		}
		fmt.Fprintf(os.Stderr, "Account %s created for portfolio %s.\n", na.User.Email, p.Slug)
		if *fromStdin {
			na.Password = ""
		}
		printSecrets(stdout, p, na)
	case "reset":
		if fs.NArg() != 1 {
			return errors.New("usage: user reset <email address>")
		}
		na, err := app.ResetAdmin{Users: users, Sessions: sessions, Hasher: hasher}.Execute(ctx, fs.Arg(0))
		if err != nil {
			return err
		}
		fmt.Fprintf(os.Stderr, "Account %s reset: new password, new code, sessions closed.\n", na.User.Email)
		printSecrets(stdout, p, na)
	case "list":
		list, err := users.ListMembers(ctx, p.ID)
		if err != nil {
			return err
		}
		w := tabwriter.NewWriter(stdout, 0, 4, 2, ' ', 0)
		fmt.Fprintln(w, "ADDRESS\tROLE\tCREATED ON\tTOTP CODE")
		for _, u := range list {
			m, err := users.MembershipOf(ctx, p.ID, u.ID)
			if err != nil {
				return err
			}
			totp := "yes"
			if u.TOTPSecret == "" {
				totp = "no"
			}
			fmt.Fprintf(w, "%s\t%s\t%s\t%s\n", u.Email, m.Role, u.CreatedAt.Format("2006-01-02"), totp)
		}
		return w.Flush()
	case "delete":
		if fs.NArg() != 1 {
			return errors.New("usage: user delete <email address>")
		}
		email, err := domain.NormalizeEmail(fs.Arg(0))
		if err != nil {
			return err
		}
		u, err := users.FindByEmail(ctx, email)
		if err != nil {
			return fmt.Errorf("%s: %w", email, err)
		}
		if err := users.Delete(ctx, u.ID); err != nil {
			return err
		}
		fmt.Fprintf(os.Stderr, "Account %s deleted, sessions closed.\n", email)
	default:
		return fmt.Errorf("unknown subcommand %q: create | reset | list | delete", cmd)
	}
	return nil
}

// printSecrets shows the secrets of an account, only once.
func printSecrets(w io.Writer, p domain.Portfolio, na app.NewAdmin) {
	fmt.Fprintln(w, "# Admin sign-in secrets: shown only once.")
	fmt.Fprintf(w, "Address: %s\n", na.User.Email)
	if na.Password != "" {
		fmt.Fprintf(w, "Password: %s\n", na.Password)
	}
	fmt.Fprintf(w, "TOTP secret (to enter in the authenticator app): %s\n", na.TOTPSecret)
	fmt.Fprintf(w, "otpauth link (to open on the phone): %s\n", domain.TOTPURI(na.TOTPSecret, "Graphorama", p.Slug+" · "+na.User.Email))
	fmt.Fprintln(w, "Sign in: <site address>/admin. Change the password in “My account” after the first sign-in.")
}
