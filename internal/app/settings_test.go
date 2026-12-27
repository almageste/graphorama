package app_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/almageste/graphorama/internal/app"
	"github.com/almageste/graphorama/internal/app/memory"
	"github.com/almageste/graphorama/internal/domain"
)

func TestManageSettings(t *testing.T) {
	ctx := context.Background()
	repo := &memory.PortfolioRepository{}
	jan := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	alex, _ := domain.NewPortfolio("p1", "alex", "Alex", []string{"photos.alex.example"}, jan)
	alex.Settings.GalleryLayout = domain.LayoutMasonry
	asso, _ := domain.NewPortfolio("p2", "asso", "Asso", []string{"asso.example"}, jan)
	_ = repo.Create(ctx, alex)
	_ = repo.Create(ctx, asso)
	_ = repo.SaveSettings(ctx, "p1", alex.Settings)
	uc := app.ManageSettings{Portfolios: repo}
	in := app.SettingsInput{Hostnames: []string{"photos.alex.example", "WWW.Alex.example"}, AboutMD: "# Moi", ContactMD: "Écrivez-moi", NotifyEmail: "Alex@Example.com", Watermark: domain.Watermark{Text: "© Alex", Opacity: 0.3}}

	p, err := uc.Save(ctx, "p1", domain.RoleInstanceAdmin, "photos.alex.example:443", in)
	if err != nil {
		t.Fatal(err)
	}
	got, _ := repo.FindByHostname(ctx, "www.alex.example")
	if got.ID != "p1" || got.Name != "Alex" || got.Settings.AboutMD != "# Moi" || got.Settings.NotifyEmail != "alex@example.com" ||
		got.Settings.Watermark.Opacity != 0.3 || p.Name != got.Name {
		t.Errorf("saved: %+v", got)
	}
	if got.Settings.GalleryLayout != domain.LayoutMasonry {
		t.Errorf("the appearance must not change: %+v", got.Settings)
	}

	cases := []struct {
		name string
		host string
		edit func(*app.SettingsInput)
		want error
	}{
		{"connection name removed", "photos.alex.example", func(i *app.SettingsInput) { i.Hostnames = []string{"alex.example"} }, app.ErrCurrentHostRemoved},
		{"domain of another portfolio", "photos.alex.example", func(i *app.SettingsInput) { i.Hostnames = append(i.Hostnames, "asso.example") }, app.ErrDuplicatePortfolio},
		{"invalid domain", "photos.alex.example", func(i *app.SettingsInput) { i.Hostnames = append(i.Hostnames, "not a domain") }, domain.ErrInvalidHostname},
		{"invalid address", "photos.alex.example", func(i *app.SettingsInput) { i.NotifyEmail = "alex" }, domain.ErrInvalidEmail},
		{"invalid watermark", "photos.alex.example", func(i *app.SettingsInput) { i.Watermark.Position = "middle" }, domain.ErrInvalidWatermark},
		{"page too long", "photos.alex.example", func(i *app.SettingsInput) { i.AboutMD = strings.Repeat("a", domain.MaxPageMarkdown+1) }, domain.ErrTextTooLong},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			bad := in
			bad.Hostnames = []string{"photos.alex.example", "www.alex.example"}
			c.edit(&bad)
			if _, err := uc.Save(ctx, "p1", domain.RoleInstanceAdmin, c.host, bad); !errors.Is(err, c.want) {
				t.Errorf("error %v, want %v", err, c.want)
			}
			if got, _ := repo.FindByID(ctx, "p1"); got.Settings.AboutMD != "# Moi" || len(got.Hostnames) != 2 {
				t.Errorf("refusal partly applied: %+v", got)
			}
		})
	}

	// Connected through an address that is not in the list (single-portfolio instance, localhost):
	// every name can be changed.
	in.Hostnames = []string{"alex.example"}
	if _, err := uc.Save(ctx, "p1", domain.RoleInstanceAdmin, "localhost:8080", in); err != nil {
		t.Errorf("from localhost: %v", err)
	}
}

// On a shared server, a portfolio admin cannot book the domain name of someone else (F-52).
func TestOnlyInstanceAdminAddsHostname(t *testing.T) {
	ctx := context.Background()
	repo := &memory.PortfolioRepository{}
	uc := app.ManageSettings{Portfolios: repo}
	alex, _ := domain.NewPortfolio("p1", "alex", "Alex", []string{"alex.example"}, time.Now())
	_ = repo.Create(ctx, alex)
	save := func(role domain.Role, hosts ...string) error {
		_, err := uc.Save(ctx, "p1", role, "localhost", app.SettingsInput{Hostnames: hosts})
		return err
	}
	if err := save(domain.RolePortfolioAdmin, "alex.example", "www.alex.example"); err != nil {
		t.Errorf("only portfolio of the server: %v", err)
	}
	asso, _ := domain.NewPortfolio("p2", "asso", "Asso", []string{"asso.example"}, time.Now())
	_ = repo.Create(ctx, asso)
	if err := save(domain.RolePortfolioAdmin, "alex.example", "www.alex.example", "bank.example"); !errors.Is(err, app.ErrHostnameReserved) {
		t.Errorf("shared server: %v, want ErrHostnameReserved", err)
	}
	if _, err := repo.FindByHostname(ctx, "bank.example"); err == nil {
		t.Error("the refused name was saved")
	}
	if err := save(domain.RolePortfolioAdmin, "www.alex.example"); err != nil {
		t.Errorf("removing a name: %v", err)
	}
	if err := save(domain.RoleInstanceAdmin, "www.alex.example", "photos.alex.example"); err != nil {
		t.Errorf("instance admin: %v", err)
	}
}

func TestAPITokenExpiry(t *testing.T) {
	ctx := context.Background()
	tokens := memory.NewAPITokenRepository()
	clock := memory.NewClock(time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC))
	uc := app.APITokens{Tokens: tokens, IDs: &memory.IDGenerator{}, Clock: clock}
	auth := app.AuthenticateAPIToken{Tokens: tokens, Clock: clock}

	tk, secret, err := uc.Create(ctx, "p1", "", "Laptop", 30*24*time.Hour)
	if err != nil || tk.ExpiresAt == nil || !tk.ExpiresAt.Equal(clock.Now().Add(30*24*time.Hour)) {
		t.Fatalf("%+v %v", tk, err)
	}
	if _, err := auth.Execute(ctx, secret); err != nil {
		t.Fatal(err)
	}
	list, _ := uc.List(ctx, "p1")
	if len(list) != 1 || list[0].LastUsedAt == nil || !list[0].LastUsedAt.Equal(clock.Now()) {
		t.Errorf("last use: %+v", list)
	}
	clock.Advance(30 * time.Second)
	_, _ = auth.Execute(ctx, secret)
	if list, _ = uc.List(ctx, "p1"); !list[0].LastUsedAt.Equal(clock.Now().Add(-30 * time.Second)) {
		t.Errorf("written less than a minute apart: %v", list[0].LastUsedAt)
	}
	clock.Advance(30*24*time.Hour - 30*time.Second)
	if _, err := auth.Execute(ctx, secret); !errors.Is(err, domain.ErrInvalidToken) {
		t.Errorf("expired token accepted: %v", err)
	}

	forever, secret2, _ := uc.Create(ctx, "p1", "", "Server", 0)
	clock.Advance(10 * 365 * 24 * time.Hour)
	if _, err := auth.Execute(ctx, secret2); err != nil || forever.ExpiresAt != nil {
		t.Errorf("token without expiry: %v", err)
	}
	if err := uc.Revoke(ctx, "p2", forever.ID); !errors.Is(err, app.ErrAPITokenNotFound) {
		t.Errorf("revocation from another portfolio: %v", err)
	}
	if _, _, err := uc.Create(ctx, "p1", "", strings.Repeat("a", app.MaxTokenLabel+1), 0); !errors.Is(err, domain.ErrTextTooLong) {
		t.Errorf("label too long: %v", err)
	}
}
