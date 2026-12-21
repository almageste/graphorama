// Package smtp sends the emails through an SMTP server: Scaleway Transactional Email, a regular
// provider, a test mailbox (Mailtrap, Mailpit) or the hosting provider's server. Standard library
// only (net/smtp).
package smtp

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/tls"
	"errors"
	"fmt"
	"mime"
	"mime/quotedprintable"
	"net"
	"net/mail"
	"net/smtp"
	"strconv"
	"strings"
	"time"

	"github.com/almageste/graphorama/internal/app"
)

// Security is the encryption of the connection to the server.
type Security string

const (
	// StartTLS: clear text connection, then mandatory switch to TLS (port 587, 2525).
	StartTLS Security = "starttls"
	// ImplicitTLS: TLS from the start of the connection (port 465).
	ImplicitTLS Security = "tls"
	// NoTLS: no encryption, only to the local machine (Mailpit, local relay).
	NoTLS Security = "none"
)

// Options configures the adapter.
type Options struct {
	Host     string
	Port     int
	Security Security
	Username string
	Password string
	// From is the sender, “Name <address>” or “address”.
	From string
	// Timeout bounds a connection and a send (30 s by default).
	Timeout time.Duration
	// TLSConfig replaces the TLS configuration (tests).
	TLSConfig *tls.Config
	Now       func() time.Time
}

// Mailer sends through SMTP.
type Mailer struct {
	o    Options
	from *mail.Address
}

var _ app.Mailer = (*Mailer)(nil)

// New checks the configuration.
func New(o Options) (*Mailer, error) {
	o.Host = strings.TrimSpace(o.Host)
	if o.Host == "" || strings.ContainsAny(o.Host, " /:") {
		return nil, fmt.Errorf("invalid SMTP server %q", o.Host)
	}
	if o.Security == "" {
		o.Security = StartTLS
		if o.Port == 465 {
			o.Security = ImplicitTLS
		}
	}
	if o.Port == 0 {
		o.Port = map[Security]int{StartTLS: 587, ImplicitTLS: 465, NoTLS: 25}[o.Security]
	}
	switch o.Security {
	case StartTLS, ImplicitTLS:
	case NoTLS:
		if !isLocal(o.Host) {
			return nil, fmt.Errorf("unencrypted SMTP refused to %s: only to the local machine", o.Host)
		}
	default:
		return nil, fmt.Errorf("unknown SMTP encryption %q: starttls, tls or none", o.Security)
	}
	if o.Port < 1 || o.Port > 65535 {
		return nil, fmt.Errorf("invalid SMTP port %d", o.Port)
	}
	if (o.Username == "") != (o.Password == "") {
		return nil, errors.New("SMTP username and password go together")
	}
	from, err := mail.ParseAddress(o.From)
	if err != nil {
		return nil, fmt.Errorf("invalid sender %q: %w", o.From, err)
	}
	if o.Timeout <= 0 {
		o.Timeout = 30 * time.Second
	}
	if o.Now == nil {
		o.Now = time.Now
	}
	return &Mailer{o: o, from: from}, nil
}

func (m *Mailer) Delivers() bool { return true }

func (m *Mailer) Send(ctx context.Context, e app.Email) error {
	if err := app.CheckEmail(e); err != nil {
		return err
	}
	msg, err := m.message(e)
	if err != nil {
		return err
	}
	if err := m.deliver(ctx, e.To, msg); err != nil {
		return fmt.Errorf("%w: %v", app.ErrMailUnavailable, err)
	}
	return nil
}

// message composes the message: UTF-8 plain text in quoted-printable, encoded subject (RFC 2047).
func (m *Mailer) message(e app.Email) ([]byte, error) {
	var b bytes.Buffer
	header := func(k, v string) { b.WriteString(k + ": " + v + "\r\n") }
	header("From", m.from.String())
	header("To", strings.Join(e.To, ", "))
	if e.ReplyTo != "" {
		header("Reply-To", e.ReplyTo)
	}
	header("Subject", mime.QEncoding.Encode("utf-8", e.Subject))
	header("Date", m.o.Now().Format(time.RFC1123Z))
	domainPart := m.from.Address[strings.LastIndexByte(m.from.Address, '@')+1:]
	header("Message-ID", "<"+strings.ToLower(rand.Text())+"@"+domainPart+">")
	header("MIME-Version", "1.0")
	header("Content-Type", "text/plain; charset=utf-8")
	header("Content-Transfer-Encoding", "quoted-printable")
	b.WriteString("\r\n")
	qp := quotedprintable.NewWriter(&b)
	text := strings.ReplaceAll(strings.ReplaceAll(e.Text, "\r\n", "\n"), "\n", "\r\n")
	if _, err := qp.Write([]byte(text)); err != nil {
		return nil, err
	}
	if err := qp.Close(); err != nil {
		return nil, err
	}
	return b.Bytes(), nil
}

func (m *Mailer) deliver(ctx context.Context, to []string, msg []byte) error {
	ctx, cancel := context.WithTimeout(ctx, m.o.Timeout)
	defer cancel()
	addr := net.JoinHostPort(m.o.Host, strconv.Itoa(m.o.Port))
	tlsConfig := m.o.TLSConfig
	if tlsConfig == nil {
		tlsConfig = &tls.Config{ServerName: m.o.Host, MinVersion: tls.VersionTLS12}
	}
	var conn net.Conn
	var err error
	if m.o.Security == ImplicitTLS {
		conn, err = (&tls.Dialer{Config: tlsConfig}).DialContext(ctx, "tcp", addr)
	} else {
		conn, err = (&net.Dialer{}).DialContext(ctx, "tcp", addr)
	}
	if err != nil {
		return err
	}
	defer conn.Close()
	deadline, _ := ctx.Deadline()
	_ = conn.SetDeadline(deadline)
	c, err := smtp.NewClient(conn, m.o.Host)
	if err != nil {
		return err
	}
	defer c.Close()
	if err := c.Hello("localhost"); err != nil {
		return err
	}
	if m.o.Security == StartTLS {
		if ok, _ := c.Extension("STARTTLS"); !ok {
			return errors.New("the server does not offer STARTTLS")
		}
		if err := c.StartTLS(tlsConfig); err != nil {
			return err
		}
	}
	if m.o.Username != "" {
		if err := c.Auth(smtp.PlainAuth("", m.o.Username, m.o.Password, m.o.Host)); err != nil {
			return fmt.Errorf("authentication: %w", err)
		}
	}
	if err := c.Mail(m.from.Address); err != nil {
		return err
	}
	for _, r := range to {
		if err := c.Rcpt(r); err != nil {
			return err
		}
	}
	w, err := c.Data()
	if err != nil {
		return err
	}
	if _, err := w.Write(msg); err != nil {
		return err
	}
	if err := w.Close(); err != nil {
		return err
	}
	return c.Quit()
}

func isLocal(host string) bool {
	if host == "localhost" || strings.HasSuffix(host, ".localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}
