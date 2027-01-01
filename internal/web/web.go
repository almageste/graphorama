// Package web is the inbound HTTP adapter: routes, security headers, template rendering. It only
// depends on the use cases (app) and the domain; outbound adapters are given to it by the
// composition root (cmd/server) through small interfaces.
package web

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"html/template"
	"io"
	"io/fs"
	"log/slog"
	"mime"
	"net/http"
	"net/url"
	"path"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/almageste/graphorama/internal/app"
	"github.com/almageste/graphorama/internal/domain"
)

// FileReader reads a locally stored file.
type FileReader interface {
	Get(ctx context.Context, key string) ([]byte, error)
}

// SignedFileReader reads a private file after checking a signed URL.
type SignedFileReader interface {
	FileReader
	app.RangeReader
	Verify(key, expires, signature string) bool
}

// ImageURLs gives the public URL of a web file.
type ImageURLs interface {
	PublicURL(key string) (string, error)
}

// Markdown converts Markdown text into safe HTML.
type Markdown interface {
	ToHTML(source string) (string, error)
}

// Options groups the dependencies of the HTTP server.
type Options struct {
	Logger *slog.Logger
	Theme  fs.FS // templates/ and static/ folders, base theme
	// Themes are the other themes that portfolios can choose, by name (F-62, F-63).
	Themes map[string]fs.FS
	// ThemeCache is the Cache-Control header of the theme files requested without their version (one
	// hour by default). “no-cache”, for themes read from disk on each request: the pages link to the
	// files without a version, since they can change while the server runs.
	ThemeCache string
	Health     app.CheckHealth
	Portfolios app.ResolvePortfolio
	Gallery    app.Gallery
	Images     ImageURLs
	Markdown   Markdown
	// Logos are the logos shown instead of the name of a portfolio (F-67).
	Logos app.LogoRepository
	// Checkout enables online sales (“Order” button, POST /checkout, F-40); nil: prices are shown
	// without a way to buy.
	Checkout *app.StartCheckout
	// Cart enables the cart (“Cart” page, Q-03); it requires Checkout.
	Cart *app.ShowCart
	// PaymentWebhook receives the notifications of the payment provider (F-41); nil: none.
	PaymentWebhook *PaymentWebhook
	// PrintOrder sends the paid orders to the print provider of their portfolio (F-43); nil: every
	// order is printed by hand.
	PrintOrder *app.PrintOrder
	// PrintWebhook receives the notifications of the print provider (F-43); nil: none.
	PrintWebhook *PrintWebhook
	// NotifyOrder sends the emails of an order (F-41, F-42): when the payment is received, and from
	// the order page in the admin; nil: no email.
	NotifyOrder *app.NotifyOrder
	// Background runs a task after the response (emails of an order, to answer the payment provider
	// quickly). nil: the task runs before the response (tests).
	Background func(task func())
	// Thanks prepares the summary of the “Thank you” page; nil: message only.
	Thanks *app.ShowThanks
	// Track is the page where the buyer follows their order (F-46); nil: no such page.
	Track *app.TrackOrder
	// PaymentBy names the payment provider on the photo page (“Stripe”).
	PaymentBy string
	// CheckoutOrigin is the origin of the payment pages, added to form-action in the CSP: the
	// “Order” form is redirected there.
	CheckoutOrigin string
	// PublicFiles serves /media/ (web files) when storage is local; nil with S3.
	PublicFiles FileReader
	// PrivateFiles serves /files/ (print files, signed URLs) when storage is local; nil with S3.
	PrivateFiles SignedFileReader
	// HTTPS enables the HSTS header (public site served over https).
	HTTPS bool
	// PublicBaseURL (PUBLIC_BASE_URL) is used for the absolute URLs of a portfolio without a host
	// name.
	PublicBaseURL string
	// BasePath (BASE_PATH, F-54) is the subfolder of the gallery (“/gallery”), without a trailing
	// “/”; empty: at the root. The server only answers under this path, and all links, redirects
	// and cookies carry it.
	BasePath string
	// DemoNotice (DEMO_NOTICE, F-91) shows on every public page that the site is a demonstration.
	DemoNotice bool
	// BehindProxy: the client address is taken from X-Forwarded-For (rate limits).
	BehindProxy bool
	// API enables the JSON admin API (/api/…), authenticated by token (S-04); nil: no API.
	API *API
	// Uploads receives the signed direct uploads to local storage (/uploads/<area>/…), by location
	// (“web”, “print”); empty with S3, where the client sends to the bucket.
	Uploads map[string]UploadReceiver
	// Admin enables the web admin (/admin/…); nil: no admin.
	Admin *Admin
}

type server struct {
	opts Options
	// translators holds the interface languages, from the base theme (F-55).
	translators map[domain.Locale]*translator
	themes      map[string]*themeSet
	admin       map[domain.Locale]map[string]*template.Template
	// csp is the content security policy, computed at startup.
	csp string
	// checkoutLimiter limits the opening of payments per client (QA J4, B7).
	checkoutLimiter *rateLimiter
	// reservationLimiter limits the limited prints held per client and edition (F-72).
	reservationLimiter *rateLimiter
	// requestLimiter bounds the rate of each client over the whole site (B12).
	requestLimiter *rateLimiter
	// health keeps the last /healthz report for a few seconds (B12).
	health healthCache
}

// NewHandler builds the HTTP router.
func NewHandler(opts Options) (http.Handler, error) {
	if opts.Logger == nil {
		opts.Logger = slog.New(slog.DiscardHandler)
	}
	s := &server{opts: opts, themes: map[string]*themeSet{}, csp: contentSecurityPolicy(opts.Images, opts.CheckoutOrigin),
		checkoutLimiter:    newRateLimiter(checkoutRateLimit, checkoutRateWindow),
		reservationLimiter: newRateLimiter(reservationLimit, app.ReservationTime),
		requestLimiter:     newRateLimiter(requestRateLimit, requestRateWindow)}
	translators, err := loadTranslators(opts.Theme, nil)
	if err != nil {
		return nil, err
	}
	s.translators = translators
	base, err := loadTheme(defaultTheme, opts.Theme, opts.BasePath, translators)
	if err != nil {
		return nil, err
	}
	s.themes[defaultTheme] = base
	for name, fsys := range opts.Themes {
		if name == defaultTheme || !domain.IsValidSlug(name) {
			return nil, fmt.Errorf("theme %q: invalid name", name)
		}
		t, err := loadTheme(name, fsys, opts.BasePath, translators)
		if err != nil {
			return nil, err
		}
		s.themes[name] = t
	}
	if opts.ThemeCache == "" {
		opts.ThemeCache = "public, max-age=3600"
	}
	if opts.ThemeCache != "no-cache" {
		for name, t := range s.themes {
			if t.version, err = staticVersion(t.static); err != nil {
				return nil, fmt.Errorf("theme %s: %w", name, err)
			}
		}
	}
	if err := s.parseAdminTemplates(); err != nil {
		return nil, err
	}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", s.healthz)
	mux.HandleFunc("GET /domain-check", s.domainCheck)
	mux.Handle("GET /theme/{name...}", base.serveStatic(opts.ThemeCache))
	for name, t := range s.themes {
		if name != defaultTheme {
			mux.Handle("GET "+t.prefix+"/{name...}", t.serveStatic(opts.ThemeCache))
		}
	}
	mux.HandleFunc("GET /portfolio.css", s.withPortfolio(s.portfolioCSS))
	if opts.Logos != nil {
		mux.HandleFunc("GET /logo/{file}", s.withPortfolio(s.logo))
	}
	if opts.PublicFiles != nil {
		mux.HandleFunc("GET /media/{key...}", s.media)
	}
	if opts.PrivateFiles != nil {
		mux.HandleFunc("GET /files/{key...}", s.files)
	}
	s.registerAPI(mux)
	s.registerAdmin(mux)
	s.registerCheckout(mux)
	s.registerPrintWebhook(mux)
	s.registerTracking(mux)
	mux.HandleFunc("GET /{$}", s.withPortfolio(s.home))
	mux.HandleFunc("GET /series", s.withPortfolio(s.firstSeries))
	mux.HandleFunc("GET /series/{slug}", s.withPortfolio(s.series))
	mux.HandleFunc("GET /books", s.withPortfolio(s.books))
	mux.HandleFunc("GET /books/{slug}", s.withPortfolio(s.book))
	mux.HandleFunc("GET /photos/{slug}", s.withPortfolio(s.photo))
	mux.HandleFunc("GET /photos", s.withPortfolio(s.browse))
	mux.HandleFunc("GET /tags/{slug}", s.withPortfolio(s.browse))
	mux.HandleFunc("GET /about", s.withPortfolio(s.textPage("about", msg("About"), func(st domain.PortfolioSettings) string { return st.AboutMD })))
	mux.HandleFunc("GET /contact", s.withPortfolio(s.textPage("contact", msg("Contact"), func(st domain.PortfolioSettings) string { return st.ContactMD })))
	mux.HandleFunc("GET /feed.xml", s.withPortfolio(s.feed))
	mux.HandleFunc("GET /sitemap.xml", s.withPortfolio(s.sitemap))
	mux.HandleFunc("GET /robots.txt", s.withPortfolio(s.robots))
	mux.HandleFunc("/", s.withPortfolio(func(w http.ResponseWriter, r *http.Request, p domain.Portfolio) {
		s.message(w, r, http.StatusNotFound, &p, "Page not found", "This page does not exist.")
	}))
	return s.securityHeaders(s.limitRequests(withBasePath(opts.BasePath, mux))), nil
}

func (s *server) securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Content-Security-Policy", s.csp)
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "strict-origin-when-cross-origin")
		h.Set("Permissions-Policy", "camera=(), microphone=(), geolocation=()")
		if s.opts.HTTPS {
			h.Set("Strict-Transport-Security", "max-age=31536000; includeSubDomains")
		}
		next.ServeHTTP(w, r)
	})
}

// contentSecurityPolicy only allows the images of the site and of its image storage (B5 of the J2
// audit: an image from another site, inserted in a Markdown page, is not shown, because it would
// allow tracking visitors). A list of allowed origins may be added later.
//
// checkout, optional, is the origin of the payment pages: the “Order” form is redirected to it,
// which form-action must allow.
func contentSecurityPolicy(images ImageURLs, checkout string) string {
	img := "'self' data:"
	if images != nil {
		if u, err := images.PublicURL("csp/origine.jpg"); err == nil {
			if parsed, err := url.Parse(u); err == nil && parsed.Host != "" && (parsed.Scheme == "https" || parsed.Scheme == "http") {
				img += " " + parsed.Scheme + "://" + parsed.Host
			}
		}
	}
	form := "'self'"
	if u, err := url.Parse(checkout); err == nil && u.Host != "" && (u.Scheme == "https" || u.Scheme == "http") {
		form += " " + u.Scheme + "://" + u.Host
	}
	return "default-src 'self'; img-src " + img + "; style-src 'self'; script-src 'self'; object-src 'none'; base-uri 'self'; form-action " + form + "; frame-ancestors 'none'"
}

func (s *server) healthz(w http.ResponseWriter, r *http.Request) {
	report := s.health.get(func() app.HealthReport { return s.opts.Health.Execute(r.Context()) })
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	if !report.OK {
		w.WriteHeader(http.StatusServiceUnavailable)
	}
	_ = json.NewEncoder(w).Encode(report)
}

// domainCheck answers 200 if the domain name is that of a portfolio, 404 otherwise. The web server in
// front asks it before it requests a certificate for a name it does not know yet (“ask” of Caddy).
func (s *server) domainCheck(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	ok, err := s.opts.Portfolios.Serves(r.Context(), r.URL.Query().Get("domain"))
	switch {
	case err != nil:
		s.opts.Logger.ErrorContext(r.Context(), "domain check", "err", err)
		w.WriteHeader(http.StatusInternalServerError)
	case !ok:
		w.WriteHeader(http.StatusNotFound)
	default:
		w.WriteHeader(http.StatusOK)
	}
}

// withPortfolio ties the request to the portfolio served by this host name (F-50).
func (s *server) withPortfolio(next func(http.ResponseWriter, *http.Request, domain.Portfolio)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		p, err := s.opts.Portfolios.Execute(r.Context(), r.Host)
		switch {
		case errors.Is(err, app.ErrPortfolioNotFound):
			s.message(w, r, http.StatusNotFound, nil, "Portfolio not found", "No portfolio is published at this address.")
		case err != nil:
			s.serverError(w, r, err)
		default:
			next(w, r.WithContext(context.WithValue(r.Context(), portfolioKey{}, &p)), p)
		}
	}
}

// portfolioKey keeps the portfolio of the request in its context, so that the error page speaks
// its language (F-55).
type portfolioKey struct{}

// Local storage only contains JPEGs (web sizes, print files) and the PDFs of the books, in the
// private folder. Serving only those, with their fixed type, guarantees that no file dropped in these folders is interpreted as a page or script
// of the gallery's origin (S-05).
const (
	servedFileExt = ".jpg"
	bookFileExt   = ".pdf"
)

func (s *server) media(w http.ResponseWriter, r *http.Request) {
	key := r.PathValue("key")
	if !strings.HasSuffix(key, servedFileExt) {
		s.fileError(w, r, app.ErrFileNotFound)
		return
	}
	body, err := s.opts.PublicFiles.Get(r.Context(), key)
	if err != nil {
		s.fileError(w, r, err)
		return
	}
	// The keys of web files change when the file changes: long, immutable cache.
	serveJPEG(w, body, "public, max-age=31536000, immutable")
}

func (s *server) files(w http.ResponseWriter, r *http.Request) {
	key := r.PathValue("key")
	if !strings.HasSuffix(key, servedFileExt) && !strings.HasSuffix(key, bookFileExt) {
		s.fileError(w, r, app.ErrFileNotFound)
		return
	}
	q := r.URL.Query()
	if !s.opts.PrivateFiles.Verify(key, q.Get("expires"), q.Get("signature")) {
		w.Header().Set("Cache-Control", "no-store")
		http.Error(w, s.visitorTr(r).T("Invalid or expired link."), http.StatusForbidden)
		return
	}
	// Print file: downloaded (attachment), not shown in a tab.
	w.Header().Set("Content-Disposition", `attachment; filename="`+path.Base(key)+`"`)
	if strings.HasSuffix(key, bookFileExt) {
		s.bookFile(w, r, key)
		return
	}
	body, err := s.opts.PrivateFiles.Get(r.Context(), key)
	if err != nil {
		w.Header().Del("Content-Disposition")
		s.fileError(w, r, err)
		return
	}
	serveJPEG(w, body, "private, no-store")
}

// bookFile sends the PDF of a book piece by piece: it can weigh a gigabyte.
func (s *server) bookFile(w http.ResponseWriter, r *http.Request, key string) {
	f, err := app.OpenStoredFile(r.Context(), s.opts.PrivateFiles, key, 0)
	if err != nil {
		w.Header().Del("Content-Disposition")
		s.fileError(w, r, err)
		return
	}
	_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(bookUpload.time))
	w.Header().Set("Content-Type", bookUpload.contentType)
	w.Header().Set("Cache-Control", "private, no-store")
	http.ServeContent(w, r, "", time.Time{}, io.NewSectionReader(f, 0, f.Size))
}

func serveJPEG(w http.ResponseWriter, body []byte, cacheControl string) {
	w.Header().Set("Content-Type", "image/jpeg")
	w.Header().Set("Cache-Control", cacheControl)
	_, _ = w.Write(body)
}

func (s *server) fileError(w http.ResponseWriter, r *http.Request, err error) {
	if errors.Is(err, app.ErrFileNotFound) || errors.Is(err, app.ErrInvalidFileKey) {
		w.Header().Set("Cache-Control", "no-store")
		http.NotFound(w, r)
		return
	}
	s.serverError(w, r, err)
}

func (s *server) serverError(w http.ResponseWriter, r *http.Request, err error) {
	s.opts.Logger.ErrorContext(r.Context(), "internal error", "method", r.Method, "path", r.URL.Path, "err", err)
	p, _ := r.Context().Value(portfolioKey{}).(*domain.Portfolio)
	s.message(w, r, http.StatusInternalServerError, p, "Error", "Something went wrong. Try again in a moment.")
}

// pageData is the model shared by all pages; Body carries the view model of the page.
type pageData struct {
	// Title is the document title: “Page · Portfolio”, or the name alone on the home page.
	Title       string
	Description string
	Portfolio   *PortfolioView
	BodyClass   string
	Heading     string
	Message     string
	Body        any
	// OG and Canonical serve share previews and search engines (F-07).
	OG        *OpenGraph
	Canonical string
	// Nav is the active menu entry: series, books, explore, about or contact.
	Nav string
	// Fonts are the font files of the theme to load early.
	Fonts []string
	// Static is the path of the theme's static files (“/theme”), filled when rendering.
	Static string
	// NoStore forbids caching the page (page specific to a visitor).
	NoStore bool
	// DemoNotice shows the band of the demonstration site (F-91), filled when rendering.
	DemoNotice bool
}

func init() {
	// Types missing from Go's built-in table and from minimal images (distroless).
	_ = mime.AddExtensionType(".woff2", "font/woff2")
	_ = mime.AddExtensionType(".ico", "image/x-icon")
}

// samplePageBodies maps each page to the empty view model it receives (dry run).
func samplePageBodies() map[string]any {
	return map[string]any{
		"books": BooksView{Books: []PhotoCard{{}}}, "book": BookView{Pictures: []ImageView{{}}, Price: "x"},
		"home": HomeView{}, "series": SeriesView{}, "photo": PhotoView{},
		"browse": BrowseView{}, "text": TextPageView{}, "message": nil, "tracking": TrackingView{Steps: []TrackingStep{{}}, Items: []ThanksItem{{}}, Shipments: []ShipmentView{{}}},
		"thanks": ThanksView{Confirmed: true, Items: []ThanksItem{{}}}, "cart": CartView{Items: []CartItemView{{Image: &ImageView{}}}},
	}
}

// themeFile serves the static files of the theme: never a folder listing or a hidden file, and 404
// for any unreadable file (symbolic link out of the folder…).
func themeFile(w http.ResponseWriter, r *http.Request, static fs.FS, cacheControl string) {
	name := r.PathValue("name")
	hidden := slices.ContainsFunc(strings.Split(name, "/"), func(seg string) bool { return strings.HasPrefix(seg, ".") })
	if !fs.ValidPath(name) || hidden {
		http.NotFound(w, r)
		return
	}
	if info, err := fs.Stat(static, name); err != nil || info.IsDir() {
		http.NotFound(w, r)
		return
	}
	// Only here: a missing file must not be cached.
	w.Header().Set("Cache-Control", cacheControl)
	http.ServeFileFS(w, r, static, name)
}

func (s *server) portfolioView(p *domain.Portfolio) *PortfolioView {
	if p == nil {
		return nil
	}
	locale := p.Settings.Locale
	if locale == "" {
		locale = domain.DefaultLocale
	}
	owner, kind := domain.SplitName(p.Name)
	v := &PortfolioView{
		Locale: locale,
		Name:   p.Name, Owner: owner, Kind: kind, Tagline: p.Settings.Tagline, Intro: p.Settings.Intro, Year: time.Now().Year(),
		HasAbout:      strings.TrimSpace(p.Settings.AboutMD) != "",
		HasContact:    strings.TrimSpace(p.Settings.ContactMD) != "",
		GalleryLayout: string(p.Settings.GalleryLayout), PhotoLayout: string(p.Settings.PhotoLayout),
	}
	if l := p.Settings.Logo; p.Settings.Header == domain.HeaderLogo && l.ID != "" {
		v.Logo = &LogoView{URL: s.path(logoURL(l.ID)), Width: l.Width, Height: l.Height, Size: cmp.Or(string(p.Settings.LogoSize), "medium")}
	}
	if i := p.Settings.Icon; i.ID != "" {
		v.Icon = &LogoView{URL: s.path(logoURL(i.ID)), Width: i.Width, Height: i.Height}
	}
	return v
}

func (s *server) newPage(p domain.Portfolio, title, description string) pageData {
	full := p.Name
	if title != "" {
		full = title + " · " + p.Name
	}
	return pageData{Title: full, Description: s.summary(description), Portfolio: s.publicView(&p), BodyClass: "layout-" + string(p.Settings.GalleryLayout)}
}

// summary extracts a short description (160 characters) from Markdown text: the text is rendered to
// HTML then stripped of its tags, to keep “a > b” or “snake_case” intact.
func (s *server) summary(md string) string {
	text := md
	if s.opts.Markdown != nil && strings.TrimSpace(md) != "" {
		if h, err := s.opts.Markdown.ToHTML(md); err == nil {
			text = html.UnescapeString(tagPattern.ReplaceAllString(h, " "))
		}
	}
	text = strings.Join(strings.Fields(text), " ")
	if r := []rune(text); len(r) > 160 {
		text = strings.TrimSpace(string(r[:157])) + "…"
	}
	return text
}

// tagPattern finds the tags of the HTML produced by the Markdown adapter (raw HTML already
// escaped).
var tagPattern = regexp.MustCompile(`<[^>]*>`)

// message shows a page with a heading and one sentence, both message keys (F-55).
func (s *server) message(w http.ResponseWriter, r *http.Request, status int, p *domain.Portfolio, heading, msg string) {
	tr := s.visitorTr(r)
	if p != nil {
		tr = s.tr(*p)
	}
	title := tr.T(heading)
	if p != nil {
		title += " · " + p.Name
	}
	s.render(w, r, status, "message", pageData{Title: title, Portfolio: s.publicView(p), Heading: tr.T(heading), Message: tr.T(msg)})
}

// publicView adds the theme and stylesheet of the portfolio to its model (F-62).
func (s *server) publicView(p *domain.Portfolio) *PortfolioView {
	v := s.portfolioView(p)
	if v != nil {
		v.ThemeName = s.theme(p.Settings.Theme).name
		v.Fonts = s.theme(p.Settings.Theme).desc.preloads(p.Settings.Tokens)
		if style := s.styleURL(*p); style != "" {
			v.StyleURL = s.path(style)
		}
		v.HasCart = s.opts.Cart != nil && s.opts.Checkout != nil
	}
	return v
}

// hasSeries tells whether the portfolio of the request has a published series. A failure only hides
// a link of the menu: it never breaks the page.
func (s *server) hasSeries(ctx context.Context) bool {
	p, ok := ctx.Value(portfolioKey{}).(*domain.Portfolio)
	if !ok {
		return false
	}
	_, err := app.FirstSeries{Gallery: s.opts.Gallery}.Execute(ctx, p.ID)
	if err != nil && !errors.Is(err, app.ErrSeriesNotFound) {
		s.opts.Logger.ErrorContext(ctx, "series of the menu", "err", err)
	}
	return err == nil
}

// hasBooks tells whether the portfolio of the request shows a book, for the menu.
func (s *server) hasBooks(ctx context.Context) bool {
	p, ok := ctx.Value(portfolioKey{}).(*domain.Portfolio)
	if !ok {
		return false
	}
	books, err := s.opts.Gallery.PublishedBooks(ctx, p.ID)
	if err != nil {
		s.opts.Logger.ErrorContext(ctx, "books of the menu", "err", err)
	}
	return len(books) > 0
}

// portfolioSells is canSell for the portfolio of the request, for the “Cart” link of the menu.
func (s *server) portfolioSells(ctx context.Context) bool {
	p, ok := ctx.Value(portfolioKey{}).(*domain.Portfolio)
	return ok && s.canSell(ctx, p.ID)
}

func (s *server) render(w http.ResponseWriter, r *http.Request, status int, page string, data pageData) {
	t, locale := s.themes[defaultTheme], s.visitorTr(r).locale
	if data.Portfolio != nil {
		t, locale = s.theme(data.Portfolio.ThemeName), data.Portfolio.Locale
	}
	data.Static = s.opts.BasePath + t.staticPath()
	data.Fonts = t.desc.preloads(nil)
	data.DemoNotice = s.opts.DemoNotice
	if data.Portfolio != nil {
		data.Fonts = data.Portfolio.Fonts
		data.Portfolio.HasSeries = status < 500 && s.hasSeries(r.Context())
		data.Portfolio.HasBooks = status < 500 && s.hasBooks(r.Context())
		data.Portfolio.HasCart = status < 500 && data.Portfolio.HasCart && s.portfolioSells(r.Context())
	}
	s.asPreview(w, r, &data)
	var buf bytes.Buffer
	if err := t.pages[locale][page].ExecuteTemplate(&buf, "layout", data); err != nil {
		s.opts.Logger.ErrorContext(r.Context(), "template rendering", "page", page, "err", err)
		http.Error(w, s.trLocale(locale).T("Internal error."), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if status >= 400 || data.NoStore {
		w.Header().Set("Cache-Control", "no-store")
	} else {
		// Public pages: short lifetime, a publication shows in less than a minute (P-02).
		w.Header().Set("Cache-Control", "public, max-age=60")
	}
	w.WriteHeader(status)
	_, _ = buf.WriteTo(w)
}
