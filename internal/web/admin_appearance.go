package web

import (
	"errors"
	"math"
	"net/http"
	"strings"

	"github.com/almageste/graphorama/internal/app"
	"github.com/almageste/graphorama/internal/domain"
)

// Appearance settings (F-38, F-62) and sanitized custom CSS (S-10).

// ColorField is an adjustable color of the theme.
type ColorField struct {
	ID, Token, Label, Value, Default string
}

// FontField is an adjustable font of the theme.
type FontField struct {
	ID, Token, Label string
	Options          []Option
}

// AppearanceView is the appearance form.
type AppearanceView struct {
	Themes         []Option
	Gallery, Photo []Option
	Colors         []ColorField
	Fonts          []FontField
	CustomCSS      string
	Removed        []string
	MaxCustomCSS   int
	HasStyle       bool
}

func (s *server) registerAdminAppearance(admin *http.ServeMux) {
	if s.opts.Admin.Settings == nil {
		return
	}
	admin.HandleFunc("GET /admin/appearance", s.withAdmin(s.adminAppearance))
	admin.HandleFunc("POST /admin/appearance", s.withAdmin(s.adminAppearanceSave))
}

func tokenID(token string) string { return "token-" + strings.TrimPrefix(token, "--") }

func (s *server) appearanceView(tr *translator, st domain.PortfolioSettings) AppearanceView {
	t := s.theme(st.Theme)
	v := AppearanceView{CustomCSS: st.CustomCSS, MaxCustomCSS: domain.MaxCustomCSS}
	for _, name := range s.themeNames() {
		v.Themes = append(v.Themes, Option{Value: name, Label: tr.T(s.themes[name].label), Selected: name == t.name})
	}
	for _, o := range []struct {
		v domain.GalleryLayout
		l string
	}{{domain.LayoutGrid, tr.T("Regular grid")}, {domain.LayoutMasonry, tr.T("Masonry (original proportions)")}} {
		v.Gallery = append(v.Gallery, Option{Value: string(o.v), Label: o.l, Selected: o.v == st.GalleryLayout})
	}
	for _, o := range []struct {
		v domain.PhotoLayout
		l string
	}{{domain.PhotoStandard, tr.T("Standard (photo and label)")}, {domain.PhotoFullscreen, tr.T("Full screen (dark background)")}} {
		v.Photo = append(v.Photo, Option{Value: string(o.v), Label: o.l, Selected: o.v == st.PhotoLayout})
	}
	for _, c := range t.desc.Colors {
		val := c.Default
		if x, ok := st.Tokens[c.Token]; ok && domain.IsHexColor(x) {
			val = strings.ToLower(x)
		}
		v.Colors = append(v.Colors, ColorField{ID: tokenID(c.Token), Token: c.Token, Label: tr.T(c.Label), Value: val, Default: c.Default})
	}
	for _, f := range t.desc.Fonts {
		cur := f.Default
		if x, ok := st.Tokens[f.Token]; ok {
			if _, known := t.desc.stack(x); known {
				cur = x
			}
		}
		field := FontField{ID: tokenID(f.Token), Token: f.Token, Label: tr.T(f.Label)}
		for _, c := range t.desc.Choices {
			label := tr.T(c.Label)
			if c.Key == f.Default {
				label += " · " + tr.T("default")
			}
			field.Options = append(field.Options, Option{Value: c.Key, Label: label, Selected: c.Key == cur})
		}
		v.Fonts = append(v.Fonts, field)
	}
	return v
}

func (s *server) adminAppearance(w http.ResponseWriter, r *http.Request, a adminRequest) {
	v := s.appearanceView(a.translator, a.Portfolio.Settings)
	v.HasStyle = s.styleURL(a.Portfolio) != ""
	data := s.adminPage(a, a.T("Appearance"), "appearance", v)
	if r.URL.Query().Get("ok") == "saved" {
		data.Notice = a.T("Appearance saved. The public site shows it within a minute.")
	}
	s.renderAdmin(w, r, http.StatusOK, "appearance", data)
}

// appearanceInput reads the form and checks it against the chosen theme; non-empty message: input
// refused.
func (s *server) appearanceInput(tr *translator, r *http.Request, current string) (app.AppearanceInput, string) {
	name := r.PostFormValue("theme")
	if name == "" {
		name = defaultTheme
	}
	in := app.AppearanceInput{GalleryLayout: domain.GalleryLayout(r.PostFormValue("gallery_layout")),
		PhotoLayout: domain.PhotoLayout(r.PostFormValue("photo_layout")), CustomCSS: r.PostFormValue("custom_css"), Tokens: map[string]string{}}
	t, ok := s.themes[name]
	if !ok {
		return in, tr.T("Unknown theme.")
	}
	if name != defaultTheme {
		in.Theme = name
	}
	// Theme change: the colors and fonts entered were those of the old theme; the new one starts
	// from its own values.
	if s.theme(current).name != t.name {
		return in, ""
	}
	values := map[string]string{}
	for _, c := range t.desc.Colors {
		v := strings.ToLower(strings.TrimSpace(r.PostFormValue(c.Token)))
		if v == "" {
			v = c.Default
		}
		if !domain.IsHexColor(v) {
			return in, tr.T("Invalid color for “%s”: six hexadecimal digits, for example #d7372b.", tr.T(c.Label))
		}
		values[c.Token] = v
		if v != c.Default {
			in.Tokens[c.Token] = v
		}
	}
	for _, pair := range t.desc.Contrast {
		if ratio := contrastRatio(values[pair[0]], values[pair[1]]); ratio < 4.5 {
			return in, tr.T("The text would be hard to read: contrast of %s:1 between the text and the background, at least %s:1 for accessibility.",
				tr.Number(math.Round(ratio*10)/10), tr.Number(4.5))
		}
	}
	for _, f := range t.desc.Fonts {
		v := r.PostFormValue(f.Token)
		if v == "" {
			v = f.Default
		}
		if _, ok := t.desc.stack(v); !ok {
			return in, tr.T("Unknown font.")
		}
		if v != f.Default {
			in.Tokens[f.Token] = v
		}
	}
	return in, ""
}

func appearanceError(tr *translator, err error) string {
	switch {
	case errors.Is(err, domain.ErrInvalidLayout):
		return tr.T("Unknown layout.")
	case errors.Is(err, domain.ErrTextTooLong):
		return tr.T("The custom CSS is over %d characters (not counting spaces and line breaks).", domain.MaxCustomCSS)
	case errors.Is(err, domain.ErrInvalidText):
		return tr.T("The custom CSS contains invisible characters that are not allowed.")
	case errors.Is(err, domain.ErrInvalidTheme), errors.Is(err, domain.ErrInvalidDesignToken):
		return tr.T("Invalid appearance setting.")
	}
	return ""
}

func (s *server) adminAppearanceSave(w http.ResponseWriter, r *http.Request, a adminRequest) {
	in, msg := s.appearanceInput(a.translator, r, a.Portfolio.Settings.Theme)
	if msg == "" {
		p, removed, err := s.opts.Admin.Settings.SaveAppearance(r.Context(), a.Portfolio.ID, in)
		switch {
		case err == nil && len(removed) == 0:
			s.redirect(w, r, "/admin/appearance?ok=saved", http.StatusSeeOther)
			return
		case err == nil:
			// The CSS was sanitized: what was removed is shown on the page itself.
			v := s.appearanceView(a.translator, p.Settings)
			v.HasStyle = s.styleURL(p) != ""
			for _, n := range removed {
				v.Removed = append(v.Removed, a.T(n.Format, n.Args...))
			}
			data := s.adminPage(a, a.T("Appearance"), "appearance", v)
			data.Notice = a.T("Appearance saved, with a corrected custom CSS: see what was removed.")
			s.renderAdmin(w, r, http.StatusOK, "appearance", data)
			return
		}
		if msg = appearanceError(a.translator, err); msg == "" {
			s.serverError(w, r, err)
			return
		}
	}
	// Input refused: the form shows again what was entered.
	st := a.Portfolio.Settings
	st.Theme, st.GalleryLayout, st.PhotoLayout, st.CustomCSS = in.Theme, in.GalleryLayout, in.PhotoLayout, in.CustomCSS
	st.Tokens = map[string]string{}
	for _, f := range s.theme(in.Theme).desc.Colors {
		st.Tokens[f.Token] = r.PostFormValue(f.Token)
	}
	for _, f := range s.theme(in.Theme).desc.Fonts {
		st.Tokens[f.Token] = r.PostFormValue(f.Token)
	}
	v := s.appearanceView(a.translator, st)
	data := s.adminPage(a, a.T("Appearance"), "appearance", v)
	data.Error = msg
	s.renderAdmin(w, r, http.StatusUnprocessableEntity, "appearance", data)
}
