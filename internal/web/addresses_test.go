package web

import (
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"testing"
)

// TestAddressesAreEnglish: addresses, their parameters and the form fields carry no French name,
// whatever the language of the interface.
func TestAddressesAreEnglish(t *testing.T) {
	var files []string
	for _, pattern := range []string{"*.go", "../../themes/default/templates/*.html", "../../themes/default/templates/admin/*.html", "../../themes/default/static/*"} {
		m, err := filepath.Glob(pattern)
		if err != nil {
			t.Fatal(err)
		}
		files = append(files, m...)
	}
	french := regexp.MustCompile(`/(panier|merci|produits|commandes|reglages|apparence|jetons|supprimer|fusionner|deplacer|accepter|rejeter|seuil|statut|fichier|revoquer)["?/{]` +
		`|[?&"](achat|panier|commande|quantite|produit|sens|raison|statut|erreur|retour|vue|seuil)=` +
		`|name="(achat|panier|commande|quantite|produit|sens|raison|statut|erreur|retour|vue|seuil|article)"` +
		`|--(couleur|police)`)
	for _, f := range files {
		if filepath.Base(f) == "addresses_test.go" {
			continue
		}
		b, err := os.ReadFile(f)
		if err != nil {
			continue // folder (fonts)
		}
		for _, m := range french.FindAllString(string(b), -1) {
			if f == "checkout.go" && m == `/merci"` {
				continue // return address of the payments opened before the translation
			}
			t.Errorf("%s: %s", f, m)
		}
	}
}

// A payment opened before the addresses were translated comes back to the former address.
func TestFormerPaymentReturnAddress(t *testing.T) {
	f, _ := salesFixture(t)
	w := get(f.handler, "localhost", "/merci?commande=cs_1&panier=vide")
	if w.Code != http.StatusSeeOther || w.Header().Get("Location") != "/thanks?cart=empty&order=cs_1" {
		t.Errorf("%d %q", w.Code, w.Header().Get("Location"))
	}
}
