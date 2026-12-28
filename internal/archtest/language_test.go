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

const installer = "tools/install/install.sh"

var (
	installerMessage     = regexp.MustCompile(`(?:^|[\s{(;])(?:t|say|step|warn|die|confirm) '([^']+)'`)
	installerTranslation = regexp.MustCompile(`(?m)^  \['([^']+)'\]=`)
)

// TestInstallerTranslations checks that each message of the installer and of the command of the server
// has its French translation, with the same values, and that no translation is left over (F-56).
func TestInstallerTranslations(t *testing.T) {
	data, err := os.ReadFile("../../" + installer)
	if err != nil {
		t.Fatal(err)
	}
	_, rest, begin := strings.Cut(string(data), "# BEGIN FRENCH\n")
	table, code, end := strings.Cut(rest, "# END FRENCH\n")
	if !begin || !end {
		t.Fatal("no table of translations")
	}
	translated := map[string]bool{}
	for _, m := range installerTranslation.FindAllStringSubmatchIndex(table, -1) {
		text := table[m[2]:m[3]]
		translated[text] = true
		line, _, _ := strings.Cut(table[m[1]:], "\n")
		if got, want := strings.Count(line, "%s"), strings.Count(text, "%s"); got != want {
			t.Errorf("translation of %q: %d values, expected %d", text, got, want)
		}
	}
	messages := installerMessage.FindAllStringSubmatch(code, -1)
	if len(messages) < 50 {
		t.Fatalf("only %d messages found", len(messages))
	}
	for _, m := range messages {
		if !translated[m[1]] {
			t.Errorf("no French translation of %q", m[1])
		}
	}
	for text := range translated {
		if !strings.Contains(code, "'"+text+"'") {
			t.Errorf("translation of a message that no longer exists: %q", text)
		}
	}
	for _, m := range regexp.MustCompile(`(?:^|\s)(?:say|step|warn|die|confirm) "[^$]`).FindAllString(code, -1) {
		t.Errorf("message in double quotes, never translated: %q", m)
	}
}

// TestCodeIsInEnglish checks that no French text comes back in the code, the scripts and their
// messages. French belongs in the interface translations (themes/*/locales, and the table of the
// installer), in the French documentation and in sample data.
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
		"site/public", // files copied by site/sync.mjs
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
		translations := false
		for i, line := range strings.Split(string(data), "\n") {
			// The installer is a single file, downloaded on its own: it carries its translations.
			if rel == installer && (line == "# BEGIN FRENCH" || line == "# END FRENCH") {
				translations = line == "# BEGIN FRENCH"
			}
			if translations {
				continue
			}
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
