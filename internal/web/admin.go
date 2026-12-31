package web

import (
	"bytes"
	"context"
	"crypto/subtle"
	"errors"
	"fmt"
	"html/template"
	"io"
	"net"
	"net/http"
	"net/netip"
	"regexp"
	"strings"
	"time"

	"github.com/almageste/graphorama/internal/app"
	"github.com/almageste/graphorama/internal/domain"
)

// Admin groups the use cases of the web admin (F-30 to F-38). Sign-in follows S-03: Argon2id
// password then TOTP code, HttpOnly, Secure and SameSite=Lax cookie, CSRF protection (origin of the
// request and form token), attempt limit.
type Admin struct {
	Login          app.Login
	Auth           app.AuthenticateAdmin
	Logout         app.Logout
	ChangePassword app.ChangePassword
	// Enroll sets up a new authenticator app, after a rescue code or from “My account” (S-03).
	Enroll app.EnrollTOTP
	// QRCode draws a text as an SVG path in a square of size units; nil: the secret is only written.
	QRCode func(text string) (size int, path string, err error)
	// NotifySignIn warns the owner of the account by email after a sign-in; nil: no email.
	NotifySignIn *app.NotifySignIn
	// Photos: list and editing of photos (F-31); nil: section missing.
	Photos *AdminPhotos
	// Taxonomy: series and tags (F-32); nil: sections missing.
	Taxonomy *app.Taxonomy
	// Catalog: product catalog and products of each photo (F-33); nil: missing.
	Catalog *app.Catalog
	// Editions: limited editions (F-70); nil: section missing.
	Editions *app.Editions
	// Artists: authors of the photos (F-76); nil: section missing.
	Artists *app.Artists
	// Books: photo books (F-44); nil: section missing.
	Books *app.Books
	// Shipping: shipping costs (F-80); nil: section missing.
	Shipping *app.ShippingGroups
	// Orders: order tracking (F-35); nil: missing.
	Orders *app.ManageOrders
	// Settings: portfolio settings (F-34); nil: section missing.
	Settings *app.ManageSettings
	// Backups: copies of the server outside it, in the settings (F-69); nil: missing.
	Backups *app.Backups
	// Appearance: appearance editor (F-65 to F-67); nil: section missing.
	Appearance *app.EditAppearance
	// Payment: payment account of the portfolio (F-47); nil: section missing.
	Payment *AdminPayment
	// Friends: friendly sites (F-92); nil: section missing.
	Friends *app.Friends
	// Printing: account of the print provider (F-43); nil: section missing.
	Printing *AdminPrinting
	// Tokens: API tokens of the CLI (S-04); nil: section missing.
	Tokens *app.APITokens
	// Suggestions: review queue of the tags suggested by AI (F-36, F-37); nil: missing.
	Suggestions *app.ReviewSuggestions
	// BehindProxy: the client address is the last element of X-Forwarded-For, added by the host's
	// proxy. Without a proxy, the header is ignored: it could be forged.
	BehindProxy bool
}

// adminPages are the admin templates (templates/admin/), with their empty view model for the dry
// run at startup.
func adminPages(tr *translator) map[string]any {
	return map[string]any{
		"login": LoginView{}, "code": LoginView{}, "authenticator": EnrollView{QRPath: "M0 0", Email: "x"}, "home": nil, "account": AccountView{}, "message": nil,
		"photos": AdminPhotosView{Photos: []AdminPhotoRow{{Series: []string{"s"}, Tags: []string{"t"}}}, Filters: []StatusFilter{{}}},
		"photo": AdminPhotoEditView{Series: []SeriesChoice{{}}, StatusList: []StatusFilter{{}},
			Suggestions: sampleSuggestions(), Vocabulary: []string{"v"}, Products: []ProductChoice{{Active: true, Numbered: true, Waiting: true}, {}}, Artists: []Option{{}},
			Editions: &PhotoEditionsView{Editions: []EditionRow{{Signed: true}, {Closed: true}}, Sizes: []Option{{}}, Total: 31}}, "photo-delete": AdminPhotoEditView{},
		"upload":         AdminUploadView{Config: "{}", Series: []string{"s"}, Products: []ProductChoice{{Numbered: true}}},
		"series-list":    AdminSeriesListView{Series: []AdminSeriesRow{{Thumb: "x"}}},
		"series":         AdminSeriesView{Photos: []AdminSeriesPhoto{{}}, Others: []SeriesOption{{}}},
		"series-delete":  AdminSeriesView{Photos: []AdminSeriesPhoto{{}}},
		"tags":           AdminTagsView{Tags: []AdminTagRow{{}, {}}},
		"products":       AdminProductsView{Products: []AdminProductRow{{Active: true, Shipping: "x"}, {}}, Form: sampleProductForm(tr), HasShipping: true},
		"product":        sampleProductForm(tr),
		"shipping":       AdminShippingView{Groups: []ShippingRow{{Above: "x"}, {}}, Unassigned: []Link{{}, {}}},
		"shipping-group": ShippingFormView{},
		"certificate":    CertificateView{Author: "x", Image: "x"},
		"edition":        AdminEditionView{Copies: []CopyRow{{Held: true, CertificateURL: "x", CanRelease: true, OrderURL: "x"}, {Held: true, Signed: "x"}, {Test: true, StatusAt: "x"}}, HasTest: true},
		"artists":        AdminArtistsView{Artists: []AdminArtistRow{{Default: true, HasAddress: true}, {}}},
		"artist":         ArtistFormView{},
		"friends":        AdminFriendsView{Friends: []AdminFriendRow{{}}},
		"friend":         FriendFormView{},
		"books":          AdminBooksView{Books: []AdminBookRow{{Thumb: "x", Published: true, ForSale: true}, {}}, Form: BookFormView{Providers: []Option{{}}, Shipping: sampleProductForm(tr).Shipping}},
		"book": AdminBookView{Config: "{}", Form: BookFormView{Providers: []Option{{Selected: true}, {}}}, CanAddPicture: true, Pictures: []AdminBookPicture{{Cover: true}, {}},
			File: &AdminBookFile{Pages: 2}},
		"orders": AdminOrdersView{Orders: []AdminOrderRow{{Thumb: "x"}}, Filters: []StatusFilter{{}}},
		"order": AdminOrderView{ShippingCost: "x", Shipping: []string{"x"}, Steps: []OrderStep{{Done: true}, {}}, Actions: []OrderAction{{}, {Danger: true}},
			PrintByHand: true, PrintNoAuthor: true, Prints: []OrderPrint{{Problem: "x", Artist: "x", CanSend: true, CanConfirm: true, Address: &AddressForm{}, Shipments: []ShipmentView{{URL: "x"}, {}}}},
			Items: []AdminOrderItem{{Thumb: "x", PhotoID: "p", HasPrintFile: true}, {BookID: "b"}, {Edition: "x"}, {Refund: true}}},
		"settings": SettingsView{Positions: []Option{{}}, Backup: &BackupView{Last: "x", State: "x", Failed: true, CanStart: true}},
		"appearance": AppearanceView{Themes: []Option{{}, {}}, Styles: []SetCard{{}}, Pairs: []SetCard{{}}, Gallery: []Option{{}}, Photo: []Option{{}},
			Colors: []ColorField{{Swatches: []SwatchView{{}}}}, Fonts: []FontField{{Options: []Option{{}}, Variants: []VariantField{{}}}},
			Removed: []string{"x"}, Changed: true, HasPrevious: true, Confirm: true, JustPublished: true, JustRolledBack: true, PreviewSeries: true, PreviewPhoto: true},
		"payment":     PaymentView{Connected: true, TestMode: true},
		"printing":    PrintingView{Connected: true, Draft: true},
		"tokens":      TokensView{Tokens: []TokenRow{{Usable: true}, {}}, Validities: []Option{{}}, NewSecret: "gra_x"},
		"suggestions": AdminSuggestionsView{Groups: []*AdminSuggestionGroup{sampleSuggestions()}, Stats: []SuggestionStatRow{{}}, Vocabulary: []string{"v"}},
	}
}

func sampleProductForm(tr *translator) ProductFormView {
	f := productForm(tr, domain.Product{}, "")
	f.Shipping = &ProductShipping{Groups: []Option{{}}}
	return f
}

func sampleSuggestions() *AdminSuggestionGroup {
	return &AdminSuggestionGroup{Tags: []string{"t"}, Suggestions: []SuggestionRow{{New: true}, {Target: "x"}, {}}, Back: "photo"}
}

// adminData is the model shared by the admin pages.
type adminData struct {
	Title     string
	Heading   string
	Portfolio *PortfolioView
	// User is the address of the signed-in account; empty on the sign-in pages.
	User string
	// CSRF is the token to send back in each form (“csrf” field).
	CSRF string
	// Nav is the active menu entry; Menu lists the available sections.
	Nav  string
	Menu []MenuItem
	// Notice is a success message, Error an error message (fixed texts).
	Notice, Error string
	// Styles are extra style sheets of the page (generated samples of the appearance editor).
	Styles []string
	Body   any
}

// MenuItem is an entry of the admin menu. Badge, if not zero, signals pending items (suggestions to
// review, orders to process).
type MenuItem struct {
	Key, Label, Href string
	Badge            int
	Active           bool
}

// menu returns the admin sections enabled by the configuration.
func (s *server) menu(tr *translator, nav string, pending, toProcess int) []MenuItem {
	var items []MenuItem
	add := func(key, label, href string, on bool) {
		if on {
			items = append(items, MenuItem{Key: key, Label: label, Href: s.path(href), Active: key == nav})
		}
	}
	add("photos", tr.T("Photos"), "/admin/photos", s.opts.Admin.Photos != nil)
	add("upload", tr.T("Upload"), "/admin/upload", s.canUpload())
	add("series", tr.T("Series"), "/admin/series", s.opts.Admin.Taxonomy != nil)
	add("tags", tr.T("Tags"), "/admin/tags", s.opts.Admin.Taxonomy != nil)
	add("suggestions", tr.T("Suggestions"), "/admin/suggestions", s.opts.Admin.Suggestions != nil)
	if n := len(items); n > 0 && items[n-1].Key == "suggestions" {
		items[n-1].Badge = pending
	}
	add("products", tr.T("Products"), "/admin/products", s.opts.Admin.Catalog != nil)
	add("books", tr.T("Books"), "/admin/books", s.canManageBooks())
	add("shipping", tr.T("Shipping costs"), "/admin/shipping", s.opts.Admin.Shipping != nil)
	add("artists", tr.T("Artists"), "/admin/artists", s.opts.Admin.Artists != nil)
	add("orders", tr.T("Orders"), "/admin/orders", s.opts.Admin.Orders != nil)
	if n := len(items); n > 0 && items[n-1].Key == "orders" {
		items[n-1].Badge = toProcess
	}
	add("friends", tr.T("Friendly sites"), "/admin/friends", s.opts.Admin.Friends != nil)
	add("settings", tr.T("Settings"), "/admin/settings", s.opts.Admin.Settings != nil)
	add("appearance", tr.T("Appearance"), "/admin/appearance", s.opts.Admin.Appearance != nil)
	add("payment", tr.T("Payment"), "/admin/payment", s.opts.Admin.Payment != nil)
	add("printing", tr.T("Printing"), "/admin/printing", s.opts.Admin.Printing != nil)
	add("tokens", tr.T("Tokens"), "/admin/tokens", s.opts.Admin.Tokens != nil)
	if len(items) == 0 {
		add("home", tr.T("Home"), "/admin", true)
	}
	return items
}

// LoginView is the model of the two sign-in pages.
type LoginView struct {
	Email string
}

// AccountView is the model of the “My account” page.
type AccountView struct {
	Email    string
	MinChars int
}

func (s *server) parseAdminTemplates() error {
	if s.opts.Admin == nil {
		return nil
	}
	s.admin = map[domain.Locale]map[string]*template.Template{}
	// {{static}}: folder of the static files of the base theme, which styles the admin.
	static := s.path(s.themes[defaultTheme].staticPath())
	for locale, tr := range s.translators {
		s.admin[locale] = map[string]*template.Template{}
		for page, body := range adminPages(tr) {
			t, err := template.New("").Funcs(templateFuncs(s.opts.BasePath, tr)).
				Funcs(template.FuncMap{"static": func() string { return static }}).
				ParseFS(s.opts.Theme, "templates/admin/layout.html", "templates/admin/partials.html", "templates/admin/"+page+".html")
			if err != nil {
				return fmt.Errorf("theme: template admin/%s: %w", page, err)
			}
			data := adminData{Title: "Test", Portfolio: &PortfolioView{Name: "Test", Icon: &LogoView{}}, User: "test@example.com", CSRF: "x", Body: body,
				Menu: []MenuItem{{Key: "photos", Label: "Photos", Href: "/admin/photos", Badge: 1, Active: true}}}
			if err := t.ExecuteTemplate(io.Discard, "layout", data); err != nil {
				return fmt.Errorf("theme: template admin/%s: %w", page, err)
			}
			s.admin[locale][page] = t
		}
	}
	return nil
}

func (s *server) registerAdmin(mux *http.ServeMux) {
	if s.opts.Admin == nil {
		return
	}
	admin := http.NewServeMux()
	admin.HandleFunc("GET /admin/login", s.withPortfolio(s.adminLoginForm))
	admin.HandleFunc("POST /admin/login", s.withPortfolio(s.adminLogin))
	admin.HandleFunc("GET /admin/login/code", s.withPortfolio(s.adminCodeForm))
	admin.HandleFunc("POST /admin/login/code", s.withPortfolio(s.adminCode))
	admin.HandleFunc("GET /admin/login/authenticator", s.withPortfolio(s.adminEnrollForm))
	admin.HandleFunc("POST /admin/login/authenticator", s.withPortfolio(s.adminEnroll))
	// Other methods on the sign-in pages: 405, not “session expired” (QA J3, B9).
	for _, path := range []string{"/admin/login", "/admin/login/code", "/admin/login/authenticator"} {
		admin.HandleFunc(path, func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Allow", "GET, HEAD, POST")
			http.Error(w, http.StatusText(http.StatusMethodNotAllowed), http.StatusMethodNotAllowed)
		})
	}
	admin.HandleFunc("POST /admin/logout", s.withAdmin(s.adminLogout))
	admin.HandleFunc("GET /admin", s.withAdmin(s.adminHome))
	admin.HandleFunc("GET /admin/account", s.withAdmin(s.adminAccount))
	admin.HandleFunc("POST /admin/account/password", s.withAdmin(s.adminChangePassword))
	admin.HandleFunc("POST /admin/account/authenticator", s.withAdmin(s.adminStartEnroll))
	s.registerAdminPhotos(admin)
	s.registerAdminUpload(admin)
	s.registerAdminTaxonomy(admin)
	s.registerAdminSuggestions(admin)
	s.registerAdminCatalog(admin)
	s.registerAdminBooks(admin)
	s.registerAdminArtists(admin)
	s.registerAdminShipping(admin)
	s.registerAdminEditions(admin)
	s.registerAdminOrders(admin)
	s.registerAdminSettings(admin)
	s.registerAdminFriends(admin)
	s.registerAdminAppearance(admin)
	s.registerAdminPayment(admin)
	s.registerAdminPrinting(admin)
	admin.HandleFunc("/admin/", s.withAdmin(func(w http.ResponseWriter, r *http.Request, a adminRequest) {
		s.adminMessage(w, r, http.StatusNotFound, a, "Page not found", "This administration page does not exist.")
	}))
	// Any POST request coming from another site is refused even before the form token is checked
	// (Sec-Fetch-Site and Origin headers, S-03).
	csrf := http.NewCrossOriginProtection()
	csrf.SetDenyHandler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		http.Error(w, s.visitorTr(r).T("Request refused: it does not come from this site."), http.StatusForbidden)
	}))
	handler := adminHeaders(csrf.Handler(admin))
	mux.Handle("/admin", handler)
	mux.Handle("/admin/", handler)
}

// adminHeaders: nothing of the admin is cached, indexed or sent as a referrer.
func adminHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Cache-Control", "no-store")
		h.Set("X-Robots-Tag", "noindex, nofollow")
		h.Set("Referrer-Policy", "same-origin")
		next.ServeHTTP(w, r)
	})
}

// adminRequest is the context of an authenticated request.
type adminRequest struct {
	Portfolio domain.Portfolio
	Identity  app.AdminIdentity
	// translator writes in the language of the portfolio: a.T, a.N, a.Date… (F-55).
	*translator
	// Pending: suggestions to review, ToProcess: paid orders to send to the lab, for the menu
	// badges (GET pages only).
	Pending, ToProcess int
}

// sessionCookie returns the name of the session cookie. Over https, the __Host- prefix prevents a
// subdomain from setting or reading it (cookie tied to the host, path /).
func (s *server) sessionCookie() string {
	// __Host- requires Path=/: in a subfolder (F-54), __Secure- keeps the https requirement.
	if s.opts.HTTPS && s.opts.BasePath == "" {
		return "__Host-graphorama_admin"
	}
	if s.opts.HTTPS {
		return "__Secure-graphorama_admin"
	}
	return "graphorama_admin"
}

func (s *server) setSession(w http.ResponseWriter, secret string, life time.Duration) {
	http.SetCookie(w, &http.Cookie{
		Name: s.sessionCookie(), Value: secret, Path: s.cookiePath("/"), MaxAge: int(life / time.Second),
		HttpOnly: true, Secure: true, SameSite: http.SameSiteLaxMode,
	})
}

func (s *server) clearSession(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{Name: s.sessionCookie(), Value: "", Path: s.cookiePath("/"), MaxAge: -1, HttpOnly: true, Secure: true, SameSite: http.SameSiteLaxMode})
}

func (s *server) sessionSecret(r *http.Request) string {
	c, err := r.Cookie(s.sessionCookie())
	if err != nil {
		return ""
	}
	return c.Value
}

// withAdmin requires an active session in the portfolio of the request; otherwise, redirects to the
// sign-in page. For any request other than GET, the CSRF token of the form must match that of the
// session.
func (s *server) withAdmin(next func(http.ResponseWriter, *http.Request, adminRequest)) http.HandlerFunc {
	return s.withPortfolio(func(w http.ResponseWriter, r *http.Request, p domain.Portfolio) {
		who, err := s.opts.Admin.Auth.Execute(r.Context(), p.ID, s.sessionSecret(r))
		if errors.Is(err, app.ErrSessionNotFound) {
			if r.Method == http.MethodGet || r.Method == http.MethodHead {
				// Link of an order email, for example: the user comes back to it after signing in.
				s.rememberReturnPath(w, r.URL.RequestURI())
				s.redirect(w, r, "/admin/login", http.StatusSeeOther)
				return
			}
			s.clearSession(w)
			http.Error(w, s.tr(p).T("Session expired: sign in again."), http.StatusUnauthorized)
			return
		}
		if err != nil {
			s.serverError(w, r, err)
			return
		}
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			r.Body = http.MaxBytesReader(w, r.Body, maxAdminForm)
			// PostFormValue would hide the reason: a file that is too large would look like an expired
			// form.
			err := r.ParseForm()
			if err == nil {
				err = r.ParseMultipartForm(maxAdminForm)
			}
			if tooLarge := (*http.MaxBytesError)(nil); errors.As(err, &tooLarge) {
				http.Error(w, s.tr(p).T("This is too large: 1 MB at most. Reduce the file and try again."), http.StatusRequestEntityTooLarge)
				return
			}
			if subtle.ConstantTimeCompare([]byte(r.PostFormValue("csrf")), []byte(who.Session.CSRFToken)) != 1 {
				http.Error(w, s.tr(p).T("Expired or invalid form: reload the page and try again."), http.StatusForbidden)
				return
			}
		}
		a := adminRequest{Portfolio: p, Identity: who, translator: s.tr(p)}
		if s.opts.Admin.Suggestions != nil && r.Method == http.MethodGet {
			if a.Pending, err = s.opts.Admin.Suggestions.PendingCount(r.Context(), p.ID); err != nil {
				s.serverError(w, r, err)
				return
			}
		}
		if s.opts.Admin.Orders != nil && r.Method == http.MethodGet {
			if a.ToProcess, err = s.opts.Admin.Orders.ToProcess(r.Context(), p.ID); err != nil {
				s.serverError(w, r, err)
				return
			}
		}
		next(w, r, a)
	})
}

// maxAdminForm bounds an admin form (texts, custom CSS).
const maxAdminForm = 1 << 20

// clientAddr returns the IP address of the client, for the attempt limit.
func (s *server) clientAddr(r *http.Request) string {
	if s.opts.BehindProxy || (s.opts.Admin != nil && s.opts.Admin.BehindProxy) {
		if xff := r.Header.Values("X-Forwarded-For"); len(xff) > 0 {
			parts := strings.Split(xff[len(xff)-1], ",")
			if a, err := netip.ParseAddr(strings.TrimSpace(parts[len(parts)-1])); err == nil {
				return a.Unmap().String()
			}
		}
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	if a, err := netip.ParseAddr(host); err == nil {
		return a.Unmap().String()
	}
	return ""
}

func (s *server) adminPage(a adminRequest, title, nav string, body any) adminData {
	return adminData{
		Title: title + " · " + a.T("Administration"), Portfolio: s.portfolioView(&a.Portfolio), User: a.Identity.User.Email,
		CSRF: a.Identity.Session.CSRFToken, Nav: nav, Menu: s.menu(a.translator, nav, a.Pending, a.ToProcess), Body: body,
	}
}

func (s *server) renderAdmin(w http.ResponseWriter, r *http.Request, status int, page string, data adminData) {
	var buf bytes.Buffer
	tr := s.trLocale(data.Portfolio.Locale)
	if err := s.admin[tr.locale][page].ExecuteTemplate(&buf, "layout", data); err != nil {
		s.opts.Logger.ErrorContext(r.Context(), "template rendering", "page", "admin/"+page, "err", err)
		http.Error(w, tr.T("Internal error."), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	_, _ = buf.WriteTo(w)
}

// adminMessage shows a heading and one sentence, both message keys (F-55).
func (s *server) adminMessage(w http.ResponseWriter, r *http.Request, status int, a adminRequest, heading, msg string) {
	data := s.adminPage(a, a.T(heading), "", nil)
	data.Heading, data.Error = a.T(heading), a.T(msg)
	s.renderAdmin(w, r, status, "message", data)
}

// ---- Sign-in ------------------------------------------------------------------------------

// returnCookie keeps the requested admin page during sign-in.
const returnCookie = "graphorama_return"

// returnPathPattern only allows an admin path of this site: no other host (“//example.com”,
// “/\example.com”), no scheme, which rules out any open redirect.
var returnPathPattern = regexp.MustCompile(`^/admin(/[A-Za-z0-9_-]+)*/?(\?[A-Za-z0-9=&_-]*)?$`)

func (s *server) rememberReturnPath(w http.ResponseWriter, path string) {
	if !returnPathPattern.MatchString(path) || path == "/admin" {
		return
	}
	http.SetCookie(w, &http.Cookie{Name: returnCookie, Value: path, Path: s.cookiePath("/admin"), MaxAge: 900,
		HttpOnly: true, Secure: s.opts.HTTPS, SameSite: http.SameSiteLaxMode})
}

// takeReturnPath returns the page to open after sign-in (“/admin” by default) and forgets the one
// that was kept.
func (s *server) takeReturnPath(w http.ResponseWriter, r *http.Request) string {
	c, err := r.Cookie(returnCookie)
	if err != nil {
		return "/admin"
	}
	http.SetCookie(w, &http.Cookie{Name: returnCookie, Path: s.cookiePath("/admin"), MaxAge: -1, HttpOnly: true, Secure: s.opts.HTTPS, SameSite: http.SameSiteLaxMode})
	if !returnPathPattern.MatchString(c.Value) {
		return "/admin"
	}
	return c.Value
}

func (s *server) loginPage(p domain.Portfolio, title string, body LoginView) adminData {
	return adminData{Title: title + " · " + s.tr(p).T("Administration"), Portfolio: s.portfolioView(&p), Body: body}
}

func (s *server) adminLoginForm(w http.ResponseWriter, r *http.Request, p domain.Portfolio) {
	if _, err := s.opts.Admin.Auth.Execute(r.Context(), p.ID, s.sessionSecret(r)); err == nil {
		s.redirect(w, r, "/admin", http.StatusSeeOther)
		return
	}
	data := s.loginPage(p, s.tr(p).T("Sign-in"), LoginView{})
	switch r.URL.Query().Get("reason") {
	case "expired":
		data.Error = s.tr(p).T("The time to enter the code has run out: sign in again.")
	case "enroll-expired":
		data.Error = s.tr(p).T("The time to set up the app has run out: sign in again.")
	case "signed-out":
		data.Notice = s.tr(p).T("You are signed out.")
	}
	s.renderAdmin(w, r, http.StatusOK, "login", data)
}

func (s *server) adminLogin(w http.ResponseWriter, r *http.Request, p domain.Portfolio) {
	r.Body = http.MaxBytesReader(w, r.Body, 16<<10)
	email := r.PostFormValue("email")
	secret, sess, err := s.opts.Admin.Login.Password(r.Context(), p.ID, email, r.PostFormValue("password"), rateKey(s.clientAddr(r)))
	if err == nil {
		s.setSession(w, secret, sess.ExpiresAt.Sub(sess.CreatedAt))
		s.redirect(w, r, "/admin/login/code", http.StatusSeeOther)
		return
	}
	data := s.loginPage(p, s.tr(p).T("Sign-in"), LoginView{Email: strings.TrimSpace(email)})
	status := http.StatusUnauthorized
	switch {
	case errors.Is(err, app.ErrInvalidCredentials):
		data.Error = s.tr(p).T("Wrong email address or password.")
	case errors.Is(err, app.ErrTooManyAttempts):
		status = http.StatusTooManyRequests
		w.Header().Set("Retry-After", fmt.Sprint(int(app.ThrottleWindow.Seconds())))
		data.Error = s.tr(p).T("Too many attempts. Try again in 15 minutes.")
	case errors.Is(err, app.ErrTOTPNotEnrolled):
		status = http.StatusForbidden
		data.Error = s.tr(p).T("This account has no one-time code. Ask the person who runs the server to reset it (graphorama-server user reset).")
	default:
		s.serverError(w, r, err)
		return
	}
	s.renderAdmin(w, r, status, "login", data)
}

func (s *server) adminCodeForm(w http.ResponseWriter, r *http.Request, p domain.Portfolio) {
	if _, err := s.opts.Admin.Login.Pending(r.Context(), p.ID, s.sessionSecret(r)); err != nil {
		s.clearSession(w)
		s.redirect(w, r, "/admin/login?reason=expired", http.StatusSeeOther)
		return
	}
	s.renderAdmin(w, r, http.StatusOK, "code", s.loginPage(p, s.tr(p).T("Sign-in code"), LoginView{}))
}

func (s *server) adminCode(w http.ResponseWriter, r *http.Request, p domain.Portfolio) {
	r.Body = http.MaxBytesReader(w, r.Body, 4<<10)
	secret, sess, err := s.opts.Admin.Login.TOTP(r.Context(), p.ID, s.sessionSecret(r), r.PostFormValue("code"), rateKey(s.clientAddr(r)))
	if err == nil {
		s.setSession(w, secret, sess.ExpiresAt.Sub(sess.CreatedAt))
		s.notifySignIn(r, p, sess)
		if sess.State == domain.SessionEnrolling {
			s.opts.Logger.InfoContext(r.Context(), "rescue code used", "user", sess.UserID)
			s.redirect(w, r, "/admin/login/authenticator", http.StatusSeeOther)
			return
		}
		s.redirect(w, r, s.takeReturnPath(w, r), http.StatusSeeOther)
		return
	}
	data := s.loginPage(p, s.tr(p).T("Sign-in code"), LoginView{})
	switch {
	case errors.Is(err, app.ErrSessionNotFound):
		s.clearSession(w)
		s.redirect(w, r, "/admin/login?reason=expired", http.StatusSeeOther)
		return
	case errors.Is(err, app.ErrInvalidCredentials):
		data.Error = s.tr(p).T("Wrong code. Enter the 6-digit code shown by your app.")
		s.renderAdmin(w, r, http.StatusUnauthorized, "code", data)
	case errors.Is(err, app.ErrTooManyAttempts):
		s.clearSession(w)
		w.Header().Set("Retry-After", fmt.Sprint(int(app.ThrottleWindow.Seconds())))
		data.Error = s.tr(p).T("Too many attempts. Try again in 15 minutes.")
		s.renderAdmin(w, r, http.StatusTooManyRequests, "login", data)
	default:
		s.serverError(w, r, err)
	}
}

// notifySignIn sends the email after the response. Its failure does not prevent the sign-in.
func (s *server) notifySignIn(r *http.Request, p domain.Portfolio, sess domain.AdminSession) {
	if s.opts.Admin.NotifySignIn == nil {
		return
	}
	ctx, client, base := context.WithoutCancel(r.Context()), s.clientAddr(r), s.baseURL(p)
	s.background(func() {
		ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
		defer cancel()
		if err := s.opts.Admin.NotifySignIn.Execute(ctx, p, sess.UserID, client, sess.State == domain.SessionEnrolling, base); err != nil {
			s.opts.Logger.ErrorContext(ctx, "sign-in email", "user", sess.UserID, "err", err)
		}
	})
}

func (s *server) adminLogout(w http.ResponseWriter, r *http.Request, a adminRequest) {
	if err := s.opts.Admin.Logout.Execute(r.Context(), s.sessionSecret(r)); err != nil {
		s.serverError(w, r, err)
		return
	}
	s.clearSession(w)
	s.redirect(w, r, "/admin/login?reason=signed-out", http.StatusSeeOther)
}

// ---- Pages ------------------------------------------------------------------------------

func (s *server) adminHome(w http.ResponseWriter, r *http.Request, a adminRequest) {
	if s.opts.Admin.Photos != nil {
		s.redirect(w, r, "/admin/photos", http.StatusSeeOther)
		return
	}
	s.renderAdmin(w, r, http.StatusOK, "home", s.adminPage(a, a.T("Home"), "home", nil))
}

func (s *server) adminAccount(w http.ResponseWriter, r *http.Request, a adminRequest) {
	data := s.adminPage(a, a.T("My account"), "account", AccountView{Email: a.Identity.User.Email, MinChars: domain.MinPasswordLength})
	switch r.URL.Query().Get("ok") {
	case "password":
		data.Notice = a.T("Password changed. Your other sessions have been closed.")
	case "authenticator":
		data.Notice = a.T("Your new authenticator app is set up. The codes of the old one no longer work, and your other sessions have been closed.")
	}
	s.renderAdmin(w, r, http.StatusOK, "account", data)
}

func (s *server) adminChangePassword(w http.ResponseWriter, r *http.Request, a adminRequest) {
	next, confirm := r.PostFormValue("new"), r.PostFormValue("confirm")
	data := s.adminPage(a, a.T("My account"), "account", AccountView{Email: a.Identity.User.Email, MinChars: domain.MinPasswordLength})
	var err error
	if next != confirm {
		data.Error = a.T("The two entries of the new password differ.")
		s.renderAdmin(w, r, http.StatusUnprocessableEntity, "account", data)
		return
	}
	err = s.opts.Admin.ChangePassword.Execute(r.Context(), a.Identity, r.PostFormValue("current"), next)
	switch {
	case err == nil:
		s.redirect(w, r, "/admin/account?ok=password", http.StatusSeeOther)
		return
	case errors.Is(err, app.ErrInvalidCredentials):
		data.Error = a.T("Wrong current password.")
	case errors.Is(err, app.ErrTooManyAttempts):
		data.Error = a.T("Too many tries of the current password: try again in 15 minutes.")
	case errors.Is(err, domain.ErrWeakPassword):
		data.Error = a.T("The new password must be from %d to %d characters long.", domain.MinPasswordLength, domain.MaxPasswordLength)
	default:
		s.serverError(w, r, err)
		return
	}
	s.renderAdmin(w, r, http.StatusUnprocessableEntity, "account", data)
}
