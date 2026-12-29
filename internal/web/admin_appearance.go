package web

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"math"
	"net/http"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/almageste/graphorama/internal/app"
	"github.com/almageste/graphorama/internal/domain"
)

// Appearance editor (F-65, F-66, F-68) and sanitized custom CSS (S-10). Every change goes to a
// draft, shown in a preview made of the real pages of the site; the public site only changes on
// publication. The page works without JavaScript, the script makes it immediate.

// SetCard is a ready-made set of values: a style or a pair of fonts.
type SetCard struct {
	Key, Label string
	Selected   bool
}

// SwatchView is a suggested color. Class carries the color: the policy of the site forbids inline
// styles.
type SwatchView struct {
	Label, Value, Class string
	Selected            bool
}

// ColorField is an adjustable color of the theme.
type ColorField struct {
	ID, Token, Label, Hint, Value string
	Swatches                      []SwatchView
}

// VariantField is a yes/no setting of a title: italics, bold, small capitals.
type VariantField struct {
	Name, Value, Label, Class string
	On                        bool
}

// FontField is an adjustable font of the theme.
type FontField struct {
	ID, Token, Label string
	// Sample is the text shown in each font offered; Chosen, the font in use.
	Sample   string
	Chosen   Option
	Options  []Option
	Variants []VariantField
	// NoteID and Note: the font lacks a variant, the browser imitates it.
	NoteID, Note string
}

// AppearanceView is the appearance editor.
type AppearanceView struct {
	Themes         []Option
	Styles, Pairs  []SetCard
	Colors         []ColorField
	Fonts          []FontField
	Gallery, Photo []Option
	// Name, Subtitle, Tagline and Intro are the texts (F-67); IntroHint, what an empty Intro shows.
	Name, Subtitle, Tagline, Intro, IntroHint string
	// HeaderLogo: the top of the site shows the logo; Logo is the file, even when it is not shown.
	HeaderLogo bool
	Logo       domain.LogoID
	LogoURL    string
	// LogoLost: the logo can hardly be seen on the background of the site.
	LogoLost  bool
	LogoSizes []Option
	// Icon is the file of the icon, empty for the one of the theme; IconURL is the picture shown.
	Icon         domain.LogoID
	IconURL      string
	CustomCSS    string
	Removed      []string
	MaxCustomCSS int
	// Style is the ready-made style the draft started from; empty: the default one.
	Style string
	// Status sums up the state of the draft; Summaries, the state of each section.
	Status    string
	Summaries map[string]string
	// Readable: enough contrast between the text and the background (F-68); Verdict says how much.
	Readable bool
	Verdict  string
	// Changed: the draft differs from the site; ChangedList names what does.
	Changed     bool
	ChangedList string
	HasPrevious bool
	// Confirm shows the confirmation, JustPublished the result of the publication, JustRolledBack the
	// one of the return to the previous version.
	Confirm, JustPublished, JustRolledBack bool
	// PreviewSeries, PreviewPhoto: the site has such a page to show.
	PreviewSeries, PreviewPhoto bool
}

func (s *server) registerAdminAppearance(admin *http.ServeMux) {
	if s.opts.Admin.Appearance == nil {
		return
	}
	admin.HandleFunc("GET /admin/appearance", s.withAdmin(s.adminAppearance))
	admin.HandleFunc("POST /admin/appearance", s.withAdmin(s.adminAppearanceSave))
	admin.HandleFunc("GET /admin/appearance/choices.css", s.withAdmin(s.adminAppearanceChoices))
	admin.HandleFunc("GET /admin/appearance/export", s.withAdmin(s.adminLookExport))
	admin.HandleFunc("POST /admin/appearance/import", s.withAdmin(s.adminLookImport))
	admin.HandleFunc("POST /admin/appearance/logo", s.withAdmin(s.adminLogoUpload))
	admin.HandleFunc("POST /admin/appearance/icon", s.withAdmin(s.adminIconUpload))
	admin.HandleFunc("GET /admin/preview/{page}", s.withAdmin(s.adminPreview))
}

func tokenID(token string) string { return "token-" + strings.TrimPrefix(token, "--") }

func swatchClass(color string) string { return "swatch-" + strings.TrimPrefix(color, "#") }

// matches tells whether the values of a ready-made set are all in place.
func (set tokenSet) matches(d themeDesc, values map[string]string, only func(token string) bool) bool {
	for token, v := range d.tokens(set.Tokens) {
		if only(token) && values[token] != v {
			return false
		}
	}
	return true
}

func anyToken(string) bool { return true }

func (d themeDesc) isColor(token string) bool {
	return slices.ContainsFunc(d.Colors, func(c colorDesc) bool { return c.Token == token })
}

func (d themeDesc) isFont(token string) bool { return !d.isColor(token) }

// style returns the ready-made style an appearance started from; the first one by default.
func (d themeDesc) style(key string) (tokenSet, bool) {
	if i := slices.IndexFunc(d.Styles, func(x tokenSet) bool { return x.Key == key }); i >= 0 {
		return d.Styles[i], true
	}
	if key == "" && len(d.Styles) > 0 {
		return d.Styles[0], true
	}
	return tokenSet{}, false
}

// styleKey is the stored form of a style: empty for the first one, so that coming back to it on a new
// site is not a change.
func (d themeDesc) styleKey(key string) string {
	if key == d.Styles[0].Key {
		return ""
	}
	return key
}

func fontNote(tr *translator, d themeDesc, f fontDesc, values map[string]string) string {
	c, _ := d.choice(values[f.Token])
	switch {
	case f.Variants == "":
	case c.NoBold && values[f.Variants+"-weight"] == "bold":
		return tr.T("%s has no true bold: the browser imitates it, less finely.", c.Label)
	case c.NoItalic && values[f.Variants+"-style"] == "italic":
		return tr.T("%s has no true italics: the browser imitates them, less finely.", c.Label)
	}
	return ""
}

// fontSample is the text that shows the fonts offered for a token: the kind of text it is used for.
func fontSample(tr *translator, token, siteName string) string {
	switch token {
	case "--font-site-name":
		return siteName
	case "--font-photo-title":
		return tr.T("The pier")
	case "--font-body":
		return tr.T("Long exposure, January 2026.")
	}
	return tr.T("Winter coast")
}

func (s *server) appearanceView(ctx context.Context, tr *translator, st app.AppearanceState) AppearanceView {
	a := st.Draft.Appearance()
	t := s.theme(a.Theme)
	d := t.desc
	values := d.tokens(a.Tokens)
	v := AppearanceView{Style: a.Style, CustomCSS: a.CustomCSS, MaxCustomCSS: domain.MaxCustomCSS, Changed: st.Changed, HasPrevious: st.HasPrevious, Readable: true}
	v.Name, v.Subtitle = domain.SplitName(a.Name)
	v.Tagline, v.Intro, v.HeaderLogo, v.Logo = a.Tagline, a.Intro, a.Header == domain.HeaderLogo, a.Logo.ID
	if a.Logo.ID != "" {
		v.LogoURL = s.path(logoURL(a.Logo.ID))
		if a.Header == domain.HeaderLogo && len(d.Contrast) > 0 {
			// A missing or damaged file gives no advice.
			if f, err := s.opts.Logos.Find(ctx, st.Draft.ID, a.Logo.ID); err == nil {
				v.LogoLost = logoLost(f.PNG, values[d.Contrast[0][1]])
			}
		}
	}
	v.Icon, v.IconURL = a.Icon.ID, s.path(t.staticPath()+"/favicon.svg")
	if a.Icon.ID != "" {
		v.IconURL = s.path(logoURL(a.Icon.ID))
	}
	for _, x := range []struct {
		value domain.LogoSize
		label string
	}{{domain.LogoSmall, tr.T("Small")}, {domain.LogoMedium, tr.T("Medium")}, {domain.LogoLarge, tr.T("Large")}} {
		v.LogoSizes = append(v.LogoSizes, Option{Value: string(x.value), Label: x.label, Selected: x.value == a.LogoSize})
	}
	for _, name := range s.themeNames() {
		v.Themes = append(v.Themes, Option{Value: name, Label: tr.T(s.themes[name].label), Selected: name == t.name})
	}
	style, hasStyle := d.style(a.Style)
	for _, x := range d.Styles {
		v.Styles = append(v.Styles, SetCard{Key: x.Key, Label: tr.T(x.Label), Selected: hasStyle && x.Key == style.Key})
	}
	pair := tr.T("Your own choice")
	for _, x := range d.Pairs {
		on := x.matches(d, values, d.isFont)
		if on {
			pair = tr.T(x.Label)
		}
		v.Pairs = append(v.Pairs, SetCard{Key: x.Key, Label: tr.T(x.Label), Selected: on})
	}
	for _, c := range d.Colors {
		field := ColorField{ID: tokenID(c.Token), Token: c.Token, Label: tr.T(c.Label), Value: values[c.Token]}
		if c.Hint != "" {
			field.Hint = tr.T(c.Hint)
		}
		for _, sw := range c.Swatches {
			field.Swatches = append(field.Swatches, SwatchView{Label: tr.T(sw.Label), Value: sw.Value, Class: swatchClass(sw.Value), Selected: sw.Value == values[c.Token]})
		}
		v.Colors = append(v.Colors, field)
	}
	variantLabels := []string{tr.T("Italics"), tr.T("Bold"), tr.T("Small capitals")}
	for _, f := range d.Fonts {
		field := FontField{ID: tokenID(f.Token), Token: f.Token, Label: tr.T(f.Label), Sample: fontSample(tr, f.Token, v.Name), NoteID: "note-" + tokenID(f.Token), Note: fontNote(tr, d, f, values)}
		for _, c := range d.Choices {
			o := Option{Value: c.Key, Label: c.Label, Selected: c.Key == values[f.Token]}
			if o.Selected {
				field.Chosen = o
			}
			field.Options = append(field.Options, o)
		}
		if f.Variants != "" {
			for i, x := range fontVariants {
				name := f.Variants + x.Suffix
				field.Variants = append(field.Variants, VariantField{Name: name, Value: x.On, Label: variantLabels[i], Class: "is-" + x.On, On: values[name] == x.On})
			}
		}
		v.Fonts = append(v.Fonts, field)
	}
	gallery, photo := tr.T("Regular grid"), tr.T("Photo and caption")
	if a.GalleryLayout == domain.LayoutMasonry {
		gallery = tr.T("Masonry")
	}
	if a.PhotoLayout == domain.PhotoFullscreen {
		photo = tr.T("Full screen")
	}
	v.Gallery = []Option{{Value: string(domain.LayoutGrid), Label: tr.T("Regular grid"), Selected: a.GalleryLayout != domain.LayoutMasonry},
		{Value: string(domain.LayoutMasonry), Label: tr.T("Masonry"), Selected: a.GalleryLayout == domain.LayoutMasonry}}
	v.Photo = []Option{{Value: string(domain.PhotoStandard), Label: tr.T("Photo and caption"), Selected: a.PhotoLayout != domain.PhotoFullscreen},
		{Value: string(domain.PhotoFullscreen), Label: tr.T("Full screen"), Selected: a.PhotoLayout == domain.PhotoFullscreen}}

	colors := tr.T("Text easy to read")
	if len(d.Contrast) > 0 {
		v.Verdict = tr.T("Readable")
		if contrastRatio(values[d.Contrast[0][0]], values[d.Contrast[0][1]]) >= 7 {
			v.Verdict = tr.T("Very readable")
		}
	}
	if _, _, _, low := d.lowContrast(values); low {
		v.Readable, colors = false, tr.T("Text hard to read")
	}
	styleSum := t.label
	if hasStyle {
		styleSum = tr.T(style.Label)
		if !style.matches(d, values, anyToken) || cmp.Or(style.GalleryLayout, string(domain.LayoutGrid)) != string(a.GalleryLayout) ||
			cmp.Or(style.PhotoLayout, string(domain.PhotoStandard)) != string(a.PhotoLayout) {
			styleSum = tr.T("%s, adjusted", styleSum)
		}
	}
	css := tr.T("Optional")
	if strings.TrimSpace(a.CustomCSS) != "" {
		css = tr.T("Custom CSS in use")
	}
	header, texts := a.Name, tr.T("Tagline and presentation")
	if v.HeaderLogo {
		header = tr.T("Logo")
	}
	switch {
	case a.Tagline == "" && a.Intro == "":
		texts = tr.T("None")
	case a.Intro == "":
		texts = tr.T("Tagline only")
	}
	icon := tr.T("Icon of the theme")
	if v.Icon != "" {
		icon = tr.T("Your picture")
	}
	v.Summaries = map[string]string{"logo": header, "icon": icon, "texts": texts, "style": styleSum, "colors": colors, "fonts": pair, "pages": gallery + ", " + photo, "advanced": css}
	v.ChangedList = strings.Join(changedParts(tr, d, st), ", ")
	switch {
	case !st.Changed:
		v.Status = tr.T("Everything is online. Try things out: nothing changes on the site before you publish.")
	case !v.Readable:
		v.Status = tr.T("Correct the colors to be able to publish.")
	default:
		v.Status = tr.T("Your changes are saved. The site online has not changed yet.")
	}
	return v
}

// changedParts names the sections whose settings differ from the site.
func changedParts(tr *translator, d themeDesc, st app.AppearanceState) (parts []string) {
	a, b := st.Draft.Appearance(), st.Published.Appearance()
	add := func(changed bool, label string) {
		if changed {
			parts = append(parts, label)
		}
	}
	add(a.Style != b.Style || a.Theme != b.Theme, tr.T("style"))
	x, y := d.tokens(a.Tokens), d.tokens(b.Tokens)
	differ := func(only func(string) bool) bool {
		for token := range x {
			if only(token) && x[token] != y[token] {
				return true
			}
		}
		return false
	}
	add(differ(d.isColor), tr.T("colors"))
	add(differ(d.isFont), tr.T("fonts"))
	add(a.Name != b.Name || a.Header != b.Header || a.Logo != b.Logo || a.LogoSize != b.LogoSize, tr.T("logo and name"))
	add(a.Icon != b.Icon, tr.T("site icon"))
	add(a.Tagline != b.Tagline || a.Intro != b.Intro, tr.T("home page texts"))
	add(a.GalleryLayout != b.GalleryLayout || a.PhotoLayout != b.PhotoLayout, tr.T("layouts"))
	add(a.CustomCSS != b.CustomCSS, tr.T("CSS"))
	return parts
}

func (s *server) adminAppearance(w http.ResponseWriter, r *http.Request, a adminRequest) {
	st, err := s.opts.Admin.Appearance.State(r.Context(), a.Portfolio.ID)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	v := s.appearanceView(r.Context(), a.translator, st)
	q := r.URL.Query()
	v.Confirm = q.Has("confirm") && v.Changed && v.Readable
	v.JustPublished = q.Get("ok") == "published" && !v.Changed && v.HasPrevious
	v.JustRolledBack = q.Get("ok") == "rollback" && v.HasPrevious
	s.renderAppearance(w, r, http.StatusOK, a, v, "")
}

func (s *server) renderAppearance(w http.ResponseWriter, r *http.Request, status int, a adminRequest, v AppearanceView, msg string) {
	page, err := app.ShowHome{Gallery: s.opts.Gallery}.Execute(r.Context(), a.Portfolio.ID)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	v.IntroHint = defaultIntro(a.translator, len(page.Series))
	v.PreviewSeries, v.PreviewPhoto = len(page.Series) > 0, len(page.Recent) > 0
	data := s.adminPage(a, a.T("Appearance"), "appearance", v)
	data.Error = msg
	data.Styles = []string{s.path("/admin/appearance/choices.css")}
	s.renderAdmin(w, r, status, "appearance", data)
}

// appearanceInput reads the form and checks it against the chosen theme; non-empty message: input
// refused. apply, optional, is a ready-made choice: “style:…”, “pair:…”, “color:…”, “fix”.
func (s *server) appearanceInput(tr *translator, r *http.Request, current domain.Appearance) (domain.Appearance, string) {
	name := cmp.Or(r.PostFormValue("theme"), defaultTheme)
	in := current
	in.Theme, in.Tokens, in.CustomCSS = "", nil, r.PostFormValue("custom_css")
	in.GalleryLayout, in.PhotoLayout = domain.GalleryLayout(r.PostFormValue("gallery_layout")), domain.PhotoLayout(r.PostFormValue("photo_layout"))
	// A field that was not sent keeps its value.
	field := func(name string, set func(v string)) {
		if r.PostForm.Has(name) {
			set(r.PostForm.Get(name))
		}
	}
	field("name", func(v string) { in.Name = domain.JoinName(v, r.PostForm.Get("subtitle")) })
	// The tagline is one paragraph: a line break typed in the field is a space.
	field("tagline", func(v string) { in.Tagline = strings.Join(strings.Fields(v), " ") })
	field("intro", func(v string) { in.Intro = normalizeNewlines(v) })
	field("header", func(v string) { in.Header = domain.Header(v) })
	field("logo", func(v string) { in.Logo = domain.Logo{ID: domain.LogoID(v)} })
	field("logo_size", func(v string) { in.LogoSize = domain.LogoSize(v) })
	field("icon", func(v string) { in.Icon = domain.Logo{ID: domain.LogoID(v)} })
	if r.PostFormValue("apply") == "icon:none" {
		in.Icon = domain.Logo{}
	}
	if in.Logo.ID == "" {
		in.Header = domain.HeaderName
	}
	t, ok := s.themes[name]
	if !ok {
		return in, tr.T("Unknown theme.")
	}
	if name != defaultTheme {
		in.Theme = name
	}
	// Theme change: the colors and fonts entered were those of the old theme; the new one starts
	// from its own values.
	if s.theme(current.Theme).name != t.name {
		in.Style = ""
		return in, ""
	}
	d := t.desc
	// The style is a field of its own, so that undoing one brings the former back.
	field("style", func(v string) {
		if _, ok := d.style(v); ok {
			in.Style = d.styleKey(v)
		}
	})
	values := map[string]string{}
	for _, c := range d.Colors {
		v := strings.ToLower(strings.TrimSpace(r.PostFormValue(c.Token)))
		if v != "" && !domain.IsHexColor(v) {
			return in, tr.T("Invalid color for “%s”: six hexadecimal digits, for example #d7372b.", tr.T(c.Label))
		}
		values[c.Token] = v
	}
	for _, f := range d.Fonts {
		v := r.PostFormValue(f.Token)
		if _, ok := d.choice(v); v != "" && !ok {
			return in, tr.T("Unknown font.")
		}
		values[f.Token] = v
		if f.Variants == "" {
			continue
		}
		for _, x := range fontVariants {
			values[f.Variants+x.Suffix] = x.Off
			if r.PostFormValue(f.Variants+x.Suffix) == x.On {
				values[f.Variants+x.Suffix] = x.On
			}
		}
	}
	values = d.tokens(values)
	kind, key, _ := strings.Cut(r.PostFormValue("apply"), ":")
	switch kind {
	case "style":
		set, ok := d.style(key)
		if !ok || key == "" {
			return in, tr.T("Invalid appearance setting.")
		}
		values, in.Style = d.tokens(set.Tokens), d.styleKey(set.Key)
		in.GalleryLayout, in.PhotoLayout = domain.GalleryLayout(set.GalleryLayout), domain.PhotoLayout(set.PhotoLayout)
	case "pair":
		i := slices.IndexFunc(d.Pairs, func(x tokenSet) bool { return x.Key == key })
		if i < 0 {
			return in, tr.T("Invalid appearance setting.")
		}
		for token, v := range d.tokens(d.Pairs[i].Tokens) {
			if d.isFont(token) {
				values[token] = v
			}
		}
	case "color":
		token, color, _ := strings.Cut(key, ":")
		if !d.isColor(token) || !domain.IsHexColor(color) {
			return in, tr.T("Invalid appearance setting.")
		}
		values[token] = strings.ToLower(color)
	case "fix":
		if pair, _, fixed, low := d.lowContrast(values); low {
			values[pair[0]] = fixed
		}
	}
	in.Tokens = d.overrides(values)
	return in, ""
}

func textsTooLong(in domain.Appearance) bool {
	over := func(text string, limit int) bool { return utf8.RuneCountInString(strings.TrimSpace(text)) > limit }
	return over(in.Name, domain.MaxPortfolioName) || over(in.Tagline, domain.MaxTagline) || over(in.Intro, domain.MaxIntro)
}

func appearanceError(tr *translator, in domain.Appearance, err error) string {
	switch {
	case errors.Is(err, domain.ErrEmptyName):
		return tr.T("The site name is required.")
	case errors.Is(err, app.ErrLogoNotFound), errors.Is(err, domain.ErrInvalidLogo):
		return tr.T("This picture no longer exists: choose it again.")
	case errors.Is(err, domain.ErrInvalidLayout):
		return tr.T("Unknown layout.")
	case errors.Is(err, domain.ErrTextTooLong) && textsTooLong(in):
		return tr.T("One of the texts is too long: name of %d characters, tagline of %d, presentation of %d at most.",
			domain.MaxPortfolioName, domain.MaxTagline, domain.MaxIntro)
	case errors.Is(err, domain.ErrTextTooLong):
		return tr.T("The custom CSS is over %d characters (not counting spaces and line breaks).", domain.MaxCustomCSS)
	case errors.Is(err, domain.ErrInvalidText):
		return tr.T("The custom CSS contains invisible characters that are not allowed.")
	case errors.Is(err, domain.ErrInvalidTheme), errors.Is(err, domain.ErrInvalidDesignToken):
		return tr.T("Invalid appearance setting.")
	}
	return ""
}

// appearanceReply is the answer to the script of the editor, which updates the page with it.
type appearanceReply struct {
	Error string `json:"error,omitempty"`
	// Values are the values of the fields, by name; a variant that is off is empty.
	Values    map[string]string `json:"values,omitempty"`
	Selected  []string          `json:"selected,omitempty"`
	Summaries map[string]string `json:"summaries,omitempty"`
	Notes     map[string]string `json:"notes,omitempty"`
	Status    string            `json:"status,omitempty"`
	Verdict   string            `json:"verdict,omitempty"`
	Readable  bool              `json:"readable"`
	Changed   bool              `json:"changed"`
	LogoLost  bool              `json:"logo_lost"`
	List      string            `json:"changed_list,omitempty"`
	Removed   []string          `json:"removed"`
	// LogoURL is the picture of the logo; empty: none yet.
	LogoURL string `json:"logo_url"`
	// IconURL is the icon shown, that of the theme if the site has none.
	IconURL string `json:"icon_url"`
	// Style is the address of the stylesheet of the preview.
	Style string `json:"style,omitempty"`
}

func (s *server) appearanceReply(v AppearanceView, draft domain.Portfolio) appearanceReply {
	out := appearanceReply{Values: map[string]string{}, Notes: map[string]string{}, Summaries: v.Summaries, Status: v.Status, Verdict: v.Verdict,
		Readable: v.Readable, Changed: v.Changed, LogoLost: v.LogoLost, List: v.ChangedList, Removed: v.Removed, LogoURL: v.LogoURL, IconURL: v.IconURL, Style: s.previewStyleURL(draft, false)}
	for _, x := range v.Styles {
		if x.Selected {
			out.Selected = append(out.Selected, "style:"+x.Key)
		}
	}
	for _, x := range v.Pairs {
		if x.Selected {
			out.Selected = append(out.Selected, "pair:"+x.Key)
		}
	}
	for _, c := range v.Colors {
		out.Values[c.Token] = c.Value
		out.Selected = append(out.Selected, "color:"+c.Token+":"+c.Value)
	}
	for _, f := range v.Fonts {
		out.Notes[f.NoteID] = f.Note
		for _, o := range f.Options {
			if o.Selected {
				out.Values[f.Token] = o.Value
			}
		}
		for _, x := range f.Variants {
			out.Values[x.Name] = ""
			if x.On {
				out.Values[x.Name] = x.Value
			}
		}
	}
	if out.Removed == nil {
		out.Removed = []string{}
	}
	for name, value := range map[string]string{"name": v.Name, "subtitle": v.Subtitle, "tagline": v.Tagline, "intro": v.Intro,
		"style": v.Style, "header": string(draft.Settings.Header), "logo": string(v.Logo), "icon": string(v.Icon), "logo_size": string(draft.Settings.LogoSize)} {
		out.Values[name] = value
	}
	out.Values["gallery_layout"], out.Values["photo_layout"] = string(draft.Settings.GalleryLayout), string(draft.Settings.PhotoLayout)
	return out
}

func (s *server) adminAppearanceSave(w http.ResponseWriter, r *http.Request, a adminRequest) {
	uc, pid, action := s.opts.Admin.Appearance, a.Portfolio.ID, r.PostFormValue("action")
	script := r.Header.Get("Accept") == "application/json"
	switch action {
	case "discard", "rollback":
		do := uc.Discard
		if action == "rollback" {
			do = uc.Rollback
		}
		if err := do(r.Context(), pid); err != nil && !errors.Is(err, app.ErrNoPreviousAppearance) {
			s.serverError(w, r, err)
			return
		}
		s.redirect(w, r, "/admin/appearance?ok="+action, http.StatusSeeOther)
		return
	}
	st, err := uc.State(r.Context(), pid)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	in, msg := s.appearanceInput(a.translator, r, st.Draft.Appearance())
	var removed []domain.CSSRemoval
	if msg == "" {
		var saved app.AppearanceState
		if saved, removed, err = uc.SaveDraft(r.Context(), pid, in); err == nil {
			st = saved
		} else if msg = appearanceError(a.translator, in, err); msg == "" {
			s.serverError(w, r, err)
			return
		}
	}
	if msg != "" {
		if script {
			writeJSON(w, http.StatusUnprocessableEntity, appearanceReply{Error: msg})
			return
		}
		// The form shows again the last saved draft, with the CSS that was typed.
		v := s.appearanceView(r.Context(), a.translator, st)
		v.CustomCSS = in.CustomCSS
		s.renderAppearance(w, r, http.StatusUnprocessableEntity, a, v, msg)
		return
	}
	v := s.appearanceView(r.Context(), a.translator, st)
	v.Removed = removedCSS(a.translator, removed)
	switch {
	case script:
		writeJSON(w, http.StatusOK, s.appearanceReply(v, st.Draft))
	case action == "publish" && !v.Readable:
		values := s.theme(in.Theme).desc.tokens(in.Tokens)
		_, ratio, _, _ := s.theme(in.Theme).desc.lowContrast(values)
		s.renderAppearance(w, r, http.StatusUnprocessableEntity, a, v,
			a.T("The text would be hard to read: contrast of %s:1 between the text and the background, at least %s:1 for accessibility.",
				a.Number(math.Round(ratio*10)/10), a.Number(minContrast)))
	case action == "publish":
		if err := uc.Publish(r.Context(), pid); err != nil && !errors.Is(err, app.ErrNothingToPublish) {
			s.serverError(w, r, err)
			return
		}
		s.redirect(w, r, "/admin/appearance?ok=published", http.StatusSeeOther)
	case len(removed) > 0:
		// The CSS was sanitized: what was removed is shown on the page itself.
		s.renderAppearance(w, r, http.StatusOK, a, v, "")
	case action == "confirm":
		s.redirect(w, r, "/admin/appearance?confirm=1", http.StatusSeeOther)
	default:
		s.redirect(w, r, "/admin/appearance", http.StatusSeeOther)
	}
}

func removedCSS(tr *translator, removed []domain.CSSRemoval) (out []string) {
	for _, n := range removed {
		out = append(out, tr.T(n.Format, n.Args...))
	}
	return out
}

// adminAppearanceChoices is the style sheet of the samples (styles, fonts, pairs of fonts, colors), made
// from the values of the themes.
func (s *server) adminAppearanceChoices(w http.ResponseWriter, r *http.Request, a adminRequest) {
	st, err := s.opts.Admin.Appearance.State(r.Context(), a.Portfolio.ID)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	d := s.theme(st.Draft.Settings.Theme).desc
	var b strings.Builder
	font := func(selector, key, extra string) {
		c, _ := d.choice(key)
		fmt.Fprintf(&b, "%s { font-family: %s; --scale: %g;%s }\n", selector, c.Stack, cmp.Or(c.Scale, 1), extra)
	}
	for _, x := range d.Styles {
		v := d.tokens(x.Tokens)
		fmt.Fprintf(&b, ".look-%s { background: %s; color: %s; --accent: %s; }\n", x.Key, v["--color-background"], v["--color-text"], v["--color-accent"])
		font(".look-"+x.Key+" .look__title", v["--font-headings"], "")
		font(".look-"+x.Key+" .look__text", v["--font-body"], "")
	}
	for _, x := range d.Pairs {
		v := d.tokens(x.Tokens)
		font(".pair-"+x.Key+" .pair__series", v["--font-headings"], "")
		font(".pair-"+x.Key+" .pair__photo", v["--font-photo-title"], " font-style: "+v["--photo-title-style"]+";")
		font(".pair-"+x.Key+" .pair__text", v["--font-body"], "")
	}
	for _, c := range d.Choices {
		font(".font-"+c.Key, c.Key, "")
	}
	for _, c := range d.Colors {
		for _, sw := range c.Swatches {
			fmt.Fprintf(&b, ".%s { background: %s; }\n", swatchClass(sw.Value), sw.Value)
		}
	}
	w.Header().Set("Content-Type", "text/css; charset=utf-8")
	_, _ = w.Write([]byte(b.String()))
}

// ---- Preview -----------------------------------------------------------------------------

// previewKey marks the requests of the preview; its value tells whether the published site is shown.
type previewKey struct{}

func (s *server) previewStyleURL(p domain.Portfolio, live bool) string {
	url := s.path("/admin/preview/style.css") + "?v=" + styleVersion(portfolioStyle(s.theme(p.Settings.Theme), p.Settings))
	if live {
		url += "&live"
	}
	return url
}

// adminPreview shows a page of the site with the draft, or as it is online (?live).
func (s *server) adminPreview(w http.ResponseWriter, r *http.Request, a adminRequest) {
	st, err := s.opts.Admin.Appearance.State(r.Context(), a.Portfolio.ID)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	live := r.URL.Query().Has("live")
	p := st.Draft
	if live {
		p = st.Published
	}
	page := r.PathValue("page")
	if page == "style.css" {
		w.Header().Set("Content-Type", "text/css; charset=utf-8")
		_, _ = w.Write([]byte(portfolioStyle(s.theme(p.Settings.Theme), p.Settings)))
		return
	}
	home, err := app.ShowHome{Gallery: s.opts.Gallery}.Execute(r.Context(), p.ID)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	// The pages of the site read their address and their options in the request: they get a clean one.
	inner := r.Clone(context.WithValue(r.Context(), previewKey{}, live))
	inner.URL.RawQuery = ""
	switch {
	case page == "home":
		s.home(w, inner, p)
	case page == "series" && len(home.Series) > 0:
		inner.SetPathValue("slug", home.Series[0].Series.Slug)
		s.series(w, inner, p)
	case page == "photo" && len(home.Recent) > 0:
		inner.SetPathValue("slug", home.Recent[0].Slug)
		s.photo(w, inner, p)
	default:
		s.notFound(w, inner, p)
	}
}

// asPreview adapts a public page to the preview of the editor: never cached, with the style sheet of
// the draft, and allowed in a frame of the admin only.
func (s *server) asPreview(w http.ResponseWriter, r *http.Request, data *pageData) {
	live, ok := r.Context().Value(previewKey{}).(bool)
	if !ok || data.Portfolio == nil {
		return
	}
	data.NoStore = true
	data.BodyClass = strings.TrimSpace(data.BodyClass + " is-preview")
	view := *data.Portfolio
	view.StyleURL = s.path("/admin/preview/style.css")
	if live {
		view.StyleURL += "?live"
	}
	data.Portfolio = &view
	h := w.Header()
	h.Set("X-Frame-Options", "SAMEORIGIN")
	h.Set("Content-Security-Policy", strings.Replace(s.csp, "frame-ancestors 'none'", "frame-ancestors 'self'", 1))
}
