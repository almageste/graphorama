package web

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/almageste/graphorama/internal/app"
	"github.com/almageste/graphorama/internal/app/memory"
	"github.com/almageste/graphorama/internal/domain"
)

// redoImages gives plain files of a 900 × 600 px photo.
type redoImages struct{}

func (redoImages) Process([]byte, app.ProcessOptions) (app.Renditions, error) {
	p := domain.Photo{Width: 900, Height: 600}
	r := app.Renditions{Width: 900, Height: 600, Web: map[int][]byte{}}
	for _, w := range domain.WebWidths {
		r.Web[w] = memory.JPEG(p.DisplayWidth(w), p.HeightFor(w))
	}
	return r, nil
}

func TestAdminRedoWebFiles(t *testing.T) {
	ctx := context.Background()
	f := newAdminFixture(t)
	b := f.browser(t, "alpha.test")
	csrf := b.signIn()
	page := func() string { return b.do("GET", "/admin/settings", nil).Body.String() }
	if strings.Contains(page(), `id="redo"`) {
		t.Error("section shown without any photo")
	}
	add := func(pid domain.PortfolioID, slug, clean string) {
		t.Helper()
		if err := f.gallery.Photos.Save(ctx, domain.Photo{ID: domain.PhotoID(slug), PortfolioID: pid, SourceHash: slug, Slug: slug, Title: slug,
			Width: 900, Height: 600, WebKeyPrefix: string(pid) + "/" + slug, CleanKey: clean, Status: domain.PhotoHidden}); err != nil {
			t.Fatal(err)
		}
	}
	add(f.alpha.ID, "old", "")
	if body := page(); !strings.Contains(body, "1 photo n&#39;a pas de copie privée") || !strings.Contains(body, `disabled>Appliquer le filigrane`) {
		t.Error("photo without a copy: missing from the page, or button enabled")
	}
	_ = f.printFiles.Put(ctx, "p-alpha/c/clean.jpg", []byte("clean"), app.PutOptions{})
	add(f.alpha.ID, "lac", "p-alpha/c/clean.jpg")
	add("p-beta", "other", "p-beta/c/clean.jpg")
	if body := page(); !strings.Contains(body, "1 photo peut recevoir") || !strings.Contains(body, `type="submit">Appliquer le filigrane`) {
		t.Error("photo ready: missing from the page, or button disabled")
	}
	if rec := b.do("POST", "/admin/redo", url.Values{"csrf": {"fake"}}); rec.Code != http.StatusForbidden {
		t.Errorf("CSRF: %d", rec.Code)
	}
	if rec := b.do("POST", "/admin/redo", url.Values{"csrf": {csrf}}); rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/admin/settings#redo" {
		t.Errorf("start: %d", rec.Code)
	}
	if !strings.Contains(page(), "Terminé le 19 décembre 2026") {
		t.Error("result missing")
	}
	if p, _ := f.gallery.Photos.FindByID(ctx, f.alpha.ID, "lac"); p.WebKeyPrefix == "p-alpha/lac" || p.Status != domain.PhotoHidden {
		t.Errorf("not made again: %+v", p)
	}
	if p, _ := f.gallery.Photos.FindByID(ctx, "p-beta", "other"); p.WebKeyPrefix != "p-beta/other" {
		t.Error("photo of another portfolio changed")
	}
}
