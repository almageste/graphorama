package web

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"
)

const testBase = "/gallery"

func atBase(o *Options) { o.BasePath = testBase }

// urlAttr finds the addresses written in the HTML, the Atom feed and the sitemap.
var urlAttr = regexp.MustCompile(`(?:href|src|action|formaction|content|data-base|data-src)="([^"]*)"|<loc>([^<]*)</loc>|<id>([^<]*)</id>`)

// checkLinks checks that each site address written in body stays under the subfolder, and returns
// the paths to visit next.
func checkLinks(t *testing.T, page, body string) []string {
	t.Helper()
	var next []string
	for _, m := range urlAttr.FindAllStringSubmatch(body, -1) {
		raw := m[1] + m[2] + m[3]
		raw = strings.ReplaceAll(raw, "&amp;", "&")
		switch {
		case raw == testBase && strings.Contains(m[0], "data-base"):
			continue
		case strings.HasPrefix(raw, "https://photos.alex.example"):
			u, err := url.Parse(raw)
			if err != nil || !strings.HasPrefix(u.Path, testBase+"/") {
				t.Errorf("%s: absolute URL outside the subfolder: %s", page, raw)
			}
		case strings.HasPrefix(raw, "/"):
			if !strings.HasPrefix(raw, testBase+"/") {
				t.Errorf("%s: link outside the subfolder: %s", page, raw)
				continue
			}
			if strings.Contains(m[0], "href=") || strings.Contains(m[0], "src=") {
				next = append(next, strings.SplitN(raw, "#", 2)[0])
			}
		}
	}
	return next
}

// crawl goes through everything the site publishes from start: each page answers, and no link,
// redirect or absolute URL leaves the subfolder (F-54).
func crawl(t *testing.T, visit func(path string) *httptest.ResponseRecorder, start ...string) map[string]bool {
	t.Helper()
	seen := map[string]bool{}
	queue := append([]string(nil), start...)
	for len(queue) > 0 {
		p := queue[0]
		queue = queue[1:]
		if seen[p] {
			continue
		}
		seen[p] = true
		w := visit(p)
		switch {
		case w.Code >= 300 && w.Code < 400:
			loc := w.Header().Get("Location")
			if !strings.HasPrefix(loc, testBase+"/") {
				t.Errorf("%s: redirect outside the subfolder: %q", p, loc)
				continue
			}
			queue = append(queue, strings.SplitN(loc, "#", 2)[0])
		case w.Code != http.StatusOK:
			t.Errorf("%s: code %d", p, w.Code)
		default:
			queue = append(queue, checkLinks(t, p, w.Body.String())...)
		}
	}
	return seen
}

func TestBasePathPublicSite(t *testing.T) {
	f, pay := salesFixture(t, atBase)
	seen := crawl(t, func(p string) *httptest.ResponseRecorder { return get(f.handler, "localhost", p) },
		testBase+"/", testBase+"/feed.xml", testBase+"/sitemap.xml")
	style := styleSheetLink.FindString(get(f.handler, "localhost", testBase+"/").Body.String())
	if !strings.HasPrefix(style, testBase+"/theme/v-") {
		t.Fatalf("style.css: address %q", style)
	}
	for _, want := range []string{testBase + "/photos/lac", testBase + "/series/alpes", testBase + "/photos", style, testBase + "/cart"} {
		if !seen[want] {
			t.Errorf("%s was not reached by the crawl (%d pages seen)", want, len(seen))
		}
	}
	if body := get(f.handler, "localhost", testBase+"/robots.txt").Body.String(); !strings.Contains(body, "Disallow: /gallery/files/") ||
		!strings.Contains(body, "Sitemap: https://photos.alex.example/gallery/sitemap.xml") {
		t.Errorf("robots.txt :\n%s", body)
	}

	// Cart: the redirect and the cookie stay in the subfolder.
	w := postForm(f.handler, testBase+"/cart/add", url.Values{"photo": {"lac"}, "product": {"pr2"}, "quantity": {"1"}}, nil)
	c := cartCookieOf(w)
	if w.Code != http.StatusSeeOther || w.Header().Get("Location") != testBase+"/photos/lac?cart=added#purchase" || c == nil || c.Path != testBase {
		t.Fatalf("adding to the cart: %d %q %+v", w.Code, w.Header().Get("Location"), c)
	}

	// Payment: the return addresses given to the provider carry the subfolder.
	w = postForm(f.handler, testBase+"/checkout", url.Values{"photo": {"lac"}, "product": {"pr2"}, "quantity": {"1"}}, map[string]string{"Sec-Fetch-Site": "same-origin"})
	if w.Code != http.StatusSeeOther || w.Header().Get("Location") != "https://paiement.exemple/pay_1" {
		t.Fatalf("payment: %d %q %s", w.Code, w.Header().Get("Location"), w.Body)
	}
	req, ok := pay.Session("pay_1")
	if !ok || !strings.HasPrefix(req.SuccessURL, "https://photos.alex.example/gallery/thanks?") || req.CancelURL != "https://photos.alex.example/gallery/photos/lac#purchase" {
		t.Errorf("return addresses: %+v", req)
	}
}

func TestBasePathOutsidePrefix(t *testing.T) {
	f, _ := salesFixture(t, atBase)
	for _, tc := range []struct {
		target, location string
		code             int
	}{
		{"/", testBase + "/", http.StatusFound},
		{testBase, testBase + "/", http.StatusFound},
		{testBase + "?tag=x", testBase + "/?tag=x", http.StatusFound},
		{"/photos/lac", "", http.StatusNotFound},
		{"/theme/style.css", "", http.StatusNotFound},
		{"/galleryx/photos/lac", "", http.StatusNotFound},
		{"/healthz", "", http.StatusOK},
		{testBase + "/healthz", "", http.StatusOK},
		{testBase + "/photos/lac", "", http.StatusOK},
	} {
		w := get(f.handler, "localhost", tc.target)
		if w.Code != tc.code || w.Header().Get("Location") != tc.location {
			t.Errorf("%s: %d %q, want %d %q", tc.target, w.Code, w.Header().Get("Location"), tc.code, tc.location)
		}
	}
	// A write outside the subfolder does not redirect: it is not found.
	if w := postForm(f.handler, "/cart/add", url.Values{"photo": {"lac"}}, nil); w.Code != http.StatusNotFound {
		t.Errorf("POST outside the subfolder: %d", w.Code)
	}
}

func TestBasePathAdmin(t *testing.T) {
	f := newAdminFixture(t, atBase)
	f.seedPhotos(t)
	b := f.browser(t, "alpha.test")
	if rec := b.do("GET", testBase+"/admin/photos", nil); rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != testBase+"/admin/login" ||
		b.next == nil || b.next.Path != testBase+"/admin" || b.next.Value != "/admin/photos" {
		t.Fatalf("access without a session: %d %q %+v", rec.Code, rec.Header().Get("Location"), b.next)
	}
	if rec := b.do("POST", testBase+"/admin/login", url.Values{"email": {"alex@example.com"}, "password": {f.admin.Password}}); rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != testBase+"/admin/login/code" {
		t.Fatalf("password: %d %q", rec.Code, rec.Header().Get("Location"))
	}
	rec := b.do("POST", testBase+"/admin/login/code", url.Values{"code": {f.code(t)}})
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != testBase+"/admin/photos" || b.cookie == nil || b.cookie.Path != testBase {
		t.Fatalf("code: %d %q %+v", rec.Code, rec.Header().Get("Location"), b.cookie)
	}
	seen := crawl(t, func(p string) *httptest.ResponseRecorder {
		// Only follow the admin: the public site has its own test.
		if !strings.HasPrefix(p, testBase+"/admin") || strings.HasPrefix(p, testBase+"/admin/logout") {
			return httptest.NewRecorder()
		}
		return b.do("GET", p, nil)
	}, testBase+"/admin")
	for _, want := range []string{testBase + "/admin/photos", testBase + "/admin/series", testBase + "/admin/tags", testBase + "/admin/settings", testBase + "/admin/tokens"} {
		if !seen[want] {
			t.Errorf("%s was not reached (%d pages seen)", want, len(seen))
		}
	}
	// Main address shown in the settings: that of the gallery, subfolder included.
	if body := b.do("GET", testBase+"/admin/settings", nil).Body.String(); !strings.Contains(body, "actuellement http://alpha.test/gallery)") {
		t.Errorf("missing main address:\n%s", body)
	}
}

func TestBasePathSessionCookieName(t *testing.T) {
	for _, tc := range []struct {
		base, want string
	}{{"", "__Host-graphorama_admin"}, {testBase, "__Secure-graphorama_admin"}} {
		s := &server{opts: Options{HTTPS: true, BasePath: tc.base}}
		if got := s.sessionCookie(); got != tc.want {
			t.Errorf("base %q: %q, want %q", tc.base, got, tc.want)
		}
	}
}
