package web

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/almageste/graphorama/internal/app"
	"github.com/almageste/graphorama/internal/domain"
)

// seedPhotos puts two series and two photos in alpha, one photo in beta.
func (f *adminFixture) seedPhotos(t *testing.T) {
	t.Helper()
	ctx := context.Background()
	now := f.clock.Now()
	for i, title := range []string{"Alpes", "Forêts"} {
		se, _ := domain.NewSeries(domain.Series{ID: domain.SeriesID("s-" + domain.Slugify(title)), PortfolioID: f.alpha.ID, Slug: domain.Slugify(title), Title: title, Position: i})
		if err := f.gallery.Series.Save(ctx, se); err != nil {
			t.Fatal(err)
		}
	}
	lac, _ := domain.NewTag("t-lac", f.alpha.ID, "Lac")
	_ = f.gallery.Tags.Save(ctx, lac)
	for _, p := range []domain.Photo{
		{ID: "ph-lac", PortfolioID: f.alpha.ID, SourceHash: "h1", Slug: "lac-d-automne", Title: "Lac d'automne", Width: 1200, Height: 800,
			WebKeyPrefix: "alpha/lac", PrintKey: "alpha/lac-print.jpg", Status: domain.PhotoPublished,
			Series: []domain.SeriesMembership{{SeriesID: "s-alpes", Position: 0}}, CreatedAt: now, UpdatedAt: now},
		{ID: "ph-givre", PortfolioID: f.alpha.ID, SourceHash: "h2", Slug: "premier-givre", Title: "First frost", Width: 800, Height: 1200,
			WebKeyPrefix: "alpha/givre", Status: domain.PhotoHidden, CreatedAt: now, UpdatedAt: now},
		{ID: "ph-beta", PortfolioID: "p-beta", SourceHash: "h3", Slug: "other", Title: "Photo de beta", Width: 10, Height: 10,
			WebKeyPrefix: "beta/x", Status: domain.PhotoPublished, CreatedAt: now, UpdatedAt: now},
	} {
		if err := f.gallery.Photos.Save(ctx, p); err != nil {
			t.Fatal(err)
		}
	}
	_ = f.gallery.Photos.SetTags(ctx, f.alpha.ID, "ph-lac", []domain.TagID{"t-lac"})
	for _, w := range domain.WebWidths {
		_ = f.webFiles.Put(ctx, domain.WebKey("alpha/lac", w), []byte("jpeg"), app.PutOptions{})
	}
	_ = f.printFiles.Put(ctx, "alpha/lac-print.jpg", []byte("print"), app.PutOptions{})
}

func TestAdminPhotoList(t *testing.T) {
	f := newAdminFixture(t)
	f.seedPhotos(t)
	b := f.browser(t, "alpha.test")
	b.signIn()
	body := b.do("GET", "/admin/photos", nil).Body.String()
	for _, want := range []string{"Lac d&#39;automne", "First frost", "Publiée", "Masquée", "Publiées", "Masquées", "Alpes", "Lac", `href="/admin/photos/ph-lac"`, "https://cdn.test/alpha/lac/480.jpg"} {
		if !strings.Contains(body, want) {
			t.Errorf("list: missing %q", want)
		}
	}
	if strings.Contains(body, "Photo de beta") {
		t.Error("the list shows a photo of another portfolio")
	}
	body = b.do("GET", "/admin/photos?status=hidden", nil).Body.String()
	if strings.Contains(body, "Lac d&#39;automne") || !strings.Contains(body, "First frost") {
		t.Error("“hidden” filter has no effect")
	}
	if rec := b.do("GET", "/admin/photos/ph-beta", nil); rec.Code != http.StatusNotFound {
		t.Errorf("photo of another portfolio: %d", rec.Code)
	}
}

func TestAdminPhotoEdit(t *testing.T) {
	f := newAdminFixture(t)
	f.seedPhotos(t)
	b := f.browser(t, "alpha.test")
	csrf := b.signIn()
	ctx := context.Background()

	body := b.do("GET", "/admin/photos/ph-lac", nil).Body.String()
	for _, want := range []string{`value="Lac d&#39;automne"`, `value="Lac"`, `value="alpes" checked`, `value="published" checked`, "Fichier d&#39;impression privé disponible"} {
		if !strings.Contains(body, want) {
			t.Errorf("page: missing %q", want)
		}
	}

	form := url.Values{
		"csrf": {csrf}, "title": {"Lac en automne"}, "caption": {"Brume sur **le lac**."}, "tags": {"Lac, Brume ; Automne"},
		"series": {"alpes", "forets"}, "status": {"hidden"}, "featured": {"1"}, "position": {"3"},
	}
	rec := b.do("POST", "/admin/photos/ph-lac", form)
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/admin/photos/ph-lac?ok=saved" {
		t.Fatalf("save: %d %s", rec.Code, rec.Body)
	}
	p, _ := f.gallery.Photos.FindByID(ctx, f.alpha.ID, "ph-lac")
	if p.Title != "Lac en automne" || p.CaptionMD != "Brume sur **le lac**." || p.Status != domain.PhotoHidden || !p.Featured || p.Position != 3 || len(p.Series) != 2 {
		t.Errorf("photo saved: %+v", p)
	}
	tags, _ := f.gallery.Photos.TagsOf(ctx, f.alpha.ID, []domain.PhotoID{"ph-lac"})
	if len(tags["ph-lac"]) != 3 {
		t.Errorf("tags: %+v", tags["ph-lac"])
	}
	if !strings.Contains(b.do("GET", "/admin/photos/ph-lac?ok=saved", nil).Body.String(), "Modifications enregistrées.") {
		t.Error("missing confirmation")
	}
	// Hidden: the public page no longer exists.
	if rec := b.do("GET", "/photos/lac-d-automne", nil); rec.Code != http.StatusNotFound {
		t.Errorf("hidden photo still public: %d", rec.Code)
	}

	// Unticking all the series removes them.
	form.Del("series")
	b.do("POST", "/admin/photos/ph-lac", form)
	if p, _ := f.gallery.Photos.FindByID(ctx, f.alpha.ID, "ph-lac"); len(p.Series) != 0 {
		t.Errorf("series not removed: %+v", p.Series)
	}
}

func TestAdminPhotoEditErrors(t *testing.T) {
	f := newAdminFixture(t)
	f.seedPhotos(t)
	b := f.browser(t, "alpha.test")
	csrf := b.signIn()
	base := func() url.Values {
		return url.Values{"csrf": {csrf}, "title": {"Lac"}, "status": {"published"}, "position": {"0"}}
	}
	cases := []struct {
		name string
		edit func(url.Values)
		want string
	}{
		{"empty title", func(v url.Values) { v.Set("title", "  ") }, "Le titre est obligatoire."},
		{"negative rank", func(v url.Values) { v.Set("position", "-1") }, "Le rang doit être un entier"},
		{"non-numeric rank", func(v url.Values) { v.Set("position", "two") }, "Le rang doit être un nombre entier."},
		{"unknown status", func(v url.Values) { v.Set("status", "public") }, "État de publication inconnu."},
		{"series that does not exist", func(v url.Values) { v.Set("series", "unknown") }, "Une des séries cochées n&#39;existe plus"},
		{"tag without a letter", func(v url.Values) { v.Set("tags", "!!!") }, "Un tag doit contenir"},
		{"control character", func(v url.Values) { v.Set("title", "Lac\u202e") }, "caractère invisible"},
		{"zero-width space in a tag", func(v url.Values) { v.Set("tags", "a\u200bb") }, "caractère invisible"},
		{"title too long", func(v url.Values) { v.Set("title", strings.Repeat("a", domain.MaxPhotoTitle+1)) }, "Texte trop long"},
		{"tag too long", func(v url.Values) { v.Set("tags", strings.Repeat("a", domain.MaxTagLabel+1)) }, "Texte trop long"},
		{"too many tags", func(v url.Values) {
			var tags []string
			for i := range domain.MaxPhotoTags + 1 {
				tags = append(tags, fmt.Sprintf("tag %d", i))
			}
			v.Set("tags", strings.Join(tags, ", "))
		}, "Texte trop long"},
	}
	for _, c := range cases {
		form := base()
		c.edit(form)
		rec := b.do("POST", "/admin/photos/ph-lac", form)
		if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), c.want) {
			t.Errorf("%s: %d", c.name, rec.Code)
		}
	}
	if p, _ := f.gallery.Photos.FindByID(context.Background(), f.alpha.ID, "ph-lac"); p.Title != "Lac d'automne" {
		t.Errorf("photo changed despite the errors: %q", p.Title)
	}
	if rec := b.do("POST", "/admin/photos/ph-lac", url.Values{"title": {"Without token"}}); rec.Code != http.StatusForbidden {
		t.Errorf("without CSRF token: %d", rec.Code)
	}
}

func TestAdminPhotoDelete(t *testing.T) {
	f := newAdminFixture(t)
	f.seedPhotos(t)
	b := f.browser(t, "alpha.test")
	csrf := b.signIn()
	ctx := context.Background()
	if body := b.do("GET", "/admin/photos/ph-lac/delete", nil).Body.String(); !strings.Contains(body, "Supprimer définitivement") || !strings.Contains(body, "fichier d&#39;impression") {
		t.Fatal("incomplete confirmation page")
	}
	rec := b.do("POST", "/admin/photos/ph-lac/delete", url.Values{"csrf": {csrf}})
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/admin/photos?ok=deleted" {
		t.Fatalf("deletion: %d", rec.Code)
	}
	if _, err := f.gallery.Photos.FindByID(ctx, f.alpha.ID, "ph-lac"); err == nil {
		t.Error("photo still in the database")
	}
	if ok, _ := f.printFiles.Exists(ctx, "alpha/lac-print.jpg"); ok {
		t.Error("print file left behind")
	}
	if ok, _ := f.webFiles.Exists(ctx, "alpha/lac/1200.jpg"); ok {
		t.Error("web size left behind")
	}
	if rec := b.do("POST", "/admin/photos/ph-beta/delete", url.Values{"csrf": {csrf}}); rec.Code != http.StatusNotFound {
		t.Errorf("deletion of a photo of beta: %d", rec.Code)
	}
}

// F-31: a page opened before a CLI push does not replace its values without saying so.
func TestAdminPhotoEditOverwriteWarning(t *testing.T) {
	f := newAdminFixture(t)
	f.seedPhotos(t)
	b := f.browser(t, "alpha.test")
	csrf := b.signIn()
	ctx := context.Background()

	if body := b.do("GET", "/admin/photos/ph-lac", nil).Body.String(); !strings.Contains(body, `name="revision" value="0"`) {
		t.Fatal("the page does not carry its revision")
	}
	// While the page is open, a push changes the title.
	p, _ := f.gallery.Photos.FindByID(ctx, f.alpha.ID, "ph-lac")
	p.Title, p.Revision, p.PushRevision = "Lac au matin", 1, 1
	if err := f.gallery.Photos.Save(ctx, p); err != nil {
		t.Fatal(err)
	}
	form := url.Values{
		"csrf": {csrf}, "revision": {"0"}, "title": {"Lac en automne"}, "caption": {""}, "tags": {"Lac"},
		"series": {"alpes"}, "status": {"published"}, "position": {"0"},
	}
	rec := b.do("POST", "/admin/photos/ph-lac", form)
	body := rec.Body.String()
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("saving on a stale page: %d", rec.Code)
	}
	for _, want := range []string{"modifiée ailleurs", "<dt>Titre</dt>", "Lac au matin", "Lac en automne", `name="revision" value="1"`, "Remplacer et enregistrer"} {
		if !strings.Contains(body, want) {
			t.Errorf("warning: missing %q", want)
		}
	}
	if p, _ := f.gallery.Photos.FindByID(ctx, f.alpha.ID, "ph-lac"); p.Title != "Lac au matin" {
		t.Fatalf("title replaced without confirmation: %q", p.Title)
	}
	// Confirming sends back the announced revision.
	form.Set("revision", "1")
	if rec := b.do("POST", "/admin/photos/ph-lac", form); rec.Code != http.StatusSeeOther {
		t.Fatalf("confirmation: %d %s", rec.Code, rec.Body)
	}
	if p, _ := f.gallery.Photos.FindByID(ctx, f.alpha.ID, "ph-lac"); p.Title != "Lac en automne" || p.Revision != 2 {
		t.Errorf("after confirmation: %q revision %d", p.Title, p.Revision)
	}
}

// The page of a photo tells where its original is (F-87); the site never does.
func TestAdminPhotoSource(t *testing.T) {
	f := newAdminFixture(t)
	f.seedPhotos(t)
	b := f.browser(t, "alpha.test")
	b.signIn()
	if body := b.do("GET", "/admin/photos/ph-lac", nil).Body.String(); !strings.Contains(body, "Non enregistré") {
		t.Error("photo without a record: nothing is said")
	}
	ctx := context.Background()
	src := &app.Sources{Gallery: app.Gallery{Photos: f.gallery.Photos, Series: f.gallery.Series, Tags: f.gallery.Tags}, Sources: f.gallery.Sources, Clock: f.clock}
	if _, err := src.SaveMaster(ctx, f.alpha.ID, "m1", "Disque <2>"); err != nil {
		t.Fatal(err)
	}
	digest := func(c string) string { return "sha256:" + strings.Repeat(c, 64) }
	if err := src.Record(ctx, f.alpha.ID, "ph-lac", domain.PhotoSource{ExportDigest: digest("a"), OriginalDigest: digest("b"), Locations: []domain.SourceLocation{
		{Kind: domain.SourceOriginal, Master: "m1", Path: "Alpes/P1410777.RW2"},
		{Kind: domain.SourceExport, Path: "/home/lou/exports/lac-final.jpg"},
	}}); err != nil {
		t.Fatal(err)
	}
	body := b.do("GET", "/admin/photos/ph-lac", nil).Body.String()
	for _, want := range []string{"Où est l&#39;original", "Disque &lt;2&gt;", "Alpes/P1410777.RW2", "Hors des dossiers maîtres", "/home/lou/exports/lac-final.jpg"} {
		if !strings.Contains(body, want) {
			t.Errorf("missing %q", want)
		}
	}
	visitor := f.browser(t, "alpha.test")
	for _, page := range []string{"/", "/photos/lac-d-automne", "/feed.xml", "/sitemap.xml"} {
		body := visitor.do("GET", page, nil).Body.String()
		for _, secret := range []string{"P1410777", "lac-final", "/home/lou", "Disque"} {
			if strings.Contains(body, secret) {
				t.Errorf("%s shows %q", page, secret)
			}
		}
	}
}
