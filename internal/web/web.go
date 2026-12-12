// Package web is the inbound HTTP adapter: routes, security headers, template rendering. It only
// depends on the use cases (app) and the domain; outbound adapters are given to it by the
// composition root (cmd/server) through small interfaces.
package web

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"io/fs"
	"log/slog"
	"net/http"
	"strings"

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
	Verify(key, expires, signature string) bool
}

// Options groups the dependencies of the HTTP server.
type Options struct {
	Logger     *slog.Logger
	Theme      fs.FS // templates/ and static/ folders
	Health     app.CheckHealth
	Portfolios app.ResolvePortfolio
	// PublicFiles serves /media/ (web files) when storage is local; nil with S3.
	PublicFiles FileReader
	// PrivateFiles serves /files/ (print files, signed URLs) when storage is local; nil with S3.
	PrivateFiles SignedFileReader
	// HTTPS enables the HSTS header (public site served over https).
	HTTPS bool
	// BasePath (BASE_PATH, F-54) is the subfolder of the gallery (“/gallery”), without a trailing
	// “/”; empty: at the root. The server only answers under this path, and all links, redirects
	// and cookies carry it.
	BasePath string
}

type server struct {
	opts Options
	// translators holds the interface languages, from the theme (F-55).
	translators map[domain.Locale]*translator
	pages       map[domain.Locale]map[string]*template.Template
}

// NewHandler builds the HTTP router.
func NewHandler(opts Options) (http.Handler, error) {
	if opts.Logger == nil {
		opts.Logger = slog.New(slog.DiscardHandler)
	}
	translators, err := loadTranslators(opts.Theme, nil)
	if err != nil {
		return nil, fmt.Errorf("theme: %w", err)
	}
	s := &server{opts: opts, translators: translators, pages: map[domain.Locale]map[string]*template.Template{}}
	for locale, tr := range translators {
		pages := map[string]*template.Template{}
		s.pages[locale] = pages
		for _, page := range []string{"home", "message"} {
			t, err := template.New("").Funcs(templateFuncs(opts.BasePath, tr)).ParseFS(opts.Theme, "templates/layout.html", "templates/"+page+".html")
			if err != nil {
				return nil, fmt.Errorf("theme: template %s: %w", page, err)
			}
			pages[page] = t
		}
	}
	static, err := fs.Sub(opts.Theme, "static")
	if err != nil {
		return nil, fmt.Errorf("theme: static folder: %w", err)
	}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", s.healthz)
	mux.Handle("GET /theme/", cache("public, max-age=3600", http.StripPrefix("/theme/", http.FileServerFS(static))))
	if opts.PublicFiles != nil {
		mux.HandleFunc("GET /media/{key...}", s.media)
	}
	if opts.PrivateFiles != nil {
		mux.HandleFunc("GET /files/{key...}", s.files)
	}
	mux.HandleFunc("GET /{$}", s.withPortfolio(s.home))
	mux.HandleFunc("/", s.withPortfolio(func(w http.ResponseWriter, r *http.Request, p domain.Portfolio) {
		s.message(w, r, http.StatusNotFound, &p, "Page not found", "This page does not exist.")
	}))
	return s.securityHeaders(withBasePath(opts.BasePath, mux)), nil
}

func (s *server) securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Content-Security-Policy", "default-src 'self'; img-src 'self' https: data:; style-src 'self'; script-src 'self'; object-src 'none'; base-uri 'self'; form-action 'self'; frame-ancestors 'none'")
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

func cache(value string, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", value)
		next.ServeHTTP(w, r)
	})
}

func (s *server) healthz(w http.ResponseWriter, r *http.Request) {
	report := s.opts.Health.Execute(r.Context())
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	if !report.OK {
		w.WriteHeader(http.StatusServiceUnavailable)
	}
	_ = json.NewEncoder(w).Encode(report)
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

// Local storage only contains JPEGs (web sizes, print files). Serving only those, always as
// image/jpeg, guarantees that no file dropped in these folders is interpreted as a page or script
// of the gallery's origin (S-05).
const servedFileExt = ".jpg"

func (s *server) home(w http.ResponseWriter, r *http.Request, p domain.Portfolio) {
	s.render(w, r, http.StatusOK, "home", pageData{Title: p.Name, Portfolio: &p})
}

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
	if !strings.HasSuffix(key, servedFileExt) {
		s.fileError(w, r, app.ErrFileNotFound)
		return
	}
	q := r.URL.Query()
	if !s.opts.PrivateFiles.Verify(key, q.Get("expires"), q.Get("signature")) {
		w.Header().Set("Cache-Control", "no-store")
		http.Error(w, s.visitorTr(r).T("Invalid or expired link."), http.StatusForbidden)
		return
	}
	body, err := s.opts.PrivateFiles.Get(r.Context(), key)
	if err != nil {
		s.fileError(w, r, err)
		return
	}
	serveJPEG(w, body, "private, no-store")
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

type pageData struct {
	Title     string
	Portfolio *domain.Portfolio
	Heading   string
	Message   string
	// Static is the path of the theme's static files (“/theme”), filled when rendering.
	Static string
}

// message shows a page with a heading and one sentence, both message keys (F-55).
func (s *server) message(w http.ResponseWriter, r *http.Request, status int, p *domain.Portfolio, heading, msg string) {
	tr := s.visitorTr(r)
	if p != nil {
		tr = s.tr(*p)
	}
	s.render(w, r, status, "message", pageData{Title: tr.T(heading), Portfolio: p, Heading: tr.T(heading), Message: tr.T(msg)})
}

func (s *server) render(w http.ResponseWriter, r *http.Request, status int, page string, data pageData) {
	locale := s.visitorTr(r).locale
	if data.Portfolio != nil {
		locale = s.tr(*data.Portfolio).locale
	}
	data.Static = s.opts.BasePath + "/theme"
	var buf bytes.Buffer
	if err := s.pages[locale][page].ExecuteTemplate(&buf, "layout", data); err != nil {
		s.opts.Logger.ErrorContext(r.Context(), "template rendering", "page", page, "err", err)
		http.Error(w, s.trLocale(locale).T("Internal error."), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if status >= 400 {
		w.Header().Set("Cache-Control", "no-store")
	}
	w.WriteHeader(status)
	_, _ = buf.WriteTo(w)
}
