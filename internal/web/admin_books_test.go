package web

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/almageste/graphorama/internal/app"
	"github.com/almageste/graphorama/internal/app/memory"
	"github.com/almageste/graphorama/internal/domain"
)

func TestAdminBooks(t *testing.T) {
	ctx := context.Background()
	f := newUploadFixture(t)
	b := f.browser(t, "alpha.test")
	csrf := b.signIn()
	page := func(path string) string { return b.do("GET", path, nil).Body.String() }

	if body := page("/admin/books"); !strings.Contains(body, "Pas encore de livre") || !strings.Contains(body, `href="/admin/books"`) {
		t.Error("empty list expected, with its menu entry")
	}
	if rec := b.do("POST", "/admin/books", url.Values{"csrf": {csrf}, "title": {"Nord <b>"}, "label": {"Rigide"}, "price": {"abc"}}); rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), "Nord &lt;b&gt;") {
		t.Errorf("wrong price: %d", rec.Code)
	}
	rec := b.do("POST", "/admin/books", url.Values{"csrf": {csrf}, "title": {"Nord"}, "label": {"Rigide, 21 × 28 cm"}, "price": {"45,50"}})
	path, _, _ := strings.Cut(rec.Header().Get("Location"), "?")
	if rec.Code != http.StatusSeeOther || !strings.HasPrefix(path, "/admin/books/") {
		t.Fatalf("creation: %d %s", rec.Code, rec.Body)
	}
	if body := page(path); !strings.Contains(body, `<option value="manual" selected>`) || !strings.Contains(body, `name="provider_ref"`) {
		t.Error("choice of the lab missing")
	}
	first := b.do("GET", path, nil)
	if first.Code != http.StatusOK || !strings.Contains(first.Header().Get("Content-Security-Policy"), "connect-src 'self'") || !strings.Contains(first.Body.String(), `value="45,50"`) {
		t.Fatalf("page: %d %s", first.Code, first.Header())
	}
	details := url.Values{"csrf": {csrf}, "title": {"Nord"}, "label": {"Rigide, 21 × 28 cm"}, "price": {"45"}, "description": {"Un texte"}, "published": {"1"}}
	// F-79: the series of the book.
	if err := f.gallery.Series.Save(ctx, domain.Series{ID: "s-nord", PortfolioID: f.alpha.ID, Slug: "nord", Title: "Côte <nord>"}); err != nil {
		t.Fatal(err)
	}
	for id, code := range map[string]int{"gone": http.StatusUnprocessableEntity, "s-nord": http.StatusSeeOther} {
		if rec := b.do("POST", path, url.Values{"csrf": {csrf}, "title": {"Nord"}, "label": {"Rigide, 21 × 28 cm"}, "price": {"45"}, "series": {id}}); rec.Code != code {
			t.Errorf("series %s: %d", id, rec.Code)
		}
	}
	if !strings.Contains(page(path), `<option value="s-nord" selected>Côte &lt;nord&gt;</option>`) {
		t.Error("the series of the book is not selected")
	}
	lab := url.Values{"csrf": {csrf}, "title": {"Nord"}, "label": {"Souple"}, "price": {"45"}, "for_sale": {"1"}, "provider": {"gelato"}, "provider_ref": {"book_200"}}
	if rec := b.do("POST", path, lab); rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), `<option value="gelato" selected>`) ||
		!strings.Contains(rec.Body.String(), `value="book_200"`) {
		t.Errorf("printed by a lab without a PDF: %d", rec.Code)
	}
	if rec := b.do("POST", path, details); rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), "Un texte") {
		t.Errorf("published without a picture: %d", rec.Code)
	}

	// A picture, as the script sends it.
	call := func(action, body string, out any) int {
		rec := b.do("POST", path+"/"+action, payload(csrf, body))
		if err := json.Unmarshal(rec.Body.Bytes(), out); err != nil {
			t.Fatalf("%s: %d %s", action, rec.Code, rec.Body)
		}
		return rec.Code
	}
	var keys []string
	for range 2 {
		var plan struct {
			Prefix string                      `json:"web_key_prefix"`
			Web    map[string]app.SignedUpload `json:"web"`
		}
		if call("presign", `{}`, &plan); len(plan.Web) != len(domain.WebWidths) {
			t.Fatalf("presign: %+v", plan)
		}
		for w := range plan.Web {
			_ = f.webFiles.Put(ctx, plan.Prefix+"/"+w+".jpg", memory.JPEG(480, 360), app.PutOptions{})
		}
		var out map[string]any
		if code := call("picture", `{"web_key_prefix":"`+plan.Prefix+`","width":1000,"height":750}`, &out); code != http.StatusOK {
			t.Fatalf("picture: %d %v", code, out)
		}
		keys = append(keys, plan.Prefix)
	}
	id := domain.BookID(strings.TrimPrefix(path, "/admin/books/"))
	repo := f.gallery.Books
	book, _ := repo.FindByID(ctx, f.alpha.ID, id)
	second := book.Pictures[1].WebKeyPrefix
	if rec := b.do("POST", path+"/cover", url.Values{"csrf": {csrf}, "picture": {second}}); rec.Code != http.StatusSeeOther {
		t.Errorf("cover: %d", rec.Code)
	}
	if book, _ = repo.FindByID(ctx, f.alpha.ID, id); book.Pictures[0].WebKeyPrefix != second {
		t.Error("cover not changed")
	}
	if rec := b.do("POST", path+"/remove-picture", url.Values{"csrf": {csrf}, "picture": {keys[0]}}); rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), "n&#39;est plus dans le livre") {
		t.Errorf("unknown picture: %d", rec.Code)
	}

	// The PDF.
	var file struct {
		Key  string           `json:"key"`
		File app.SignedUpload `json:"file"`
	}
	call("presign", `{"file":true}`, &file)
	if file.File.Headers["Content-Type"] != "application/pdf" || !strings.HasPrefix(file.Key, "uploads/p-alpha/") {
		t.Fatalf("presign of the PDF: %+v", file)
	}
	_ = f.printFiles.Put(ctx, file.Key, []byte("not a PDF"), app.PutOptions{})
	var out struct {
		Message string `json:"message"`
		Pages   int    `json:"pages"`
	}
	if code := call("file", `{"key":"`+file.Key+`","name":"nord.pdf"}`, &out); code != http.StatusUnprocessableEntity || !strings.Contains(out.Message, "PDF/X-4") {
		t.Errorf("damaged PDF: %d %+v", code, out)
	}
	call("presign", `{"file":true}`, &file)
	_ = f.printFiles.Put(ctx, file.Key, memory.PDF(62), app.PutOptions{})
	if code := call("file", `{"key":"`+file.Key+`","name":"nord.pdf"}`, &out); code != http.StatusOK || out.Pages != 62 {
		t.Errorf("PDF: %d %+v", code, out)
	}
	if body := page(path); !strings.Contains(body, "nord.pdf") || !strings.Contains(body, "62 pages") || strings.Contains(body, "/book.pdf") {
		t.Error("the page must show the name and the pages of the PDF, never its key")
	}
	if rec := b.do("GET", path+"/file", nil); rec.Code != http.StatusSeeOther || !strings.Contains(rec.Header().Get("Location"), "expires-in=900") {
		t.Errorf("download: %d %s", rec.Code, rec.Header())
	}
	details.Set("for_sale", "1")
	if rec := b.do("POST", path, details); rec.Code != http.StatusSeeOther {
		t.Errorf("publication: %d", rec.Code)
	}
	if body := page("/admin/books"); !strings.Contains(body, "Sur le site") || !strings.Contains(body, "En vente") || !strings.Contains(body, "62 pages") {
		t.Error("state missing from the list")
	}
	if strings.Contains(page("/admin/products"), "21 × 28 cm") || strings.Contains(page("/admin/products"), `<option value="book"`) {
		t.Error("a book has its own page, it must not appear among the products")
	}
	if rec := b.do("POST", path+"/remove-file", url.Values{"csrf": {csrf}}); rec.Code != http.StatusSeeOther {
		t.Errorf("removal of the PDF: %d", rec.Code)
	}
	if rec := b.do("GET", path+"/file", nil); rec.Code != http.StatusNotFound {
		t.Errorf("PDF removed: %d", rec.Code)
	}
	if rec := b.do("POST", path+"/delete", url.Values{"csrf": {csrf}}); rec.Code != http.StatusSeeOther {
		t.Errorf("deletion: %d", rec.Code)
	}
	if rec := b.do("GET", path, nil); rec.Code != http.StatusNotFound {
		t.Errorf("deleted book: %d", rec.Code)
	}
}

// F-51, S-03: the books of another portfolio do not exist, and nothing works without the form key.
func TestAdminBooksAreProtected(t *testing.T) {
	ctx := context.Background()
	f := newUploadFixture(t)
	other, err := domain.NewBook(domain.Book{ID: "bk-beta", PortfolioID: "p-beta", Slug: "secret", Title: "Secret",
		File:    domain.BookFile{Key: "p-beta/1/book.pdf", Pages: 3, Bytes: 9},
		Product: domain.Product{ID: "pr-beta", Label: "Rigide", PriceCents: 100}, CreatedAt: time.Unix(0, 0), UpdatedAt: time.Unix(0, 0)})
	if err != nil {
		t.Fatal(err)
	}
	if err := f.gallery.Books.Save(ctx, other); err != nil {
		t.Fatal(err)
	}
	b := f.browser(t, "alpha.test")
	csrf := b.signIn()
	if strings.Contains(b.do("GET", "/admin/books", nil).Body.String(), "Secret") {
		t.Error("book of another portfolio listed")
	}
	form := url.Values{"csrf": {csrf}, "title": {"Volé"}, "label": {"x"}, "price": {"1"}, "picture": {"x"}, "payload": {`{"key":"uploads/p-alpha/1/book.pdf","web_key_prefix":"uploads/p-alpha/1"}`}}
	for _, action := range []string{"", "/delete", "/cover", "/remove-picture", "/remove-file", "/picture", "/file"} {
		if rec := b.do("POST", "/admin/books/bk-beta"+action, form); rec.Code != http.StatusNotFound {
			t.Errorf("POST %s: %d", action, rec.Code)
		}
		if rec := b.do("POST", "/admin/books/bk-beta"+action, url.Values{"title": {"x"}}); rec.Code != http.StatusForbidden {
			t.Errorf("POST %s without the form key: %d", action, rec.Code)
		}
	}
	for _, path := range []string{"/admin/books/bk-beta", "/admin/books/bk-beta/file"} {
		if rec := b.do("GET", path, nil); rec.Code != http.StatusNotFound {
			t.Errorf("GET %s: %d", path, rec.Code)
		}
	}
	if x, err := f.gallery.Books.FindByID(ctx, "p-beta", "bk-beta"); err != nil || x.Title != "Secret" || x.File.Key == "" {
		t.Errorf("book of another portfolio changed: %+v, %v", x, err)
	}
}

// signedBooks is a private folder whose links are always valid.
type signedBooks struct{ *memory.PrivateFileStore }

func (signedBooks) Verify(_, _, signature string) bool { return signature == "ok" }

func TestBookFileRoutes(t *testing.T) {
	recv := anyReceiver{got: map[string]string{}}
	files := signedBooks{&memory.PrivateFileStore{}}
	f := newAdminFixture(t, func(o *Options) {
		o.Uploads = map[string]UploadReceiver{"web": recv, "print": recv}
		o.PrivateFiles = files
	})
	for _, c := range []struct {
		target, contentType string
		want                int
	}{
		{"/uploads/print/p1/x/book.pdf?signature=ok", "application/pdf", http.StatusOK},
		// The public folder never receives the PDF of a book (S-01).
		{"/uploads/web/p1/x/book.pdf?signature=ok", "application/pdf", http.StatusUnsupportedMediaType},
		{"/uploads/print/p1/x/page.html?signature=ok", "application/pdf", http.StatusUnsupportedMediaType},
		{"/uploads/print/p1/x/book.pdf?signature=ok", "image/jpeg", http.StatusUnsupportedMediaType},
	} {
		r := httptest.NewRequest(http.MethodPut, c.target, strings.NewReader("%PDF"))
		r.Header.Set("Content-Type", c.contentType)
		w := httptest.NewRecorder()
		f.handler.ServeHTTP(w, r)
		if w.Code != c.want {
			t.Errorf("PUT %s (%s): %d, want %d", c.target, c.contentType, w.Code, c.want)
		}
	}
	pdf := string(memory.PDF(3))
	_ = files.Put(context.Background(), "p1/x/book.pdf", []byte(pdf), app.PutOptions{})
	get := func(target string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		f.handler.ServeHTTP(w, httptest.NewRequest(http.MethodGet, target, nil))
		return w
	}
	w := get("/files/p1/x/book.pdf?signature=ok")
	if h := w.Header(); w.Code != http.StatusOK || w.Body.String() != pdf || h.Get("Content-Type") != "application/pdf" ||
		!strings.HasPrefix(h.Get("Content-Disposition"), "attachment") || !strings.Contains(h.Get("Cache-Control"), "no-store") {
		t.Errorf("download: %d %v", w.Code, h)
	}
	if w := get("/files/p1/x/book.pdf?signature=bad"); w.Code != http.StatusForbidden {
		t.Errorf("wrong signature: %d", w.Code)
	}
	if w := get("/files/p1/none/book.pdf?signature=ok"); w.Code != http.StatusNotFound {
		t.Errorf("missing file: %d", w.Code)
	}
	if w := get("/media/p1/x/book.pdf"); w.Code != http.StatusNotFound {
		t.Errorf("PDF in the public folder: %d", w.Code)
	}
}
