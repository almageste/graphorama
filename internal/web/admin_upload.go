package web

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"

	"github.com/almageste/graphorama/internal/app"
	"github.com/almageste/graphorama/internal/domain"
)

// Upload of photos from the admin (F-39). The browser prepares the files (sizes, watermark, removal
// of metadata) and sends them straight to the storage; the server only signs the upload URLs and
// checks the result, exactly as for the command line: the same use cases, the same checks (S-01,
// S-02). Its two routes answer in JSON; they are protected like any form of the admin.

// AdminUploadView is the model of the upload page.
type AdminUploadView struct {
	// Config is the JSON read by the script: sizes to produce and watermark to apply.
	Config   string
	Series   []string
	Products []ProductChoice
	// SuggestTags: an AI is configured on this server; the page offers its suggestions.
	SuggestTags bool
}

func (s *server) canUpload() bool {
	return s.opts.API != nil && s.opts.API.Presign.Web != nil && s.opts.API.Presign.Print != nil && s.opts.Admin.Photos != nil
}

func (s *server) registerAdminUpload(admin *http.ServeMux) {
	if !s.canUpload() {
		return
	}
	admin.HandleFunc("GET /admin/upload", s.withAdmin(s.adminUpload))
	admin.HandleFunc("POST /admin/upload/presign", s.withAdmin(s.withPayload(s.adminUploadPresign)))
	admin.HandleFunc("POST /admin/upload/publish", s.withAdmin(s.withPayload(s.apiPublishPhoto)))
	if s.opts.API.SuggestTags != nil {
		admin.HandleFunc("POST /admin/upload/suggest", s.withAdmin(s.withPayload(s.adminUploadSuggest)))
	}
}

// imageConfig tells the scripts how to prepare an image: sizes to produce and watermark to apply.
func imageConfig(p domain.Portfolio) string {
	wm, err := p.Settings.Watermark.Resolve(p.Name)
	if err != nil {
		wm, _ = domain.Watermark{}.Resolve(p.Name)
	}
	config, _ := json.Marshal(map[string]any{"widths": domain.WebWidths,
		"watermark": map[string]any{"text": wm.Text, "position": wm.Position, "opacity": wm.Opacity, "size": wm.Size}})
	return string(config)
}

func (s *server) adminUpload(w http.ResponseWriter, r *http.Request, a adminRequest) {
	v := AdminUploadView{Config: imageConfig(a.Portfolio), SuggestTags: s.opts.API.SuggestTags != nil}
	all, err := s.opts.Admin.Photos.Series.Execute(r.Context(), a.Portfolio.ID)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	for _, se := range all {
		v.Series = append(v.Series, se.Title)
	}
	if c := s.opts.Admin.Catalog; c != nil {
		list, err := c.List(r.Context(), a.Portfolio.ID)
		if err != nil {
			s.serverError(w, r, err)
			return
		}
		for _, u := range list {
			if u.Product.Active {
				v.Products = append(v.Products, ProductChoice{ID: string(u.Product.ID), Label: u.Product.Label,
					Price: a.Price(u.Product.PriceCents, u.Product.Currency), Active: true,
					Numbered: u.Product.Kind == domain.ProductNumbered})
			}
		}
	}
	policy, err := s.uploadPolicy(r, a.Portfolio.ID)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	w.Header().Set("Content-Security-Policy", policy)
	s.renderAdmin(w, r, http.StatusOK, "upload", s.adminPage(a, a.T("Upload photos"), "upload", v))
}

// uploadPolicy is the content security policy of the site, plus the right for the scripts of this
// page to send files to the storage. Its addresses are those of a real signed upload, never used.
func (s *server) uploadPolicy(r *http.Request, pid domain.PortfolioID) (string, error) {
	plan, err := s.opts.API.Presign.Execute(r.Context(), pid, app.UploadRequest{Widths: domain.WebWidths[:1], Print: true})
	if err != nil {
		return "", err
	}
	origins := []string{"'self'"}
	for _, target := range []string{plan.Web[domain.WebWidths[0]].URL, plan.Print.URL} {
		u, err := url.Parse(target)
		if err != nil || u.Host == "" || (u.Scheme != "https" && u.Scheme != "http") {
			continue
		}
		if origin := u.Scheme + "://" + u.Host; !slices.Contains(origins, origin) {
			origins = append(origins, origin)
		}
	}
	return s.csp + "; connect-src " + strings.Join(origins, " "), nil
}

// withPayload gives the JSON of the “payload” field to a handler of the API. The request itself is
// a form, so that it goes through the same CSRF check as the rest of the admin.
func (s *server) withPayload(next func(http.ResponseWriter, *http.Request, domain.Portfolio)) func(http.ResponseWriter, *http.Request, adminRequest) {
	return func(w http.ResponseWriter, r *http.Request, a adminRequest) {
		r.Body = io.NopCloser(strings.NewReader(r.PostFormValue("payload")))
		next(w, r, a.Portfolio)
	}
}

// adminUploadPresign signs the uploads of a new photo. A photo already on the site is left alone:
// its title, tags and series were perhaps changed since, and sending the same file again must not
// undo them.
func (s *server) adminUploadPresign(w http.ResponseWriter, r *http.Request, p domain.Portfolio) {
	body := r.PostFormValue("payload")
	var in struct {
		Image struct {
			SourceHash string `json:"source_hash"`
		} `json:"image"`
	}
	if err := json.Unmarshal([]byte(body), &in); err != nil || in.Image.SourceHash == "" {
		writeAPIError(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	old, err := s.opts.API.Publish.Photos.FindBySourceHash(r.Context(), p.ID, in.Image.SourceHash)
	switch {
	case err == nil:
		writeJSON(w, http.StatusConflict, map[string]string{"error": "photo already on the site", "existing": string(old.ID)})
	case errors.Is(err, app.ErrPhotoNotFound):
		s.apiPresign(w, r, p)
	default:
		s.apiError(w, r, err)
	}
}

// adminUploadSuggest asks the AI for the tags of a photo that has just been published. The browser
// sends the reduced copy, without metadata or watermark (S-09); the reply only gives the number of
// tags to review.
func (s *server) adminUploadSuggest(w http.ResponseWriter, r *http.Request, p domain.Portfolio) {
	var in struct {
		Photo string `json:"photo"`
	}
	if err := json.Unmarshal([]byte(r.PostFormValue("payload")), &in); err != nil || in.Photo == "" {
		writeAPIError(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	image, err := formFile(r, "file")
	if err != nil {
		s.apiError(w, r, err)
		return
	}
	n, err := s.opts.API.SuggestTags.Execute(r.Context(), p, domain.PhotoID(in.Photo), image)
	switch {
	case errors.Is(err, app.ErrSuggesterUnavailable), errors.Is(err, app.ErrInvalidSuggestions):
		s.opts.Logger.Warn("no tag suggested", "photo", in.Photo, "error", err)
		writeAPIError(w, http.StatusBadGateway, "no suggestion from the AI provider")
	case err != nil:
		s.apiError(w, r, err)
	default:
		writeJSON(w, http.StatusOK, map[string]int{"suggested": n})
	}
}
