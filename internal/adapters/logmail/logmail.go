// Package logmail replaces sending emails when no SMTP server is configured: the message is noted
// in the log (subject and masked recipients, without the buyer's data), and the admin shows the
// order to process (SPEC §6).
package logmail

import (
	"context"
	"log/slog"
	"strings"

	"github.com/almageste/graphorama/internal/app"
)

// Mailer writes to the log.
type Mailer struct{ Logger *slog.Logger }

var _ app.Mailer = Mailer{}

func (m Mailer) Send(ctx context.Context, e app.Email) error {
	if err := app.CheckEmail(e); err != nil {
		return err
	}
	m.Logger.InfoContext(ctx, "email not sent (no SMTP server configured)", "subject", e.Subject, "to", masked(e.To))
	return nil
}

func (Mailer) Delivers() bool { return false }

// masked masks the addresses: the log goes to the hosting provider, and the buyer's address has no
// business there.
func masked(addrs []string) string {
	out := make([]string, len(addrs))
	for i, a := range addrs {
		out[i] = app.MaskEmail(a)
	}
	return strings.Join(out, ", ")
}
