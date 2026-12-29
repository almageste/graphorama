// Package archtest checks the import rules of the hexagonal architecture (SPEC §6, CLAUDE.md). It
// reads the source files: a broken rule fails go test, hence the CI.
package archtest

import (
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
)

const module = "github.com/almageste/graphorama"

// rule says which imports a package may use, besides the standard library.
type rule struct {
	internal   []string // prefixes of packages of the module
	thirdParty []string // prefixes of external modules
	testOnly   []string // prefixes allowed only in _test.go files
}

func ruleFor(pkg string) (rule, bool) {
	appAndDomain := []string{"internal/domain", "internal/app"}
	switch {
	case pkg == "internal/domain":
		return rule{}, true
	case pkg == "internal/app":
		return rule{internal: []string{"internal/domain"}, testOnly: []string{"internal/app/memory"}}, true
	case pkg == "internal/app/memory":
		return rule{internal: appAndDomain, testOnly: []string{"internal/contracttest"}}, true
	case pkg == "internal/contracttest":
		return rule{internal: appAndDomain}, true
	case pkg == "internal/config":
		return rule{}, true
	case pkg == "internal/web":
		return rule{internal: appAndDomain, testOnly: []string{"internal/app/memory", "themes"}}, true
	case pkg == "internal/adapters/postgres":
		return rule{internal: appAndDomain, thirdParty: []string{"github.com/jackc/pgx/"},
			testOnly: []string{"internal/contracttest", "github.com/testcontainers/"}}, true
	case pkg == "internal/adapters/s3store":
		return rule{internal: appAndDomain, thirdParty: []string{"github.com/aws/"},
			testOnly: []string{"internal/contracttest", "github.com/testcontainers/"}}, true
	case pkg == "internal/adapters/imaging":
		return rule{internal: appAndDomain, thirdParty: []string{"golang.org/x/image/"}, testOnly: []string{"internal/adapters/exif"}}, true
	case pkg == "internal/adapters/apiclient":
		// HTTP client of the CLI: standard library only. Its tests start a real server.
		return rule{internal: appAndDomain, testOnly: []string{"internal/contracttest", "internal/app/memory", "internal/web",
			"internal/adapters/localfs", "internal/adapters/markdown", "themes"}}, true
	case pkg == "internal/adapters/sidecar":
		return rule{internal: appAndDomain, thirdParty: []string{"go.yaml.in/yaml/"}}, true
	case pkg == "internal/adapters/argon2id":
		return rule{internal: []string{"internal/app"}, thirdParty: []string{"golang.org/x/crypto/argon2"}, testOnly: []string{"internal/contracttest"}}, true
	case pkg == "internal/adapters/pdf":
		return rule{internal: appAndDomain, thirdParty: []string{"github.com/ledongthuc/pdf"}, testOnly: []string{"internal/contracttest", "internal/app/memory"}}, true
	case pkg == "internal/adapters/qrcode":
		return rule{thirdParty: []string{"rsc.io/qr"}}, true
	case pkg == "internal/adapters/markdown":
		return rule{thirdParty: []string{"github.com/yuin/goldmark"}}, true
	case pkg == "internal/adapters/stripe":
		// Stripe HTTP API with the standard library; the tests go through the fake Stripe.
		return rule{internal: appAndDomain, testOnly: []string{"internal/contracttest", "internal/adapters/stripe/stripetest"}}, true
	case pkg == "internal/adapters/stripe/stripetest":
		// Fake Stripe: standard library only, no Graphorama logic.
		return rule{}, true
	case pkg == "internal/adapters/gelato":
		// Gelato HTTP API with the standard library; the tests go through the fake Gelato.
		return rule{internal: appAndDomain, testOnly: []string{"internal/contracttest", "internal/adapters/gelato/gelatotest"}}, true
	case pkg == "internal/adapters/gelato/gelatotest":
		return rule{}, true
	case pkg == "internal/demo":
		return rule{internal: appAndDomain, testOnly: []string{"internal/app/memory"}}, true
	case strings.HasPrefix(pkg, "internal/adapters/"):
		return rule{internal: appAndDomain, testOnly: []string{"internal/contracttest", "internal/app/memory"}}, true
	case pkg == "tools/fake-stripe":
		// Development tool: the fake Stripe only, never in the server image.
		return rule{internal: []string{"internal/adapters/stripe/stripetest"}}, true
	case pkg == "tools/fake-gelato":
		return rule{internal: []string{"internal/adapters/gelato/gelatotest"}}, true
	case pkg == "internal/archtest", pkg == "themes":
		return rule{}, true
	case strings.HasPrefix(pkg, "cmd/"):
		// The composition root assembles everything, but does not use the adapters' libraries
		// directly.
		return rule{internal: []string{"internal/", "themes"}}, true
	}
	return rule{}, false
}

func isStdlib(path string) bool {
	first, _, _ := strings.Cut(path, "/")
	return !strings.Contains(first, ".")
}

func allowed(imp string, prefixes []string) bool {
	for _, p := range prefixes {
		if !isStdlib(p) { // external module: “github.com/…”, “golang.org/x/…”
			if strings.HasPrefix(imp, p) {
				return true
			}
			continue
		}
		// “internal/domain” means this package alone; “internal/” (with a trailing “/”) a whole
		// subtree.
		full := module + "/" + p
		if imp == full || (strings.HasSuffix(p, "/") && strings.HasPrefix(imp, full)) {
			return true
		}
	}
	return false
}

func TestImportRules(t *testing.T) {
	_, file, _, _ := runtime.Caller(0)
	root := filepath.Join(filepath.Dir(file), "..", "..")
	fset := token.NewFileSet()
	checked := 0
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if name := d.Name(); path != root && (strings.HasPrefix(name, ".") || name == "testdata" || name == "vendor") {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") {
			return nil
		}
		rel, _ := filepath.Rel(root, filepath.Dir(path))
		pkg := filepath.ToSlash(rel)
		r, ok := ruleFor(pkg)
		if !ok {
			t.Errorf("%s: package without an architecture rule, add one in archtest", pkg)
			return nil
		}
		f, err := parser.ParseFile(fset, path, nil, parser.ImportsOnly)
		if err != nil {
			return err
		}
		isTest := strings.HasSuffix(path, "_test.go")
		for _, spec := range f.Imports {
			imp, _ := strconv.Unquote(spec.Path.Value)
			switch {
			case isStdlib(imp):
			case imp == module+"/"+pkg:
			case allowed(imp, r.internal), allowed(imp, r.thirdParty):
			case isTest && allowed(imp, r.testOnly):
			default:
				name, _ := filepath.Rel(root, path)
				t.Errorf("%s: forbidden import %q", filepath.ToSlash(name), imp)
			}
		}
		checked++
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if checked < 20 {
		t.Fatalf("only %d files checked: the walk through the repository is broken", checked)
	}
}

func TestAllowed(t *testing.T) {
	cases := []struct {
		imp      string
		prefixes []string
		want     bool
	}{
		{module + "/internal/domain", []string{"internal/domain"}, true},
		{module + "/internal/domainx", []string{"internal/domain"}, false},
		{module + "/internal/app/memory", []string{"internal/app"}, false},
		{module + "/internal/adapters/postgres", []string{"internal/"}, true},
		{"github.com/jackc/pgx/v5/pgxpool", []string{"github.com/jackc/pgx/"}, true},
		{"github.com/aws/aws-sdk-go-v2/aws", []string{"github.com/jackc/pgx/"}, false},
		{"golang.org/x/image/draw", []string{"golang.org/x/image/"}, true},
		{"golang.org/x/image/draw", []string{"github.com/jackc/pgx/"}, false},
	}
	for _, c := range cases {
		if got := allowed(c.imp, c.prefixes); got != c.want {
			t.Errorf("allowed(%q, %v) = %v", c.imp, c.prefixes, got)
		}
	}
}
