package contracttest

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/almageste/graphorama/internal/app"
	"github.com/almageste/graphorama/internal/domain"
)

// Appearances checks the drafts and versions of the appearance (F-65), and portfolio isolation.
func Appearances(t *testing.T, newRepos func(t *testing.T) (app.PortfolioRepository, app.AppearanceRepository)) {
	ctx := context.Background()
	const (
		a = domain.PortfolioID("10000000-0000-4000-8000-0000000000d1")
		b = domain.PortfolioID("10000000-0000-4000-8000-0000000000d2")
	)
	portfolios, repo := newRepos(t)
	for i, pid := range []domain.PortfolioID{a, b} {
		p, _ := domain.NewPortfolio(pid, []string{"look-a", "look-b"}[i], "P", nil, time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC))
		if err := portfolios.Create(ctx, p); err != nil {
			t.Fatal(err)
		}
	}
	versions := func(pid domain.PortfolioID) domain.AppearanceVersions {
		t.Helper()
		v, err := repo.Versions(ctx, pid)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	if v := versions(a); v.Draft != nil || v.Previous != nil {
		t.Errorf("before any change: %+v", v)
	}

	p, err := portfolios.FindByID(ctx, a)
	if err != nil {
		t.Fatal(err)
	}
	initial := p.Appearance()

	draft := domain.Appearance{Name: "Q · R", Tagline: "T", Intro: "I", Header: domain.HeaderLogo, LogoSize: domain.LogoLarge, Logo: domain.Logo{ID: "l", Width: 2, Height: 1}, Icon: domain.Logo{ID: "i", Width: 1, Height: 1}, Style: "darkroom", GalleryLayout: domain.LayoutMasonry, PhotoLayout: domain.PhotoFullscreen,
		Tokens: map[string]string{"--color-text": "#ffffff"}, CustomCSS: ".x {\n  color: red;\n}"}
	for range 2 {
		if err := repo.SaveDraft(ctx, a, &draft); err != nil {
			t.Fatal(err)
		}
	}
	if v := versions(a); v.Draft == nil || !v.Draft.Equal(draft) || v.Previous != nil {
		t.Errorf("draft: %+v", v)
	}
	if v := versions(b); v.Draft != nil {
		t.Error("draft visible on another portfolio")
	}
	if p, _ := portfolios.FindByID(ctx, a); !p.Appearance().Equal(initial) {
		t.Errorf("a draft changed the site: %+v", p.Settings)
	}

	if err := repo.Publish(ctx, p.WithAppearance(draft), p.Appearance(), nil); err != nil {
		t.Fatal(err)
	}
	if v := versions(a); v.Draft != nil || v.Previous == nil || !v.Previous.Equal(initial) {
		t.Errorf("after the publication: %+v", v)
	}
	if p, _ := portfolios.FindByID(ctx, a); !p.Appearance().Equal(draft) {
		t.Errorf("published: %+v", p.Settings)
	}
	if p, _ := portfolios.FindByID(ctx, b); !p.Appearance().Equal(initial) {
		t.Error("publication applied to another portfolio")
	}

	if err := repo.Publish(ctx, p, draft, &draft); err != nil {
		t.Fatal(err)
	}
	if v := versions(a); v.Draft == nil || !v.Draft.Equal(draft) || !v.Previous.Equal(draft) {
		t.Errorf("publication that keeps a draft: %+v", v)
	}
	if err := repo.SaveDraft(ctx, a, nil); err != nil {
		t.Fatal(err)
	}
	if v := versions(a); v.Draft != nil || v.Previous == nil {
		t.Errorf("draft discarded: %+v", v)
	}

	unknown := domain.PortfolioID("10000000-0000-4000-8000-0000000000d9")
	if err := repo.SaveDraft(ctx, unknown, &draft); !errors.Is(err, app.ErrPortfolioNotFound) {
		t.Errorf("draft of an unknown portfolio: %v", err)
	}
	p.ID = unknown
	if err := repo.Publish(ctx, p, draft, nil); !errors.Is(err, app.ErrPortfolioNotFound) {
		t.Errorf("publication of an unknown portfolio: %v", err)
	}
}

// Logos checks the storage of the logos (F-67), and portfolio isolation.
func Logos(t *testing.T, newRepos func(t *testing.T) (app.PortfolioRepository, app.LogoRepository)) {
	ctx := context.Background()
	at := time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC)
	const (
		a = domain.PortfolioID("10000000-0000-4000-8000-0000000000e1")
		b = domain.PortfolioID("10000000-0000-4000-8000-0000000000e2")
	)
	portfolios, repo := newRepos(t)
	for i, pid := range []domain.PortfolioID{a, b} {
		p, _ := domain.NewPortfolio(pid, []string{"logo-a", "logo-b"}[i], "P", nil, at)
		if err := portfolios.Create(ctx, p); err != nil {
			t.Fatal(err)
		}
	}
	ids := []domain.LogoID{"20000000-0000-4000-8000-000000000001", "20000000-0000-4000-8000-000000000002", "20000000-0000-4000-8000-000000000003"}
	for i, id := range ids {
		f := app.LogoFile{Logo: domain.Logo{ID: id, Width: 80 + i, Height: 24}, PNG: []byte{1, 0, byte(i)}, CreatedAt: at.Add(time.Duration(i) * time.Hour)}
		if err := repo.Save(ctx, a, f); err != nil {
			t.Fatal(err)
		}
	}
	f, err := repo.Find(ctx, a, ids[1])
	if err != nil || f.Logo != (domain.Logo{ID: ids[1], Width: 81, Height: 24}) || string(f.PNG) != "\x01\x00\x01" || !f.CreatedAt.Equal(at.Add(time.Hour)) {
		t.Errorf("read back: %+v, %v", f, err)
	}
	for _, c := range []struct {
		pid domain.PortfolioID
		id  domain.LogoID
	}{{b, ids[0]}, {a, "20000000-0000-4000-8000-000000000009"}, {a, "../x"}, {a, ""}} {
		if _, err := repo.Find(ctx, c.pid, c.id); !errors.Is(err, app.ErrLogoNotFound) {
			t.Errorf("logo %q: %v", c.id, err)
		}
	}
	// Old and not kept: only the second one. The other portfolio erases nothing here.
	if err := repo.DeleteUnused(ctx, b, nil, at.Add(48*time.Hour)); err != nil {
		t.Fatal(err)
	}
	if err := repo.DeleteUnused(ctx, a, []domain.LogoID{ids[0], ""}, at.Add(90*time.Minute)); err != nil {
		t.Fatal(err)
	}
	for i, want := range []error{nil, app.ErrLogoNotFound, nil} {
		if _, err := repo.Find(ctx, a, ids[i]); !errors.Is(err, want) {
			t.Errorf("logo %d after the cleaning: %v, want %v", i, err, want)
		}
	}
	if err := repo.Save(ctx, "10000000-0000-4000-8000-0000000000e9", app.LogoFile{Logo: domain.Logo{ID: "20000000-0000-4000-8000-000000000004", Width: 1, Height: 1}, PNG: []byte{1}, CreatedAt: at}); !errors.Is(err, app.ErrPortfolioNotFound) {
		t.Errorf("unknown portfolio: %v", err)
	}
}
