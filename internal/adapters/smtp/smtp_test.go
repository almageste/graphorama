package smtp

import (
	"bufio"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"errors"
	"io"
	"math/big"
	"mime/quotedprintable"
	"net"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/almageste/graphorama/internal/app"
	"github.com/almageste/graphorama/internal/contracttest"
)

// fakeServer is a minimal SMTP server: EHLO, STARTTLS, AUTH PLAIN, MAIL, RCPT, DATA, QUIT.
type fakeServer struct {
	ln       net.Listener
	tls      *tls.Config
	user     string
	password string

	mu       sync.Mutex
	received []contracttest.ReceivedMail
	down     bool
	authed   bool
	usedTLS  bool
}

func newFakeServer(t *testing.T, tlsConfig *tls.Config) *fakeServer {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	s := &fakeServer{ln: ln, tls: tlsConfig, user: "user", password: "secret"}
	t.Cleanup(func() { ln.Close() })
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go s.serve(c)
		}
	}()
	return s
}

func (s *fakeServer) port() int { return s.ln.Addr().(*net.TCPAddr).Port }

func (s *fakeServer) Received() []contracttest.ReceivedMail {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]contracttest.ReceivedMail(nil), s.received...)
}

func (s *fakeServer) SetDown(down bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.down = down
}

func (s *fakeServer) serve(c net.Conn) {
	defer c.Close()
	s.mu.Lock()
	down := s.down
	s.mu.Unlock()
	if down {
		io.WriteString(c, "421 service unavailable\r\n")
		return
	}
	r, w := bufio.NewReader(c), c
	reply := func(line string) { io.WriteString(w, line+"\r\n") }
	reply("220 fake SMTP")
	var to []string
	secure := false
	for {
		line, err := r.ReadString('\n')
		if err != nil {
			return
		}
		cmd := strings.TrimRight(line, "\r\n")
		verb := strings.ToUpper(strings.SplitN(cmd, " ", 2)[0])
		switch verb {
		case "EHLO", "HELO":
			if s.tls != nil && !secure {
				reply("250-faux\r\n250-STARTTLS\r\n250 AUTH PLAIN")
			} else {
				reply("250-faux\r\n250 AUTH PLAIN")
			}
		case "STARTTLS":
			reply("220 allons-y")
			tc := tls.Server(c, s.tls)
			if tc.Handshake() != nil {
				return
			}
			c, r, w, secure = tc, bufio.NewReader(tc), tc, true
			s.mu.Lock()
			s.usedTLS = true
			s.mu.Unlock()
		case "AUTH":
			raw, _ := base64.StdEncoding.DecodeString(strings.TrimPrefix(cmd, "AUTH PLAIN "))
			if string(raw) != "\x00"+s.user+"\x00"+s.password {
				reply("535 credentials refused")
				continue
			}
			s.mu.Lock()
			s.authed = true
			s.mu.Unlock()
			reply("235 ok")
		case "MAIL":
			to = nil
			reply("250 ok")
		case "RCPT":
			to = append(to, strings.Trim(strings.TrimPrefix(cmd, "RCPT TO:"), "<>"))
			reply("250 ok")
		case "DATA":
			reply("354 send")
			var b strings.Builder
			for {
				l, err := r.ReadString('\n')
				if err != nil {
					return
				}
				if l == ".\r\n" {
					break
				}
				b.WriteString(l)
			}
			s.mu.Lock()
			s.received = append(s.received, contracttest.ReceivedMail{To: to, Raw: b.String()})
			s.mu.Unlock()
			reply("250 received")
		case "QUIT":
			reply("221 goodbye")
			return
		default:
			reply("502 unknown")
		}
	}
}

func TestContract(t *testing.T) {
	contracttest.Mailer(t, func(t *testing.T) (app.Mailer, contracttest.MailBox) {
		srv := newFakeServer(t, nil)
		m, err := New(Options{Host: "127.0.0.1", Port: srv.port(), Security: NoTLS, Username: "user", Password: "secret",
			From: "Galerie d'Alex <galerie@example.com>", Timeout: 5 * time.Second})
		if err != nil {
			t.Fatal(err)
		}
		return m, srv
	})
}

func selfSigned(t *testing.T) (*tls.Config, *x509.CertPool) {
	t.Helper()
	key, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	tpl := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "127.0.0.1"},
		IPAddresses: []net.IP{net.ParseIP("127.0.0.1")}, NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour),
		KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}}
	der, err := x509.CreateCertificate(rand.Reader, tpl, tpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	cert, _ := x509.ParseCertificate(der)
	pool := x509.NewCertPool()
	pool.AddCert(cert)
	return &tls.Config{Certificates: []tls.Certificate{{Certificate: [][]byte{der}, PrivateKey: key}}}, pool
}

func TestStartTLSAndMessage(t *testing.T) {
	serverTLS, pool := selfSigned(t)
	srv := newFakeServer(t, serverTLS)
	m, err := New(Options{Host: "127.0.0.1", Port: srv.port(), Username: "user", Password: "secret",
		From: "Galerie d'Alex <galerie@example.com>", TLSConfig: &tls.Config{RootCAs: pool, ServerName: "127.0.0.1"},
		Now: func() time.Time { return time.Date(2026, 12, 21, 10, 0, 0, 0, time.UTC) }})
	if err != nil {
		t.Fatal(err)
	}
	err = m.Send(context.Background(), app.Email{To: []string{"camille@example.com"}, ReplyTo: "alex@example.com",
		Subject: "Votre commande 2026-0007 : « Lac d'hiver »", Text: "Bonjour Camille,\nMerci pour votre commande : 131 €.\n" + strings.Repeat("é", 100)})
	if err != nil {
		t.Fatal(err)
	}
	srv.mu.Lock()
	usedTLS, authed := srv.usedTLS, srv.authed
	srv.mu.Unlock()
	if !usedTLS || !authed {
		t.Errorf("STARTTLS %v, authentication %v", usedTLS, authed)
	}
	raw := srv.Received()[0].Raw
	head, body, _ := strings.Cut(raw, "\r\n\r\n")
	for _, want := range []string{
		`From: "Galerie d'Alex" <galerie@example.com>`, "To: camille@example.com", "Reply-To: alex@example.com",
		"Subject: =?utf-8?q?Votre_commande_2026-0007_:_=C2=AB_Lac_d'hiver_=C2=BB?=",
		"Date: Mon, 21 Dec 2026 10:00:00 +0000", "Message-ID: <", "@example.com>",
		"Content-Type: text/plain; charset=utf-8", "Content-Transfer-Encoding: quoted-printable",
	} {
		if !strings.Contains(head, want) {
			t.Errorf("missing header: %s\n%s", want, head)
		}
	}
	decoded, _ := io.ReadAll(quotedprintable.NewReader(strings.NewReader(body)))
	if !strings.Contains(string(decoded), "Merci pour votre commande : 131 €.\r\n") || !strings.Contains(string(decoded), strings.Repeat("é", 100)) {
		t.Errorf("body: %q", decoded)
	}
	for _, l := range strings.Split(raw, "\r\n") {
		if len(l) > 78 {
			t.Errorf("line of %d characters: %q", len(l), l)
		}
	}
}

func TestStartTLSRequired(t *testing.T) {
	srv := newFakeServer(t, nil) // does not offer STARTTLS
	m, _ := New(Options{Host: "127.0.0.1", Port: srv.port(), From: "g@example.com", Timeout: 2 * time.Second})
	err := m.Send(context.Background(), app.Email{To: []string{"a@example.com"}, Subject: "s", Text: "t"})
	if !errors.Is(err, app.ErrMailUnavailable) || len(srv.Received()) != 0 {
		t.Errorf("clear text send: %v", err)
	}
}

func TestWrongPassword(t *testing.T) {
	srv := newFakeServer(t, nil)
	m, _ := New(Options{Host: "127.0.0.1", Port: srv.port(), Security: NoTLS, Username: "user", Password: "fake", From: "g@example.com"})
	if err := m.Send(context.Background(), app.Email{To: []string{"a@example.com"}, Subject: "s", Text: "t"}); !errors.Is(err, app.ErrMailUnavailable) {
		t.Errorf("wrong password: %v", err)
	}
}

func TestNewChecksConfiguration(t *testing.T) {
	for name, o := range map[string]Options{
		"without a server":           {From: "g@example.com"},
		"clear text to the internet": {Host: "smtp.example.com", Security: NoTLS, From: "g@example.com"},
		"unknown encryption":         {Host: "smtp.example.com", Security: "ssl", From: "g@example.com"},
		"username without a secret":  {Host: "smtp.example.com", Username: "u", From: "g@example.com"},
		"invalid sender":             {Host: "smtp.example.com", From: "galerie"},
		"invalid port":               {Host: "smtp.example.com", Port: 70000, From: "g@example.com"},
	} {
		if _, err := New(o); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	for port, want := range map[int]Security{587: StartTLS, 2525: StartTLS, 465: ImplicitTLS} {
		m, err := New(Options{Host: "smtp.example.com", Port: port, From: "g@example.com"})
		if err != nil || m.o.Security != want {
			t.Errorf("port %s: %v, %v", strconv.Itoa(port), m, err)
		}
	}
}
