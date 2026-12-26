package main

import (
	"bytes"
	"slices"
	"strings"
	"testing"

	"github.com/almageste/graphorama/internal/app"
	"github.com/almageste/graphorama/internal/domain"
)

// Deployment scripts, kept outside this repository, hide the secrets of a new account from their logs
// by recognizing the start of each line: a new wording here would leak them. Change the scripts first.
func TestAccountSecretsKeepTheirPrefix(t *testing.T) {
	var out bytes.Buffer
	printSecrets(&out, domain.Portfolio{Slug: "alex"},
		app.NewAdmin{User: domain.User{Email: "alex@example.com"}, Password: "S3CRET-pass", TOTPSecret: "S3CRETTOTP"})
	printUnlock(&out, app.UnlockedAdmin{User: domain.User{Email: "alex@example.com"}, Password: "S3CRET-new", Code: "S3CRET"})
	secrets := 0
	for line := range strings.Lines(out.String()) {
		if !strings.Contains(line, "S3CRET") {
			continue
		}
		secrets++
		if !slices.ContainsFunc([]string{"Password: ", "Rescue code: ", "TOTP secret", "otpauth link"},
			func(prefix string) bool { return strings.HasPrefix(line, prefix) }) {
			t.Errorf("unknown prefix: %q", line)
		}
	}
	if secrets != 5 {
		t.Fatalf("%d secret lines, want 5", secrets)
	}
}
