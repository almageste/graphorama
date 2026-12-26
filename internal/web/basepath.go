package web

import (
	"net/http"
	"strings"
)

// Subfolder (F-54): with BASE_PATH=/gallery, the gallery lives under
// https://photos.example.com/gallery. The code of the package only handles application paths
// (“/photos/x”): withBasePath removes the prefix from incoming requests, and the prefix is added on
// the way out, by s.path for view models and cookies, s.redirect for redirects, and the “base”
// template function for links written in templates. Absolute URLs start from baseURL, which already
// carries the prefix.

// withBasePath only serves the paths under base, stripped of the prefix. The root of the domain and
// “/gallery” without a trailing “/” redirect to the gallery home page; /healthz and
// /domain-check also answer outside the prefix, for the host. Everything else is not found.
func withBasePath(base string, next http.Handler) http.Handler {
	if base == "" {
		return next
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := r.URL.Path
		switch {
		case strings.HasPrefix(p, base+"/"):
			r2 := new(http.Request)
			*r2 = *r
			u := *r.URL
			u.Path = strings.TrimPrefix(p, base)
			u.RawPath = ""
			r2.URL = &u
			r2.RequestURI = u.RequestURI()
			next.ServeHTTP(w, r2)
		case (p == base || p == "/") && (r.Method == http.MethodGet || r.Method == http.MethodHead):
			target := base + "/"
			if r.URL.RawQuery != "" && p == base {
				target += "?" + r.URL.RawQuery
			}
			w.Header().Set("Cache-Control", "no-store")
			http.Redirect(w, r, target, http.StatusFound)
		case p == "/healthz" || p == "/domain-check":
			next.ServeHTTP(w, r)
		default:
			w.Header().Set("Cache-Control", "no-store")
			http.NotFound(w, r)
		}
	})
}

// path adds the subfolder to an application path.
func (s *server) path(appPath string) string { return s.opts.BasePath + appPath }

// redirect sends to an application path, or to an absolute URL left as it is.
func (s *server) redirect(w http.ResponseWriter, r *http.Request, target string, code int) {
	if strings.HasPrefix(target, "/") && !strings.HasPrefix(target, "//") {
		target = s.path(target)
	}
	http.Redirect(w, r, target, code)
}

// cookiePath is the Path attribute of a cookie valid for appPath (“/”: the whole gallery).
func (s *server) cookiePath(appPath string) string {
	if s.opts.BasePath == "" {
		return appPath
	}
	return strings.TrimSuffix(s.path(appPath), "/")
}
