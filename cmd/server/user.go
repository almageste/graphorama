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
	"github.com/almageste/graphorama/internal/adapters/qrcode"
	"github.com/almageste/graphorama/internal/adapters/system"
	"github.com/almageste/graphorama/internal/app"
	"github.com/almageste/graphorama/internal/config"
	"github.com/almageste/graphorama/internal/domain"
)

// runUser manages the web admin accounts (F-30, S-03): creation, reset (lost password and TOTP
// code), list and deletion. Secrets are shown only once, on standard output.
func runUser(ctx context.Context, lookup config.Lookup, args []string, stdin io.Reader, stdout io.Writer) error {
	if len(args) == 0 {
		return errors.New("subcommand expected: user create | unlock | reset | list | revoke | delete")
	}
	cmd := args[0]
	fs := flag.NewFlagSet("user "+cmd, flag.ContinueOnError)
	slug := fs.String("portfolio", "", "portfolio slug (default: the first portfolio of the instance)")
	role := fs.String("role", "", "role: portfolio_admin (default) or instance_admin; without it, an existing account keeps its role (create)")
	fromStdin := fs.Bool("password-stdin", false, "read the password from standard input instead of generating one (create)")
	newPassword := fs.Bool("new-password", false, "also replace a forgotten password (unlock)")
	if err := fs.Parse(args[1:]); err != nil {
		return err
	}
	pool, p, err := openPortfolio(ctx, lookup, *slug)
	if err != nil {
		return err
	}
	defer pool.Close()
	users, err := openUsers(lookup, pool)
	if err != nil {
		return err
	}
	portfolios := postgres.PortfolioRepository{Pool: pool}
	sessions := postgres.AdminSessionRepository{Pool: pool}
	tokens, clock := postgres.APITokenRepository{Pool: pool}, system.Clock{}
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
		na, created, err := app.CreateAdmin{Portfolios: portfolios, Users: users, Hasher: hasher, IDs: system.UUIDGenerator{}, Clock: system.Clock{}}.
			Execute(ctx, p.ID, fs.Arg(0), password, domain.Role(*role))
		if err != nil {
			return accessError(err, p, fs.Arg(0))
		}
		if !created {
			fmt.Fprintf(os.Stderr, "Account %s already existed: it manages portfolio %s (role %s). Its secrets have not changed.\n", na.User.Email, p.Slug, na.Role)
			return nil
		}
		fmt.Fprintf(os.Stderr, "Account %s created for portfolio %s.\n", na.User.Email, p.Slug)
		if *fromStdin {
			na.Password = ""
		}
		return showSecrets(stdout, p, na)
	case "reset":
		if fs.NArg() != 1 {
			return errors.New("usage: user reset <email address>")
		}
		na, err := app.ResetAdmin{Users: users, Sessions: sessions, Tokens: tokens, Hasher: hasher, Clock: clock}.Execute(ctx, fs.Arg(0))
		if err != nil {
			return err
		}
		fmt.Fprintf(os.Stderr, "Account %s reset: new password, new code, sessions closed, API tokens revoked.\n", na.User.Email)
		warnServerTokens(ctx, tokens, clock, p)
		return showSecrets(stdout, p, na)
	case "unlock":
		if fs.NArg() != 1 {
			return errors.New("usage: user unlock [-new-password] <email address>")
		}
		ua, err := app.UnlockAdmin{Users: users, Sessions: sessions, Hasher: hasher, Clock: system.Clock{}}.Execute(ctx, fs.Arg(0), *newPassword)
		if err != nil {
			return err
		}
		printUnlock(stdout, ua)
	case "list":
		list, err := users.ListMembers(ctx, p.ID)
		if err != nil {
			return err
		}
		w := tabwriter.NewWriter(stdout, 0, 4, 2, ' ', 0)
		fmt.Fprintln(w, "ADDRESS\tROLE\tCREATED ON\tTOTP CODE")
		row := func(u domain.User, role string) {
			totp := "yes"
			if u.TOTPSecret == "" {
				totp = "no"
			}
			fmt.Fprintf(w, "%s\t%s\t%s\t%s\n", u.Email, role, u.CreatedAt.Format("2006-01-02"), totp)
		}
		for _, u := range list {
			m, err := users.MembershipOf(ctx, p.ID, u.ID)
			if err != nil {
				return err
			}
			row(u, string(m.Role))
		}
		admins, err := app.InstanceAdmins(ctx, portfolios, users)
		if err != nil {
			return err
		}
		for _, a := range admins {
			if a.Portfolio.ID != p.ID {
				row(a.User, fmt.Sprintf("%s (of portfolio %s, opens every site)", domain.RoleInstanceAdmin, a.Portfolio.Slug))
			}
		}
		return w.Flush()
	case "revoke":
		if fs.NArg() != 1 {
			return errors.New("usage: user revoke [-portfolio <slug>] <email address>")
		}
		if err := (app.RevokeAdmin{Portfolios: portfolios, Users: users, Sessions: sessions, Tokens: tokens, Clock: clock}).Execute(ctx, p.ID, fs.Arg(0)); err != nil {
			return accessError(err, p, fs.Arg(0))
		}
		fmt.Fprintf(os.Stderr, "Account %s no longer manages portfolio %s: sessions closed, its API tokens revoked.\n", fs.Arg(0), p.Slug)
		warnServerTokens(ctx, tokens, clock, p)
	case "delete":
		if fs.NArg() != 1 {
			return errors.New("usage: user delete <email address>")
		}
		if err := (app.DeleteAdmin{Portfolios: portfolios, Users: users}).Execute(ctx, fs.Arg(0)); err != nil {
			return accessError(err, p, fs.Arg(0))
		}
		fmt.Fprintf(os.Stderr, "Account %s deleted, with its sessions and its API tokens.\n", fs.Arg(0))
		warnServerTokens(ctx, tokens, clock, p)
	default:
		return fmt.Errorf("unknown subcommand %q: create | unlock | reset | list | revoke | delete", cmd)
	}
	return nil
}

// warnServerTokens reminds that tokens without an account keep working. A failure only hides the
// reminder: the command itself has succeeded.
func warnServerTokens(ctx context.Context, tokens app.APITokenRepository, clock app.Clock, p domain.Portfolio) {
	if n, err := app.ActiveServerTokens(ctx, tokens, clock, p.ID); err == nil && n > 0 {
		fmt.Fprintf(os.Stderr, "Portfolio %s has %d active API token(s) that belong to no account and still work: see token list and token revoke -portfolio %s <id>.\n", p.Slug, n, p.Slug)
	}
}

// accessError says what to do when an access cannot be withdrawn.
func accessError(err error, p domain.Portfolio, email string) error {
	switch {
	case errors.Is(err, app.ErrStillInstanceAdmin):
		return fmt.Errorf("%w.\nNothing changed. To withdraw this role: user revoke in that portfolio (-portfolio), or user delete %s", err, email)
	case errors.Is(err, app.ErrLastInstanceAdmin):
		return fmt.Errorf("%w.\nNothing changed. Give the role to someone else first: user create -portfolio %s -role %s <email address>", err, p.Slug, domain.RoleInstanceAdmin)
	}
	return err
}

// showSecrets adds the QR code to the secrets in a terminal only: elsewhere, such as the logs of a
// deployment, a script can hide the lines of printSecrets but not a drawing.
func showSecrets(stdout io.Writer, p domain.Portfolio, na app.NewAdmin) error {
	printSecrets(stdout, p, na)
	f, ok := stdout.(*os.File)
	if !ok {
		return nil
	}
	if info, err := f.Stat(); err != nil || info.Mode()&os.ModeCharDevice == 0 {
		return nil
	}
	fmt.Fprintln(stdout, "\nOr scan this code with the authenticator app:")
	return qrcode.Terminal(stdout, totpURI(p, na))
}

func totpURI(p domain.Portfolio, na app.NewAdmin) string {
	return domain.TOTPURI(na.TOTPSecret, "Graphorama", p.Slug+" · "+na.User.Email)
}

// printSecrets shows the secrets of an account, only once.
func printSecrets(w io.Writer, p domain.Portfolio, na app.NewAdmin) {
	fmt.Fprintln(w, "# Admin sign-in secrets: shown only once.")
	fmt.Fprintf(w, "Address: %s\n", na.User.Email)
	if na.Password != "" {
		fmt.Fprintf(w, "Password: %s\n", na.Password)
	}
	fmt.Fprintf(w, "TOTP secret (to enter in the authenticator app): %s\n", na.TOTPSecret)
	fmt.Fprintf(w, "otpauth link (to open on the phone): %s\n", totpURI(p, na))
	fmt.Fprintln(w, "Sign in: <site address>/admin. Change the password in “My account” after the first sign-in.")
}

// printUnlock shows a rescue code, only once. The deployment scripts hide the lines “Password” and
// “Rescue code” from their logs.
func printUnlock(w io.Writer, ua app.UnlockedAdmin) {
	fmt.Fprintln(w, "# Rescue code: shown only once.")
	fmt.Fprintf(w, "Address: %s\n", ua.User.Email)
	if ua.Password != "" {
		fmt.Fprintf(w, "Password: %s\n", ua.Password)
	}
	fmt.Fprintf(w, "Rescue code: %s\n", ua.Code)
	fmt.Fprintf(w, "Works once, until %s. Sign in at <site address>/admin with the password, then type this code instead of the one of the app: the page then shows a QR code to set up a new app.\n",
		ua.Expires.Format("2006-01-02 15:04 MST"))
}
