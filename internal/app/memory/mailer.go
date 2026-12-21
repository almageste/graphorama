package memory

import (
	"context"
	"strings"
	"sync"

	"github.com/almageste/graphorama/internal/app"
)

// Mailer keeps emails in memory, after the same checks as a real send.
type Mailer struct {
	mu   sync.Mutex
	sent []app.Email
	// Down simulates an unreachable server.
	Down bool
}

var _ app.Mailer = (*Mailer)(nil)

func (m *Mailer) Send(_ context.Context, e app.Email) error {
	if err := app.CheckEmail(e); err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.Down {
		return app.ErrMailUnavailable
	}
	m.sent = append(m.sent, e)
	return nil
}

func (m *Mailer) Delivers() bool { return true }

// Sent returns the messages sent.
func (m *Mailer) Sent() []app.Email {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]app.Email(nil), m.sent...)
}

// Raw presents a message as a server would receive it (for the contract suite).
func Raw(e app.Email) string {
	var b strings.Builder
	b.WriteString("To: " + strings.Join(e.To, ", ") + "\r\n")
	if e.ReplyTo != "" {
		b.WriteString("Reply-To: " + e.ReplyTo + "\r\n")
	}
	b.WriteString("Subject: " + e.Subject + "\r\nContent-Type: text/plain; charset=utf-8\r\n\r\n" + e.Text)
	return b.String()
}
