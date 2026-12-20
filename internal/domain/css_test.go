package domain

import (
	"errors"
	"fmt"
	"strings"
	"testing"
)

func TestSanitizeCSSKeepsOrdinaryCSS(t *testing.T) {
	src := `/* titres */
.site-header h1 , .title::before { color: #D7372B; font-size: clamp(1.5rem, 4vw, 3rem) !important; letter-spacing: -0.02em }
a[href^="https"]:hover > span + em ~ b { --ombre: 0 2px 4px rgba(0,0,0,.2); box-shadow: var(--ombre); }
@media (min-width: 40em) and (prefers-reduced-motion: no-preference) {
  .grille { grid-template-columns: repeat(3, 1fr); transition: opacity .3s ease-in-out }
}
@supports (display: grid) { .x { display: grid } }
@keyframes apparition { from { opacity: 0 } 50% { opacity: .5 } to { opacity: 1 } }
@layer base, theme;
.citation::after { content: "\201C fin <\/style>"; }
.fond { background: url(/theme/papier.png) repeat, url("/media/p1/abc/480.jpg"); }
.parent { color: red; &:hover { color: blue; } }`
	got, removed, err := SanitizeCSS(src)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		".site-header h1 , .title::before {", "color: #D7372B;", "font-size: clamp(1.5rem, 4vw, 3rem) !important;", "letter-spacing: -0.02em;",
		`a[href^="https"]:hover > span + em ~ b {`, "--ombre: 0 2px 4px rgba(0,0,0,.2);", "box-shadow: var(--ombre);",
		"@media (min-width: 40em) and (prefers-reduced-motion: no-preference) {", "grid-template-columns: repeat(3, 1fr);",
		"@supports (display: grid) {", "@keyframes apparition {", "50% {", "@layer base, theme;",
		`content: "\201C fin \3c \/style>";`, `background: url("/theme/papier.png") repeat, url("/media/p1/abc/480.jpg");`,
		"&:hover {",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in:\n%s", want, got)
		}
	}
	if len(removed) != 0 || strings.Contains(got, "headings") {
		t.Errorf("unexpected removals: %v\n%s", removed, got)
	}
}

func TestSanitizeCSSRemovesDangerousParts(t *testing.T) {
	cases := []struct {
		name, src, gone, removed string
	}{
		{"import", `@import url("https://evil.example/x.css"); .a { color: red }`, "evil", "@import"},
		{"string import", `@import "x.css"; .a { color: red }`, "x.css", "@import"},
		{"external url", `.a { background: url(https://evil.example/p.png); color: red }`, "evil", "external url()"},
		{"protocol-relative url", `.a { background: url(//evil.example/p.png) }`, "evil", "external url()"},
		{"data url", `.a { background: url("data:image/svg+xml,<svg onload=alert(1)>") }`, "data:", "external url()"},
		{"javascript url", `.a { background: url(javascript:alert(1)) }`, "javascript", "declaration"},
		{"quoted javascript url", `.a { background: url("javascript:alert(1)") }`, "javascript", "external url()"},
		{"parent-path url", `.a { background: url(/media/../files/print.jpg) }`, "files", "external url()"},
		{"escaped url", `.a { background: \75 rl(https://evil.example/) }`, "evil", "declaration"},
		{"escaped property", `.a { b\61 ckground: red }`, "ckground", "invalid declaration"},
		{"image-set", `.a { background: image-set("https://evil.example/a.png" 1x) }`, "evil", "image-set"},
		{"expression", `.a { width: expression(alert(1)) }`, "alert", "expression"},
		{"behavior", `.a { behavior: url(/x.htc); color: red }`, "htc", "behavior"},
		{"moz-binding", `.a { -moz-binding: url(/x.xml#b) }`, "xml", "-moz-binding"},
		{"font-face", `@font-face { font-family: x; src: url(https://evil.example/f.woff2) }`, "evil", "@font-face"},
		{"unknown rule", `@namespace svg url(http://www.w3.org/2000/svg); .a { color: red }`, "w3.org", "@namespace"},
		{"selector escape", `.\3c script { color: red }`, "script", "invalid selector"},
		{"unclosed string", ".a { content: \"x\n; color: red }", `"x`, "declaration"},
		{"html tag", `</style><script>alert(1)</script>`, "script>", "outside any rule"},
		{"url in @supports", `@supports (background: url(https://evil.example/)) { .a { color: red } }`, "evil", "@supports"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, removed, err := SanitizeCSS(c.src)
			if err != nil {
				t.Fatal(err)
			}
			if strings.Contains(got, c.gone) {
				t.Errorf("%q kept:\n%s", c.gone, got)
			}
			if !strings.Contains(fmt.Sprint(removed), c.removed) {
				t.Errorf("retraits %v, want %q", removed, c.removed)
			}
			if strings.Contains(c.src, "color: red") && !strings.Contains(got, "color: red") && c.name != "selector escape" && c.name != "unclosed string" && c.name != "url in @supports" {
				t.Errorf("the rest should have been kept:\n%s", got)
			}
			if strings.Contains(got, "</") {
				t.Errorf("raw “<” in the output:\n%s", got)
			}
		})
	}
}

func TestSanitizeCSSLimits(t *testing.T) {
	// The bound counts characters other than white space: minified CSS close to the limit passes,
	// and its reformatted version, displayed by the admin, can be saved again (J3 QA, B1).
	minified := strings.Repeat(`a{b:"<"}`, (MaxCustomCSS-8)/8)
	out, _, err := SanitizeCSS(minified)
	if err != nil {
		t.Fatalf("minified CSS under the limit refused: %v", err)
	}
	if _, _, err := SanitizeCSS(out); err != nil {
		t.Errorf("reformatted CSS refused when saved again: %v", err)
	}
	if _, _, err := SanitizeCSS(strings.Repeat("a", MaxCustomCSS+1)); !errors.Is(err, ErrTextTooLong) {
		t.Errorf("too long: %v", err)
	}
	if _, _, err := SanitizeCSS(".a { color: red }\u202e"); !errors.Is(err, ErrInvalidText) {
		t.Errorf("invisible character: %v", err)
	}
	deep := strings.Repeat("@media print { ", 20) + ".a { color: red }" + strings.Repeat(" }", 20)
	got, removed, _ := SanitizeCSS(deep)
	if strings.Count(got, "@media") > maxCSSDepth || len(removed) == 0 {
		t.Errorf("nesting: %d levels, %v", strings.Count(got, "@media"), removed)
	}
	// Unclosed blocks, stray closing tokens: never a panic, balanced output.
	for _, src := range []string{".a { color: red", "}}} .a { color: red }", "@media (x {", "url(", `"`, "\\", ".a{b:c(}", "@", "#", "/*"} {
		got, _, err := SanitizeCSS(src)
		if err != nil || strings.Count(got, "{") != strings.Count(got, "}") {
			t.Errorf("%q → %q, %v", src, got, err)
		}
	}
	// Idempotent: sanitizing twice gives the same text.
	src := `.a > b:hover { color: #fff; background: url(/theme/x.png) } @media print { .b { display: none } }`
	once, _, _ := SanitizeCSS(src)
	twice, removed, _ := SanitizeCSS(once)
	if once != twice || len(removed) != 0 {
		t.Errorf("not idempotent :\n%s\n---\n%s\n%v", once, twice, removed)
	}
}

func FuzzSanitizeCSS(f *testing.F) {
	for _, s := range []string{".a { color: red }", "@media x { .b { c: d } }", `.a { background: url("/x") }`, `@import "x";`} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, src string) {
		got, _, err := SanitizeCSS(src)
		if err != nil {
			return
		}
		if strings.Contains(got, "</") || strings.Contains(got, "<!") || strings.Contains(strings.ToLower(got), "@import") {
			t.Fatalf("dangerous output: %q", got)
		}
		again, removed, err := SanitizeCSS(got)
		if err != nil || again != got || len(removed) != 0 {
			t.Fatalf("not idempotent: %q → %q (%v, %v)", got, again, removed, err)
		}
	})
}

func TestSanitizeCSSStrayClosers(t *testing.T) {
	got, _, _ := SanitizeCSS(`.a { b: url)(https://evil.example/x.png) } .ok { color: red }`)
	if strings.Contains(got, "evil") || !strings.Contains(got, "color: red") {
		t.Errorf("stray closing token:\n%s", got)
	}
}
