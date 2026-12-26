package web

import (
	"context"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"testing"

	"github.com/almageste/graphorama/internal/app"
	"github.com/almageste/graphorama/internal/app/memory"
	"github.com/almageste/graphorama/internal/domain"
)

var secretField = regexp.MustCompile(`name="secret" value="([A-Z2-7]{32})"`)

func (b *browser) follow(rec interface{ Result() *http.Response }) {
	for _, c := range rec.Result().Cookies() {
		if strings.HasSuffix(c.Name, "graphorama_admin") {
			b.cookie = c
		}
	}
}

// A lost phone (S-03): password, rescue code, then the QR code of a new app.
func TestRescueCode(t *testing.T) {
	ctx := context.Background()
	f := newAdminFixture(t)
	unlock := app.UnlockAdmin{Users: f.users, Sessions: f.sessions, Hasher: memory.PasswordHasher{}, Clock: f.clock}
	ua, err := unlock.Execute(ctx, "alex@example.com", false)
	if err != nil {
		t.Fatal(err)
	}
	b := f.browser(t, "alpha.test")
	login := url.Values{"email": {"alex@example.com"}, "password": {f.admin.Password}}
	b.follow(b.do("POST", "/admin/login", login))
	rec := b.do("POST", "/admin/login/code", url.Values{"code": {ua.Code[:3] + " " + ua.Code[3:]}})
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/admin/login/authenticator" {
		t.Fatalf("rescue code: %d %s", rec.Code, rec.Header().Get("Location"))
	}
	b.follow(rec)

	// This session opens the set-up page and nothing else.
	for _, path := range []string{"/admin/photos", "/admin/account", "/admin/orders"} {
		if rec := b.do("GET", path, nil); rec.Code != http.StatusSeeOther || !strings.HasPrefix(rec.Header().Get("Location"), "/admin/login") {
			t.Errorf("%s before the set-up: %d", path, rec.Code)
		}
	}
	page := b.do("GET", "/admin/login/authenticator", nil)
	html := page.Body.String()
	m := secretField.FindStringSubmatch(html)
	if page.Code != http.StatusOK || m == nil || !strings.Contains(html, `<path d="M4 4h7v1h-7z"`) || page.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("set-up page: %d %s", page.Code, html)
	}
	if strings.Contains(html, f.admin.TOTPSecret) {
		t.Error("the page shows the secret in use")
	}
	csrf := regexp.MustCompile(`name="csrf" value="([^"]+)"`).FindStringSubmatch(html)[1]
	code, _ := domain.TOTPCode(m[1], domain.TOTPStep(f.clock.Now()))
	send := func(csrf, secret, code string) int {
		rec := b.do("POST", "/admin/login/authenticator", url.Values{"csrf": {csrf}, "secret": {secret}, "code": {code}})
		b.follow(rec)
		return rec.Code
	}
	if got := send("wrong", m[1], code); got != http.StatusForbidden {
		t.Errorf("without the form token: %d", got)
	}
	if got := send(csrf, "AAAA", code); got != http.StatusForbidden {
		t.Errorf("weak secret: %d", got)
	}
	if got := send(csrf, m[1], "000000"); got != http.StatusUnauthorized {
		t.Errorf("wrong code: %d", got)
	}
	if got := send(csrf, m[1], code); got != http.StatusSeeOther {
		t.Fatalf("right code: %d", got)
	}
	if page := b.do("GET", "/admin/account?ok=authenticator", nil); page.Code != http.StatusOK || !strings.Contains(page.Body.String(), "Votre nouvelle application") {
		t.Errorf("signed in: %d", page.Code)
	}
	if u, _ := f.users.FindByEmail(ctx, "alex@example.com"); u.TOTPSecret != m[1] {
		t.Error("the new secret was not kept")
	}
	// The set-up session is over.
	other := f.browser(t, "alpha.test")
	if rec := other.do("GET", "/admin/login/authenticator", nil); rec.Code != http.StatusSeeOther {
		t.Errorf("page without a session: %d", rec.Code)
	}
}

// A new phone, the old one still at hand: the password is asked again.
func TestNewAuthenticatorFromAccount(t *testing.T) {
	f := newAdminFixture(t)
	b := f.browser(t, "alpha.test")
	csrf := b.signIn()
	if rec := b.do("GET", "/admin/login/authenticator", nil); rec.Code != http.StatusSeeOther {
		t.Errorf("page with an ordinary session: %d", rec.Code)
	}
	if rec := b.do("POST", "/admin/account/authenticator", url.Values{"csrf": {csrf}, "password": {"wrong"}}); rec.Code != http.StatusUnprocessableEntity || secretField.MatchString(rec.Body.String()) {
		t.Errorf("wrong password: %d", rec.Code)
	}
	rec := b.do("POST", "/admin/account/authenticator", url.Values{"csrf": {csrf}, "password": {f.admin.Password}})
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/admin/login/authenticator" {
		t.Fatalf("right password: %d", rec.Code)
	}
	b.follow(rec)
	if page := b.do("GET", "/admin/login/authenticator", nil); !secretField.MatchString(page.Body.String()) {
		t.Errorf("set-up page: %d", page.Code)
	}
	b.host = "beta.test"
	if rec := b.do("GET", "/admin/login/authenticator", nil); rec.Code != http.StatusSeeOther {
		t.Errorf("other portfolio: %d", rec.Code)
	}
}
