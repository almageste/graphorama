package web

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/almageste/graphorama/internal/app"
	"github.com/almageste/graphorama/internal/domain"
)

// API groups the use cases of the JSON admin API, used by the CLI (SPEC §9, S-04).
type API struct {
	Authenticate app.AuthenticateAPIToken
	Presign      app.PresignUpload
	Publish      app.PublishPhoto
	List         app.ListPhotos
	Find         app.FindPhoto
	Update       app.UpdatePhoto
	Delete       app.DeletePhoto
	Vocabulary   app.ListVocabulary
	// Suggestions and ListSuggest: tag suggestions by AI (F-27). Optional.
	Suggestions app.RecordSuggestions
	ListSuggest app.ListSuggestions
	// SuggestTags asks an AI for the tags of a photo uploaded from the admin (F-39); nil: no AI
	// configured, nothing is offered.
	SuggestTags *app.SuggestForPhoto
	// Backups: copies of the server outside it (F-69); nil: none.
	Backups *app.Backups
	// Sources: master folders and where the photos come from (F-86, F-87); nil: not recorded.
	Sources *app.Sources
}

// UploadReceiver receives a file sent directly to the server (local storage only): the URL was
// signed by the localfs adapter.
type UploadReceiver interface {
	VerifyUpload(key, contentType, expires, signature string) bool
	// Receive writes the file as it arrives; an interrupted upload leaves nothing.
	Receive(ctx context.Context, key string, body io.Reader) error
}

const (
	maxAPIBody    = 1 << 20   // 1 MiB: description of a photo
	maxUploadBody = 200 << 20 // 200 MiB: full-resolution print file
)

// uploadLimits: what the local storage receives, and for how long. The PDF of a book (F-44) only
// goes to the private folder.
type uploadLimit struct {
	contentType, ext string
	bytes            int64
	time             time.Duration
}

var (
	jpegUpload = uploadLimit{contentType: "image/jpeg", ext: servedFileExt, bytes: maxUploadBody, time: 10 * time.Minute}
	bookUpload = uploadLimit{contentType: "application/pdf", ext: bookFileExt, bytes: domain.MaxBookFileBytes, time: time.Hour}
)

func (s *server) registerAPI(mux *http.ServeMux) {
	if s.opts.API != nil {
		mux.HandleFunc("GET /api/portfolio", s.withAPIToken(s.apiPortfolio))
		mux.HandleFunc("POST /api/uploads/presign", s.withAPIToken(s.apiPresign))
		mux.HandleFunc("GET /api/photos", s.withAPIToken(s.apiListPhotos))
		mux.HandleFunc("POST /api/photos", s.withAPIToken(s.apiPublishPhoto))
		mux.HandleFunc("POST /api/photos/conflicts", s.withAPIToken(s.apiPhotoConflicts))
		mux.HandleFunc("POST /api/photos/matches", s.withAPIToken(s.apiPhotoMatches))
		mux.HandleFunc("GET /api/photos/{ref}", s.withAPIToken(s.apiGetPhoto))
		mux.HandleFunc("PATCH /api/photos/{ref}", s.withAPIToken(s.apiUpdatePhoto))
		mux.HandleFunc("DELETE /api/photos/{ref}", s.withAPIToken(s.apiDeletePhoto))
		mux.HandleFunc("GET /api/tags", s.withAPIToken(s.apiTags))
		if s.opts.API.Suggestions.Suggestions != nil {
			mux.HandleFunc("POST /api/photos/{ref}/suggestions", s.withAPIToken(s.apiRecordSuggestions))
			mux.HandleFunc("GET /api/photos/{ref}/suggestions", s.withAPIToken(s.apiListSuggestions))
		}
		if s.opts.API.Sources != nil {
			mux.HandleFunc("GET /api/masters", s.withAPIToken(s.apiListMasters))
			mux.HandleFunc("PUT /api/masters/{id}", s.withAPIToken(s.apiSaveMaster))
			mux.HandleFunc("DELETE /api/masters/{id}", s.withAPIToken(s.apiDeleteMaster))
			mux.HandleFunc("GET /api/photos/{ref}/source", s.withAPIToken(s.apiGetSource))
			mux.HandleFunc("PUT /api/photos/{ref}/source", s.withAPIToken(s.apiRecordSource))
			mux.HandleFunc("PUT /api/sources/locations", s.withAPIToken(s.apiCorrectSources))
			mux.HandleFunc("GET /api/sources", s.withAPIToken(s.apiListSources))
		}
		if s.opts.API.Backups != nil {
			mux.HandleFunc("GET /api/backup", s.withAPIToken(s.apiBackupStatus))
			mux.HandleFunc("POST /api/backup", s.withAPIToken(s.apiBackupStart))
		}
		mux.HandleFunc("/api/", func(w http.ResponseWriter, r *http.Request) {
			writeAPIError(w, http.StatusNotFound, "unknown route")
		})
	}
	for area, recv := range s.opts.Uploads {
		mux.HandleFunc("PUT /uploads/"+area+"/{key...}", s.upload(area, recv))
	}
}

// withAPIToken authenticates the request with its token (Authorization: Bearer header). The token
// must belong to the portfolio served by this host name: a token is only valid for its portfolio.
func (s *server) withAPIToken(next func(http.ResponseWriter, *http.Request, domain.Portfolio)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		secret, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		if !ok {
			w.Header().Set("WWW-Authenticate", `Bearer realm="graphorama"`)
			writeAPIError(w, http.StatusUnauthorized, "missing API token (Authorization: Bearer … header)")
			return
		}
		pid, err := s.opts.API.Authenticate.Execute(r.Context(), strings.TrimSpace(secret))
		if err != nil && !errors.Is(err, domain.ErrInvalidToken) {
			s.apiError(w, r, err)
			return
		}
		p, perr := s.opts.Portfolios.Execute(r.Context(), r.Host)
		if errors.Is(err, domain.ErrInvalidToken) || perr != nil || p.ID != pid {
			w.Header().Set("WWW-Authenticate", `Bearer realm="graphorama", error="invalid_token"`)
			writeAPIError(w, http.StatusUnauthorized, domain.ErrInvalidToken.Error())
			return
		}
		next(w, r, p)
	}
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeAPIError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}

// apiError translates a business error into an HTTP status; the others are internal errors.
func (s *server) apiError(w http.ResponseWriter, r *http.Request, err error) {
	// F-31: the list of replaced fields comes with the refusal, so that the CLI shows it.
	if oe, ok := errors.AsType[*app.OverwriteError](err); ok {
		writeJSON(w, http.StatusConflict, map[string]any{"error": err.Error(), "photo": oe.Photo, "revision": oe.Revision, "changes": oe.Changes})
		return
	}
	var status int
	switch {
	case errors.Is(err, app.ErrPhotoNotFound), errors.Is(err, app.ErrNoBackup), errors.Is(err, app.ErrMasterNotFound), errors.Is(err, app.ErrNoSource), errors.Is(err, app.ErrTargetNotFound):
		status = http.StatusNotFound
	case errors.Is(err, app.ErrDuplicateSlug), errors.Is(err, app.ErrPhotoHasOrders), errors.Is(err, app.ErrCheckoutOpen), errors.Is(err, app.ErrImageChanged),
		errors.Is(err, app.ErrFileKeyInUse), errors.Is(err, app.ErrBackupRecent), errors.Is(err, app.ErrDuplicateMaster), errors.Is(err, app.ErrIdentityTaken), errors.Is(err, app.ErrSourceChanged):
		status = http.StatusConflict
	case errors.Is(err, app.ErrInvalidUpload), errors.Is(err, app.ErrMissingFile), errors.Is(err, app.ErrPrintFileRequired),
		errors.Is(err, app.ErrInvalidSourceHash), errors.Is(err, app.ErrInvalidPhotoStatus), errors.Is(err, app.ErrProductNotFound),
		errors.Is(err, app.ErrSeriesNotFound), errors.Is(err, app.ErrTagNotFound), errors.Is(err, domain.ErrInvalidSlug),
		errors.Is(err, domain.ErrEmptyTitle), errors.Is(err, domain.ErrInvalidSize), errors.Is(err, domain.ErrDuplicateSeries),
		errors.Is(err, app.ErrInvalidFileKey), errors.Is(err, domain.ErrInvalidSuggestion), errors.Is(err, domain.ErrInvalidWebFile),
		errors.Is(err, domain.ErrInvalidText), errors.Is(err, domain.ErrTextTooLong), errors.Is(err, domain.ErrInvalidMasterName), errors.Is(err, domain.ErrInvalidSource):
		status = http.StatusUnprocessableEntity
	default:
		s.opts.Logger.ErrorContext(r.Context(), "internal API error", "method", r.Method, "path", r.URL.Path, "err", err)
		writeAPIError(w, http.StatusInternalServerError, "internal error")
		return
	}
	writeAPIError(w, status, err.Error())
}

func decodeJSON(w http.ResponseWriter, r *http.Request, v any) bool {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxAPIBody))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		writeAPIError(w, http.StatusBadRequest, "invalid JSON: "+err.Error())
		return false
	}
	return true
}

// ---- JSON models ------------------------------------------------------------------------

type apiTechnical struct {
	Camera   string  `json:"camera,omitempty"`
	Lens     string  `json:"lens,omitempty"`
	FocalMM  float64 `json:"focal_mm,omitempty"`
	Aperture float64 `json:"aperture,omitempty"`
	Shutter  string  `json:"shutter,omitempty"`
	ISO      int     `json:"iso,omitempty"`
}

type apiPhoto struct {
	ID           string       `json:"id"`
	Slug         string       `json:"slug"`
	Title        string       `json:"title"`
	CaptionMD    string       `json:"caption_md,omitempty"`
	Status       string       `json:"status"`
	Featured     bool         `json:"featured"`
	SourceHash   string       `json:"source_hash"`
	SourceDigest string       `json:"source_digest,omitempty"`
	TakenAt      *time.Time   `json:"taken_at,omitempty"`
	Width        int          `json:"width"`
	Height       int          `json:"height"`
	Technical    apiTechnical `json:"technical"`
	WebKeyPrefix string       `json:"web_key_prefix"`
	ForSale      bool         `json:"for_sale"`
	Tags         []string     `json:"tags"`
	Series       []string     `json:"series"`
	URL          string       `json:"url"`
	ImageURL     string       `json:"image_url,omitempty"`
	CreatedAt    time.Time    `json:"created_at"`
	UpdatedAt    time.Time    `json:"updated_at"`
}

func (s *server) toAPIPhoto(p domain.Portfolio, ap app.AdminPhoto) apiPhoto {
	ph := ap.Photo
	out := apiPhoto{
		ID: string(ph.ID), Slug: ph.Slug, Title: ph.Title, CaptionMD: ph.CaptionMD, Status: string(ph.Status),
		Featured: ph.Featured, SourceHash: ph.SourceHash, SourceDigest: ph.SourceDigest, TakenAt: ph.TakenAt, Width: ph.Width, Height: ph.Height,
		Technical:    apiTechnical(ph.Technical),
		WebKeyPrefix: ph.WebKeyPrefix, ForSale: ph.PrintKey != "", Tags: []string{}, Series: []string{},
		URL: s.baseURL(p) + photoURL(ph.Slug), CreatedAt: ph.CreatedAt, UpdatedAt: ph.UpdatedAt,
	}
	if u, err := s.opts.Images.PublicURL(domain.WebKey(ph.WebKeyPrefix, 1200)); err == nil {
		out.ImageURL = app.AbsoluteURL(s.baseURL(p), u)
	}
	for _, t := range ap.Tags {
		out.Tags = append(out.Tags, t.Label)
	}
	for _, se := range ap.Series {
		out.Series = append(out.Series, se.Title)
	}
	return out
}

// ---- Routes -----------------------------------------------------------------------------

func (s *server) apiPortfolio(w http.ResponseWriter, r *http.Request, p domain.Portfolio) {
	wm, err := p.Settings.Watermark.Resolve(p.Name)
	if err != nil {
		wm, _ = domain.Watermark{}.Resolve(p.Name)
	}
	products, err := s.opts.API.Publish.Products.List(r.Context(), p.ID)
	if err != nil {
		s.apiError(w, r, err)
		return
	}
	labels := make([]string, 0, len(products))
	for _, pr := range products {
		labels = append(labels, pr.Label)
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"products": labels,
		"slug":     p.Slug, "name": p.Name, "url": s.baseURL(p), "web_widths": domain.WebWidths, "locale": p.Settings.Locale,
		"watermark": map[string]any{"text": wm.Text, "position": wm.Position, "opacity": wm.Opacity, "size": wm.Size}, "keeps_clean": true,
	})
}

func (s *server) apiPresign(w http.ResponseWriter, r *http.Request, p domain.Portfolio) {
	var in struct {
		Widths []int `json:"widths"`
		Print  bool  `json:"print"`
		Clean  bool  `json:"clean"`
		// Image (optional): checked before the upload against the photo with the same identity
		// (F-24).
		Image *struct {
			SourceHash   string     `json:"source_hash"`
			SourceDigest string     `json:"source_digest"`
			TakenAt      *time.Time `json:"taken_at"`
			Width        int        `json:"width"`
			Height       int        `json:"height"`
		} `json:"image"`
		Replace bool `json:"replace"`
	}
	if !decodeJSON(w, r, &in) {
		return
	}
	req := app.UploadRequest{Widths: in.Widths, Print: in.Print, Clean: in.Clean, Replace: in.Replace}
	if in.Image != nil {
		req.Image = &app.ImageIdentity{SourceHash: in.Image.SourceHash, Digest: in.Image.SourceDigest,
			TakenAt: in.Image.TakenAt, Width: in.Image.Width, Height: in.Image.Height}
	}
	plan, err := s.opts.API.Presign.Execute(r.Context(), p.ID, req)
	if err != nil {
		s.apiError(w, r, err)
		return
	}
	web := map[string]app.SignedUpload{}
	for width, u := range plan.Web {
		web[strconv.Itoa(width)] = u
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"web_key_prefix": plan.WebKeyPrefix, "web": web, "print_key": plan.PrintKey, "print": plan.Print,
		"clean_key": plan.CleanKey, "clean": plan.Clean,
		"expires_in": int(app.UploadTTL.Seconds()),
	})
}

type apiPhotoInput struct {
	SourceHash   string       `json:"source_hash"`
	Slug         string       `json:"slug"`
	Title        string       `json:"title"`
	CaptionMD    string       `json:"caption_md"`
	TakenAt      *time.Time   `json:"taken_at"`
	Technical    apiTechnical `json:"technical"`
	Width        int          `json:"width"`
	Height       int          `json:"height"`
	WebKeyPrefix string       `json:"web_key_prefix"`
	PrintKey     string       `json:"print_key"`
	CleanKey     string       `json:"clean_key"`
	Tags         []string     `json:"tags"`
	Series       []string     `json:"series"`
	Products     []string     `json:"products"`
	Featured     *bool        `json:"featured"`
	Status       string       `json:"status"`
	SourceDigest string       `json:"source_digest"`
	Replace      bool         `json:"replace"`
	Overwrite    bool         `json:"overwrite"`
	PhotoID      string       `json:"photo_id"`
	KeepTexts    bool         `json:"keep_texts"`
}

func (in apiPhotoInput) app() app.PhotoInput {
	return app.PhotoInput{
		SourceHash: in.SourceHash, Slug: in.Slug, Title: in.Title, CaptionMD: in.CaptionMD, TakenAt: in.TakenAt,
		Technical: domain.TechnicalData(in.Technical), Width: in.Width, Height: in.Height,
		WebKeyPrefix: in.WebKeyPrefix, PrintKey: in.PrintKey, CleanKey: in.CleanKey, Tags: in.Tags, Series: in.Series, Products: in.Products,
		Featured: in.Featured, Status: domain.PhotoStatus(in.Status), SourceDigest: in.SourceDigest, Replace: in.Replace,
		Overwrite: in.Overwrite, PhotoID: domain.PhotoID(in.PhotoID), KeepTexts: in.KeepTexts,
	}
}

// apiPhotoConflicts says, before the files are sent, whether publishing this description would
// replace values changed in the admin since the last push (F-31).
func (s *server) apiPhotoConflicts(w http.ResponseWriter, r *http.Request, p domain.Portfolio) {
	var in apiPhotoInput
	if !decodeJSON(w, r, &in) {
		return
	}
	changes, err := s.opts.API.Publish.Conflicts(r.Context(), p.ID, in.app())
	if err != nil {
		s.apiError(w, r, err)
		return
	}
	if changes == nil {
		changes = []app.FieldChange{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"changes": changes})
}

// apiPhotoMatches finds the photos online that a file is, or could be, before it is sent (F-88).
func (s *server) apiPhotoMatches(w http.ResponseWriter, r *http.Request, p domain.Portfolio) {
	var in struct {
		apiPhotoInput
		OriginalDigest string   `json:"original_digest"`
		Names          []string `json:"names"`
		Master         string   `json:"master"`
		Path           string   `json:"path"`
	}
	if !decodeJSON(w, r, &in) {
		return
	}
	list, err := s.opts.API.Publish.Recognize(r.Context(), p.ID, app.RecognizeRequest{Photo: in.app(), OriginalDigest: in.OriginalDigest,
		Names: in.Names, Place: domain.SourceLocation{Kind: domain.SourceExport, Master: domain.MasterFolderID(in.Master), Path: in.Path}})
	if err != nil {
		s.apiError(w, r, err)
		return
	}
	type match struct {
		Reason    string   `json:"reason"`
		Certain   bool     `json:"certain"`
		Unchanged bool     `json:"unchanged"`
		Photo     apiPhoto `json:"photo"`
	}
	out := make([]match, 0, len(list))
	for _, m := range list {
		out = append(out, match{string(m.Reason), m.Certain, m.Unchanged, s.toAPIPhoto(p, m.Photo)})
	}
	writeJSON(w, http.StatusOK, map[string]any{"matches": out})
}

func (s *server) apiPublishPhoto(w http.ResponseWriter, r *http.Request, p domain.Portfolio) {
	var in apiPhotoInput
	if !decodeJSON(w, r, &in) {
		return
	}
	res, err := s.opts.API.Publish.Execute(r.Context(), p.ID, in.app())
	if err != nil {
		s.apiError(w, r, err)
		return
	}
	ap, err := s.opts.API.Find.Execute(r.Context(), p.ID, string(res.Photo.ID))
	if err != nil {
		s.apiError(w, r, err)
		return
	}
	status := http.StatusOK
	if res.Created {
		status = http.StatusCreated
	}
	writeJSON(w, status, map[string]any{"created": res.Created, "replaced": res.Replaced, "photo": s.toAPIPhoto(p, ap)})
}

func (s *server) apiListPhotos(w http.ResponseWriter, r *http.Request, p domain.Portfolio) {
	list, err := s.opts.API.List.Execute(r.Context(), p.ID)
	if err != nil {
		s.apiError(w, r, err)
		return
	}
	out := make([]apiPhoto, 0, len(list))
	for _, ap := range list {
		out = append(out, s.toAPIPhoto(p, ap))
	}
	writeJSON(w, http.StatusOK, map[string]any{"photos": out})
}

func (s *server) apiGetPhoto(w http.ResponseWriter, r *http.Request, p domain.Portfolio) {
	ap, err := s.opts.API.Find.Execute(r.Context(), p.ID, r.PathValue("ref"))
	if err != nil {
		s.apiError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, s.toAPIPhoto(p, ap))
}

func (s *server) apiUpdatePhoto(w http.ResponseWriter, r *http.Request, p domain.Portfolio) {
	var in struct {
		Title     *string   `json:"title"`
		CaptionMD *string   `json:"caption_md"`
		Status    *string   `json:"status"`
		Featured  *bool     `json:"featured"`
		Tags      *[]string `json:"tags"`
		Series    *[]string `json:"series"`
	}
	if !decodeJSON(w, r, &in) {
		return
	}
	found, err := s.opts.API.Find.Execute(r.Context(), p.ID, r.PathValue("ref"))
	if err != nil {
		s.apiError(w, r, err)
		return
	}
	patch := app.PhotoPatch{Title: in.Title, CaptionMD: in.CaptionMD, Featured: in.Featured, Tags: in.Tags, Series: in.Series}
	if in.Status != nil {
		st := domain.PhotoStatus(*in.Status)
		patch.Status = &st
	}
	ap, err := s.opts.API.Update.Execute(r.Context(), p.ID, found.Photo.ID, patch)
	if err != nil {
		s.apiError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, s.toAPIPhoto(p, ap))
}

func (s *server) apiDeletePhoto(w http.ResponseWriter, r *http.Request, p domain.Portfolio) {
	found, err := s.opts.API.Find.Execute(r.Context(), p.ID, r.PathValue("ref"))
	if err == nil {
		err = s.opts.API.Delete.Execute(r.Context(), p.ID, found.Photo.ID)
	}
	if err != nil {
		s.apiError(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusNoContent)
}

func (s *server) apiTags(w http.ResponseWriter, r *http.Request, p domain.Portfolio) {
	tags, err := s.opts.API.Vocabulary.Execute(r.Context(), p.ID)
	if err != nil {
		s.apiError(w, r, err)
		return
	}
	out := make([]map[string]string, 0, len(tags))
	for _, t := range tags {
		out = append(out, map[string]string{"slug": t.Slug, "label": t.Label})
	}
	writeJSON(w, http.StatusOK, map[string]any{"tags": out})
}

// upload receives a file sent through a signed URL to the local storage (equivalent of the S3
// presigned PUT). The signature covers the location, the key, the type and the expiry.
func (s *server) upload(area string, recv UploadReceiver) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		key, q := r.PathValue("key"), r.URL.Query()
		contentType := r.Header.Get("Content-Type")
		if !recv.VerifyUpload(key, contentType, q.Get("expires"), q.Get("signature")) {
			http.Error(w, "Invalid or expired upload link.", http.StatusForbidden)
			return
		}
		// The server signs nothing else: any other upload reveals a compromised secret (S-05).
		limit := jpegUpload
		if area == "print" && contentType == bookUpload.contentType {
			limit = bookUpload
		}
		if contentType != limit.contentType || !strings.HasSuffix(key, limit.ext) {
			http.Error(w, "This type of file is not accepted.", http.StatusUnsupportedMediaType)
			return
		}
		// A large file takes a long time to send: both deadlines are extended, or the reply is lost.
		rc := http.NewResponseController(w)
		_ = rc.SetReadDeadline(time.Now().Add(limit.time))
		_ = rc.SetWriteDeadline(time.Now().Add(limit.time + time.Minute))
		body := &receivedBody{Reader: http.MaxBytesReader(w, r.Body, limit.bytes)}
		if err := recv.Receive(r.Context(), key, body); err != nil {
			if body.err != nil {
				http.Error(w, fmt.Sprintf("Upload interrupted or too large (maximum %d MiB).", limit.bytes>>20), http.StatusRequestEntityTooLarge)
				return
			}
			s.opts.Logger.ErrorContext(r.Context(), "local upload", "key", key, "err", err)
			http.Error(w, "Internal error.", http.StatusInternalServerError)
			return
		}
		w.WriteHeader(http.StatusOK)
	}
}

// receivedBody remembers that the client, not the disk, interrupted an upload.
type receivedBody struct {
	io.Reader
	err error
}

func (b *receivedBody) Read(p []byte) (int, error) {
	n, err := b.Reader.Read(p)
	if err != nil && err != io.EOF {
		b.err = err
	}
	return n, err
}

// ---- Tag suggestions (F-27, F-28) ----

type apiSuggestion struct {
	ID         string     `json:"id"`
	Label      string     `json:"label"`
	Existing   bool       `json:"existing"`
	Confidence float64    `json:"confidence"`
	Provider   string     `json:"provider"`
	Model      string     `json:"model"`
	Status     string     `json:"status"`
	CreatedAt  time.Time  `json:"created_at"`
	DecidedAt  *time.Time `json:"decided_at,omitempty"`
}

func toAPISuggestions(list []domain.TagSuggestion) []apiSuggestion {
	out := make([]apiSuggestion, 0, len(list))
	for _, s := range list {
		out = append(out, apiSuggestion{ID: string(s.ID), Label: s.Label, Existing: s.ExistingTagID != "", Confidence: s.Confidence,
			Provider: s.Provider, Model: s.Model, Status: string(s.Status), CreatedAt: s.CreatedAt, DecidedAt: s.DecidedAt})
	}
	return out
}

func (s *server) apiRecordSuggestions(w http.ResponseWriter, r *http.Request, p domain.Portfolio) {
	var in struct {
		Provider    string `json:"provider"`
		Model       string `json:"model"`
		Suggestions []struct {
			Label      string  `json:"label"`
			Confidence float64 `json:"confidence"`
			Status     string  `json:"status"`
		} `json:"suggestions"`
	}
	if !decodeJSON(w, r, &in) {
		return
	}
	found, err := s.opts.API.Find.Execute(r.Context(), p.ID, r.PathValue("ref"))
	if err != nil {
		s.apiError(w, r, err)
		return
	}
	inputs := make([]app.SuggestionInput, 0, len(in.Suggestions))
	for _, sg := range in.Suggestions {
		inputs = append(inputs, app.SuggestionInput{Label: sg.Label, Confidence: sg.Confidence, Status: domain.SuggestionStatus(sg.Status)})
	}
	saved, err := s.opts.API.Suggestions.Execute(r.Context(), p.ID, found.Photo.ID, in.Provider, in.Model, inputs)
	if err != nil {
		s.apiError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"saved": len(saved), "suggestions": toAPISuggestions(saved)})
}

func (s *server) apiListSuggestions(w http.ResponseWriter, r *http.Request, p domain.Portfolio) {
	found, err := s.opts.API.Find.Execute(r.Context(), p.ID, r.PathValue("ref"))
	if err != nil {
		s.apiError(w, r, err)
		return
	}
	list, err := s.opts.API.ListSuggest.Execute(r.Context(), p.ID, found.Photo.ID)
	if err != nil {
		s.apiError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"suggestions": toAPISuggestions(list)})
}
