package app_test

import (
	"context"
	"errors"
	"testing"

	"github.com/almageste/graphorama/internal/app"
	"github.com/almageste/graphorama/internal/app/memory"
	"github.com/almageste/graphorama/internal/domain"
)

func TestInitInstance(t *testing.T) {
	ctx := context.Background()
	portfolios, users := &memory.PortfolioRepository{}, memory.NewUserRepository()
	uc := app.InitInstance{Portfolios: portfolios, Users: users, Hasher: memory.PasswordHasher{}, IDs: &memory.IDGenerator{}, Clock: &memory.Clock{}}
	in := app.InitInput{Slug: "portfolio", Name: "Lou · Ceramics", Hostnames: []string{"Lou.example.com"}, Locale: domain.LocaleEnglish, Email: "lou@example.com"}

	for name, c := range map[string]struct {
		change func(*app.InitInput)
		want   error
	}{
		"address":  {func(i *app.InitInput) { i.Email = "lou" }, domain.ErrInvalidEmail},
		"name":     {func(i *app.InitInput) { i.Name = " " }, domain.ErrEmptyName},
		"language": {func(i *app.InitInput) { i.Locale = "de" }, domain.ErrInvalidLocale},
	} {
		bad := in
		c.change(&bad)
		if _, err := uc.Execute(ctx, bad); !errors.Is(err, c.want) {
			t.Errorf("%s: %v, want %v", name, err, c.want)
		}
		if n, _ := portfolios.Count(ctx); n != 0 {
			t.Fatalf("%s: a refused input created a portfolio", name)
		}
	}

	first, err := uc.Execute(ctx, in)
	if err != nil || !first.PortfolioCreated || !first.AdminCreated {
		t.Fatalf("%+v %v", first, err)
	}
	if p := first.Portfolio; p.Name != in.Name || !p.ServesHost("lou.example.com") || p.Settings.Locale != domain.LocaleEnglish {
		t.Errorf("portfolio: %+v", p)
	}
	if first.Admin.Role != domain.RoleInstanceAdmin || first.Admin.Password == "" || first.Admin.TOTPSecret == "" {
		t.Errorf("account: %+v", first.Admin)
	}

	// Second run, even with other answers: nothing changes and no secret comes out.
	in.Name, in.Email = "Someone else", "other@example.com"
	again, err := uc.Execute(ctx, in)
	if err != nil || again.PortfolioCreated || again.AdminCreated || again.Admin.Password != "" || again.Portfolio.Name != "Lou · Ceramics" {
		t.Errorf("second run: %+v %v", again, err)
	}
}
