package web

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/almageste/graphorama/internal/app"
	"github.com/almageste/graphorama/internal/app/memory"
	"github.com/almageste/graphorama/internal/domain"
	"github.com/almageste/graphorama/themes"
)

// adminFixture: two portfolios on two host names; Alex manages “alpha” only.
type adminFixture struct {
	handler     http.Handler
	clock       *memory.Clock
	admin       app.NewAdmin
	gallery     memory.Gallery
	alpha       domain.Portfolio
	users       *memory.UserRepository
	sessions    *memory.AdminSessionRepository
	webFiles    *memory.PublicFileStore
	printFiles  *memory.PrivateFileStore
	suggestions *memory.TagSuggestionRepository
	portfolios  *memory.PortfolioRepository
	tokens      *memory.APITokenRepository
	appearance  *app.EditAppearance
	backups     *memory.BackupRunner
}

func newAdminFixture(t *testing.T, mutate ...func(*Options)) *adminFixture {
	t.Helper()
	ctx := context.Background()
	f := &adminFixture{clock: memory.NewClock(time.Date(2026, 12, 19, 18, 0, 5, 0, time.UTC)), gallery: memory.NewGallery()}
	repo := &memory.PortfolioRepository{}
	var err error
	f.alpha, _ = domain.NewPortfolio("p-alpha", "alpha", "Alex · Photographies", []string{"alpha.test"}, f.clock.Now())
	beta, _ := domain.NewPortfolio("p-beta", "beta", "Asso", []string{"beta.test"}, f.clock.Now())
	_ = repo.Create(ctx, f.alpha)
	_ = repo.Create(ctx, beta)
	f.users, f.sessions = memory.NewUserRepository(), memory.NewAdminSessionRepository()
	f.users.Sessions = f.sessions
	hasher := memory.PasswordHasher{}
	f.admin, _, err = app.CreateAdmin{Users: f.users, Hasher: hasher, IDs: &memory.IDGenerator{}, Clock: f.clock}.
		Execute(ctx, f.alpha.ID, "alex@example.com", "", domain.RolePortfolioAdmin)
	if err != nil {
		t.Fatal(err)
	}
	login := app.Login{Users: f.users, Sessions: f.sessions, Throttle: memory.NewLoginThrottle(), Hasher: hasher, Clock: f.clock}
	opts := Options{
		Theme:      themes.Default(),
		Portfolios: app.ResolvePortfolio{Portfolios: repo},
		Gallery:    app.Gallery{Photos: f.gallery.Photos, Series: f.gallery.Series, Tags: f.gallery.Tags, Artists: f.gallery.Artists, Editions: f.gallery.Editions, Books: f.gallery.Books},
		Images:     cdn{},
		Markdown:   markdownStub{},
		Admin: &Admin{
			Login:          login,
			Enroll:         app.EnrollTOTP{Login: login},
			QRCode:         func(string) (int, string, error) { return 29, "M4 4h7v1h-7z", nil },
			Auth:           app.AuthenticateAdmin{Users: f.users, Sessions: f.sessions, Clock: f.clock},
			Logout:         app.Logout{Sessions: f.sessions},
			ChangePassword: app.ChangePassword{Users: f.users, Sessions: f.sessions, Hasher: hasher, Throttle: memory.NewLoginThrottle(), Clock: f.clock},
		},
	}
	g := app.Gallery{Photos: f.gallery.Photos, Series: f.gallery.Series, Tags: f.gallery.Tags, Artists: f.gallery.Artists, Editions: f.gallery.Editions, Books: f.gallery.Books}
	f.webFiles, f.printFiles = &memory.PublicFileStore{}, &memory.PrivateFileStore{}
	ids := &memory.IDGenerator{}
	opts.Admin.Photos = &AdminPhotos{
		List: app.ListPhotos{Gallery: g}, Find: app.FindPhoto{Gallery: g},
		Update: app.UpdatePhoto{Gallery: g, IDs: ids, Clock: f.clock, Products: f.gallery.Products},
		Delete: app.DeletePhoto{Photos: g.Photos, WebFiles: f.webFiles, PrintFiles: f.printFiles},
		Series: app.ListAllSeries{Series: g.Series},
	}
	f.suggestions = &memory.TagSuggestionRepository{Photos: f.gallery.Photos}
	opts.Admin.Taxonomy = &app.Taxonomy{Gallery: g, IDs: ids, Suggestions: f.suggestions}
	opts.Admin.Catalog = &app.Catalog{Products: f.gallery.Products, Editions: f.gallery.Editions, Clock: f.clock, IDs: ids}
	opts.Admin.Editions = &app.Editions{Editions: f.gallery.Editions, Artists: f.gallery.Artists, Orders: f.gallery.Orders, Photos: f.gallery.Photos, IDs: ids, Clock: f.clock}
	opts.Admin.Sources = &app.Sources{Gallery: g, Sources: f.gallery.Sources, Clock: f.clock}
	opts.Admin.Artists = &app.Artists{Artists: f.gallery.Artists, IDs: ids}
	opts.Admin.Shipping = &app.ShippingGroups{Groups: f.gallery.Shipping, IDs: ids}
	opts.Admin.Books = &app.Books{Books: f.gallery.Books, WebFiles: f.webFiles, PrintFiles: f.printFiles, Inspector: memory.BookInspector{}, IDs: ids, Clock: f.clock}
	opts.Admin.Orders = &app.ManageOrders{Books: f.gallery.Books, Editions: f.gallery.Editions, Orders: f.gallery.Orders, Photos: f.gallery.Photos, Products: f.gallery.Products, PrintFiles: f.printFiles, Clock: f.clock}
	opts.Admin.Suggestions = &app.ReviewSuggestions{Gallery: g, Suggestions: f.suggestions, IDs: ids, Clock: f.clock}
	f.portfolios, f.tokens = repo, memory.NewAPITokenRepository()
	opts.Admin.Settings = &app.ManageSettings{Portfolios: repo}
	logos := &memory.LogoRepository{Portfolios: repo}
	opts.Logos = logos
	f.appearance = &app.EditAppearance{Portfolios: repo, Versions: &memory.AppearanceRepository{Portfolios: repo}, Logos: logos, IDs: ids, Clock: f.clock}
	opts.Admin.Appearance = f.appearance
	opts.Admin.Tokens = &app.APITokens{Tokens: f.tokens, IDs: ids, Clock: f.clock}
	f.backups = &memory.BackupRunner{Clock: f.clock}
	opts.Admin.Backups = &app.Backups{Runner: f.backups, Clock: f.clock}
	opts.Admin.Redo = &app.RedoWebFiles{Photos: g.Photos, WebFiles: f.webFiles, PrintFiles: f.printFiles, Images: redoImages{}, IDs: ids, Clock: f.clock}
	for _, m := range mutate {
		m(&opts)
	}
	if f.handler, err = NewHandler(opts); err != nil {
		t.Fatal(err)
	}
	return f
}

// browser replays requests with a session cookie, like a browser on a given host.
type browser struct {
	t      *testing.T
	f      *adminFixture
	host   string
	cookie *http.Cookie
	// next is the cookie of the page to reopen after sign-in (returnCookie).
	next *http.Cookie
	addr string
}

func (f *adminFixture) browser(t *testing.T, host string) *browser {
	return &browser{t: t, f: f, host: host, addr: "192.0.2.1:5000"}
}

func (b *browser) do(method, path string, form url.Values, headers ...string) *httptest.ResponseRecorder {
	b.t.Helper()
	var body *strings.Reader
	if form != nil {
		body = strings.NewReader(form.Encode())
	} else {
		body = strings.NewReader("")
	}
	req := httptest.NewRequest(method, "http://"+b.host+path, body)
	req.RemoteAddr = b.addr
	if form != nil {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	if method == http.MethodPost {
		req.Header.Set("Sec-Fetch-Site", "same-origin")
	}
	for i := 0; i+1 < len(headers); i += 2 {
		req.Header.Set(headers[i], headers[i+1])
	}
	if b.cookie != nil {
		req.AddCookie(b.cookie)
	}
	if b.next != nil {
		req.AddCookie(b.next)
	}
	rec := httptest.NewRecorder()
	b.f.handler.ServeHTTP(rec, req)
	for _, c := range rec.Result().Cookies() {
		if c.Name == returnCookie {
			b.next = c
			if c.MaxAge < 0 {
				b.next = nil
			}
			continue
		}
		if c.MaxAge < 0 {
			b.cookie = nil
		} else {
			b.cookie = c
		}
	}
	return rec
}

func (f *adminFixture) code(t *testing.T) string {
	t.Helper()
	c, err := domain.TOTPCode(f.admin.TOTPSecret, domain.TOTPStep(f.clock.Now()))
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// signIn signs the browser in with the account of alpha and returns the CSRF token of the session.
func (b *browser) signIn() string {
	b.t.Helper()
	return b.signInAs("alex@example.com", b.f.alpha.ID)
}

// signInAs signs the browser in with f.admin (address email, portfolio pid).
func (b *browser) signInAs(email string, pid domain.PortfolioID) string {
	b.t.Helper()
	if rec := b.do("POST", "/admin/login", url.Values{"email": {email}, "password": {b.f.admin.Password}}); rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/admin/login/code" {
		b.t.Fatalf("password: %d %s", rec.Code, rec.Body)
	}
	if rec := b.do("POST", "/admin/login/code", url.Values{"code": {b.f.code(b.t)}}); rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/admin" {
		b.t.Fatalf("code: %d %s", rec.Code, rec.Body)
	}
	who, err := app.AuthenticateAdmin{Users: b.f.users, Sessions: b.f.sessions, Clock: b.f.clock}.Execute(context.Background(), pid, b.cookie.Value)
	if err != nil {
		b.t.Fatal(err)
	}
	return who.Session.CSRFToken
}

func TestAdminLoginFlow(t *testing.T) {
	f := newAdminFixture(t)
	b := f.browser(t, "alpha.test")

	if rec := b.do("GET", "/admin", nil); rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/admin/login" {
		t.Fatalf("without session: %d %s", rec.Code, rec.Header().Get("Location"))
	}
	rec := b.do("GET", "/admin/login", nil)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `autocomplete="current-password"`) {
		t.Fatalf("form: %d", rec.Code)
	}
	for name, want := range map[string]string{"Cache-Control": "no-store", "X-Robots-Tag": "noindex, nofollow", "X-Frame-Options": "DENY"} {
		if got := rec.Header().Get(name); got != want {
			t.Errorf("%s = %q", name, got)
		}
	}

	rec = b.do("POST", "/admin/login", url.Values{"email": {"alex@example.com"}, "password": {f.admin.Password}})
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("password: %d %s", rec.Code, rec.Body)
	}
	c := b.cookie
	if c == nil || c.Name != "graphorama_admin" || !c.HttpOnly || !c.Secure || c.SameSite != http.SameSiteLaxMode || c.Path != "/" || c.MaxAge != 300 {
		t.Fatalf("cookie: %+v", c)
	}
	// The password alone does not open the admin.
	if rec := b.do("GET", "/admin", nil); rec.Code != http.StatusSeeOther {
		t.Fatalf("session awaiting the code accepted: %d", rec.Code)
	}
	if rec := b.do("GET", "/admin/login/code", nil); rec.Code != 200 || !strings.Contains(rec.Body.String(), `autocomplete="one-time-code"`) {
		t.Fatalf("code page: %d", rec.Code)
	}
	pending := b.cookie.Value
	rec = b.do("POST", "/admin/login/code", url.Values{"code": {f.code(t)}})
	if rec.Code != http.StatusSeeOther || b.cookie == nil || b.cookie.Value == pending || b.cookie.MaxAge != int(domain.SessionLifetime/time.Second) {
		t.Fatalf("code: %d, cookie %+v", rec.Code, b.cookie)
	}
	rec = b.do("GET", "/admin", nil)
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/admin/photos" {
		t.Fatalf("home: %d %s", rec.Code, rec.Body)
	}
	rec = b.do("GET", "/admin/photos", nil)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "alex@example.com") || !strings.Contains(rec.Body.String(), "Se déconnecter") {
		t.Fatalf("photos: %d %s", rec.Code, rec.Body)
	}
	// Already signed in: the sign-in page redirects to the admin.
	if rec := b.do("GET", "/admin/login", nil); rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/admin" {
		t.Errorf("already signed in: %d", rec.Code)
	}
}

// The owner of the account learns about each sign-in, and about the rescue code (S-03).
func TestSignInMail(t *testing.T) {
	templates, err := NewMailTemplates(themes.Default())
	if err != nil {
		t.Fatal(err)
	}
	mailer := &memory.Mailer{}
	f := newAdminFixture(t, func(o *Options) {
		o.Admin.NotifySignIn = &app.NotifySignIn{Mailer: mailer, Templates: templates, Users: o.Admin.Login.Users, Clock: o.Admin.Login.Clock}
	})
	signIn := func(code string) string {
		t.Helper()
		b := f.browser(t, "alpha.test")
		b.follow(b.do("POST", "/admin/login", url.Values{"email": {"alex@example.com"}, "password": {f.admin.Password}}))
		b.do("POST", "/admin/login/code", url.Values{"code": {"000000"}})
		before := len(mailer.Sent())
		if rec := b.do("POST", "/admin/login/code", url.Values{"code": {code}}); rec.Code != http.StatusSeeOther {
			t.Fatalf("sign-in: %d", rec.Code)
		}
		sent := mailer.Sent()
		if len(sent) != before+1 {
			t.Fatalf("%d emails, want one more than %d", len(sent), before)
		}
		m := sent[len(sent)-1]
		if len(m.To) != 1 || m.To[0] != "alex@example.com" {
			t.Errorf("recipient: %v", m.To)
		}
		return m.Subject + "\n" + m.Text
	}
	mail := signIn(f.code(t))
	for _, want := range []string{"Nouvelle connexion : administration de Alex · Photographies", "192.0.2.1", "http://alpha.test/admin/account", "19 décembre 2026"} {
		if !strings.Contains(mail, want) {
			t.Errorf("missing %q:\n%s", want, mail)
		}
	}
	ua, err := app.UnlockAdmin{Users: f.users, Sessions: f.sessions, Hasher: memory.PasswordHasher{}, Clock: f.clock}.Execute(context.Background(), "alex@example.com", false)
	if err != nil {
		t.Fatal(err)
	}
	if mail = signIn(ua.Code); !strings.Contains(mail, "Code de secours utilisé") {
		t.Errorf("rescue code:\n%s", mail)
	}
	// An unreachable mail server does not lock anyone out.
	mailer.Down = true
	f.clock.Advance(time.Minute)
	b := f.browser(t, "alpha.test")
	b.follow(b.do("POST", "/admin/login", url.Values{"email": {"alex@example.com"}, "password": {f.admin.Password}}))
	if rec := b.do("POST", "/admin/login/code", url.Values{"code": {f.code(t)}}); rec.Code != http.StatusSeeOther {
		t.Errorf("sign-in without a mail server: %d", rec.Code)
	}
}

func TestAdminLoginErrors(t *testing.T) {
	f := newAdminFixture(t)
	b := f.browser(t, "alpha.test")
	for _, form := range []url.Values{
		{"email": {"alex@example.com"}, "password": {"wrong password"}},
		{"email": {"unknown@example.com"}, "password": {f.admin.Password}},
	} {
		rec := b.do("POST", "/admin/login", form)
		if rec.Code != http.StatusUnauthorized || !strings.Contains(rec.Body.String(), "Adresse e-mail ou mot de passe incorrect.") || b.cookie != nil {
			t.Errorf("%v: %d", form, rec.Code)
		}
	}
	// Other method on the sign-in page: 405, not “session expired”.
	if rec := b.do("PUT", "/admin/login", url.Values{}); rec.Code != http.StatusMethodNotAllowed || rec.Header().Get("Allow") == "" {
		t.Errorf("PUT /admin/login: %d", rec.Code)
	}
	// The account of alpha does not exist for beta.
	other := f.browser(t, "beta.test")
	if rec := other.do("POST", "/admin/login", url.Values{"email": {"alex@example.com"}, "password": {f.admin.Password}}); rec.Code != http.StatusUnauthorized {
		t.Errorf("beta: %d", rec.Code)
	}
	for range app.MaxPairFailures - 1 {
		b.do("POST", "/admin/login", url.Values{"email": {"alex@example.com"}, "password": {"wrong again"}})
	}
	rec := b.do("POST", "/admin/login", url.Values{"email": {"alex@example.com"}, "password": {f.admin.Password}})
	if rec.Code != http.StatusTooManyRequests || rec.Header().Get("Retry-After") != "900" || !strings.Contains(rec.Body.String(), "Trop de tentatives") {
		t.Fatalf("after 5 failures: %d %q", rec.Code, rec.Header().Get("Retry-After"))
	}
}

func TestAdminCodeErrors(t *testing.T) {
	f := newAdminFixture(t)
	b := f.browser(t, "alpha.test")
	b.do("POST", "/admin/login", url.Values{"email": {"alex@example.com"}, "password": {f.admin.Password}})
	bad := "000000"
	if bad == f.code(t) {
		bad = "111111"
	}
	rec := b.do("POST", "/admin/login/code", url.Values{"code": {bad}})
	if rec.Code != http.StatusUnauthorized || !strings.Contains(rec.Body.String(), "Code incorrect") {
		t.Fatalf("wrong code: %d", rec.Code)
	}
	f.clock.Advance(domain.SessionTOTPLifetime)
	rec = b.do("POST", "/admin/login/code", url.Values{"code": {f.code(t)}})
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/admin/login?reason=expired" {
		t.Fatalf("timeout passed: %d %s", rec.Code, rec.Header().Get("Location"))
	}
	if rec := b.do("GET", "/admin/login?reason=expired", nil); !strings.Contains(rec.Body.String(), "Le délai pour saisir le code est passé") {
		t.Error("missing expiry message")
	}
}

func TestAdminSessionBoundToHost(t *testing.T) {
	f := newAdminFixture(t)
	b := f.browser(t, "alpha.test")
	b.signIn()
	stolen := *b.cookie
	other := f.browser(t, "beta.test")
	other.cookie = &stolen
	if rec := other.do("GET", "/admin", nil); rec.Code != http.StatusSeeOther {
		t.Errorf("session of alpha accepted on beta: %d", rec.Code)
	}
}

func TestAdminCSRF(t *testing.T) {
	f := newAdminFixture(t)
	b := f.browser(t, "alpha.test")
	csrf := b.signIn()
	cases := []struct {
		name    string
		form    url.Values
		headers []string
		want    int
	}{
		{"without token", url.Values{}, nil, http.StatusForbidden},
		{"wrong token", url.Values{"csrf": {"fake"}}, nil, http.StatusForbidden},
		{"other site, right token", url.Values{"csrf": {csrf}}, []string{"Sec-Fetch-Site", "cross-site"}, http.StatusForbidden},
		{"foreign origin, right token", url.Values{"csrf": {csrf}}, []string{"Sec-Fetch-Site", "", "Origin", "https://evil.test"}, http.StatusForbidden},
	}
	for _, c := range cases {
		if rec := b.do("POST", "/admin/logout", c.form, c.headers...); rec.Code != c.want {
			t.Errorf("%s: %d", c.name, rec.Code)
		}
	}
	if rec := b.do("GET", "/admin/account", nil); rec.Code != 200 {
		t.Fatalf("the session must stay open: %d", rec.Code)
	}
	// Sign-in itself refuses a form posted from another site.
	other := f.browser(t, "alpha.test")
	if rec := other.do("POST", "/admin/login", url.Values{"email": {"alex@example.com"}, "password": {f.admin.Password}}, "Sec-Fetch-Site", "cross-site"); rec.Code != http.StatusForbidden {
		t.Errorf("sign-in from another site: %d", rec.Code)
	}
}

func TestAdminLogout(t *testing.T) {
	f := newAdminFixture(t)
	b := f.browser(t, "alpha.test")
	csrf := b.signIn()
	old := *b.cookie
	rec := b.do("POST", "/admin/logout", url.Values{"csrf": {csrf}})
	if rec.Code != http.StatusSeeOther || b.cookie != nil {
		t.Fatalf("sign-out: %d, cookie %+v", rec.Code, b.cookie)
	}
	b.cookie = &old
	if rec := b.do("GET", "/admin", nil); rec.Code != http.StatusSeeOther {
		t.Errorf("cookie of a closed session accepted: %d", rec.Code)
	}
}

func TestAdminChangePassword(t *testing.T) {
	f := newAdminFixture(t)
	b := f.browser(t, "alpha.test")
	csrf := b.signIn()
	rec := b.do("POST", "/admin/account/password", url.Values{"csrf": {csrf}, "current": {"fake"}, "new": {"a long passphrase"}, "confirm": {"a long passphrase"}})
	if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), "Mot de passe actuel incorrect.") {
		t.Errorf("wrong current password: %d", rec.Code)
	}
	rec = b.do("POST", "/admin/account/password", url.Values{"csrf": {csrf}, "current": {f.admin.Password}, "new": {"a long passphrase"}, "confirm": {"another passphrase"}})
	if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), "diffèrent") {
		t.Errorf("confirmation: %d", rec.Code)
	}
	rec = b.do("POST", "/admin/account/password", url.Values{"csrf": {csrf}, "current": {f.admin.Password}, "new": {"a long passphrase"}, "confirm": {"a long passphrase"}})
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/admin/account?ok=password" {
		t.Fatalf("change: %d %s", rec.Code, rec.Body)
	}
	if rec := b.do("GET", "/admin/account?ok=password", nil); !strings.Contains(rec.Body.String(), "Mot de passe changé") {
		t.Error("missing confirmation")
	}
}

func TestAdminClientAddress(t *testing.T) {
	// Without a declared proxy, X-Forwarded-For is ignored: an attacker does not get around the
	// per-machine limit by changing the header on each attempt.
	f := newAdminFixture(t)
	b := f.browser(t, "alpha.test")
	for i := range app.MaxClientFailures {
		b.do("POST", "/admin/login", url.Values{"email": {"try" + string(rune('a'+i)) + "@example.com"}, "password": {"x"}},
			"X-Forwarded-For", "203.0.113."+string(rune('0'+i%10)))
	}
	if rec := b.do("POST", "/admin/login", url.Values{"email": {"alex@example.com"}, "password": {f.admin.Password}}); rec.Code != http.StatusTooManyRequests {
		t.Errorf("machine not blocked: %d", rec.Code)
	}

	// A subscriber has a whole IPv6 /64: changing address inside it does not reset the count.
	f = newAdminFixture(t, func(o *Options) { o.Admin.BehindProxy = true })
	b = f.browser(t, "alpha.test")
	login := func(password, addr string) int {
		return b.do("POST", "/admin/login", url.Values{"email": {"alex@example.com"}, "password": {password}}, "X-Forwarded-For", addr).Code
	}
	for i := range app.MaxPairFailures {
		login("wrong", "2001:db8:1:1::"+string(rune('1'+i)))
	}
	if code := login(f.admin.Password, "2001:db8:1:1::ffff"); code != http.StatusTooManyRequests {
		t.Errorf("same /64 not blocked: %d", code)
	}
	if code := login(f.admin.Password, "2001:db8:1:2::1"); code != http.StatusSeeOther {
		t.Errorf("other /64 blocked: %d", code)
	}

	s := &server{opts: Options{Admin: &Admin{BehindProxy: true}}}
	for _, c := range []struct {
		xff  []string
		want string
	}{
		{[]string{"198.51.100.7"}, "198.51.100.7"},
		{[]string{"1.2.3.4, 198.51.100.7"}, "198.51.100.7"},
		{[]string{"1.2.3.4", "198.51.100.7"}, "198.51.100.7"},
		{[]string{"not an ip"}, "192.0.2.1"},
		{nil, "192.0.2.1"},
	} {
		req := httptest.NewRequest("GET", "/", nil)
		req.RemoteAddr = "192.0.2.1:1234"
		for _, v := range c.xff {
			req.Header.Add("X-Forwarded-For", v)
		}
		if got := s.clientAddr(req); got != c.want {
			t.Errorf("%v: %q", c.xff, got)
		}
	}
}

func TestAdminHTTPSCookie(t *testing.T) {
	f := newAdminFixture(t, func(o *Options) { o.HTTPS = true })
	b := f.browser(t, "alpha.test")
	b.signIn()
	if b.cookie.Name != "__Host-graphorama_admin" || !b.cookie.Secure {
		t.Errorf("cookie: %+v", b.cookie)
	}
}
