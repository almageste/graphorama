package web

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/almageste/graphorama/internal/app"
	"github.com/almageste/graphorama/internal/app/memory"
	"github.com/almageste/graphorama/internal/domain"
)

// newUploadFixture is the admin fixture with the upload of photos (F-39).
func newUploadFixture(t *testing.T, mutate ...func(*Options)) *adminFixture {
	t.Helper()
	return newAdminFixture(t, append([]func(*Options){func(o *Options) {
		g := o.Gallery
		web, private := o.Admin.Photos.Delete.WebFiles.(*memory.PublicFileStore), o.Admin.Photos.Delete.PrintFiles.(*memory.PrivateFileStore)
		products := o.Admin.Catalog.Products
		ids := &memory.IDGenerator{}
		o.API = &API{
			Presign: app.PresignUpload{Web: web, Print: private, IDs: ids, Photos: g.Photos},
			Publish: app.PublishPhoto{Gallery: g, Products: products, WebFiles: web, PrintFiles: private, IDs: ids, Clock: memory.NewClock(o.Admin.Auth.Clock.Now())},
			Find:    app.FindPhoto{Gallery: g},
		}
	}}, mutate...)...)
}

func payload(csrf, body string) url.Values {
	return url.Values{"csrf": {csrf}, "payload": {body}}
}

func TestAdminUpload(t *testing.T) {
	ctx := context.Background()
	f := newUploadFixture(t)
	if err := f.gallery.Products.Save(ctx, domain.Product{ID: "a4", PortfolioID: f.alpha.ID, Kind: domain.ProductPrint, Label: "Tirage A4", PriceCents: 4500, Currency: "EUR", Provider: "manual", Active: true}); err != nil {
		t.Fatal(err)
	}
	b := f.browser(t, "alpha.test")
	csrf := b.signIn()

	page := b.do("GET", "/admin/upload", nil)
	if page.Code != http.StatusOK || !strings.Contains(page.Body.String(), `&#34;widths&#34;:[480,1200,2000]`) || !strings.Contains(page.Body.String(), "Tirage A4") {
		t.Fatalf("page: %d %s", page.Code, page.Body)
	}
	// P-02: the scripts of the admin follow the version of the theme too.
	if strings.Contains(page.Body.String(), `"/theme/admin`) || !strings.Contains(page.Body.String(), `/admin-upload.js"`) {
		t.Error("admin file linked without its version")
	}
	if csp := page.Header().Get("Content-Security-Policy"); !strings.Contains(csp, "script-src 'self';") || !strings.HasSuffix(csp, "; connect-src 'self'") {
		t.Errorf("policy: %s", csp)
	}

	const image = `"source_hash":"sha256:aa","source_digest":"sha256:aa","width":1000,"height":800`
	const presign = `{"widths":[480,1200,2000],"print":true,"image":{` + image + `,"taken_at":null}}`
	rec := b.do("POST", "/admin/upload/presign", payload(csrf, presign))
	var plan struct {
		Prefix string                      `json:"web_key_prefix"`
		Print  string                      `json:"print_key"`
		Web    map[string]app.SignedUpload `json:"web"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &plan); err != nil || rec.Code != http.StatusOK || len(plan.Web) != 3 || !strings.HasPrefix(plan.Prefix, "uploads/p-alpha/") || !strings.HasPrefix(plan.Print, "uploads/p-alpha/") {
		t.Fatalf("presign: %d %s", rec.Code, rec.Body)
	}
	publish := fmt.Sprintf(`{%s,"title":"Lac","taken_at":null,"technical":{"camera":"X"},"web_key_prefix":%q,"print_key":%q,"tags":["mer"],"series":["Bretagne"],"products":["a4"],"status":"published"}`, image, plan.Prefix, plan.Print)
	if rec := b.do("POST", "/admin/upload/publish", payload(csrf, publish)); rec.Code != http.StatusUnprocessableEntity {
		t.Errorf("publish before the files are sent: %d %s", rec.Code, rec.Body)
	}
	for w := range plan.Web {
		if err := f.webFiles.Put(ctx, plan.Prefix+"/"+w+".jpg", memory.JPEG(480, 384), app.PutOptions{}); err != nil {
			t.Fatal(err)
		}
	}
	if err := f.printFiles.Put(ctx, plan.Print, memory.JPEG(1000, 800), app.PutOptions{}); err != nil {
		t.Fatal(err)
	}
	if rec := b.do("POST", "/admin/upload/publish", payload(csrf, publish)); rec.Code != http.StatusCreated {
		t.Fatalf("publish: %d %s", rec.Code, rec.Body)
	}
	p, err := f.gallery.Photos.FindBySlug(ctx, f.alpha.ID, "lac")
	if err != nil || p.Status != domain.PhotoPublished || !strings.HasPrefix(p.PrintKey, "p-alpha/") || len(p.Series) != 1 {
		t.Errorf("photo: %+v %v", p, err)
	}

	// The same file again: nothing is signed, the photo is left as it is.
	rec = b.do("POST", "/admin/upload/presign", payload(csrf, presign))
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), `"existing":"`+string(p.ID)+`"`) {
		t.Errorf("photo already online: %d %s", rec.Code, rec.Body)
	}
	// Files of another portfolio cannot be used.
	other := strings.ReplaceAll(strings.ReplaceAll(publish, "sha256:aa", "sha256:bb"), "p-alpha/", "p-beta/")
	if rec := b.do("POST", "/admin/upload/publish", payload(csrf, other)); rec.Code != http.StatusUnprocessableEntity {
		t.Errorf("files of another portfolio: %d %s", rec.Code, rec.Body)
	}
	if list := b.do("GET", "/admin/photos", nil).Body.String(); !strings.Contains(list, `href="/admin/upload"`) || strings.Contains(list, "graphorama push") {
		t.Error("the list of photos must lead to the upload page")
	}
}

func TestAdminUploadIsProtected(t *testing.T) {
	f := newUploadFixture(t)
	anonymous := f.browser(t, "alpha.test")
	signed := f.browser(t, "alpha.test")
	signed.signIn()
	for _, path := range []string{"/admin/upload/presign", "/admin/upload/publish"} {
		if rec := anonymous.do("POST", path, payload("x", "{}")); rec.Code != http.StatusUnauthorized {
			t.Errorf("%s without a session: %d", path, rec.Code)
		}
		if rec := signed.do("POST", path, payload("wrong", "{}")); rec.Code != http.StatusForbidden {
			t.Errorf("%s without the form token: %d", path, rec.Code)
		}
	}
	// A session of alpha is worth nothing on beta.
	signed.host = "beta.test"
	if rec := signed.do("GET", "/admin/upload", nil); rec.Code != http.StatusSeeOther {
		t.Errorf("other portfolio: %d", rec.Code)
	}
	// Without the API (no storage for uploads), the page and its menu entry are missing.
	plain := newAdminFixture(t).browser(t, "alpha.test")
	plain.signIn()
	if rec := plain.do("GET", "/admin/upload", nil); rec.Code != http.StatusNotFound {
		t.Errorf("upload not available: %d", rec.Code)
	}
}

// Tags suggested by AI for an uploaded photo (F-27, F-39): optional, pending until they are
// reviewed, and without any effect on the photo when the AI fails (F-29).
func TestAdminUploadSuggestions(t *testing.T) {
	ctx := context.Background()
	model := &memory.TagSuggester{Result: app.Suggestions{Provider: "p", Model: "m", Tags: []app.SuggestedTag{
		{Label: "mer", Confidence: 0.9}, {Label: "Brume", Confidence: 0.8}, {Label: "nuit", Confidence: 0.7}}}}
	repo := &memory.TagSuggestionRepository{}
	f := newUploadFixture(t, func(o *Options) {
		o.API.SuggestTags = &app.SuggestForPhoto{Suggest: app.SuggestTags{Suggester: model, Timeout: 50 * time.Millisecond},
			Record: app.RecordSuggestions{Gallery: o.Gallery, Suggestions: repo, IDs: &memory.IDGenerator{}, Clock: o.Admin.Auth.Clock}}
	})
	photo := func(id domain.PhotoID, pid domain.PortfolioID, slug string) domain.Photo {
		p := domain.Photo{ID: id, PortfolioID: pid, Slug: slug, Title: slug, Status: domain.PhotoPublished, Width: 6000, Height: 4000,
			SourceHash: "sha256:" + slug, WebKeyPrefix: string(pid) + "/" + slug, Technical: domain.TechnicalData{FocalMM: 25}}
		if err := f.gallery.Photos.Save(ctx, p); err != nil {
			t.Fatal(err)
		}
		return p
	}
	lake, foreign := photo("ai-lake", f.alpha.ID, "ai-lake"), photo("ai-foreign", "p-beta", "ai-foreign")
	b := f.browser(t, "alpha.test")
	csrf := b.signIn()
	if page := b.do("GET", "/admin/upload", nil).Body.String(); !strings.Contains(page, `name="suggest" checked`) {
		t.Error("the page must offer the suggestions")
	}
	ask := func(id domain.PhotoID, image []byte) (int, string) {
		rec := b.uploadWith("/admin/upload/suggest", map[string]string{"csrf": csrf, "payload": fmt.Sprintf(`{"photo":%q}`, id)}, image)
		return rec.Code, rec.Body.String()
	}
	copy1200 := memory.JPEG(1200, 800)

	if code, body := ask(lake.ID, copy1200); code != http.StatusOK || !strings.Contains(body, `"suggested":3`) {
		t.Fatalf("suggestions: %d %s", code, body)
	}
	if !bytes.Equal(model.Last.Image, copy1200) || model.Last.FocalMM != 25 || model.Last.Locale != f.alpha.Settings.Locale {
		t.Errorf("request: %+v", model.Last)
	}
	if list, err := repo.ListPending(ctx, f.alpha.ID); err != nil || len(list) != 3 {
		t.Errorf("pending: %+v %v", list, err)
	}
	if tags, err := f.gallery.Photos.TagsOf(ctx, f.alpha.ID, []domain.PhotoID{lake.ID}); err != nil || len(tags[lake.ID]) != 0 {
		t.Errorf("a suggested tag was published: %+v %v", tags, err)
	}

	// Nothing leaves for the AI if the copy is not one, or if the photo belongs to another site.
	calls := model.Calls
	for name, c := range map[string]struct {
		id    domain.PhotoID
		image []byte
		code  int
	}{
		"photo of another portfolio": {foreign.ID, copy1200, http.StatusNotFound},
		"full definition":            {lake.ID, memory.JPEG(6000, 4000), http.StatusUnprocessableEntity},
		"not a JPEG":                 {lake.ID, []byte("GIF89a"), http.StatusUnprocessableEntity},
		"no file":                    {lake.ID, nil, http.StatusUnprocessableEntity},
		"metadata":                   {lake.ID, append([]byte("\xff\xd8\xff\xe1\x00\x0aExif\x00\x00II"), copy1200[2:]...), http.StatusUnprocessableEntity},
	} {
		if code, body := ask(c.id, c.image); code != c.code {
			t.Errorf("%s: %d %s, want %d", name, code, body, c.code)
		}
	}
	if model.Calls != calls {
		t.Error("a refused copy was sent to the AI")
	}

	// An outage or a slow answer: an error for this page only, the photo stays online.
	model.Err = errors.New("boom")
	if code, _ := ask(lake.ID, copy1200); code != http.StatusBadGateway {
		t.Errorf("outage: %d", code)
	}
	model.Err, model.Delay = nil, func(ctx context.Context) error { <-ctx.Done(); return ctx.Err() }
	if code, _ := ask(lake.ID, copy1200); code != http.StatusBadGateway {
		t.Errorf("too slow: %d", code)
	}
	if p, err := f.gallery.Photos.FindByID(ctx, f.alpha.ID, lake.ID); err != nil || p.Status != domain.PhotoPublished {
		t.Errorf("photo after the outage: %+v %v", p, err)
	}

	// Without a session or the form token.
	if rec := b.uploadWith("/admin/upload/suggest", map[string]string{"csrf": "wrong", "payload": `{"photo":"ai-lake"}`}, copy1200); rec.Code != http.StatusForbidden {
		t.Errorf("without the form token: %d", rec.Code)
	}

	// Without an AI on the server: no option on the page, no route.
	plain := newUploadFixture(t).browser(t, "alpha.test")
	csrf = plain.signIn()
	if page := plain.do("GET", "/admin/upload", nil).Body.String(); strings.Contains(page, `name="suggest"`) {
		t.Error("the page offers suggestions without an AI")
	}
	if rec := plain.uploadWith("/admin/upload/suggest", map[string]string{"csrf": csrf, "payload": `{"photo":"x"}`}, copy1200); rec.Code != http.StatusNotFound {
		t.Errorf("route without an AI: %d", rec.Code)
	}
}
