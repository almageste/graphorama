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
	t.Run("ArchiveStore", func(t *testing.T) {
		contracttest.ArchiveStore(t, func(t *testing.T) app.ArchiveStore {
			s, err := NewArchiveStore(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = s.Close() })
			return s
		})
	})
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
	t.Run("UploadSigner web", func(t *testing.T) {
		contracttest.UploadSigner(t, func(t *testing.T) app.UploadSigner {
			s, _ := NewPublicStore(t.TempDir(), "/media")
			t.Cleanup(func() { _ = s.Close() })
			s, err := s.EnableUploads("http://localhost/uploads", secret, memory.NewClock(time.Now()))
			if err != nil {
				t.Fatal(err)
			}
			return s
		})
	})
	t.Run("UploadSigner print", func(t *testing.T) {
		contracttest.UploadSigner(t, func(t *testing.T) app.UploadSigner {
			s, err := newPrivate(t, memory.NewClock(time.Now())).EnableUploads("http://localhost/uploads")
			if err != nil {
				t.Fatal(err)
			}
			return s
		})
	})
}

func TestUploadSignature(t *testing.T) {
	clock := memory.NewClock(time.Now())
	pub, _ := NewPublicStore(t.TempDir(), "/media")
	pub, _ = pub.EnableUploads("http://localhost/uploads", secret, clock)
	priv, _ := newPrivate(t, clock).EnableUploads("http://localhost/uploads")
	up, err := pub.SignedPutURL(context.Background(), "p1/a/480.jpg", app.PutOptions{ContentType: "image/jpeg"}, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(up.URL, "http://localhost/uploads/web/p1/a/480.jpg?") {
		t.Errorf("unexpected URL: %s", up.URL)
	}
	u, _ := url.Parse(up.URL)
	exp, sig := u.Query().Get("expires"), u.Query().Get("signature")
	cases := []struct {
		name         string
		verify       func(key, ct, exp, sig string) bool
		key, ct, exp string
		want         bool
	}{
		{"valid", pub.VerifyUpload, "p1/a/480.jpg", "image/jpeg", exp, true},
		{"other key", pub.VerifyUpload, "p1/a/1200.jpg", "image/jpeg", exp, false},
		{"other type", pub.VerifyUpload, "p1/a/480.jpg", "text/html", exp, false},
		{"other expiry", pub.VerifyUpload, "p1/a/480.jpg", "image/jpeg", exp + "0", false},
		// A web upload signature is valid neither for the print folder nor for reading.
		{"other location", priv.VerifyUpload, "p1/a/480.jpg", "image/jpeg", exp, false},
		{"signed read", func(k, _, e, s string) bool { return priv.Verify(k, e, s) }, "p1/a/480.jpg", "", exp, false},
	}
	for _, c := range cases {
		if got := c.verify(c.key, c.ct, c.exp, sig); got != c.want {
			t.Errorf("%s: %v", c.name, got)
		}
	}
	clock.Advance(61 * time.Second)
	if pub.VerifyUpload("p1/a/480.jpg", "image/jpeg", exp, sig) {
		t.Error("an expired upload URL is accepted")
	}
	var disabled PublicStore
	if _, err := disabled.SignedPutURL(context.Background(), "p1/a.jpg", app.PutOptions{}, time.Minute); err == nil {
		t.Error("upload signed without configuration")
	}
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
