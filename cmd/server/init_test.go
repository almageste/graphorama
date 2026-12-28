package main

import (
	"strings"
	"testing"

	"github.com/almageste/graphorama/internal/app"
	"github.com/almageste/graphorama/internal/domain"
)

// The first account is shown in the language of its site (F-55, F-56).
func TestPrintInit(t *testing.T) {
	admin := app.NewAdmin{User: domain.User{ID: "u1", Email: "lou@example.com"}, Password: "S3CRET-pass", TOTPSecret: "JBSWY3DPEHPK3PXP"}
	for _, c := range []struct {
		name    string
		locale  domain.Locale
		created bool
		admin   app.NewAdmin
		want    []string
	}{
		{"English", domain.LocaleEnglish, true, admin, []string{"Site “Lou <3 & Co” created.", "  Password     S3CRET-pass\n", "https://lou.example.com/admin", "instead: JBSWY3DPEHPK3PXP", "█"}},
		{"French", domain.LocaleFrench, true, admin, []string{"Site « Lou <3 & Co » créé.", "  Mot de passe   S3CRET-pass\n", "https://lou.example.com/admin", "application : JBSWY3DPEHPK3PXP", "█"}},
		{"existing account", domain.LocaleFrench, false, app.NewAdmin{User: admin.User}, []string{"Le compte lou@example.com existait déjà"}},
		{"nothing to do", domain.LocaleEnglish, false, app.NewAdmin{}, []string{"It already has an account."}},
	} {
		t.Run(c.name, func(t *testing.T) {
			p := domain.Portfolio{Name: "Lou <3 & Co"}
			p.Settings.Locale = c.locale
			var out strings.Builder
			if err := printInit(&out, app.InitResult{Portfolio: p, PortfolioCreated: true, AdminCreated: c.created, Admin: c.admin}, "https://lou.example.com/admin"); err != nil {
				t.Fatal(err)
			}
			for _, w := range c.want {
				if !strings.Contains(out.String(), w) {
					t.Errorf("%q is missing from:\n%s", w, out.String())
				}
			}
		})
	}
}
