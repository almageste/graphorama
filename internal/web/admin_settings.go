package web

import (
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/almageste/graphorama/internal/app"
	"github.com/almageste/graphorama/internal/domain"
)

// Portfolio settings (F-34) and API tokens (S-04).

// SettingsView is the settings form.
type SettingsView struct {
	Hostnames, CurrentHost, AboutMD, ContactMD                           string
	WatermarkText, WatermarkDefault, Opacity, WatermarkSize, NotifyEmail string
	Positions                                                            []Option
	// Locales are the interface languages, each under its own name (F-55).
	Locales []Option
	// MainURL is the main address of the site (first domain name).
	MainURL string
	// Backup is the section about the copies outside the server (F-69); nil: none set up.
	Backup *BackupView
	// Redo applies the watermark to the photos already online (F-93); nil: no photo.
	Redo *RedoView
}

// watermarkPositionLabels and the labels of tokenValidities are message keys.
var watermarkPositionLabels = []struct {
	Value domain.WatermarkPosition
	Label string
}{
	{domain.WatermarkBottomRight, msg("Bottom right")}, {domain.WatermarkBottomLeft, msg("Bottom left")},
	{domain.WatermarkTopRight, msg("Top right")}, {domain.WatermarkTopLeft, msg("Top left")},
	{domain.WatermarkCenter, msg("Center")}, {domain.WatermarkRepeated, msg("Repeated over the whole image")},
}

// localeNames writes each language in that language: they are not translated.
var localeNames = map[domain.Locale]string{domain.LocaleFrench: "Français", domain.LocaleEnglish: "English"}

// TokenRow is a token of the list.
type TokenRow struct {
	ID, Label, Created, Expires, LastUsed, State, Chip string
	Usable                                             bool
}

// TokensView is the tokens page. NewSecret is filled only once, right after creation: the token in
// clear text is never read again.
type TokensView struct {
	Tokens              []TokenRow
	Validities          []Option
	Label               string
	NewSecret, NewLabel string
	SiteURL             string
}

// tokenValidities are the durations offered when creating a token.
var tokenValidities = []struct {
	Value string
	Label string
	D     time.Duration
}{
	{"30", msg("30 days"), 30 * 24 * time.Hour}, {"90", msg("90 days"), 90 * 24 * time.Hour},
	{"365", msg("1 year"), 365 * 24 * time.Hour}, {"0", msg("No expiry"), 0},
}

func (s *server) registerAdminSettings(admin *http.ServeMux) {
	if s.opts.Admin.Settings != nil {
		admin.HandleFunc("GET /admin/settings", s.withAdmin(s.adminSettings))
		admin.HandleFunc("POST /admin/settings", s.withAdmin(s.adminSettingsSave))
		if s.opts.Admin.Backups != nil {
			admin.HandleFunc("POST /admin/backup", s.withAdmin(s.adminBackupStart))
		}
		if s.opts.Admin.Redo != nil {
			admin.HandleFunc("POST /admin/redo", s.withAdmin(s.adminRedoStart))
		}
	}
	if s.opts.Admin.Tokens != nil {
		admin.HandleFunc("GET /admin/tokens", s.withAdmin(s.adminTokens))
		admin.HandleFunc("POST /admin/tokens", s.withAdmin(s.adminTokenCreate))
		admin.HandleFunc("POST /admin/tokens/{id}/revoke", s.withAdmin(s.adminTokenRevoke))
	}
}

func (s *server) settingsView(tr *translator, r *http.Request, p domain.Portfolio, in app.SettingsInput) SettingsView {
	v := SettingsView{Hostnames: strings.Join(in.Hostnames, "\n"), CurrentHost: domain.NormalizeHostname(r.Host),
		AboutMD: in.AboutMD, ContactMD: in.ContactMD, WatermarkText: in.Watermark.Text,
		WatermarkDefault: "© " + p.Name, NotifyEmail: in.NotifyEmail, MainURL: s.baseURL(p)}
	opacity := in.Watermark.Opacity
	if opacity == 0 {
		opacity = domain.DefaultWatermarkOpacity
	}
	v.Opacity = strconv.Itoa(int(opacity*100 + 0.5))
	size := in.Watermark.Size
	if size == 0 {
		size = domain.DefaultWatermarkSize
	}
	v.WatermarkSize = strconv.Itoa(int(size*100 + 0.5))
	pos := in.Watermark.Position
	if pos == "" {
		pos = domain.WatermarkBottomRight
	}
	for _, o := range watermarkPositionLabels {
		v.Positions = append(v.Positions, Option{Value: string(o.Value), Label: tr.T(o.Label), Selected: o.Value == pos})
	}
	for _, l := range domain.Locales {
		v.Locales = append(v.Locales, Option{Value: string(l), Label: localeNames[l], Selected: l == in.Locale || (in.Locale == "" && l == domain.DefaultLocale)})
	}
	return v
}

func settingsInputOf(p domain.Portfolio) app.SettingsInput {
	st := p.Settings
	return app.SettingsInput{Hostnames: p.Hostnames, AboutMD: st.AboutMD, ContactMD: st.ContactMD,
		Watermark: st.Watermark, NotifyEmail: st.NotifyEmail, Locale: st.Locale}
}

func (s *server) adminSettings(w http.ResponseWriter, r *http.Request, a adminRequest) {
	v := s.settingsView(a.translator, r, a.Portfolio, settingsInputOf(a.Portfolio))
	v.Backup, v.Redo = s.backupView(r, a), s.redoView(r, a)
	data := s.adminPage(a, a.T("Settings"), "settings", v)
	switch r.URL.Query().Get("ok") {
	case "saved":
		data.Notice = a.T("Settings saved. The public site shows them within a minute.")
	case "redo-running":
		data.Notice = a.T("The web files of a site of this server are already being made again: try again in a few minutes.")
	case "backup-recent":
		data.Notice = a.T("The last copy is less than 10 minutes old: no need for another one yet.")
	}
	s.renderAdmin(w, r, http.StatusOK, "settings", data)
}

// settingsForm reads the form; non-empty message: input refused even before validation.
func settingsForm(tr *translator, r *http.Request) (app.SettingsInput, string) {
	in := app.SettingsInput{Hostnames: hostnameLines(r.PostFormValue("hostnames")),
		AboutMD:   normalizeNewlines(r.PostFormValue("about_md")),
		ContactMD: normalizeNewlines(r.PostFormValue("contact_md")), NotifyEmail: r.PostFormValue("notify_email"), Locale: domain.Locale(r.PostFormValue("locale")),
		Watermark: domain.Watermark{Text: r.PostFormValue("watermark_text"), Position: domain.WatermarkPosition(r.PostFormValue("watermark_position"))}}
	// An empty language would silently go back to the default one.
	if in.Locale == "" {
		return in, tr.T("Unknown language.")
	}
	percent := func(field string) (int, error) {
		return strconv.Atoi(strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(r.PostFormValue(field)), "%")))
	}
	pct, err := percent("watermark_opacity")
	if err != nil || pct < 5 || pct > 100 {
		return in, tr.T("The opacity of the watermark is a percentage between 5 and 100.")
	}
	in.Watermark.Opacity = float64(pct) / 100
	pct, err = percent("watermark_size")
	if err != nil || pct < 100*domain.MinWatermarkSize || pct > 100*domain.MaxWatermarkSize {
		return in, tr.T("The size of the watermark is a percentage between 50 and 500.")
	}
	in.Watermark.Size = float64(pct) / 100
	return in, ""
}

// normalizeNewlines: browsers send the line endings of a textarea as CRLF.
func normalizeNewlines(s string) string { return strings.ReplaceAll(s, "\r\n", "\n") }

func settingsError(tr *translator, err error) string {
	switch {
	case errors.Is(err, app.ErrCurrentHostRemoved):
		return tr.T("You are signed in through this domain name: removing it would lock you out of the administration. Sign in through another name to remove it.")
	case errors.Is(err, app.ErrHostnameReserved):
		return tr.T("This server hosts several sites: only the person who runs it can add a domain name. You can still remove one or change their order.")
	case errors.Is(err, app.ErrDuplicatePortfolio):
		return tr.T("One of these domain names is already used by another portfolio of this instance.")
	case errors.Is(err, domain.ErrInvalidHostname):
		return tr.T("Invalid domain name: one name per line, without “https://” or a path, for example photos.example.com (10 at most).")
	case errors.Is(err, domain.ErrInvalidEmail):
		return tr.T("The notification address is not a valid email address.")
	case errors.Is(err, domain.ErrInvalidLocale):
		return tr.T("Unknown language.")
	case errors.Is(err, domain.ErrInvalidWatermark):
		return tr.T("Invalid watermark setting.")
	case errors.Is(err, domain.ErrTextTooLong):
		return tr.T("One of the texts is too long: watermark 80 characters, pages 20,000.")
	case errors.Is(err, domain.ErrInvalidText):
		return tr.T("One of the texts contains invisible characters that are not allowed, or a line break where a single line is expected.")
	}
	return ""
}

func (s *server) adminSettingsSave(w http.ResponseWriter, r *http.Request, a adminRequest) {
	in, msg := settingsForm(a.translator, r)
	if msg == "" {
		_, err := s.opts.Admin.Settings.Save(r.Context(), a.Portfolio.ID, a.Identity.Role, r.Host, in)
		if err == nil {
			s.redirect(w, r, "/admin/settings?ok=saved", http.StatusSeeOther)
			return
		}
		if msg = settingsError(a.translator, err); msg == "" {
			s.serverError(w, r, err)
			return
		}
	}
	v := s.settingsView(a.translator, r, a.Portfolio, in)
	v.Hostnames = r.PostFormValue("hostnames")
	v.Opacity = strings.TrimSpace(r.PostFormValue("watermark_opacity"))
	v.WatermarkSize = strings.TrimSpace(r.PostFormValue("watermark_size"))
	v.Backup, v.Redo = s.backupView(r, a), s.redoView(r, a)
	data := s.adminPage(a, a.T("Settings"), "settings", v)
	data.Error = msg
	s.renderAdmin(w, r, http.StatusUnprocessableEntity, "settings", data)
}

// ---- Tokens -----------------------------------------------------------------------------

func (s *server) tokensView(r *http.Request, a adminRequest, validity string) (TokensView, error) {
	list, err := s.opts.Admin.Tokens.List(r.Context(), a.Portfolio.ID)
	if err != nil {
		return TokensView{}, err
	}
	now := s.opts.Admin.Tokens.Now()
	v := TokensView{SiteURL: s.baseURL(a.Portfolio)}
	if validity == "" {
		validity = "90"
	}
	for _, o := range tokenValidities {
		v.Validities = append(v.Validities, Option{Value: o.Value, Label: a.T(o.Label), Selected: o.Value == validity})
	}
	for _, t := range list {
		row := TokenRow{ID: string(t.ID), Label: t.Label, Created: a.Date(t.CreatedAt.In(adminZone)), Expires: a.T("Never"), LastUsed: a.T("Never")}
		if t.ExpiresAt != nil {
			row.Expires = a.Date(t.ExpiresAt.In(adminZone))
		}
		if t.LastUsedAt != nil {
			row.LastUsed = a.Time(*t.LastUsedAt)
		}
		switch {
		case !t.IsActive():
			row.State, row.Chip = a.T("Revoked"), "hidden"
		case t.IsExpiredAt(now):
			row.State, row.Chip = a.T("Expired"), "hidden"
		default:
			row.State, row.Chip, row.Usable = a.T("Active"), "published", true
		}
		v.Tokens = append(v.Tokens, row)
	}
	return v, nil
}

func (s *server) adminTokens(w http.ResponseWriter, r *http.Request, a adminRequest) {
	v, err := s.tokensView(r, a, "")
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	data := s.adminPage(a, a.T("Access tokens"), "tokens", v)
	if r.URL.Query().Get("ok") == "revoked" {
		data.Notice = a.T("Token revoked: it is refused from now on.")
	}
	s.renderAdmin(w, r, http.StatusOK, "tokens", data)
}

// adminTokenCreate shows the created token in the response itself, without a redirect: it never
// goes through a URL nor the history.
func (s *server) adminTokenCreate(w http.ResponseWriter, r *http.Request, a adminRequest) {
	label, validity := r.PostFormValue("label"), r.PostFormValue("validity")
	var d time.Duration
	known := false
	for _, o := range tokenValidities {
		if o.Value == validity {
			d, known = o.D, true
		}
	}
	msg := ""
	var created domain.APIToken
	var secret string
	if !known {
		msg = a.T("Unknown validity period.")
	} else {
		var err error
		created, secret, err = s.opts.Admin.Tokens.Create(r.Context(), a.Portfolio.ID, a.Identity.User.ID, label, d)
		switch {
		case errors.Is(err, domain.ErrEmptyLabel):
			msg = a.T("Give the token a name, for example the computer that will use it.")
		case errors.Is(err, domain.ErrTextTooLong), errors.Is(err, domain.ErrInvalidText):
			msg = a.T("The name of the token fits on one line of 80 characters at most.")
		case err != nil:
			s.serverError(w, r, err)
			return
		}
	}
	v, err := s.tokensView(r, a, validity)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	status := http.StatusOK
	data := s.adminPage(a, a.T("Access tokens"), "tokens", v)
	if msg != "" {
		v.Label = label
		data.Body, data.Error, status = v, msg, http.StatusUnprocessableEntity
	} else {
		v.NewSecret, v.NewLabel = secret, created.Label
		data.Body = v
	}
	s.renderAdmin(w, r, status, "tokens", data)
}

func (s *server) adminTokenRevoke(w http.ResponseWriter, r *http.Request, a adminRequest) {
	err := s.opts.Admin.Tokens.Revoke(r.Context(), a.Portfolio.ID, domain.APITokenID(r.PathValue("id")))
	if errors.Is(err, app.ErrAPITokenNotFound) {
		s.adminMessage(w, r, http.StatusNotFound, a, "Token not found", "This token does not exist.")
		return
	}
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	s.redirect(w, r, "/admin/tokens?ok=revoked", http.StatusSeeOther)
}

// hostnameLines splits the input line by line (or by comma): “a b” on one line stays a single
// entry, refused, rather than two guessed domains (QA J3, B9).
func hostnameLines(s string) []string {
	return strings.FieldsFunc(s, func(r rune) bool { return r == '\n' || r == '\r' || r == ',' })
}
