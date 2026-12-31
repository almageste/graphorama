package web

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/almageste/graphorama/internal/domain"
)

func TestFriends(t *testing.T) {
	f := newAdminFixture(t)
	ctx := context.Background()
	beta, _ := f.portfolios.FindByID(ctx, "p-beta")
	beta.Settings.Friends = []domain.Friend{{ID: "fr-beta", Name: "Secret", URL: "https://secret.example"}}
	_ = f.portfolios.SaveSettings(ctx, "p-beta", beta.Settings)
	b := f.browser(t, "alpha.test")
	csrf := b.signIn()
	page := func(path string) string { return b.do("GET", path, nil).Body.String() }
	post := func(path string, form url.Values) (int, string) {
		form.Set("csrf", csrf)
		rec := b.do("POST", path, form)
		return rec.Code, rec.Body.String()
	}
	list := func() []domain.Friend {
		p, _ := f.portfolios.FindByID(ctx, f.alpha.ID)
		return p.Settings.Friends
	}

	// Empty list: neither the page, nor its link, nor its place in the sitemap.
	if code := b.do("GET", "/friends", nil).Code; code != http.StatusNotFound {
		t.Errorf("empty page: %d", code)
	}
	if strings.Contains(page("/"), "/friends") || strings.Contains(page("/sitemap.xml"), "/friends") {
		t.Error("link to an empty page")
	}
	if strings.Contains(page("/admin/friends"), "Secret") {
		t.Error("site of another portfolio (F-51)")
	}

	for _, form := range []url.Values{
		{"name": {"Lou <b>"}, "url": {"www.lou.example/sea"}, "note": {"The sea."}},
		{"name": {"Zoe"}, "url": {"https://zoe.example"}},
	} {
		if code, body := post("/admin/friends", form); code != http.StatusSeeOther {
			t.Fatalf("added: %d %s", code, body)
		}
	}
	code, body := post("/admin/friends", url.Values{"name": {"Kept"}, "url": {"javascript:alert(1)"}})
	if code != http.StatusUnprocessableEntity || !strings.Contains(body, "Adresse invalide") || !strings.Contains(body, `value="Kept"`) {
		t.Errorf("invalid address: %d", code)
	}
	if body := page("/friends"); !strings.Contains(body, `href="https://www.lou.example/sea">Lou &lt;b&gt;</a>`) || !strings.Contains(body, "The sea.") ||
		!strings.Contains(body, ">lou.example<") || strings.Contains(body, "Secret") {
		t.Errorf("public page:\n%s", body)
	}
	if !strings.Contains(page("/"), `href="/friends"`) || !strings.Contains(page("/sitemap.xml"), "/friends</loc>") {
		t.Error("page not linked")
	}

	lou, zoe := list()[0], list()[1]
	if code, _ := post("/admin/friends/"+string(zoe.ID)+"/move", url.Values{"direction": {"up"}}); code != http.StatusSeeOther || list()[0].ID != zoe.ID {
		t.Errorf("moved: %d %+v", code, list())
	}
	// At the end of the list, nothing changes.
	if code, _ := post("/admin/friends/"+string(zoe.ID)+"/move", url.Values{"direction": {"up"}}); code != http.StatusSeeOther || list()[0].ID != zoe.ID {
		t.Errorf("moved past the end: %d %+v", code, list())
	}
	edit := "/admin/friends/" + string(lou.ID)
	if body := page(edit); !strings.Contains(body, "https://www.lou.example/sea") || !strings.Contains(body, "Supprimer « Lou &lt;b&gt; »") {
		t.Error("form not filled in, or without the name of the site")
	}
	if code, body := post(edit, url.Values{"name": {""}, "url": {"lou.example"}}); code != http.StatusUnprocessableEntity || !strings.Contains(body, "obligatoire") {
		t.Errorf("empty name: %d", code)
	}
	if code, _ := post(edit, url.Values{"name": {"Lou"}, "url": {"lou.example"}}); code != http.StatusSeeOther || list()[1] != (domain.Friend{ID: lou.ID, Name: "Lou", URL: "https://lou.example"}) {
		t.Errorf("changed: %d %+v", code, list())
	}
	for _, path := range []string{"", "/move", "/delete"} {
		if code, _ := post("/admin/friends/fr-beta"+path, url.Values{"name": {"X"}, "url": {"x.example"}}); code != http.StatusNotFound {
			t.Errorf("site of another portfolio%s: %d (F-51)", path, code)
		}
	}
	// The other settings do not touch the list.
	if code, body := post("/admin/settings", url.Values{"hostnames": {"alpha.test"}, "locale": {"en"}, "watermark_opacity": {"50"}, "watermark_position": {"center"}}); code != http.StatusSeeOther || len(list()) != 2 {
		t.Errorf("settings saved: %d, %d sites left\n%s", code, len(list()), body)
	}
	for _, x := range list() {
		if code, _ := post("/admin/friends/"+string(x.ID)+"/delete", url.Values{}); code != http.StatusSeeOther {
			t.Errorf("deleted: %d", code)
		}
	}
	if code := b.do("GET", "/friends", nil).Code; code != http.StatusNotFound {
		t.Errorf("page of an emptied list: %d", code)
	}
}

func TestFriendsAreLimited(t *testing.T) {
	f := newAdminFixture(t)
	ctx := context.Background()
	st := f.alpha.Settings
	st.Friends = make([]domain.Friend, domain.MaxFriends)
	_ = f.portfolios.SaveSettings(ctx, f.alpha.ID, st)
	b := f.browser(t, "alpha.test")
	csrf := b.signIn()
	rec := b.do("POST", "/admin/friends", url.Values{"csrf": {csrf}, "name": {"Lou"}, "url": {"lou.example"}})
	if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), "La liste est pleine") {
		t.Errorf("full list: %d", rec.Code)
	}
}
