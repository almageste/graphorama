package contracttest

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/almageste/graphorama/internal/app"
)

// MailBox reads the messages received by the fake server of a Mailer adapter.
type MailBox interface {
	// Received returns the received messages, in order: envelope recipients and raw message
	// (headers and body, as transmitted).
	Received() []ReceivedMail
	// SetDown makes the server unreachable (true) or restores it.
	SetDown(down bool)
}

// ReceivedMail is a message as the server received it.
type ReceivedMail struct {
	To  []string
	Raw string
}

// Mailer checks the contract of app.Mailer (F-41, F-42).
func Mailer(t *testing.T, newMailer func(t *testing.T) (app.Mailer, MailBox)) {
	ctx := context.Background()
	msg := app.Email{To: []string{"alex@example.com"}, ReplyTo: "camille@example.com",
		Subject: "Nouvelle commande 2026-0007 : « Lac d'hiver », tirage 30 × 40 cm",
		Text:    "Bonjour,\n\nCamille Rivière a commandé un tirage.\nTotal : 131 €\n\nAdresse : 12 rue des Lilas, 35000 Rennes\n"}

	t.Run("transmits the message", func(t *testing.T) {
		m, box := newMailer(t)
		if !m.Delivers() {
			t.Fatal("the adapter must deliver messages")
		}
		if err := m.Send(ctx, msg); err != nil {
			t.Fatal(err)
		}
		got := box.Received()
		if len(got) != 1 || len(got[0].To) != 1 || got[0].To[0] != "alex@example.com" {
			t.Fatalf("received: %+v", got)
		}
		raw := got[0].Raw
		for _, want := range []string{"camille@example.com", "text/plain", "charset=utf-8"} {
			if !strings.Contains(strings.ToLower(raw), strings.ToLower(want)) {
				t.Errorf("missing from the message: %q\n%s", want, raw)
			}
		}
	})

	t.Run("refuses header injections", func(t *testing.T) {
		m, box := newMailer(t)
		for name, bad := range map[string]app.Email{
			"subject over two lines":      {To: msg.To, Subject: "Order\r\nBcc: pirate@example.com", Text: "x"},
			"compound recipient":          {To: []string{"alex@example.com, pirate@example.com"}, Subject: "s", Text: "x"},
			"recipient with a line break": {To: []string{"alex@example.com\r\nBcc: pirate@example.com"}, Subject: "s", Text: "x"},
			"reply-to with a line break":  {To: msg.To, ReplyTo: "a@example.com\nBcc: pirate@example.com", Subject: "s", Text: "x"},
			"without recipient":           {Subject: "s", Text: "x"},
		} {
			if err := m.Send(ctx, bad); !errors.Is(err, app.ErrInvalidEmail) {
				t.Errorf("%s: %v", name, err)
			}
		}
		if n := len(box.Received()); n != 0 {
			t.Errorf("%d messages partis", n)
		}
	})

	t.Run("reports an outage", func(t *testing.T) {
		m, box := newMailer(t)
		box.SetDown(true)
		if err := m.Send(ctx, msg); !errors.Is(err, app.ErrMailUnavailable) {
			t.Errorf("outage: %v", err)
		}
		box.SetDown(false)
		if err := m.Send(ctx, msg); err != nil {
			t.Errorf("after the outage: %v", err)
		}
	})
}
