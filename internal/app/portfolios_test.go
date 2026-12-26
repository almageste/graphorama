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

func TestAddPortfolio(t *testing.T) {
	ctx := context.Background()
	portfolios, users := &memory.PortfolioRepository{}, memory.NewUserRepository()
	clock, ids := memory.NewClock(time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)), &memory.IDGenerator{}
	first, err := app.InitInstance{Portfolios: portfolios, Users: users, Hasher: memory.PasswordHasher{}, IDs: ids, Clock: clock}.
		Execute(ctx, app.InitInput{Slug: "lou", Name: "Lou", Locale: domain.LocaleEnglish, Email: "lou@example.com"})
	if err != nil {
		t.Fatal(err)
	}
	uc := app.AddPortfolio{Portfolios: portfolios, Users: users, Hasher: memory.PasswordHasher{}, IDs: ids, Clock: clock}
	in := app.AddPortfolioInput{Name: "Photo club", Hostnames: []string{"Club.example.org"}, Locale: domain.LocaleFrench, Email: "club@example.com"}

	// The first portfolio answers on every address: a second one would make it unreachable.
	if _, err := uc.Execute(ctx, in); !errors.Is(err, app.ErrPortfolioWithoutHostname) {
		t.Fatalf("first portfolio without a domain name: %v", err)
	}
	set := app.SetHostnames{Portfolios: portfolios}
	if _, err := set.Execute(ctx, "lou", nil); !errors.Is(err, app.ErrHostnameRequired) {
		t.Errorf("no domain name: %v", err)
	}
	if p, err := set.Execute(ctx, "lou", []string{"lou.example.com"}); err != nil || !p.ServesHost("lou.example.com") {
		t.Fatalf("%+v %v", p, err)
	}

	for name, c := range map[string]struct {
		change func(*app.AddPortfolioInput)
		want   error
	}{
		"address":        {func(i *app.AddPortfolioInput) { i.Email = "club" }, domain.ErrInvalidEmail},
		"name":           {func(i *app.AddPortfolioInput) { i.Name = " " }, domain.ErrEmptyName},
		"language":       {func(i *app.AddPortfolioInput) { i.Locale = "de" }, domain.ErrInvalidLocale},
		"no domain":      {func(i *app.AddPortfolioInput) { i.Hostnames = nil }, app.ErrHostnameRequired},
		"invalid domain": {func(i *app.AddPortfolioInput) { i.Hostnames = []string{"192.168.1.1"} }, domain.ErrInvalidHostname},
		"taken domain":   {func(i *app.AddPortfolioInput) { i.Hostnames = []string{"lou.example.com"} }, app.ErrDuplicatePortfolio},
	} {
		bad := in
		c.change(&bad)
		if _, err := uc.Execute(ctx, bad); !errors.Is(err, c.want) {
			t.Errorf("%s: %v, want %v", name, err, c.want)
		}
		if n, _ := portfolios.Count(ctx); n != 1 {
			t.Fatalf("%s: a refused input created a portfolio", name)
		}
	}

	res, err := uc.Execute(ctx, in)
	if err != nil || !res.PortfolioCreated || !res.AdminCreated || res.Admin.Password == "" {
		t.Fatalf("%+v %v", res, err)
	}
	if p := res.Portfolio; p.Slug != "club-example-org" || p.Settings.Locale != domain.LocaleFrench || !p.ServesHost("club.example.org") {
		t.Errorf("portfolio: %+v", p)
	}
	if res.Admin.Role != domain.RolePortfolioAdmin {
		t.Errorf("role: %s", res.Admin.Role)
	}
	if _, err := users.MembershipOf(ctx, first.Portfolio.ID, res.Admin.User.ID); !errors.Is(err, app.ErrUserNotFound) {
		t.Errorf("the account of the second portfolio has access to the first: %v", err)
	}

	// An existing account manages one more portfolio, with the secrets it already has.
	in.Hostnames, in.Slug = []string{"other.example.org"}, "other"
	again, err := uc.Execute(ctx, in)
	if err != nil || again.AdminCreated || again.Admin.Password != "" || again.Admin.User.ID != res.Admin.User.ID {
		t.Errorf("existing account: %+v %v", again, err)
	}
	tokens := memory.NewAPITokenRepository()
	revoke := app.RevokeAdmin{Portfolios: portfolios, Users: users, Sessions: memory.NewAdminSessionRepository(), Tokens: tokens, Clock: clock}
	auth := app.AuthenticateAPIToken{Tokens: tokens, Users: users, Clock: clock}
	token := func(pid domain.PortfolioID, user domain.UserID) string {
		t.Helper()
		_, secret, err := app.APITokens{Tokens: tokens, IDs: ids, Clock: clock}.Create(ctx, pid, user, "Laptop", 0)
		if err != nil {
			t.Fatal(err)
		}
		return secret
	}
	works := func(secret string) bool { _, err := auth.Execute(ctx, secret); return err == nil }
	kept, withdrawn := token(res.Portfolio.ID, res.Admin.User.ID), token(again.Portfolio.ID, res.Admin.User.ID)
	if err := revoke.Execute(ctx, again.Portfolio.ID, "Club@example.com"); err != nil {
		t.Fatal(err)
	}
	if !works(kept) || works(withdrawn) {
		t.Errorf("tokens after the withdrawal: kept portfolio %v, withdrawn portfolio %v", works(kept), works(withdrawn))
	}
	// Giving the access back does not bring a revoked token back.
	if err := users.AddMembership(ctx, domain.Membership{PortfolioID: again.Portfolio.ID, UserID: res.Admin.User.ID, Role: domain.RolePortfolioAdmin}); err != nil {
		t.Fatal(err)
	}
	if works(withdrawn) {
		t.Error("revoked token works again")
	}
	if err := revoke.Execute(ctx, again.Portfolio.ID, "club@example.com"); err != nil {
		t.Fatal(err)
	}
	if list, _ := users.Memberships(ctx, res.Admin.User.ID); len(list) != 1 || list[0].PortfolioID != res.Portfolio.ID {
		t.Errorf("memberships after the withdrawal: %+v", list)
	}

	// The role of instance admin opens every site: withdrawing one of them would change nothing.
	admins := app.CreateAdmin{Portfolios: portfolios, Users: users, Hasher: memory.PasswordHasher{}, IDs: ids, Clock: clock}
	if _, _, err := admins.Execute(ctx, again.Portfolio.ID, "lou@example.com", "", domain.RolePortfolioAdmin); err != nil {
		t.Fatal(err)
	}
	if err := revoke.Execute(ctx, again.Portfolio.ID, "lou@example.com"); !errors.Is(err, app.ErrStillInstanceAdmin) {
		t.Errorf("instance admin elsewhere: %v", err)
	}
	if err := revoke.Execute(ctx, first.Portfolio.ID, "lou@example.com"); !errors.Is(err, app.ErrLastInstanceAdmin) {
		t.Errorf("last instance admin: %v", err)
	}
	remove := app.DeleteAdmin{Portfolios: portfolios, Users: users}
	if err := remove.Execute(ctx, "Lou@example.com"); !errors.Is(err, app.ErrLastInstanceAdmin) {
		t.Errorf("deletion of the last instance admin: %v", err)
	}
	if _, _, err := admins.Execute(ctx, first.Portfolio.ID, "lou@example.com", "", domain.RolePortfolioAdmin); !errors.Is(err, app.ErrLastInstanceAdmin) {
		t.Errorf("role of the last instance admin lowered: %v", err)
	}
	if _, _, err := admins.Execute(ctx, first.Portfolio.ID, "second@example.com", "", domain.RoleInstanceAdmin); err != nil {
		t.Fatal(err)
	}
	lou, err := users.FindByEmail(ctx, "lou@example.com")
	if err != nil {
		t.Fatal(err)
	}
	everywhere := token(res.Portfolio.ID, lou.ID) // a portfolio that only the role opens
	if !works(everywhere) {
		t.Error("token of an instance admin refused")
	}
	if err := revoke.Execute(ctx, first.Portfolio.ID, "lou@example.com"); err != nil {
		t.Errorf("one of two instance admins: %v", err)
	}
	if works(everywhere) {
		t.Error("the token of a former instance admin still works")
	}
	if err := remove.Execute(ctx, "lou@example.com"); err != nil {
		t.Errorf("deletion of an ordinary account: %v", err)
	}

	photos := memory.NewGallery().Photos
	del := app.DeletePortfolio{Portfolios: portfolios, Photos: photos, Users: users}
	if _, err := del.Execute(ctx, "nobody"); !errors.Is(err, app.ErrPortfolioNotFound) {
		t.Errorf("unknown portfolio: %v", err)
	}
	if _, err := del.Execute(ctx, "lou"); !errors.Is(err, app.ErrLastInstanceAdmin) {
		t.Errorf("portfolio of the last instance admin: %v", err)
	}
	photo := domain.Photo{ID: "ph", PortfolioID: again.Portfolio.ID, Slug: "ph", Title: "Ph"}
	if err := photos.Save(ctx, photo); err != nil {
		t.Fatal(err)
	}
	if _, err := del.Execute(ctx, "other"); !errors.Is(err, app.ErrPortfolioInUse) {
		t.Errorf("portfolio with a photo: %v", err)
	}
	if err := photos.Delete(ctx, photo.PortfolioID, photo.ID); err != nil {
		t.Fatal(err)
	}
	for _, slug := range []string{"other", "club-example-org"} {
		if _, err := del.Execute(ctx, slug); err != nil {
			t.Errorf("%s: %v", slug, err)
		}
	}
	if _, err := del.Execute(ctx, "lou"); !errors.Is(err, app.ErrLastPortfolio) {
		t.Errorf("only portfolio: %v", err)
	}
}

func TestAbsoluteURL(t *testing.T) {
	for _, c := range [][3]string{
		{"https://club.test/gallery", "/gallery/media/a/480.jpg", "https://club.test/gallery/media/a/480.jpg"},
		{"https://club.test", "https://cdn.test/a.jpg", "https://cdn.test/a.jpg"},
		{"http://localhost:8080", "/uploads/web/a.jpg?expires=1&signature=x_-", "http://localhost:8080/uploads/web/a.jpg?expires=1&signature=x_-"},
	} {
		if got := app.AbsoluteURL(c[0], c[1]); got != c[2] {
			t.Errorf("AbsoluteURL(%q, %q) = %q, want %q", c[0], c[1], got, c[2])
		}
	}
}
