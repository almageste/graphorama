package app_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/almageste/graphorama/internal/app"
	"github.com/almageste/graphorama/internal/app/memory"
	"github.com/almageste/graphorama/internal/domain"
)

func portfolio(t *testing.T, slug string, hosts ...string) domain.Portfolio {
	t.Helper()
	p, err := domain.NewPortfolio(domain.PortfolioID(slug), slug, slug, hosts, time.Unix(int64(len(slug)), 0))
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func TestResolvePortfolio(t *testing.T) {
	ctx := context.Background()

	t.Run("serves the only portfolio whatever the host", func(t *testing.T) {
		repo := &memory.PortfolioRepository{}
		_ = repo.Create(ctx, portfolio(t, "alex"))
		p, err := app.ResolvePortfolio{Portfolios: repo}.Execute(ctx, "localhost:3000")
		if err != nil || p.Slug != "alex" {
			t.Fatalf("got %v, %v", p.Slug, err)
		}
	})

	t.Run("chooses by hostname when there are several", func(t *testing.T) {
		repo := &memory.PortfolioRepository{}
		_ = repo.Create(ctx, portfolio(t, "alex", "photos.alex.example"))
		_ = repo.Create(ctx, portfolio(t, "asso", "asso.example.org"))
		uc := app.ResolvePortfolio{Portfolios: repo}
		if p, _ := uc.Execute(ctx, "ASSO.example.org:443"); p.Slug != "asso" {
			t.Errorf("got %q", p.Slug)
		}
		if _, err := uc.Execute(ctx, "inconnu.example"); !errors.Is(err, app.ErrPortfolioNotFound) {
			t.Errorf("an unknown host must be refused, got %v", err)
		}
	})

	t.Run("serves nothing on an empty instance", func(t *testing.T) {
		_, err := app.ResolvePortfolio{Portfolios: &memory.PortfolioRepository{}}.Execute(ctx, "x")
		if !errors.Is(err, app.ErrPortfolioNotFound) {
			t.Errorf("got %v", err)
		}
	})
}

func TestEnsureDefaultPortfolio(t *testing.T) {
	ctx := context.Background()
	repo := &memory.PortfolioRepository{}
	uc := app.EnsureDefaultPortfolio{Portfolios: repo, IDs: &memory.IDGenerator{}, Clock: memory.NewClock(time.Now())}

	_, created, err := uc.Execute(ctx, app.DefaultPortfolio{Slug: "galerie", Name: "My gallery"})
	if err != nil || !created {
		t.Fatalf("first start: created=%v err=%v", created, err)
	}
	p, created, err := uc.Execute(ctx, app.DefaultPortfolio{Slug: "other", Name: "Other"})
	if err != nil || created || p.Slug != "galerie" {
		t.Fatalf("second start: %v created=%v err=%v", p.Slug, created, err)
	}
	if n, _ := repo.Count(ctx); n != 1 {
		t.Errorf("%d portfolios, want 1", n)
	}
}

func TestCheckHealth(t *testing.T) {
	report := app.CheckHealth{Probes: []app.HealthProbe{
		memory.HealthProbe{ProbeName: "database", Healthy: true},
		memory.HealthProbe{ProbeName: "storage", Healthy: false},
	}}.Execute(context.Background())
	if report.OK || report.Checks["database"] != "ok" || report.Checks["storage"] != "error" {
		t.Errorf("unexpected report: %+v", report)
	}
}

func TestCheckFileKey(t *testing.T) {
	for _, key := range []string{"web/abc/1200.jpg", "print/x_y-z.jpg"} {
		if err := app.CheckFileKey(key); err != nil {
			t.Errorf("%q refused: %v", key, err)
		}
	}
	for _, key := range []string{"", "../secret", "/absolute", "a//b", "a/./b", "a b", "é.jpg"} {
		if err := app.CheckFileKey(key); !errors.Is(err, app.ErrInvalidFileKey) {
			t.Errorf("%q accepted", key)
		}
	}
}
