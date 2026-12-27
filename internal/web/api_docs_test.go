package web

import (
	"os"
	"regexp"
	"slices"
	"testing"
)

// The API reference (docs/api.md and its translation) names every route of the API, and no other.
func TestAPIReferenceIsComplete(t *testing.T) {
	src, err := os.ReadFile("api.go")
	if err != nil {
		t.Fatal(err)
	}
	routes := matches(regexp.MustCompile(`HandleFunc\("([A-Z]+ /api/[^"]+)"`), src)
	if len(routes) < 10 {
		t.Fatalf("only %d routes found in api.go", len(routes))
	}
	for _, page := range []string{"../../docs/api.md", "../../docs/fr/api.md"} {
		text, err := os.ReadFile(page)
		if err != nil {
			t.Fatal(err)
		}
		documented := matches(regexp.MustCompile("`([A-Z]+ /api/[^`]+)`"), text)
		for _, r := range routes {
			if !slices.Contains(documented, r) {
				t.Errorf("%s: route %q is not documented", page, r)
			}
		}
		for _, r := range documented {
			if !slices.Contains(routes, r) {
				t.Errorf("%s: route %q does not exist", page, r)
			}
		}
	}
}

func matches(re *regexp.Regexp, text []byte) (out []string) {
	for _, m := range re.FindAllSubmatch(text, -1) {
		out = append(out, string(m[1]))
	}
	return out
}
