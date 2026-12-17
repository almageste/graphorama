package markdown

import (
	"strings"
	"testing"
)

func TestToHTML(t *testing.T) {
	r := New()
	cases := []struct {
		in, want, forbidden string
	}{
		{"Au *matin*", "<p>Au <em>matin</em></p>", ""},
		{"<script>alert(1)</script>", "", "<script"},
		{"[x](javascript:alert(1))", "", "javascript:"},
		{`<img src=x onerror="alert(1)">`, "", "onerror"},
		{"Voir https://example.com", `<a href="https://example.com">`, ""},
		{"# Titre", "<h2>Titre</h2>", "<h1"},
		{"# Titre\n\n###### Fin", "<h6>Fin</h6>", "<h7"},
		{"## Section", "<h2>Section</h2>", "<h3"},
		{"# Titre\n\n## Section", "<h3>Section</h3>", "<h1"},
	}
	for _, c := range cases {
		got, err := r.ToHTML(c.in)
		if err != nil {
			t.Fatal(err)
		}
		if c.want != "" && !strings.Contains(got, c.want) {
			t.Errorf("%q → %q, want %q", c.in, got, c.want)
		}
		if c.forbidden != "" && strings.Contains(got, c.forbidden) {
			t.Errorf("%q → %q contains %q", c.in, got, c.forbidden)
		}
	}
}
