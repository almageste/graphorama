package web

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/almageste/graphorama/internal/app"
	"github.com/almageste/graphorama/internal/app/memory"
	"github.com/almageste/graphorama/internal/domain"
	"github.com/almageste/graphorama/themes"
)

type apiFixture struct {
	handler      http.Handler
	web          *memory.PublicFileStore
	print        *memory.PrivateFileStore
	tokenA       string // portfolio p1, served on alex.test
	tokenB       string // portfolio p2, served on asso.test
	revoked      string
	gallery      memory.Gallery
	productLabel string
}

func newAPIFixture(t *testing.T) apiFixture {
	t.Helper()
	ctx := context.Background()
	repo := &memory.PortfolioRepository{}
	for _, p := range []domain.Portfolio{portfolio(t, "p1", "alex", "Photos d'Alex", "alex.test"), portfolio(t, "p2", "asso", "Asso", "asso.test")} {
		if err := repo.Create(ctx, p); err != nil {
			t.Fatal(err)
		}
	}
	g := memory.NewGallery()
	tokens := memory.NewAPITokenRepository()
	ids := &memory.IDGenerator{}
	clock := memory.NewClock(time.Date(2026, 12, 17, 10, 0, 0, 0, time.UTC))
	create := app.CreateAPIToken{Tokens: tokens, IDs: ids, Clock: clock}
	f := apiFixture{web: &memory.PublicFileStore{}, print: &memory.PrivateFileStore{}, gallery: g, productLabel: "Tirage A4"}
	var err error
	if _, f.tokenA, err = create.Execute(ctx, "p1", "CLI"); err != nil {
		t.Fatal(err)
	}
	_, f.tokenB, _ = create.Execute(ctx, "p2", "CLI asso")
	old, secret, _ := create.Execute(ctx, "p1", "old")
	_ = app.RevokeAPIToken{Tokens: tokens, Clock: clock}.Execute(ctx, "p1", old.ID)
	f.revoked = secret
	_ = g.Products.Save(ctx, domain.Product{ID: "pr1", PortfolioID: "p1", Kind: domain.ProductPrint, Label: f.productLabel, PriceCents: 4000, Currency: "EUR", Active: true})

	gallery := app.Gallery{Photos: g.Photos, Series: g.Series, Tags: g.Tags}
	f.handler, err = NewHandler(Options{
		Theme: themes.Default(), Portfolios: app.ResolvePortfolio{Portfolios: repo}, Gallery: gallery,
		Images: cdn{}, Markdown: markdownStub{}, PublicBaseURL: "https://alex.test", HTTPS: true,
		API: &API{
			Authenticate: app.AuthenticateAPIToken{Tokens: tokens, Clock: clock},
			Presign:      app.PresignUpload{Web: f.web, Print: f.print, IDs: ids, Photos: gallery.Photos},
			Publish:      app.PublishPhoto{Gallery: gallery, Products: g.Products, WebFiles: f.web, PrintFiles: f.print, IDs: ids, Clock: clock, Sources: g.Sources},
			List:         app.ListPhotos{Gallery: gallery},
			Find:         app.FindPhoto{Gallery: gallery},
			Update:       app.UpdatePhoto{Gallery: gallery, IDs: ids, Clock: clock},
			Delete:       app.DeletePhoto{Photos: g.Photos, WebFiles: f.web, PrintFiles: f.print},
			Vocabulary:   app.ListVocabulary{Tags: g.Tags},
			Sources:      &app.Sources{Gallery: gallery, Sources: g.Sources, Clock: clock},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	return f
}

func (f apiFixture) call(t *testing.T, method, host, target, token string, body any) (*httptest.ResponseRecorder, map[string]any) {
	t.Helper()
	var buf bytes.Buffer
	if body != nil {
		if s, ok := body.(string); ok {
			buf.WriteString(s)
		} else {
			_ = json.NewEncoder(&buf).Encode(body)
		}
	}
	r := httptest.NewRequest(method, target, &buf)
	r.Host = host
	if token != "" {
		r.Header.Set("Authorization", "Bearer "+token)
	}
	w := httptest.NewRecorder()
	f.handler.ServeHTTP(w, r)
	var out map[string]any
	_ = json.Unmarshal(w.Body.Bytes(), &out)
	return w, out
}

// photo reads the photo of an API reply, with its file keys.
func (f apiFixture) photo(t *testing.T, pid domain.PortfolioID, reply map[string]any) domain.Photo {
	t.Helper()
	p, err := f.gallery.Photos.FindByID(context.Background(), pid, domain.PhotoID(reply["id"].(string)))
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// upload simulates the client sending the files of an upload plan directly.
func (f apiFixture) upload(t *testing.T, plan map[string]any) {
	t.Helper()
	ctx := context.Background()
	prefix := plan["web_key_prefix"].(string)
	for width := range plan["web"].(map[string]any) {
		if err := f.web.Put(ctx, prefix+"/"+width+".jpg", memory.JPEG(40, 30), app.PutOptions{}); err != nil {
			t.Fatal(err)
		}
	}
	if key, _ := plan["print_key"].(string); key != "" {
		if err := f.print.Put(ctx, key, []byte("print"), app.PutOptions{}); err != nil {
			t.Fatal(err)
		}
	}
}

func TestAPIAuthentication(t *testing.T) {
	f := newAPIFixture(t)
	cases := []struct {
		name, host, token string
		want              int
	}{
		{"without token", "alex.test", "", http.StatusUnauthorized},
		{"made-up token", "alex.test", "gra_" + strings.Repeat("x", 43), http.StatusUnauthorized},
		{"malformed token", "alex.test", "anything", http.StatusUnauthorized},
		{"revoked token", "alex.test", f.revoked, http.StatusUnauthorized},
		{"token of another portfolio (S-04)", "alex.test", f.tokenB, http.StatusUnauthorized},
		{"valid token", "alex.test", f.tokenA, http.StatusOK},
		{"valid token, its portfolio", "asso.test", f.tokenB, http.StatusOK},
	}
	for _, c := range cases {
		w, _ := f.call(t, http.MethodGet, c.host, "/api/tags", c.token, nil)
		if w.Code != c.want {
			t.Errorf("%s: %d, want %d", c.name, w.Code, c.want)
		}
		if w.Header().Get("Cache-Control") != "no-store" {
			t.Errorf("%s: Cache-Control %q", c.name, w.Header().Get("Cache-Control"))
		}
		if c.want == http.StatusUnauthorized && !strings.HasPrefix(w.Header().Get("WWW-Authenticate"), "Bearer") {
			t.Errorf("%s: no WWW-Authenticate header", c.name)
		}
	}
	if w, _ := f.call(t, http.MethodGet, "alex.test", "/api/inconnue", f.tokenA, nil); w.Code != http.StatusNotFound || !strings.HasPrefix(w.Header().Get("Content-Type"), "application/json") {
		t.Errorf("unknown route: %d %s", w.Code, w.Header().Get("Content-Type"))
	}
}

func TestAPIPublishFlow(t *testing.T) {
	f := newAPIFixture(t)
	host, tok := "alex.test", f.tokenA

	w, port := f.call(t, http.MethodGet, host, "/api/portfolio", tok, nil)
	if w.Code != http.StatusOK || port["watermark"].(map[string]any)["text"] != "© Photos d'Alex" {
		t.Fatalf("portfolio: %d %v", w.Code, port)
	}

	// 1. Upload plan: keys under the portfolio prefix, signed URLs.
	w, plan := f.call(t, http.MethodPost, host, "/api/uploads/presign", tok, map[string]any{"widths": []int{480, 1200, 2000}, "print": true})
	if w.Code != http.StatusOK || !strings.HasPrefix(plan["web_key_prefix"].(string), "uploads/p1/") || !strings.HasPrefix(plan["print_key"].(string), "uploads/p1/") || len(plan["web"].(map[string]any)) != 3 {
		t.Fatalf("presign: %d %v", w.Code, plan)
	}
	photo := map[string]any{
		"source_hash": "sha256:abc", "title": "Lac d'automne", "caption_md": "Les *mélèzes*.",
		"taken_at": "2026-10-12T08:30:00Z", "width": 3000, "height": 2000,
		"technical":      map[string]any{"camera": "Lumix G9", "focal_mm": 25, "aperture": 5.6, "shutter": "1/250", "iso": 200},
		"web_key_prefix": plan["web_key_prefix"], "print_key": plan["print_key"],
		"tags": []string{"Lac", "Automne"}, "series": []string{"Forêts", "Alpes"}, "products": []string{f.productLabel},
	}
	// 2. Publishing before the files are sent is refused.
	if w, out := f.call(t, http.MethodPost, host, "/api/photos", tok, photo); w.Code != http.StatusUnprocessableEntity {
		t.Fatalf("missing files: %d %v", w.Code, out)
	}
	f.upload(t, plan)
	w, out := f.call(t, http.MethodPost, host, "/api/photos", tok, photo)
	if w.Code != http.StatusCreated || out["created"] != true {
		t.Fatalf("publication: %d %v", w.Code, out)
	}
	created := out["photo"].(map[string]any)
	if created["slug"] != "lac-d-automne" || created["status"] != "published" || created["for_sale"] != true ||
		len(created["tags"].([]any)) != 2 || len(created["series"].([]any)) != 2 || created["url"] != "https://alex.test/photos/lac-d-automne" {
		t.Errorf("photo created: %v", created)
	}
	// 3. Visible at once, without redeploying (F-23).
	if pw := get(f.handler, host, "/photos/lac-d-automne"); pw.Code != http.StatusOK || !strings.Contains(pw.Body.String(), "Tirage A4") {
		t.Errorf("public page: %d", pw.Code)
	}

	// 4. Pushing the same photo again updates it, without a duplicate, and removes the old files
	// (F-24).
	old := f.photo(t, "p1", created)
	_, plan2 := f.call(t, http.MethodPost, host, "/api/uploads/presign", tok, map[string]any{"widths": []int{480, 1200, 2000}})
	f.upload(t, plan2)
	photo["web_key_prefix"], photo["print_key"], photo["products"] = plan2["web_key_prefix"], "", []string{}
	photo["title"] = "Lac d'automne, matin"
	w, out = f.call(t, http.MethodPost, host, "/api/photos", tok, photo)
	if w.Code != http.StatusOK || out["created"] != false {
		t.Fatalf("update: %d %v", w.Code, out)
	}
	updated := out["photo"].(map[string]any)
	if updated["id"] != created["id"] || updated["slug"] != "lac-d-automne" || updated["for_sale"] != false {
		t.Errorf("update: %v", updated)
	}
	if ok, _ := f.web.Exists(context.Background(), old.WebKeyPrefix+"/480.jpg"); ok {
		t.Error("the old web files were not removed")
	}
	if ok, _ := f.print.Exists(context.Background(), old.PrintKey); ok {
		t.Error("the old print file was not removed")
	}
	_, list := f.call(t, http.MethodGet, host, "/api/photos", tok, nil)
	if n := len(list["photos"].([]any)); n != 1 {
		t.Errorf("%d photos after two pushes of the same photo", n)
	}

	// 5. Hide (F-26): the photo disappears from the public gallery.
	if w, out := f.call(t, http.MethodPatch, host, "/api/photos/lac-d-automne", tok, map[string]any{"status": "hidden"}); w.Code != http.StatusOK || out["status"] != "hidden" {
		t.Fatalf("hide: %d %v", w.Code, out)
	}
	if pw := get(f.handler, host, "/photos/lac-d-automne"); pw.Code != http.StatusNotFound {
		t.Errorf("hidden photo visible: %d", pw.Code)
	}
	// Another portfolio neither sees nor changes the photo.
	if w, _ := f.call(t, http.MethodGet, "asso.test", "/api/photos/lac-d-automne", f.tokenB, nil); w.Code != http.StatusNotFound {
		t.Errorf("photo of p1 read by p2: %d", w.Code)
	}
	if w, _ := f.call(t, http.MethodDelete, "asso.test", "/api/photos/"+created["id"].(string), f.tokenB, nil); w.Code != http.StatusNotFound {
		t.Errorf("photo of p1 deleted by p2: %d", w.Code)
	}

	current := f.photo(t, "p1", created)

	// 6. Deleting also removes the files (F-26).
	if w, _ := f.call(t, http.MethodDelete, host, "/api/photos/"+created["id"].(string), tok, nil); w.Code != http.StatusNoContent {
		t.Fatalf("deletion: %d", w.Code)
	}
	if ok, _ := f.web.Exists(context.Background(), current.WebKeyPrefix+"/1200.jpg"); ok {
		t.Error("web file left after deletion")
	}
	if w, _ := f.call(t, http.MethodGet, host, "/api/photos/lac-d-automne", tok, nil); w.Code != http.StatusNotFound {
		t.Errorf("deleted photo still read: %d", w.Code)
	}
	// The vocabulary keeps the created tags (F-27).
	if _, tags := f.call(t, http.MethodGet, host, "/api/tags", tok, nil); len(tags["tags"].([]any)) != 2 {
		t.Errorf("vocabulary: %v", tags)
	}
}

func TestAPIRejectsBadInput(t *testing.T) {
	f := newAPIFixture(t)
	host, tok := "alex.test", f.tokenA
	_, plan := f.call(t, http.MethodPost, host, "/api/uploads/presign", tok, map[string]any{"widths": []int{480}})
	f.upload(t, plan)
	base := func() map[string]any {
		return map[string]any{"source_hash": "h", "title": "T", "width": 400, "height": 300, "web_key_prefix": plan["web_key_prefix"]}
	}
	cases := []struct {
		name   string
		path   string
		body   any
		mutate func(map[string]any)
		want   int
	}{
		{"invalid JSON", "/api/photos", "{", nil, http.StatusBadRequest},
		{"unknown field", "/api/photos", map[string]any{"headline": "x"}, nil, http.StatusBadRequest},
		{"unknown width", "/api/uploads/presign", map[string]any{"widths": []int{999}}, nil, http.StatusUnprocessableEntity},
		{"prefix of another portfolio", "/api/photos", nil, func(m map[string]any) { m["web_key_prefix"] = "p2/x" }, http.StatusUnprocessableEntity},
		{"prefix that goes up", "/api/photos", nil, func(m map[string]any) { m["web_key_prefix"] = "p1/../p2" }, http.StatusUnprocessableEntity},
		{"without title", "/api/photos", nil, func(m map[string]any) { m["title"] = " " }, http.StatusUnprocessableEntity},
		{"without identity", "/api/photos", nil, func(m map[string]any) { m["source_hash"] = "" }, http.StatusUnprocessableEntity},
		{"unknown product", "/api/photos", nil, func(m map[string]any) { m["products"] = []string{"Mug"} }, http.StatusUnprocessableEntity},
		{"for sale without a print file", "/api/photos", nil, func(m map[string]any) { m["products"] = []string{"tirage a4"} }, http.StatusUnprocessableEntity},
		{"unknown status", "/api/photos", nil, func(m map[string]any) { m["status"] = "public" }, http.StatusUnprocessableEntity},
		{"null byte in the title", "/api/photos", nil, func(m map[string]any) { m["title"] = "T\x00" }, http.StatusUnprocessableEntity},
		{"terminal escape in a tag", "/api/photos", nil, func(m map[string]any) { m["tags"] = []string{"\x1b[31mLac"} }, http.StatusUnprocessableEntity},
		{"direction override in the caption", "/api/photos", nil, func(m map[string]any) { m["caption_md"] = "Lac\u202e" }, http.StatusUnprocessableEntity},
		{"null byte in the identity", "/api/photos", nil, func(m map[string]any) { m["source_hash"] = "h\x00" }, http.StatusUnprocessableEntity},
		{"valid", "/api/photos", nil, nil, http.StatusCreated},
	}
	var published any
	for _, c := range cases {
		body := c.body
		if body == nil {
			m := base()
			if c.mutate != nil {
				c.mutate(m)
			}
			body = m
		}
		w, out := f.call(t, http.MethodPost, host, c.path, tok, body)
		if w.Code != c.want {
			t.Errorf("%s: %d %v, want %d", c.name, w.Code, out, c.want)
		}
		if ph, ok := out["photo"].(map[string]any); ok {
			published = f.photo(t, "p1", ph).WebKeyPrefix
		}
	}
	// The files of the published photo cannot serve another one (S-01).
	m := base()
	m["source_hash"], m["web_key_prefix"] = "h2", published
	if w, out := f.call(t, http.MethodPost, host, "/api/photos", tok, m); w.Code != http.StatusConflict {
		t.Errorf("files of another photo: %d %v, want 409", w.Code, out)
	}
	// Two photos with the same title: distinct slugs.
	_, plan2 := f.call(t, http.MethodPost, host, "/api/uploads/presign", tok, map[string]any{"widths": []int{480}})
	f.upload(t, plan2)
	m["web_key_prefix"] = plan2["web_key_prefix"]
	if _, out := f.call(t, http.MethodPost, host, "/api/photos", tok, m); out["photo"] == nil || out["photo"].(map[string]any)["slug"] != "t-2" {
		t.Errorf("duplicate slug: %v", out)
	}
}

// An original sent by mistake to a web location is not published (S-01, S-02).
func TestAPIRefusesOriginalAsWebFile(t *testing.T) {
	f := newAPIFixture(t)
	host, tok := "alex.test", f.tokenA
	_, plan := f.call(t, http.MethodPost, host, "/api/uploads/presign", tok, map[string]any{"widths": []int{480}})
	prefix := plan["web_key_prefix"].(string)
	if err := f.web.Put(context.Background(), prefix+"/480.jpg", memory.JPEG(4000, 3000), app.PutOptions{}); err != nil {
		t.Fatal(err)
	}
	w, out := f.call(t, http.MethodPost, host, "/api/photos", tok, map[string]any{"source_hash": "h", "title": "T",
		"width": 4000, "height": 3000, "web_key_prefix": prefix})
	if msg, _ := out["error"].(string); w.Code != http.StatusUnprocessableEntity || !strings.Contains(msg, "web file refused") {
		t.Errorf("original published as a web size: %d %v", w.Code, out)
	}
}

// fakeReceiver simulates the local storage that receives signed uploads.
type fakeReceiver struct{ got map[string]string }

func (fakeReceiver) VerifyUpload(key, ct, exp, sig string) bool {
	return key == "p1/x/480.jpg" && ct == "image/jpeg" && exp == "9" && sig == "ok"
}
func (r fakeReceiver) Receive(_ context.Context, key string, body io.Reader) error {
	b, err := io.ReadAll(body)
	if err == nil {
		r.got[key] = string(b)
	}
	return err
}

// anyReceiver accepts any “ok” signature, as if the secret had leaked.
type anyReceiver struct{ got map[string]string }

func (anyReceiver) VerifyUpload(_, _, _, sig string) bool { return sig == "ok" }
func (r anyReceiver) Receive(_ context.Context, key string, body io.Reader) error {
	b, err := io.ReadAll(body)
	if err == nil {
		r.got[key] = string(b)
	}
	return err
}

func TestLocalUploadRoute(t *testing.T) {
	recv := fakeReceiver{got: map[string]string{}}
	g := memory.NewGallery()
	repo := &memory.PortfolioRepository{}
	_ = repo.Create(context.Background(), portfolio(t, "p1", "alex", "Alex"))
	h, err := NewHandler(Options{Theme: themes.Default(), Portfolios: app.ResolvePortfolio{Portfolios: repo},
		Gallery: app.Gallery{Photos: g.Photos, Series: g.Series, Tags: g.Tags}, Images: cdn{},
		Uploads: map[string]UploadReceiver{"web": recv}})
	if err != nil {
		t.Fatal(err)
	}
	put := func(target, ct string) int {
		r := httptest.NewRequest(http.MethodPut, target, strings.NewReader("jpeg"))
		r.Header.Set("Content-Type", ct)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w.Code
	}
	if c := put("/uploads/web/p1/x/480.jpg?expires=9&signature=bad", "image/jpeg"); c != http.StatusForbidden {
		t.Errorf("wrong signature: %d", c)
	}
	if c := put("/uploads/web/p1/x/480.jpg?expires=9&signature=ok", "text/html"); c != http.StatusForbidden {
		t.Errorf("other type: %d", c)
	}
	if c := put("/uploads/print/p1/x/480.jpg?expires=9&signature=ok", "image/jpeg"); c == http.StatusOK {
		t.Errorf("unconfigured location accepted: %d", c)
	}
	if c := put("/uploads/web/p1/x/480.jpg?expires=9&signature=ok", "image/jpeg"); c != http.StatusOK || recv.got["p1/x/480.jpg"] != "jpeg" {
		t.Errorf("valid upload: %d %v", c, recv.got)
	}
	// Even with a valid signature (compromised secret), only JPEGs are received.
	leaky := anyReceiver{got: map[string]string{}}
	h2, err := NewHandler(Options{Theme: themes.Default(), Portfolios: app.ResolvePortfolio{Portfolios: repo},
		Gallery: app.Gallery{Photos: g.Photos, Series: g.Series, Tags: g.Tags}, Images: cdn{},
		Uploads: map[string]UploadReceiver{"web": leaky}})
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ target, ct string }{
		{"/uploads/web/p1/x/page.html?expires=9&signature=ok", "text/html"},
		{"/uploads/web/p1/x/page.html?expires=9&signature=ok", "image/jpeg"},
		{"/uploads/web/p1/x/480.jpg?expires=9&signature=ok", "text/html"},
	} {
		r := httptest.NewRequest(http.MethodPut, c.target, strings.NewReader("<script>"))
		r.Header.Set("Content-Type", c.ct)
		w := httptest.NewRecorder()
		h2.ServeHTTP(w, r)
		if w.Code != http.StatusUnsupportedMediaType || len(leaky.got) != 0 {
			t.Errorf("%s (%s): %d, received %v", c.target, c.ct, w.Code, leaky.got)
		}
	}
	// Without a configured API, /api/ does not exist.
	if w := get(h, "localhost", "/api/tags"); w.Code != http.StatusNotFound || strings.HasPrefix(w.Header().Get("Content-Type"), "application/json") {
		t.Errorf("API without configuration: %d", w.Code)
	}
}
