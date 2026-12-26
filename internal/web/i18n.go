package web

import (
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"io/fs"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/almageste/graphorama/internal/domain"
)

// Interface languages (F-55). The source text of every message is English and doubles as its
// key: T("Your cart is empty."). The theme holds the other languages in locales/<locale>.json,
// a flat object from English text to translated text. A message missing from the catalog shows
// in English, and a test checks that none is.
//
// Texts written by the photographer (titles, captions, pages) are never translated.

// translator writes messages, dates, numbers and prices in one language.
type translator struct {
	locale  domain.Locale
	catalog map[string]string
}

// loadTranslators reads the catalogs of a theme, one translator per locale. A theme may ship
// its own file, for the texts of its own templates: base completes it.
func loadTranslators(theme fs.FS, base map[domain.Locale]*translator) (map[domain.Locale]*translator, error) {
	out := map[domain.Locale]*translator{}
	for _, l := range domain.Locales {
		tr := &translator{locale: l, catalog: map[string]string{}}
		if b := base[l]; b != nil {
			for k, v := range b.catalog {
				tr.catalog[k] = v
			}
		}
		name := "locales/" + string(l) + ".json"
		raw, err := fs.ReadFile(theme, name)
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return nil, fmt.Errorf("%s: %w", name, err)
		}
		if err == nil {
			var own map[string]string
			if err := json.Unmarshal(raw, &own); err != nil {
				return nil, fmt.Errorf("%s: %w", name, err)
			}
			for k, v := range own {
				if !sameArguments(k, v) {
					return nil, fmt.Errorf("%s: %q and its translation do not take the same arguments", name, k)
				}
				tr.catalog[k] = v
			}
		}
		out[l] = tr
	}
	return out, nil
}

// sameArguments checks that a translation takes the arguments of its message, in the same
// order: otherwise fmt would print "%!d(string=…)" to visitors. Each form of a plural takes
// the number, or leaves it out, and none may be missing.
func sameArguments(msg, translated string) bool {
	if !strings.Contains(msg, "|") {
		return verbs(msg) == verbs(translated)
	}
	forms, translatedForms := strings.Split(msg, "|"), strings.Split(translated, "|")
	if len(translatedForms) != len(forms) {
		return false
	}
	for _, form := range append(forms, translatedForms...) {
		if v := verbs(form); v != "" && v != "d" {
			return false
		}
	}
	return true
}

// verbs lists the formatting verbs of a message, in order, escaped percent signs included.
func verbs(msg string) string {
	var b strings.Builder
	for i := 0; i+1 < len(msg); i++ {
		if msg[i] == '%' {
			i++
			if strings.IndexByte("sdqv%", msg[i]) >= 0 {
				b.WriteByte(msg[i])
			}
		}
	}
	return b.String()
}

// T translates msg, then formats it when there are arguments.
func (t *translator) T(msg string, args ...any) string {
	if s, ok := t.catalog[msg]; ok {
		msg = s
	}
	if len(args) == 0 {
		return msg
	}
	return fmt.Sprintf(msg, args...)
}

// N translates a "singular|plural" message and formats it with n. French uses the singular
// for zero, English the plural. A form may leave the number out ("Its photo|Its %d photos").
func (t *translator) N(msg string, n int) string {
	one, many, _ := strings.Cut(t.T(msg), "|")
	form := many
	if n == 1 || (n == 0 && t.locale == domain.LocaleFrench) {
		form = one
	}
	if !strings.Contains(form, "%d") {
		return form
	}
	return fmt.Sprintf(form, n)
}

var (
	frenchMonths = [...]string{"janvier", "février", "mars", "avril", "mai", "juin", "juillet", "août", "septembre", "octobre", "novembre", "décembre"}
)

// Date writes a day: "14 July 2025", « 14 juillet 2025 ».
func (t *translator) Date(d time.Time) string {
	if t.locale == domain.LocaleFrench {
		return fmt.Sprintf("%d %s %d", d.Day(), frenchMonths[d.Month()-1], d.Year())
	}
	return d.Format("2 January 2006")
}

// Time writes a day and time in the time zone of the administration.
func (t *translator) Time(d time.Time) string {
	d = d.In(adminZone)
	if t.locale == domain.LocaleFrench {
		return fmt.Sprintf("%s, %d h %02d", t.Date(d), d.Hour(), d.Minute())
	}
	return t.Date(d) + ", " + d.Format("15:04")
}

// Price writes an amount: "€1,250" and "€45.50", « 1 250 € » and « 45,50 € » (with
// no-break spaces).
func (t *translator) Price(cents int, currency string) string {
	french := t.locale == domain.LocaleFrench
	group, point := ",", "."
	if french {
		group, point = "\u202f", ","
	}
	digits := strconv.Itoa(cents / 100)
	var b strings.Builder
	for i, r := range digits {
		if i > 0 && (len(digits)-i)%3 == 0 {
			b.WriteString(group)
		}
		b.WriteRune(r)
	}
	if rest := cents % 100; rest != 0 {
		fmt.Fprintf(&b, "%s%02d", point, rest)
	}
	switch {
	case french && currency == "EUR":
		return b.String() + "\u00a0€"
	case french:
		return b.String() + "\u00a0" + currency
	case currency == "EUR":
		return "€" + b.String()
	}
	return currency + "\u00a0" + b.String()
}

// Number writes a decimal number: "2.8", « 2,8 ».
func (t *translator) Number(f float64) string {
	s := strconv.FormatFloat(f, 'f', -1, 64)
	if t.locale == domain.LocaleFrench {
		s = strings.Replace(s, ".", ",", 1)
	}
	return s
}

// msg marks a message stored for later translation (tables of labels), so that the test of
// the catalogs finds it.
func msg(s string) string { return s }

// tr returns the translator of a portfolio.
func (s *server) tr(p domain.Portfolio) *translator { return s.trLocale(p.Settings.Locale) }

func (s *server) trLocale(l domain.Locale) *translator {
	if t, ok := s.translators[l]; ok {
		return t
	}
	return s.translators[domain.DefaultLocale]
}

// visitorTr picks a language for the few answers given before the portfolio is known (unknown
// host, too many requests, refused origin): the first supported one in Accept-Language.
func (s *server) visitorTr(r *http.Request) *translator {
	for _, part := range strings.Split(r.Header.Get("Accept-Language"), ",") {
		tag, _, _ := strings.Cut(strings.TrimSpace(part), ";")
		lang, _, _ := strings.Cut(strings.ToLower(tag), "-")
		if t, ok := s.translators[domain.Locale(lang)]; ok {
			return t
		}
	}
	return s.translators[domain.DefaultLocale]
}

// templateFuncs gives templates:
//   - base, the sub-path to put before every hard-coded link: href="{{base}}/photos";
//   - t and tn, which translate a message: {{t "Order %s" .Ref}}, {{tn "%d photo|%d photos" .Count}};
//   - lang and ogLocale, the language of the page.
//
// Admin templates also have static, the folder of the static files, with its version (P-02).
func templateFuncs(base string, tr *translator) template.FuncMap {
	return template.FuncMap{
		"base": func() string { return base },
		"t":    tr.T,
		"tn":   tr.N,
		"lang": func() string { return string(tr.locale) },
		"ogLocale": func() string {
			if tr.locale == domain.LocaleFrench {
				return "fr_FR"
			}
			return "en_GB"
		},
	}
}
