package web

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/almageste/graphorama/internal/domain"
)

func TestAdminSeriesList(t *testing.T) {
	f := newAdminFixture(t)
	f.seedPhotos(t)
	b := f.browser(t, "alpha.test")
	csrf := b.signIn()
	ctx := context.Background()

	body := b.do("GET", "/admin/series", nil).Body.String()
	for _, want := range []string{"Alpes", "Forêts", `href="/admin/series/s-alpes"`, "1 en ligne", `href="/admin/series"`, `href="/admin/tags"`} {
		if !strings.Contains(body, want) {
			t.Errorf("list: missing %q", want)
		}
	}
	// Create, with the address taken from the title, at the end of the list.
	rec := b.do("POST", "/admin/series", url.Values{"csrf": {csrf}, "title": {"Bords de mer"}, "description": {"Des *vagues*."}})
	if rec.Code != http.StatusSeeOther || !strings.HasPrefix(rec.Header().Get("Location"), "/admin/series/") {
		t.Fatalf("creation: %d %s", rec.Code, rec.Body)
	}
	created, err := f.gallery.Series.FindBySlug(ctx, f.alpha.ID, "bords-de-mer")
	if err != nil || created.Position != 2 || created.DescriptionMD != "Des *vagues*." {
		t.Fatalf("series created: %+v %v", created, err)
	}
	// Address already taken: message, and the input is kept.
	rec = b.do("POST", "/admin/series", url.Values{"csrf": {csrf}, "title": {"Alpes encore"}, "slug": {"alpes"}})
	if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), "porte déjà cette adresse") || !strings.Contains(rec.Body.String(), `value="Alpes encore"`) {
		t.Errorf("duplicate: %d", rec.Code)
	}
	rec = b.do("POST", "/admin/series", url.Values{"csrf": {csrf}, "title": {"  "}})
	if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), "titre est obligatoire") {
		t.Errorf("empty title: %d", rec.Code)
	}
	// Move “Bords de mer” up: it goes before “Forêts”.
	if rec := b.do("POST", "/admin/series/"+string(created.ID)+"/move", url.Values{"csrf": {csrf}, "direction": {"up"}}); rec.Code != http.StatusSeeOther {
		t.Fatalf("move: %d", rec.Code)
	}
	all, _ := f.gallery.Series.List(ctx, f.alpha.ID)
	var order []string
	for _, s := range all {
		order = append(order, s.Slug)
	}
	if strings.Join(order, ",") != "alpes,bords-de-mer,forets" {
		t.Errorf("order: %v", order)
	}
}

func TestAdminSeriesEdit(t *testing.T) {
	f := newAdminFixture(t)
	f.seedPhotos(t)
	b := f.browser(t, "alpha.test")
	csrf := b.signIn()
	ctx := context.Background()
	// Two photos in “Alpes”: lac (rank 0) then givre (rank 1).
	givre, _ := f.gallery.Photos.FindByID(ctx, f.alpha.ID, "ph-givre")
	givre.Series = []domain.SeriesMembership{{SeriesID: "s-alpes", Position: 1}}
	_ = f.gallery.Photos.Save(ctx, givre)

	body := b.do("GET", "/admin/series/s-alpes", nil).Body.String()
	if strings.Index(body, "Lac d&#39;automne") > strings.Index(body, "First frost") {
		t.Error("unexpected initial order")
	}
	for _, want := range []string{`value="Alpes"`, `href="/series/alpes"`, `<option value="s-forets">Forêts</option>`, "Masquée"} {
		if !strings.Contains(body, want) {
			t.Errorf("page: missing %q", want)
		}
	}
	// Move the lake down.
	rec := b.do("POST", "/admin/series/s-alpes/photos", url.Values{"csrf": {csrf}, "photo": {"ph-lac"}, "direction": {"down"}})
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/admin/series/s-alpes#photo-ph-lac" {
		t.Fatalf("order of the photos: %d %s", rec.Code, rec.Header().Get("Location"))
	}
	body = b.do("GET", "/admin/series/s-alpes", nil).Body.String()
	if strings.Index(body, "Lac d&#39;automne") < strings.Index(body, "First frost") {
		t.Error("the lake did not move down")
	}
	// Photo outside the series, or of another portfolio.
	if rec := b.do("POST", "/admin/series/s-forets/photos", url.Values{"csrf": {csrf}, "photo": {"ph-lac"}, "direction": {"down"}}); rec.Code != http.StatusNotFound {
		t.Errorf("photo outside the series: %d", rec.Code)
	}
	// Rename and change the address.
	rec = b.do("POST", "/admin/series/s-alpes", url.Values{"csrf": {csrf}, "title": {"Hautes Alpes"}, "slug": {"hautes-alpes"}, "description": {"Neige."}})
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("save: %d %s", rec.Code, rec.Body)
	}
	s, _ := f.gallery.Series.FindByID(ctx, f.alpha.ID, "s-alpes")
	if s.Title != "Hautes Alpes" || s.Slug != "hautes-alpes" || s.DescriptionMD != "Neige." {
		t.Errorf("series: %+v", s)
	}
	rec = b.do("POST", "/admin/series/s-alpes", url.Values{"csrf": {csrf}, "title": {"X"}, "slug": {"Not Valid"}})
	if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), "lettres minuscules") {
		t.Errorf("invalid address: %d", rec.Code)
	}
	// Other portfolio.
	beta, _ := domain.NewSeries(domain.Series{ID: "s-beta", PortfolioID: "p-beta", Slug: "beta", Title: "Beta"})
	_ = f.gallery.Series.Save(ctx, beta)
	for _, path := range []string{"/admin/series/s-beta", "/admin/series/s-beta/delete"} {
		if rec := b.do("GET", path, nil); rec.Code != http.StatusNotFound {
			t.Errorf("GET %s: %d", path, rec.Code)
		}
	}
	if rec := b.do("POST", "/admin/series/s-beta/delete", url.Values{"csrf": {csrf}}); rec.Code != http.StatusNotFound {
		t.Errorf("deletion of a series of beta: %d", rec.Code)
	}
	if rec := b.do("POST", "/admin/series/s-alpes/merge", url.Values{"csrf": {csrf}, "into": {"s-beta"}}); rec.Code != http.StatusNotFound {
		t.Errorf("merge into beta: %d", rec.Code)
	}
	if _, err := f.gallery.Series.FindByID(ctx, "p-beta", "s-beta"); err != nil {
		t.Error("the series of beta was touched")
	}
}

func TestAdminSeriesMergeDelete(t *testing.T) {
	f := newAdminFixture(t)
	f.seedPhotos(t)
	b := f.browser(t, "alpha.test")
	csrf := b.signIn()
	ctx := context.Background()

	if rec := b.do("POST", "/admin/series/s-alpes/merge", url.Values{"csrf": {csrf}, "into": {"s-alpes"}}); rec.Code != http.StatusUnprocessableEntity {
		t.Errorf("merge with itself: %d", rec.Code)
	}
	rec := b.do("POST", "/admin/series/s-alpes/merge", url.Values{"csrf": {csrf}, "into": {"s-forets"}})
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/admin/series/s-forets?ok=saved" {
		t.Fatalf("merge: %d", rec.Code)
	}
	lac, _ := f.gallery.Photos.FindByID(ctx, f.alpha.ID, "ph-lac")
	if !lac.InSeries("s-forets") || lac.InSeries("s-alpes") {
		t.Errorf("after merging: %+v", lac.Series)
	}
	if _, err := f.gallery.Series.FindByID(ctx, f.alpha.ID, "s-alpes"); err == nil {
		t.Error("the source series still exists")
	}
	body := b.do("GET", "/admin/series/s-forets/delete", nil).Body.String()
	if !strings.Contains(body, "photo reste en ligne") {
		t.Errorf("confirmation: %s", body)
	}
	if rec := b.do("POST", "/admin/series/s-forets/delete", url.Values{"csrf": {csrf}}); rec.Code != http.StatusSeeOther {
		t.Fatalf("deletion: %d", rec.Code)
	}
	lac, err := f.gallery.Photos.FindByID(ctx, f.alpha.ID, "ph-lac")
	if err != nil || len(lac.Series) != 0 || lac.Status != domain.PhotoPublished {
		t.Errorf("the photo must stay published, outside the series: %+v %v", lac, err)
	}
	if rec := b.do("GET", "/series/forets", nil); rec.Code != http.StatusNotFound {
		t.Errorf("public page of the deleted series: %d", rec.Code)
	}
}

func TestAdminTags(t *testing.T) {
	f := newAdminFixture(t)
	f.seedPhotos(t)
	b := f.browser(t, "alpha.test")
	csrf := b.signIn()
	ctx := context.Background()
	for _, l := range []string{"Brume", "Montagne"} {
		tg, _ := domain.NewTag(domain.TagID("t-"+domain.Slugify(l)), f.alpha.ID, l)
		_ = f.gallery.Tags.Save(ctx, tg)
	}
	other, _ := domain.NewTag("t-beta", "p-beta", "Secret")
	_ = f.gallery.Tags.Save(ctx, other)
	_ = f.gallery.Photos.SetTags(ctx, f.alpha.ID, "ph-givre", []domain.TagID{"t-brume"})

	body := b.do("GET", "/admin/tags", nil).Body.String()
	for _, want := range []string{`value="Lac"`, `value="Brume"`, `value="Montagne"`, "3 tags"} {
		if !strings.Contains(body, want) {
			t.Errorf("list: missing %q", want)
		}
	}
	if strings.Contains(body, "Secret") {
		t.Error("tag of another portfolio visible")
	}
	// Rename: the public address follows.
	if rec := b.do("POST", "/admin/tags/t-lac", url.Values{"csrf": {csrf}, "label": {"  Lac  de   montagne "}}); rec.Code != http.StatusSeeOther {
		t.Fatalf("renaming: %d %s", rec.Code, rec.Body)
	}
	if rec := b.do("GET", "/tags/lac-de-montagne", nil); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "Lac d&#39;automne") {
		t.Errorf("public page of the renamed tag: %d", rec.Code)
	}
	// Name of another tag: offer to merge.
	rec := b.do("POST", "/admin/tags/t-lac", url.Values{"csrf": {csrf}, "label": {"brume"}})
	if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), "Fusionner") || !strings.Contains(rec.Body.String(), `value="brume" aria-invalid="true"`) {
		t.Errorf("duplicate: %d", rec.Code)
	}
	if rec := b.do("POST", "/admin/tags/t-lac", url.Values{"csrf": {csrf}, "label": {strings.Repeat("a", 61)}}); rec.Code != http.StatusUnprocessableEntity {
		t.Errorf("too long: %d", rec.Code)
	}
	if rec := b.do("POST", "/admin/tags/t-lac", url.Values{"csrf": {csrf}, "label": {"—"}}); rec.Code != http.StatusUnprocessableEntity {
		t.Errorf("without a letter: %d", rec.Code)
	}
	// Merge “Brume” into “Lac de montagne”: the frost takes the tag.
	if rec := b.do("POST", "/admin/tags/t-brume/merge", url.Values{"csrf": {csrf}, "into": {"t-lac"}}); rec.Code != http.StatusSeeOther {
		t.Fatalf("merge: %d", rec.Code)
	}
	tags, _ := f.gallery.Photos.TagsOf(ctx, f.alpha.ID, []domain.PhotoID{"ph-givre", "ph-lac"})
	if g := tags["ph-givre"]; len(g) != 1 || g[0].ID != "t-lac" {
		t.Errorf("tags of the frost: %+v", g)
	}
	if rec := b.do("POST", "/admin/tags/t-lac/merge", url.Values{"csrf": {csrf}, "into": {"t-beta"}}); rec.Code != http.StatusNotFound {
		t.Errorf("merge into beta: %d", rec.Code)
	}
	// Delete: removed from the photos.
	if rec := b.do("POST", "/admin/tags/t-lac/delete", url.Values{"csrf": {csrf}}); rec.Code != http.StatusSeeOther {
		t.Fatalf("deletion: %d", rec.Code)
	}
	tags, _ = f.gallery.Photos.TagsOf(ctx, f.alpha.ID, []domain.PhotoID{"ph-lac"})
	if len(tags["ph-lac"]) != 0 {
		t.Errorf("tags of the lake: %+v", tags["ph-lac"])
	}
	for _, path := range []string{"/admin/tags/t-beta", "/admin/tags/t-beta/delete"} {
		if rec := b.do("POST", path, url.Values{"csrf": {csrf}, "label": {"x"}}); rec.Code != http.StatusNotFound {
			t.Errorf("POST %s: %d", path, rec.Code)
		}
	}
	if found, _ := f.gallery.Tags.FindBySlugs(ctx, "p-beta", []string{"secret"}); len(found) != 1 || found[0].Label != "Secret" {
		t.Errorf("tag of beta touched: %+v", found)
	}
	// Without a CSRF token: refused.
	if rec := b.do("POST", "/admin/tags/t-montagne/delete", url.Values{}); rec.Code != http.StatusForbidden {
		t.Errorf("without token: %d", rec.Code)
	}
}
