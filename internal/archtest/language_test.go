package archtest

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// frenchWords are frequent French words that do not exist in English. "sans" and "est" are left
// out: font names and time zones.
var frenchWords = regexp.MustCompile(`(?i)(^|[^\p{L}\d_/.-])(les|des|une|pour|avec|dans|sont|aucune?|cette|qui|sur|chaque|leurs?|être|déjà|depuis|sauf|seulement|lorsque|puis|même|introuvable|requis|nous|vous|votre|vos|du|au|aux|et|d'une?|n'est|qu'|l'on|accroche|erreur|fichiers?|réglages?|titres?|légendes?|prix|langue|adresse|aide|voir|nouveau|nouvelle)([^\p{L}\d_-]|$)`)

// TestCodeIsInEnglish checks that no French text comes back in the code, the scripts and their
// messages. French belongs in the interface translations (themes/*/locales), in the French
// documentation and in sample data.
func TestCodeIsInEnglish(t *testing.T) {
	const root = "../.."
	extensions := []string{".go", ".js", ".css", ".html", ".xml", ".json", ".sql", ".sh", ".py", ".yml", ".yaml", ".env", ".example"}
	skipped := []string{
		"themes/default/locales",            // translations of the interface
		"site/src/content/i18n",             // words of the search of the documentation site
		"tools/demo-maquette/manifest.json", // content of a French sample gallery
		"internal/archtest/language_test.go",
		"site/dist", // built documentation site, with its French pages
		"site/.astro",
	}
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		if d.IsDir() {
			if rel == ".git" || rel == "data" || d.Name() == "node_modules" || slices.Contains(skipped, rel) {
				return filepath.SkipDir
			}
			return nil
		}
		name := d.Name()
		if slices.Contains(skipped, rel) || (!slices.Contains(extensions, filepath.Ext(name)) && name != "Dockerfile") {
			return nil
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		isTest := strings.HasSuffix(name, "_test.go") || strings.HasPrefix(rel, "internal/contracttest/") ||
			strings.HasPrefix(rel, "internal/adapters/stripe/stripetest/")
		for i, line := range strings.Split(string(data), "\n") {
			// Tests use French sample data: only their comments are checked.
			if isTest && !strings.HasPrefix(strings.TrimSpace(line), "//") {
				continue
			}
			if m := frenchWords.FindStringSubmatch(line); m != nil {
				t.Errorf("%s:%d: French word %q in %q", rel, i+1, m[2], strings.TrimSpace(line))
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
