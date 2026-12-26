package secretbox

import (
	"strings"
	"testing"

	"github.com/almageste/graphorama/internal/app"
	"github.com/almageste/graphorama/internal/contracttest"
)

func TestContract(t *testing.T) {
	contracttest.SecretBox(t, Box{}, func(t *testing.T) app.SecretBox {
		b, err := New(strings.Repeat("k", 32))
		if err != nil {
			t.Fatal(err)
		}
		return b
	})
}

// A restarted server reads what the previous one wrote; another key reads nothing.
func TestKey(t *testing.T) {
	a, _ := New(strings.Repeat("a", 32))
	again, _ := New(strings.Repeat("a", 32))
	other, _ := New(strings.Repeat("b", 32))
	sealed, err := a.Seal("secret", "totp:1")
	if err != nil {
		t.Fatal(err)
	}
	if got, err := again.Open(sealed, "totp:1"); err != nil || got != "secret" {
		t.Errorf("same key: %q, %v", got, err)
	}
	if got, err := other.Open(sealed, "totp:1"); err == nil {
		t.Errorf("another key opened it: %q", got)
	}
}
