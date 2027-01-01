package web

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/almageste/graphorama/internal/app"
	"github.com/almageste/graphorama/internal/domain"
)

func settingsForm_(csrf string, edit func(url.Values)) url.Values {
	v := url.Values{"csrf": {csrf}, "hostnames": {"alpha.test\r\nwww.alpha.test"},
		"about_md": {"# Moi\r\n\r\nPhotographe."}, "contact_md": {"Écrivez-moi."},
		"watermark_text": {"© Alex"}, "watermark_position": {"center"}, "watermark_opacity": {"30"}, "watermark_size": {"250"}, "notify_email": {"alex@example.com"},
		"locale": {"fr"}}
	if edit != nil {
		edit(v)
	}
	return v
}

func TestAdminSettings(t *testing.T) {
	f := newAdminFixture(t)
	b := f.browser(t, "alpha.test")
	csrf := b.signIn()
	ctx := context.Background()

	body := b.do("GET", "/admin/settings", nil).Body.String()
	for _, want := range []string{`href="/admin/settings"`, `href="/admin/tokens"`, `<a class="link" href="/admin/appearance">Apparence</a>`, "Vous êtes connecté par alpha.test",
		`placeholder="© Alex · Photographies"`, `value="50"`, `name="watermark_size" type="number" min="50" max="500" step="5" required value="100"`, `<option value="bottom-right" selected>`} {
		if !strings.Contains(body, want) {
			t.Errorf("form: missing %q", want)
		}
	}

	// Another site shares this server: a portfolio admin does not add a domain name (F-52).
	rec := b.do("POST", "/admin/settings", settingsForm_(csrf, nil))
	if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), "Ce serveur héberge plusieurs sites") {
		t.Fatalf("domain name added by a portfolio admin: %d", rec.Code)
	}
	_ = f.users.AddMembership(ctx, domain.Membership{PortfolioID: f.alpha.ID, UserID: f.admin.User.ID, Role: domain.RoleInstanceAdmin})
	rec = b.do("POST", "/admin/settings", settingsForm_(csrf, nil))
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/admin/settings?ok=saved" {
		t.Fatalf("save: %d %s", rec.Code, rec.Body.String())
	}
	p, _ := f.portfolios.FindByHostname(ctx, "www.alpha.test")
	st := p.Settings
	if p.ID != f.alpha.ID || st.AboutMD != "# Moi\n\nPhotographe." || st.NotifyEmail != "alex@example.com" ||
		st.Watermark != (domain.Watermark{Text: "© Alex", Position: domain.WatermarkCenter, Opacity: 0.3, Size: 2.5}) {
		t.Errorf("settings saved: %+v", p)
	}
	// The public site follows (About page) and the API sends the watermark to the CLI.
	if about := b.do("GET", "/about", nil); about.Code != http.StatusOK || !strings.Contains(about.Body.String(), "Photographe.") {
		t.Errorf("About page: %d", about.Code)
	}
	body = b.do("GET", "/admin/settings?ok=saved", nil).Body.String()
	if !strings.Contains(body, "Réglages enregistrés") || !strings.Contains(body, `<option value="center" selected>`) || !strings.Contains(body, `value="30"`) || !strings.Contains(body, `value="250"`) {
		t.Error("reading the form again")
	}

	cases := []struct {
		name, want string
		edit       func(url.Values)
	}{
		{"connection name removed", "vous couperait l&#39;accès", func(v url.Values) { v.Set("hostnames", "www.alpha.test") }},
		{"domain of another portfolio", "déjà utilisé par un autre portfolio", func(v url.Values) { v.Set("hostnames", "alpha.test\nbeta.test") }},
		{"invalid domain", "Nom de domaine invalide", func(v url.Values) { v.Set("hostnames", "alpha.test\n192.168.1.1") }},
		{"two names on one line", "Nom de domaine invalide", func(v url.Values) { v.Set("hostnames", "alpha.test\nwww.alpha.test other.test") }},
		{"invalid address", "pas une adresse e-mail valide", func(v url.Values) { v.Set("notify_email", "alex") }},
		{"opacity out of bounds", "entre 5 et 100", func(v url.Values) { v.Set("watermark_opacity", "150") }},
		{"size out of bounds", "entre 50 et 500", func(v url.Values) { v.Set("watermark_size", "600") }},
		{"unknown position", "Filigrane invalide", func(v url.Values) { v.Set("watermark_position", "middle") }},
		{"watermark over two lines", "caractères invisibles", func(v url.Values) { v.Set("watermark_text", "a\nb") }},
		{"empty language", "Langue inconnue", func(v url.Values) { v.Del("locale") }},
		{"page too long", "trop long", func(v url.Values) { v.Set("about_md", strings.Repeat("a", domain.MaxPageMarkdown+1)) }},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			rec := b.do("POST", "/admin/settings", settingsForm_(csrf, func(v url.Values) { v.Set("contact_md", "Refused"); c.edit(v) }))
			if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(strings.ToLower(rec.Body.String()), strings.ToLower(c.want)) {
				t.Errorf("%d, want message %q", rec.Code, c.want)
			}
			if p, _ := f.portfolios.FindByID(ctx, f.alpha.ID); p.Settings.ContactMD != "Écrivez-moi." || len(p.Hostnames) != 2 {
				t.Errorf("refusal partly applied: %+v", p)
			}
		})
	}
	// Without a form token: refused.
	if rec := b.do("POST", "/admin/settings", settingsForm_("fake", nil)); rec.Code != http.StatusForbidden {
		t.Errorf("CSRF: %d", rec.Code)
	}
}

func TestAdminTokens(t *testing.T) {
	f := newAdminFixture(t)
	b := f.browser(t, "alpha.test")
	csrf := b.signIn()
	ctx := context.Background()
	auth := app.AuthenticateAPIToken{Tokens: f.tokens, Users: f.users, Clock: f.clock}

	if body := b.do("GET", "/admin/tokens", nil).Body.String(); !strings.Contains(body, "Aucun jeton") || !strings.Contains(body, `<option value="90" selected>`) {
		t.Error("empty page")
	}
	rec := b.do("POST", "/admin/tokens", url.Values{"csrf": {csrf}, "label": {"Portable du studio"}, "validity": {"30"}})
	body := rec.Body.String()
	secret := regexp.MustCompile(`GRAPHORAMA_TOKEN=(gra_[A-Za-z0-9_-]{43})`).FindStringSubmatch(body)
	if rec.Code != http.StatusOK || secret == nil || !strings.Contains(body, "GRAPHORAMA_URL=http://alpha.test") || !strings.Contains(body, "ne sera plus jamais affiché") {
		t.Fatalf("creation: %d %s", rec.Code, body)
	}
	if rec.Header().Get("Location") != "" || rec.Header().Get("Cache-Control") != "no-store" {
		t.Error("the token must go through neither a redirect nor a cache")
	}
	if pid, err := auth.Execute(ctx, secret[1]); err != nil || pid != f.alpha.ID {
		t.Fatalf("created token refused: %v", err)
	}
	// The list never shows the secret again.
	body = b.do("GET", "/admin/tokens", nil).Body.String()
	for _, want := range []string{"Portable du studio", "18 janvier 2027", "19 décembre 2026, 19 h 00", "Actif", "Révoquer"} {
		if !strings.Contains(body, want) {
			t.Errorf("list: missing %q", want)
		}
	}
	if strings.Contains(body, secret[1]) {
		t.Error("the secret appears again in the list")
	}

	for _, bad := range []url.Values{{"label": {" "}, "validity": {"30"}}, {"label": {"x"}, "validity": {"7"}}, {"label": {strings.Repeat("a", 81)}, "validity": {"0"}}} {
		bad.Set("csrf", csrf)
		if rec := b.do("POST", "/admin/tokens", bad); rec.Code != http.StatusUnprocessableEntity || strings.Contains(rec.Body.String(), "GRAPHORAMA_TOKEN") {
			t.Errorf("%v: %d", bad, rec.Code)
		}
	}

	list, _ := f.tokens.List(ctx, f.alpha.ID)
	if len(list) != 1 {
		t.Fatalf("tokens: %+v", list)
	}
	id := string(list[0].ID)
	// Another portfolio cannot revoke it.
	other := domain.APIToken{ID: "t-beta", PortfolioID: "p-beta", Hash: "h", Label: "Asso", CreatedAt: f.clock.Now()}
	_ = f.tokens.Create(ctx, other)
	if rec := b.do("POST", "/admin/tokens/t-beta/revoke", url.Values{"csrf": {csrf}}); rec.Code != http.StatusNotFound {
		t.Errorf("revocation of a token of another portfolio: %d", rec.Code)
	}
	if strings.Contains(b.do("GET", "/admin/tokens", nil).Body.String(), "Asso") {
		t.Error("token of another portfolio listed")
	}
	if rec := b.do("POST", "/admin/tokens/"+id+"/revoke", url.Values{"csrf": {csrf}}); rec.Header().Get("Location") != "/admin/tokens?ok=revoked" {
		t.Fatalf("revocation: %d", rec.Code)
	}
	if _, err := auth.Execute(ctx, secret[1]); !errors.Is(err, domain.ErrInvalidToken) {
		t.Errorf("revoked token accepted: %v", err)
	}
	body = b.do("GET", "/admin/tokens?ok=revoked", nil).Body.String()
	if !strings.Contains(body, "Révoqué") || strings.Contains(body, ">Révoquer<") {
		t.Error("revoked state")
	}

	// Expiry: shown and applied.
	rec = b.do("POST", "/admin/tokens", url.Values{"csrf": {csrf}, "label": {"Court"}, "validity": {"30"}})
	short := regexp.MustCompile(`GRAPHORAMA_TOKEN=(gra_[A-Za-z0-9_-]{43})`).FindStringSubmatch(rec.Body.String())
	f.clock.Advance(31 * 24 * time.Hour)
	b.signIn()
	if _, err := auth.Execute(ctx, short[1]); !errors.Is(err, domain.ErrInvalidToken) {
		t.Errorf("expired token accepted: %v", err)
	}
	if !strings.Contains(b.do("GET", "/admin/tokens", nil).Body.String(), "Expiré") {
		t.Error("expired state not shown")
	}
}
