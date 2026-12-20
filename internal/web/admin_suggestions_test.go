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

// seedSuggestions saves suggestions like the CLI: Lac (existing) 0.9, Brume 0.75, Reflet 0.4 on the
// lake; Givre 0.95 on the frost (hidden).
func (f *adminFixture) seedSuggestions(t *testing.T) map[string]string {
	t.Helper()
	f.seedPhotos(t)
	ctx := context.Background()
	_ = f.gallery.Photos.SetTags(ctx, f.alpha.ID, "ph-lac", nil)
	rec := app.RecordSuggestions{Gallery: app.Gallery{Photos: f.gallery.Photos, Series: f.gallery.Series, Tags: f.gallery.Tags},
		Suggestions: f.suggestions, IDs: &prefixIDs{prefix: "sg-"}, Clock: f.clock}
	ids := map[string]string{}
	for photo, in := range map[domain.PhotoID][]app.SuggestionInput{
		"ph-lac":   {{Label: "lac", Confidence: 0.9}, {Label: "Brume", Confidence: 0.75}, {Label: "Reflet", Confidence: 0.4}},
		"ph-givre": {{Label: "Givre", Confidence: 0.95}},
	} {
		saved, err := rec.Execute(ctx, f.alpha.ID, photo, "scaleway", "mistral-small", in)
		if err != nil {
			t.Fatal(err)
		}
		for _, s := range saved {
			ids[s.Label] = string(s.ID)
		}
	}
	return ids
}

type prefixIDs struct {
	prefix string
	n      int
}

func (g *prefixIDs) NewID() string {
	g.n++
	return g.prefix + string(rune('a'+g.n))
}

func (f *adminFixture) photoTags(t *testing.T, photo domain.PhotoID) []string {
	t.Helper()
	m, _ := f.gallery.Photos.TagsOf(context.Background(), f.alpha.ID, []domain.PhotoID{photo})
	var out []string
	for _, tg := range m[photo] {
		out = append(out, tg.Label)
	}
	return out
}

func TestAdminSuggestionQueue(t *testing.T) {
	f := newAdminFixture(t)
	ids := f.seedSuggestions(t)
	b := f.browser(t, "alpha.test")
	csrf := b.signIn()

	// No AI tag is publicly visible before validation.
	for _, path := range []string{"/photos/lac-d-automne", "/photos", "/"} {
		if body := b.do("GET", path, nil).Body.String(); strings.Contains(body, "Brume") || strings.Contains(body, "Reflet") {
			t.Errorf("%s shows a pending suggestion", path)
		}
	}
	if rec := b.do("GET", "/tags/brume", nil); rec.Code != http.StatusNotFound {
		t.Errorf("/tags/brume before validation: %d", rec.Code)
	}

	body := b.do("GET", "/admin/suggestions", nil).Body.String()
	for _, want := range []string{"4 tags proposés", "Lac d&#39;automne", "First frost", `value="Brume"`, ">Lac</span>", "90 %", "Nouveau",
		`<span class="admin-nav__badge"><span class="visually-hidden">, en attente : </span>4</span>`, "mistral-small", `<option value="Lac">`} {
		if !strings.Contains(body, want) {
			t.Errorf("queue: missing %q", want)
		}
	}
	// Accept an existing tag, then a new renamed tag.
	rec := b.do("POST", "/admin/suggestions/"+ids["Lac"]+"/accept", url.Values{"csrf": {csrf}})
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/admin/suggestions?ok=accepted" {
		t.Fatalf("accept: %d %s", rec.Code, rec.Header().Get("Location"))
	}
	rec = b.do("POST", "/admin/suggestions/"+ids["Brume"]+"/accept", url.Values{"csrf": {csrf}, "label": {"Brume du matin"}})
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("accept renamed: %d", rec.Code)
	}
	if got := strings.Join(f.photoTags(t, "ph-lac"), ","); got != "Lac,Brume du matin" && got != "Brume du matin,Lac" {
		t.Errorf("tags of the lake: %s", got)
	}
	if rec := b.do("GET", "/tags/brume-du-matin", nil); rec.Code != http.StatusOK {
		t.Errorf("accepted tag not public: %d", rec.Code)
	}
	// Reject: no longer offered.
	if rec := b.do("POST", "/admin/suggestions/"+ids["Reflet"]+"/reject", url.Values{"csrf": {csrf}}); rec.Code != http.StatusSeeOther {
		t.Fatalf("reject: %d", rec.Code)
	}
	if rec := b.do("POST", "/admin/suggestions/"+ids["Reflet"]+"/accept", url.Values{"csrf": {csrf}}); rec.Header().Get("Location") != "/admin/suggestions?error=already-reviewed" {
		t.Errorf("accepting a rejected suggestion: %s", rec.Header().Get("Location"))
	}
	body = b.do("GET", "/admin/suggestions?error=already-reviewed", nil).Body.String()
	if !strings.Contains(body, "déjà été traitée") || strings.Contains(body, `value="Reflet"`) || !strings.Contains(body, "1 tag proposé") {
		t.Error("queue after the decisions")
	}
	if !strings.Contains(body, "<td>2</td><td>1</td><td>1</td><td><strong>67 %</strong>") {
		t.Errorf("missing acceptance rate: %s", body[strings.Index(body, "Utilité"):])
	}
	// Invalid label.
	rec = b.do("POST", "/admin/suggestions/"+ids["Givre"]+"/accept", url.Values{"csrf": {csrf}, "label": {"???"}})
	if rec.Header().Get("Location") != "/admin/suggestions?error=label" {
		t.Errorf("invalid label: %s", rec.Header().Get("Location"))
	}
	// Without a CSRF token.
	if rec := b.do("POST", "/admin/suggestions/"+ids["Givre"]+"/accept", url.Values{}); rec.Code != http.StatusForbidden {
		t.Errorf("without token: %d", rec.Code)
	}
}

func TestAdminSuggestionThreshold(t *testing.T) {
	f := newAdminFixture(t)
	f.seedSuggestions(t)
	b := f.browser(t, "alpha.test")
	csrf := b.signIn()
	for _, bad := range []string{"", "101", "-1", "abc"} {
		if rec := b.do("POST", "/admin/suggestions/threshold", url.Values{"csrf": {csrf}, "threshold": {bad}}); rec.Header().Get("Location") != "/admin/suggestions?error=threshold" {
			t.Errorf("threshold %q: %s", bad, rec.Header().Get("Location"))
		}
	}
	rec := b.do("POST", "/admin/suggestions/threshold", url.Values{"csrf": {csrf}, "threshold": {"80"}})
	if rec.Header().Get("Location") != "/admin/suggestions?ok=threshold&n=2" {
		t.Fatalf("global threshold: %s", rec.Header().Get("Location"))
	}
	if !strings.Contains(b.do("GET", "/admin/suggestions?ok=threshold&n=2", nil).Body.String(), "2 tags ajoutés.") {
		t.Error("threshold message")
	}
	if got := f.photoTags(t, "ph-givre"); len(got) != 1 || got[0] != "Givre" {
		t.Errorf("givre: %v", got)
	}
	// On the photo page: threshold for this photo only, then reject the rest.
	body := b.do("GET", "/admin/photos/ph-lac", nil).Body.String()
	for _, want := range []string{`id="suggestions"`, "2 suggestions en attente", `value="Brume"`, `name="back" value="photo"`} {
		if !strings.Contains(body, want) {
			t.Errorf("page: missing %q", want)
		}
	}
	rec = b.do("POST", "/admin/suggestions/threshold", url.Values{"csrf": {csrf}, "threshold": {"70"}, "photo": {"ph-lac"}, "back": {"photo"}})
	if rec.Header().Get("Location") != "/admin/photos/ph-lac?ok=threshold&n=1#suggestions" {
		t.Fatalf("threshold of the photo: %s", rec.Header().Get("Location"))
	}
	rec = b.do("POST", "/admin/suggestions/photo/ph-lac/reject", url.Values{"csrf": {csrf}, "back": {"photo"}})
	if rec.Header().Get("Location") != "/admin/photos/ph-lac?ok=rest-rejected#suggestions" {
		t.Fatalf("reject the rest: %s", rec.Header().Get("Location"))
	}
	if body := b.do("GET", "/admin/photos/ph-lac?ok=rest-rejected", nil).Body.String(); strings.Contains(body, `id="suggestions"`) || !strings.Contains(body, "Suggestions restantes écartées") {
		t.Error("page after processing")
	}
	if body := b.do("GET", "/admin/suggestions", nil).Body.String(); !strings.Contains(body, "Aucune suggestion en attente") || strings.Contains(body, "admin-nav__badge") {
		t.Error("empty queue expected, without a badge")
	}
}

func TestAdminSuggestionIsolation(t *testing.T) {
	f := newAdminFixture(t)
	ids := f.seedSuggestions(t)
	b := f.browser(t, "beta.test")
	// An account of beta neither sees nor reviews the suggestions of alpha.
	admin, _, err := app.CreateAdmin{Users: f.users, Hasher: memory.PasswordHasher{}, IDs: &prefixIDs{prefix: "u-"}, Clock: f.clock}.
		Execute(context.Background(), "p-beta", "asso@example.com", "", domain.RolePortfolioAdmin)
	if err != nil {
		t.Fatal(err)
	}
	f.admin = admin
	csrf := b.signInAs("asso@example.com", "p-beta")
	if body := b.do("GET", "/admin/suggestions", nil).Body.String(); strings.Contains(body, "Brume") {
		t.Error("beta sees the suggestions of alpha")
	}
	for _, path := range []string{"/accept", "/reject"} {
		b.do("POST", "/admin/suggestions/"+ids["Brume"]+path, url.Values{"csrf": {csrf}})
	}
	b.do("POST", "/admin/suggestions/threshold", url.Values{"csrf": {csrf}, "threshold": {"0"}})
	if n, _ := f.suggestions.ListPending(context.Background(), f.alpha.ID); len(n) != 4 {
		t.Errorf("beta reviewed suggestions of alpha: %d pending", len(n))
	}
}

// Merging tags: a pending suggestion follows the destination tag.
func TestAdminSuggestionFollowsTagMerge(t *testing.T) {
	f := newAdminFixture(t)
	ids := f.seedSuggestions(t)
	b := f.browser(t, "alpha.test")
	csrf := b.signIn()
	ctx := context.Background()
	ciel, _ := domain.NewTag("t-ciel", f.alpha.ID, "Ciel")
	_ = f.gallery.Tags.Save(ctx, ciel)
	if rec := b.do("POST", "/admin/tags/t-lac/merge", url.Values{"csrf": {csrf}, "into": {"t-ciel"}}); rec.Code != http.StatusSeeOther {
		t.Fatalf("merge: %d", rec.Code)
	}
	body := b.do("GET", "/admin/suggestions", nil).Body.String()
	if !strings.Contains(body, `<span class="chip chip--ink">Lac</span> <span class="admin-muted">→</span> <span class="chip chip--ink">Ciel</span>`) {
		t.Error("the suggestion does not show the destination tag")
	}
	b.do("POST", "/admin/suggestions/"+ids["Lac"]+"/accept", url.Values{"csrf": {csrf}})
	if got := f.photoTags(t, "ph-lac"); len(got) != 1 || got[0] != "Ciel" {
		t.Errorf("tags of the lake: %v", got)
	}
}
