package web

import (
	"encoding/xml"
	"html/template"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/almageste/graphorama/internal/app"
	"github.com/almageste/graphorama/internal/domain"
)

// ---- “About” and “Contact” pages (F-08) ----------------------------------------------------

type TextPageView struct {
	// Eyebrow is the name of the page (“About”); Title, the title shown: the first line of the text
	// if it starts with “# ”, otherwise the name of the page.
	Eyebrow string
	Title   string
	Body    template.HTML
}

// splitHeading separates a first-level heading placed at the top of the Markdown.
func splitHeading(md string) (heading, rest string) {
	trimmed := strings.TrimLeft(md, " \t\r\n")
	if !strings.HasPrefix(trimmed, "# ") {
		return "", md
	}
	line, rest, _ := strings.Cut(trimmed, "\n")
	return strings.TrimSpace(strings.TrimPrefix(line, "# ")), rest
}

func (s *server) textPage(nav, title string, source func(domain.PortfolioSettings) string) func(http.ResponseWriter, *http.Request, domain.Portfolio) {
	return func(w http.ResponseWriter, r *http.Request, p domain.Portfolio) {
		md := source(p.Settings)
		if strings.TrimSpace(md) == "" {
			s.notFound(w, r, p)
			return
		}
		title := s.tr(p).T(title)
		heading, rest := splitHeading(md)
		view := TextPageView{Eyebrow: title, Title: heading}
		if heading == "" {
			view = TextPageView{Title: title}
		}
		var err error
		if view.Body, err = s.markdown(rest); err != nil {
			s.serverError(w, r, err)
			return
		}
		data := s.newPage(p, title, md)
		data.Nav = nav
		data.Body = view
		s.withOpenGraph(r, &data, p, nil)
		s.render(w, r, http.StatusOK, "text", data)
	}
}

// ---- Open Graph (F-07) ------------------------------------------------------------------

// OpenGraph describes the preview of a page shared on a social network or messaging app.
type OpenGraph struct {
	Type        string
	Title       string
	Description string
	URL         string
	SiteName    string
	Image       *ImageView
}

// baseURL returns the public origin of the portfolio: its first host name, otherwise
// PUBLIC_BASE_URL. Never the Host header of the request, which the visitor chooses: absolute URLs
// (canonical, Open Graph, Atom identifiers, sitemap) stay stable and cannot poison a cache.
//
// It carries the subfolder of the gallery (F-54): baseURL(p) + an application path gives the public
// URL of the page.
func (s *server) baseURL(p domain.Portfolio) string {
	return s.origin(p) + s.opts.BasePath
}

func (s *server) origin(p domain.Portfolio) string {
	if len(p.Hostnames) > 0 {
		scheme := "http"
		if s.opts.HTTPS {
			scheme = "https"
		}
		host := p.Hostnames[0]
		// A port in PUBLIC_BASE_URL is that of every portfolio: they share the same server.
		if u, err := url.Parse(s.opts.PublicBaseURL); err == nil && u.Port() != "" {
			host += ":" + u.Port()
		}
		return scheme + "://" + host
	}
	if s.opts.PublicBaseURL != "" {
		return strings.TrimSuffix(s.opts.PublicBaseURL, "/")
	}
	return "http://localhost"
}

// withOpenGraph fills the preview and the canonical URL. The thumbnail is the 1200 px web file,
// watermarked and without metadata (F-07, S-02).
func (s *server) withOpenGraph(r *http.Request, data *pageData, p domain.Portfolio, photo *domain.Photo) {
	og := &OpenGraph{Type: "website", Title: data.Title, Description: data.Description, URL: s.baseURL(p) + r.URL.Path, SiteName: p.Name}
	if photo != nil {
		if img, err := s.image(*photo, "", domain.OpenGraphWidth, false); err == nil {
			img.Src = app.AbsoluteURL(s.baseURL(p), img.Src)
			og.Image = &img
		}
		og.Type = "article"
	}
	data.OG = og
	data.Canonical = og.URL
}

// ---- Atom feed (F-09) ----

type atomFeed struct {
	XMLName xml.Name    `xml:"http://www.w3.org/2005/Atom feed"`
	ID      string      `xml:"id"`
	Title   string      `xml:"title"`
	Updated string      `xml:"updated"`
	Links   []atomLink  `xml:"link"`
	Author  atomPerson  `xml:"author"`
	Entries []atomEntry `xml:"entry"`
}

type atomLink struct {
	Rel  string `xml:"rel,attr,omitempty"`
	Type string `xml:"type,attr,omitempty"`
	Href string `xml:"href,attr"`
}

type atomPerson struct {
	Name string `xml:"name"`
}

type atomText struct {
	Type string `xml:"type,attr"`
	Body string `xml:",chardata"`
}

type atomEntry struct {
	ID        string     `xml:"id"`
	Title     string     `xml:"title"`
	Updated   string     `xml:"updated"`
	Published string     `xml:"published"`
	Links     []atomLink `xml:"link"`
	Content   atomText   `xml:"content"`
}

func (s *server) feed(w http.ResponseWriter, r *http.Request, p domain.Portfolio) {
	photos, err := app.ListRecentPhotos{Gallery: s.opts.Gallery}.Execute(r.Context(), p.ID)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	base := s.baseURL(p)
	f := atomFeed{
		ID: base + "/", Title: p.Name, Author: atomPerson{Name: p.Name},
		Links: []atomLink{{Rel: "self", Type: "application/atom+xml", Href: base + "/feed.xml"}, {Rel: "alternate", Type: "text/html", Href: base + "/"}},
	}
	// <updated> of the feed: the latest change among the entries (RFC 4287 §4.2.15).
	updated := p.CreatedAt
	for _, ph := range photos {
		if ph.UpdatedAt.After(updated) {
			updated = ph.UpdatedAt
		}
	}
	f.Updated = updated.UTC().Format(time.RFC3339)
	for _, ph := range photos {
		img, err := s.image(ph, "", domain.OpenGraphWidth, false)
		if err != nil {
			s.serverError(w, r, err)
			return
		}
		img.Src = app.AbsoluteURL(base, img.Src)
		caption, err := s.markdown(ph.CaptionMD)
		if err != nil {
			s.serverError(w, r, err)
			return
		}
		var content strings.Builder
		if err := atomContent.Execute(&content, struct {
			Image   ImageView
			Caption template.HTML
		}{img, caption}); err != nil {
			s.serverError(w, r, err)
			return
		}
		url := base + photoURL(ph.Slug)
		f.Entries = append(f.Entries, atomEntry{
			ID: url, Title: ph.Title, Links: []atomLink{{Rel: "alternate", Type: "text/html", Href: url}},
			Updated: ph.UpdatedAt.UTC().Format(time.RFC3339), Published: ph.CreatedAt.UTC().Format(time.RFC3339),
			Content: atomText{Type: "html", Body: content.String()},
		})
	}
	writeXML(w, r, s, "application/atom+xml; charset=utf-8", f)
}

var atomContent = template.Must(template.New("atom").Parse(
	`<p><img src="{{.Image.Src}}" width="{{.Image.Width}}" height="{{.Image.Height}}" alt="{{.Image.Alt}}"></p>{{.Caption}}`))

// ---- Sitemap and robots.txt (F-09) -------------------------------------------------------

type sitemapURLSet struct {
	XMLName xml.Name     `xml:"http://www.sitemaps.org/schemas/sitemap/0.9 urlset"`
	URLs    []sitemapURL `xml:"url"`
}

type sitemapURL struct {
	Loc     string `xml:"loc"`
	LastMod string `xml:"lastmod,omitempty"`
}

func (s *server) sitemap(w http.ResponseWriter, r *http.Request, p domain.Portfolio) {
	sm, err := app.BuildSitemap{Gallery: s.opts.Gallery}.Execute(r.Context(), p.ID)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	base := s.baseURL(p)
	set := sitemapURLSet{URLs: []sitemapURL{{Loc: base + "/"}, {Loc: base + "/photos"}}}
	if strings.TrimSpace(p.Settings.AboutMD) != "" {
		set.URLs = append(set.URLs, sitemapURL{Loc: base + "/about"})
	}
	if strings.TrimSpace(p.Settings.ContactMD) != "" {
		set.URLs = append(set.URLs, sitemapURL{Loc: base + "/contact"})
	}
	if len(p.Settings.Friends) > 0 {
		set.URLs = append(set.URLs, sitemapURL{Loc: base + "/friends"})
	}
	for _, ss := range sm.Series {
		set.URLs = append(set.URLs, sitemapURL{Loc: base + seriesURL(ss.Series.Slug)})
	}
	if len(sm.Books) > 0 {
		set.URLs = append(set.URLs, sitemapURL{Loc: base + "/books"})
	}
	for _, b := range sm.Books {
		set.URLs = append(set.URLs, sitemapURL{Loc: base + bookURL(b.Slug), LastMod: b.UpdatedAt.UTC().Format("2006-01-02")})
	}
	for _, u := range sm.Tags {
		set.URLs = append(set.URLs, sitemapURL{Loc: base + tagURL(u.Tag.Slug)})
	}
	for _, ph := range sm.Photos {
		set.URLs = append(set.URLs, sitemapURL{Loc: base + photoURL(ph.Slug), LastMod: ph.UpdatedAt.UTC().Format("2006-01-02")})
	}
	writeXML(w, r, s, "application/xml; charset=utf-8", set)
}

func (s *server) robots(w http.ResponseWriter, r *http.Request, p domain.Portfolio) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Cache-Control", "public, max-age=3600")
	_, _ = w.Write([]byte("User-agent: *\nAllow: " + s.path("/") + "\nDisallow: " + s.path("/files/") + "\n\nSitemap: " + s.baseURL(p) + "/sitemap.xml\n"))
}

func writeXML(w http.ResponseWriter, r *http.Request, s *server, contentType string, v any) {
	out, err := xml.MarshalIndent(v, "", "  ")
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Cache-Control", "public, max-age=300")
	_, _ = w.Write([]byte(xml.Header))
	_, _ = w.Write(out)
}
