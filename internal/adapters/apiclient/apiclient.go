// Package apiclient is the HTTP client of the admin API (SPEC §9), used by the CLI. It only uses
// the standard library.
package apiclient

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/almageste/graphorama/internal/app"
	"github.com/almageste/graphorama/internal/domain"
)

// Client talks to a gallery on behalf of an API token.
type Client struct {
	base  *url.URL
	token string
	http  *http.Client
	// api carries the token: it follows no redirect (see noRedirect).
	api *http.Client
	// UserAgent identifies the CLI in the server logs.
	UserAgent string
	// OnWait, if given, is told of each pause asked by a server that receives too many requests.
	OnWait func(time.Duration)
}

var _ app.GalleryClient = (*Client)(nil)

// New checks the address of the gallery (https, or http on the local machine only) and the format
// of the token.
func New(baseURL, token string, httpClient *http.Client) (*Client, error) {
	u, err := url.Parse(strings.TrimRight(strings.TrimSpace(baseURL), "/"))
	if err != nil || u.Host == "" || (u.Scheme != "https" && u.Scheme != "http") {
		return nil, fmt.Errorf("invalid gallery address %q (expected https://…)", baseURL)
	}
	if u.Scheme == "http" && !isLocal(u.Hostname()) {
		// The token would travel in clear text: refused outside the local machine.
		return nil, fmt.Errorf("address %q: https required outside localhost", baseURL)
	}
	token = strings.TrimSpace(token)
	if !domain.LooksLikeAPIToken(token) {
		return nil, fmt.Errorf("missing or malformed API token (gra_…): %w", app.ErrUnauthorized)
	}
	if httpClient == nil {
		httpClient = &http.Client{Timeout: 5 * time.Minute}
	}
	return &Client{base: u, token: token, http: httpClient, api: noRedirect(httpClient), UserAgent: "graphorama-cli"}, nil
}

// noRedirect returns a copy of the client that does not follow redirects. Go's HTTP client sends
// the Authorization header again to a redirect on the same hostname, even from https to http: the
// token would leave in clear text (S-04). A request that carries the token therefore stops at the
// first redirect.
func noRedirect(c *http.Client) *http.Client {
	api := *c
	api.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return &api
}

func isLocal(host string) bool {
	return host == "localhost" || host == "127.0.0.1" || host == "::1" || strings.HasSuffix(host, ".localhost")
}

// apiError takes over the server's JSON error message.
type apiError struct {
	Status  int
	Message string
}

func (e *apiError) Error() string {
	return fmt.Sprintf("the server replied %d: %s", e.Status, e.Message)
}

const (
	// maxWaits and maxWait bound the patience of the client with a busy server.
	maxWaits = 5
	maxWait  = 2 * time.Minute
)

// send sends a request, again after the delay the server asks for if there were too many of them.
func (c *Client) send(ctx context.Context, client *http.Client, request func() (*http.Request, error)) (*http.Response, error) {
	for n := 0; ; n++ {
		req, err := request()
		if err != nil {
			return nil, err
		}
		resp, err := client.Do(req)
		if err != nil || resp.StatusCode != http.StatusTooManyRequests || n == maxWaits {
			return resp, err
		}
		seconds, err := strconv.Atoi(resp.Header.Get("Retry-After"))
		if err != nil || seconds < 0 {
			return resp, nil
		}
		resp.Body.Close()
		wait := min(time.Duration(seconds)*time.Second, maxWait)
		if c.OnWait != nil {
			c.OnWait(wait)
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(wait):
		}
	}
}

func (c *Client) do(ctx context.Context, method, path string, in, out any) error {
	var body []byte
	if in != nil {
		var err error
		if body, err = json.Marshal(in); err != nil {
			return err
		}
	}
	resp, err := c.send(ctx, c.api, func() (*http.Request, error) {
		req, err := http.NewRequestWithContext(ctx, method, c.base.String()+path, bytes.NewReader(body))
		if err != nil {
			return nil, err
		}
		req.Header.Set("Authorization", "Bearer "+c.token)
		req.Header.Set("Accept", "application/json")
		req.Header.Set("User-Agent", c.UserAgent)
		if in != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		return req, nil
	})
	if err != nil {
		return fmt.Errorf("%s %s: %w", method, path, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 && resp.StatusCode < 400 {
		return fmt.Errorf("%s %s: the server redirects to %q; the token is not sent there, check GRAPHORAMA_URL",
			method, path, resp.Header.Get("Location"))
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, 32<<20))
	if err != nil {
		return fmt.Errorf("%s %s: %w", method, path, err)
	}
	if resp.StatusCode >= 300 {
		var e struct {
			Error    string            `json:"error"`
			Photo    string            `json:"photo"`
			Revision int               `json:"revision"`
			Changes  []app.FieldChange `json:"changes"`
		}
		_ = json.Unmarshal(data, &e)
		if e.Error == "" {
			e.Error = http.StatusText(resp.StatusCode)
		}
		ae := &apiError{Status: resp.StatusCode, Message: e.Error}
		switch resp.StatusCode {
		case http.StatusUnauthorized, http.StatusForbidden:
			return fmt.Errorf("%w (%s)", app.ErrUnauthorized, e.Error)
		case http.StatusNotFound:
			if path == mastersPath || strings.HasPrefix(path, mastersPath+"/") || strings.HasSuffix(path, sourceSuffix) || path == matchesPath ||
				strings.HasPrefix(path, sourcesPath) {
				return sourceError(e.Error, ae)
			}
			if strings.HasPrefix(path, "/api/photos/") {
				return fmt.Errorf("%w: %s", app.ErrPhotoNotFound, strings.TrimPrefix(path, "/api/photos/"))
			}
			if path == backupPath {
				return app.ErrNoBackup
			}
		case http.StatusConflict:
			if path == backupPath {
				return app.ErrBackupRecent
			}
			if strings.HasPrefix(path, mastersPath+"/") {
				return app.ErrDuplicateMaster
			}
			if len(e.Changes) > 0 {
				return &app.OverwriteError{Photo: e.Photo, Revision: e.Revision, Changes: e.Changes}
			}
			if strings.Contains(e.Error, "order") {
				return fmt.Errorf("%w: %s", app.ErrPhotoHasOrders, e.Error)
			}
			if strings.HasSuffix(e.Error, app.ErrImageChanged.Error()) {
				return serverError{msg: e.Error, err: app.ErrImageChanged}
			}
		}
		return ae
	}
	if out == nil {
		return nil
	}
	if err := json.Unmarshal(data, out); err != nil {
		return fmt.Errorf("%s %s: unreadable reply: %w", method, path, err)
	}
	return nil
}

func (c *Client) Portfolio(ctx context.Context) (app.RemotePortfolio, error) {
	var out struct {
		Slug      string           `json:"slug"`
		Name      string           `json:"name"`
		URL       string           `json:"url"`
		WebWidths []int            `json:"web_widths"`
		Watermark domain.Watermark `json:"watermark"`
		Locale    domain.Locale    `json:"locale"`
		Products  []string         `json:"products"`
		Clean     bool             `json:"keeps_clean"`
	}
	if err := c.do(ctx, http.MethodGet, "/api/portfolio", nil, &out); err != nil {
		return app.RemotePortfolio{}, err
	}
	wm, err := out.Watermark.Resolve(out.Name)
	if err != nil {
		return app.RemotePortfolio{}, err
	}
	return app.RemotePortfolio{Slug: out.Slug, Name: out.Name, URL: out.URL, WebWidths: out.WebWidths, Watermark: wm, Locale: out.Locale, Products: out.Products, KeepsClean: out.Clean}, nil
}

func (c *Client) Presign(ctx context.Context, req app.UploadRequest) (app.UploadPlan, error) {
	var out struct {
		WebKeyPrefix string                      `json:"web_key_prefix"`
		Web          map[string]app.SignedUpload `json:"web"`
		PrintKey     string                      `json:"print_key"`
		Print        *app.SignedUpload           `json:"print"`
		CleanKey     string                      `json:"clean_key"`
		Clean        *app.SignedUpload           `json:"clean"`
	}
	in := map[string]any{"widths": req.Widths, "print": req.Print, "replace": req.Replace}
	// An older server refuses the fields it does not know.
	if req.Clean {
		in["clean"] = true
	}
	if im := req.Image; im != nil {
		in["image"] = map[string]any{"source_hash": im.SourceHash, "source_digest": im.Digest,
			"taken_at": im.TakenAt, "width": im.Width, "height": im.Height}
	}
	if err := c.do(ctx, http.MethodPost, "/api/uploads/presign", in, &out); err != nil {
		return app.UploadPlan{}, err
	}
	// A server that stores the files itself signs paths, valid on whichever of its domain names.
	for _, u := range []*app.SignedUpload{out.Print, out.Clean} {
		if u != nil {
			u.URL = app.AbsoluteURL(c.base.String(), u.URL)
		}
	}
	plan := app.UploadPlan{WebKeyPrefix: out.WebKeyPrefix, Web: map[int]app.SignedUpload{}, PrintKey: out.PrintKey, Print: out.Print,
		CleanKey: out.CleanKey, Clean: out.Clean}
	for k, v := range out.Web {
		w, err := strconv.Atoi(k)
		if err != nil {
			return app.UploadPlan{}, fmt.Errorf("width %q: %w", k, app.ErrInvalidUpload)
		}
		v.URL = app.AbsoluteURL(c.base.String(), v.URL)
		plan.Web[w] = v
	}
	return plan, nil
}

// Upload sends the file directly to storage (S3, or the server with local storage): the URL is
// signed, the API token is never attached to it.
func (c *Client) Upload(ctx context.Context, to app.SignedUpload, body []byte) error {
	u, err := url.Parse(to.URL)
	if err != nil || (u.Scheme != "https" && !(u.Scheme == "http" && isLocal(u.Hostname()))) {
		return fmt.Errorf("upload URL refused: %w", app.ErrInvalidUpload)
	}
	method := to.Method
	if method == "" {
		method = http.MethodPut
	}
	resp, err := c.send(ctx, c.http, func() (*http.Request, error) {
		req, err := http.NewRequestWithContext(ctx, method, to.URL, bytes.NewReader(body))
		if err != nil {
			return nil, err
		}
		for k, v := range to.Headers {
			req.Header.Set(k, v)
		}
		req.ContentLength = int64(len(body))
		return req, nil
	})
	if err != nil {
		return fmt.Errorf("upload to %s: %w", u.Host, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 2048))
		return fmt.Errorf("upload to %s: %d %s", u.Host, resp.StatusCode, strings.TrimSpace(string(msg)))
	}
	return nil
}

type apiPhoto struct {
	ID         string    `json:"id"`
	Slug       string    `json:"slug"`
	Title      string    `json:"title"`
	Status     string    `json:"status"`
	Featured   bool      `json:"featured"`
	ForSale    bool      `json:"for_sale"`
	SourceHash string    `json:"source_hash"`
	Tags       []string  `json:"tags"`
	Series     []string  `json:"series"`
	URL        string    `json:"url"`
	ImageURL   string    `json:"image_url"`
	UpdatedAt  time.Time `json:"updated_at"`
	// Only read by ListSources.
	CaptionMD    string       `json:"caption_md"`
	SourceDigest string       `json:"source_digest"`
	TakenAt      *time.Time   `json:"taken_at"`
	Technical    apiTechnical `json:"technical"`
}

func (p apiPhoto) remote() app.RemotePhoto {
	return app.RemotePhoto{ID: p.ID, Slug: p.Slug, Title: p.Title, Status: domain.PhotoStatus(p.Status), Featured: p.Featured,
		ForSale: p.ForSale, SourceHash: p.SourceHash, Tags: p.Tags, Series: p.Series, URL: p.URL, ImageURL: p.ImageURL,
		UpdatedAt: p.UpdatedAt}
}

type apiTechnical struct {
	Camera   string  `json:"camera,omitempty"`
	Lens     string  `json:"lens,omitempty"`
	FocalMM  float64 `json:"focal_mm,omitempty"`
	Aperture float64 `json:"aperture,omitempty"`
	Shutter  string  `json:"shutter,omitempty"`
	ISO      int     `json:"iso,omitempty"`
}

func (c *Client) Publish(ctx context.Context, in app.PhotoInput) (app.RemotePhoto, bool, error) {
	var out struct {
		Created  bool     `json:"created"`
		Replaced bool     `json:"replaced"`
		Photo    apiPhoto `json:"photo"`
	}
	if err := c.do(ctx, http.MethodPost, "/api/photos", publishBody(in), &out); err != nil {
		return app.RemotePhoto{}, false, err
	}
	rp := out.Photo.remote()
	rp.ImageReplaced = out.Replaced
	return rp, out.Created, nil
}

func (c *Client) Conflicts(ctx context.Context, in app.PhotoInput) ([]app.FieldChange, error) {
	var out struct {
		Changes []app.FieldChange `json:"changes"`
	}
	if err := c.do(ctx, http.MethodPost, "/api/photos/conflicts", publishBody(in), &out); err != nil {
		return nil, err
	}
	return out.Changes, nil
}

// Recognize reads the answer of a server that knows the route: an older one is told apart.
func (c *Client) Recognize(ctx context.Context, req app.RecognizeRequest) ([]app.RemoteMatch, error) {
	body := publishBody(req.Photo)
	body["original_digest"], body["names"] = req.OriginalDigest, req.Names
	body["master"], body["path"] = string(req.Place.Master), req.Place.Path
	var out struct {
		Matches []struct {
			Reason    app.MatchReason `json:"reason"`
			Certain   bool            `json:"certain"`
			Unchanged bool            `json:"unchanged"`
			Photo     apiPhoto        `json:"photo"`
		} `json:"matches"`
	}
	if err := c.do(ctx, http.MethodPost, matchesPath, body, &out); err != nil {
		return nil, err
	}
	list := make([]app.RemoteMatch, 0, len(out.Matches))
	for _, m := range out.Matches {
		list = append(list, app.RemoteMatch{Photo: m.Photo.remote(), Reason: m.Reason, Certain: m.Certain, Unchanged: m.Unchanged})
	}
	return list, nil
}

func publishBody(in app.PhotoInput) map[string]any {
	body := map[string]any{
		"source_hash": in.SourceHash, "slug": in.Slug, "title": in.Title, "caption_md": in.CaptionMD,
		"taken_at": in.TakenAt, "technical": apiTechnical(in.Technical), "width": in.Width, "height": in.Height,
		"web_key_prefix": in.WebKeyPrefix, "print_key": in.PrintKey,
		"tags": in.Tags, "series": in.Series, "products": in.Products, "featured": in.Featured, "status": string(in.Status),
		"source_digest": in.SourceDigest, "replace": in.Replace, "overwrite": in.Overwrite,
	}
	// An older server refuses the fields it does not know.
	if in.PhotoID != "" {
		body["photo_id"] = string(in.PhotoID)
	}
	if in.KeepTexts {
		body["keep_texts"] = true
	}
	if in.CleanKey != "" {
		body["clean_key"] = in.CleanKey
	}
	return body
}

// serverError keeps the message of the server while still matching with errors.Is.
type serverError struct {
	msg string
	err error
}

func (e serverError) Error() string { return e.msg }
func (e serverError) Unwrap() error { return e.err }

func (c *Client) ListPhotos(ctx context.Context) ([]app.RemotePhoto, error) {
	var out struct {
		Photos []apiPhoto `json:"photos"`
	}
	if err := c.do(ctx, http.MethodGet, "/api/photos", nil, &out); err != nil {
		return nil, err
	}
	list := make([]app.RemotePhoto, 0, len(out.Photos))
	for _, p := range out.Photos {
		list = append(list, p.remote())
	}
	return list, nil
}

func photoPath(ref string) (string, error) {
	ref = strings.TrimSpace(ref)
	if ref == "" || strings.ContainsAny(ref, "/?#") {
		return "", fmt.Errorf("%w: %q", app.ErrPhotoNotFound, ref)
	}
	return "/api/photos/" + url.PathEscape(ref), nil
}

func (c *Client) SetStatus(ctx context.Context, ref string, status domain.PhotoStatus) (app.RemotePhoto, error) {
	p, err := photoPath(ref)
	if err != nil {
		return app.RemotePhoto{}, err
	}
	var out apiPhoto
	if err := c.do(ctx, http.MethodPatch, p, map[string]any{"status": string(status)}, &out); err != nil {
		return app.RemotePhoto{}, err
	}
	return out.remote(), nil
}

func (c *Client) DeletePhoto(ctx context.Context, ref string) error {
	p, err := photoPath(ref)
	if err != nil {
		return err
	}
	return c.do(ctx, http.MethodDelete, p, nil, nil)
}

func (c *Client) Vocabulary(ctx context.Context) ([]string, error) {
	var out struct {
		Tags []struct {
			Label string `json:"label"`
		} `json:"tags"`
	}
	if err := c.do(ctx, http.MethodGet, "/api/tags", nil, &out); err != nil {
		return nil, err
	}
	labels := make([]string, 0, len(out.Tags))
	for _, t := range out.Tags {
		labels = append(labels, t.Label)
	}
	return labels, nil
}

func (c *Client) RecordSuggestions(ctx context.Context, ref string, s app.Suggestions, decided map[string]domain.SuggestionStatus) (int, error) {
	p, err := photoPath(ref)
	if err != nil {
		return 0, err
	}
	type item struct {
		Label      string  `json:"label"`
		Confidence float64 `json:"confidence"`
		Status     string  `json:"status,omitempty"`
	}
	items := make([]item, 0, len(s.Tags))
	for _, t := range s.Tags {
		items = append(items, item{Label: t.Label, Confidence: t.Confidence, Status: string(decided[t.Label])})
	}
	var out struct {
		Saved int `json:"saved"`
	}
	body := map[string]any{"provider": s.Provider, "model": s.Model, "suggestions": items}
	if err := c.do(ctx, http.MethodPost, p+"/suggestions", body, &out); err != nil {
		return 0, err
	}
	return out.Saved, nil
}

// FetchImage downloads a public image (without a token: it is public).
func (c *Client) FetchImage(ctx context.Context, raw string) ([]byte, error) {
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "https" && !(u.Scheme == "http" && isLocal(u.Hostname()))) {
		return nil, fmt.Errorf("image address %q refused", raw)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, raw, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", c.UserAgent)
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("image %s: %w", u.Host, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("image %s: %d", u.Path, resp.StatusCode)
	}
	return io.ReadAll(io.LimitReader(resp.Body, 50<<20))
}

const backupPath = "/api/backup"

func (c *Client) StartBackup(ctx context.Context) (app.BackupStatus, error) {
	return c.backup(ctx, http.MethodPost)
}

func (c *Client) BackupStatus(ctx context.Context) (app.BackupStatus, error) {
	return c.backup(ctx, http.MethodGet)
}

func (c *Client) backup(ctx context.Context, method string) (app.BackupStatus, error) {
	var out struct {
		State       app.BackupState `json:"state"`
		At          time.Time       `json:"at"`
		LastSuccess *time.Time      `json:"last_success"`
	}
	if err := c.do(ctx, method, backupPath, nil, &out); err != nil {
		return app.BackupStatus{}, err
	}
	st := app.BackupStatus{State: out.State, At: out.At}
	if out.LastSuccess != nil {
		st.LastSuccess = *out.LastSuccess
	}
	return st, nil
}
