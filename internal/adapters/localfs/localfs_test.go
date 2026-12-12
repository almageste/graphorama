package localfs

import (
	"context"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/almageste/graphorama/internal/app"
	"github.com/almageste/graphorama/internal/app/memory"
	"github.com/almageste/graphorama/internal/contracttest"
)

const secret = "0123456789abcdef0123456789abcdef"

func newPrivate(t *testing.T, clock app.Clock) PrivateStore {
	t.Helper()
	s, err := NewPrivateStore(t.TempDir(), "http://localhost/files", secret, clock)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	return s
}

func TestContracts(t *testing.T) {
	t.Run("PublicFileStore", func(t *testing.T) {
		contracttest.PublicFileStore(t, func(t *testing.T) app.PublicFileStore {
			s, err := NewPublicStore(t.TempDir(), "/media")
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = s.Close() })
			return s
		})
	})
	t.Run("PrivateFileStore", func(t *testing.T) {
		contracttest.PrivateFileStore(t, func(t *testing.T) app.PrivateFileStore {
			return newPrivate(t, memory.NewClock(time.Now()))
		})
	})
}

func TestSignedURL(t *testing.T) {
	clock := memory.NewClock(time.Now())
	s := newPrivate(t, clock)
	raw, err := s.SignedGetURL(context.Background(), "print/abc.jpg", time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	u, _ := url.Parse(raw)
	exp, sig := u.Query().Get("expires"), u.Query().Get("signature")

	if !strings.HasPrefix(raw, "http://localhost/files/print/abc.jpg?") {
		t.Errorf("unexpected URL: %s", raw)
	}
	if !s.Verify("print/abc.jpg", exp, sig) {
		t.Error("a valid signature is refused")
	}
	if s.Verify("print/other.jpg", exp, sig) {
		t.Error("a signature is accepted for another file")
	}
	if s.Verify("print/abc.jpg", exp+"0", sig) {
		t.Error("a changed expiry date is accepted")
	}
	clock.Advance(61 * time.Second)
	if s.Verify("print/abc.jpg", exp, sig) {
		t.Error("an expired URL is accepted")
	}
}

func TestShortSecretRefused(t *testing.T) {
	if _, err := NewPrivateStore(t.TempDir(), "http://x/files", "court", memory.NewClock(time.Now())); err == nil {
		t.Error("a secret that is too short is accepted")
	}
}
