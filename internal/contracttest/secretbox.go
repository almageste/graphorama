package contracttest

import (
	"errors"
	"strings"
	"testing"

	"github.com/almageste/graphorama/internal/app"
)

// SecretBox checks the encryption of the secrets (S-07). off is a box without a key.
func SecretBox(t *testing.T, off app.SecretBox, newBox func(*testing.T) app.SecretBox) {
	t.Run("reads back what it sealed", func(t *testing.T) {
		b := newBox(t)
		if !b.Configured() {
			t.Fatal("a box with a key must be configured")
		}
		for _, text := range []string{"JBSWY3DPEHPK3PXP", "sk_live_é", ""} {
			sealed, err := b.Seal(text, "totp:1")
			if err != nil || !app.IsSealed(sealed) || (text != "" && strings.Contains(sealed, text)) {
				t.Fatalf("Seal(%q) = %q, %v", text, sealed, err)
			}
			if got, err := b.Open(sealed, "totp:1"); err != nil || got != text {
				t.Errorf("Open = %q, %v; want %q", got, err, text)
			}
		}
	})

	t.Run("never gives the same value twice", func(t *testing.T) {
		b := newBox(t)
		one, _ := b.Seal("secret", "totp:1")
		two, _ := b.Seal("secret", "totp:1")
		if one == two {
			t.Error("two equal secrets can be recognized")
		}
	})

	t.Run("refuses a moved, altered or clear value", func(t *testing.T) {
		b := newBox(t)
		sealed, _ := b.Seal("secret", "totp:1")
		last := byte('A')
		if sealed[len(sealed)-1] == last {
			last = 'Q'
		}
		for name, c := range map[string][2]string{
			"another context": {sealed, "totp:2"},
			"altered":         {sealed[:len(sealed)-1] + string(last), "totp:1"},
			"cut":             {sealed[:len(app.SealedPrefix)+2], "totp:1"},
			"clear":           {"secret", "totp:1"},
			"empty":           {"", "totp:1"},
		} {
			if got, err := b.Open(c[0], c[1]); !errors.Is(err, app.ErrUnreadableSecret) || got != "" {
				t.Errorf("%s: %q, %v; want ErrUnreadableSecret", name, got, err)
			}
		}
	})

	t.Run("says that it has no key", func(t *testing.T) {
		if off.Configured() {
			t.Error("Configured without a key")
		}
		if v, err := off.Seal("secret", "totp:1"); !errors.Is(err, app.ErrNoSecretsKey) || v != "" {
			t.Errorf("Seal = %q, %v", v, err)
		}
		if _, err := off.Open(app.SealedPrefix+"AAAA", "totp:1"); !errors.Is(err, app.ErrNoSecretsKey) {
			t.Errorf("Open: %v", err)
		}
	})
}
