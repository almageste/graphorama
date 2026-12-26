package web

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image/color"
	"image/png"
	"io"
	"net/http"
	"slices"
	"strings"

	"github.com/almageste/graphorama/internal/app"
	"github.com/almageste/graphorama/internal/domain"
)

// Files of the appearance editor: the logo and the icon (F-67), and the look of the site as an archive, to share
// it or to keep it (F-65).

const (
	lookFile, lookCSS = "appearance.json", "custom.css"
	lookFormat        = 1
	// maxLookEntry bounds an unpacked file of an archive.
	maxLookEntry = 256 << 10
)

// look is the shared part of an appearance: neither the name, nor the texts, nor the logo or the icon, which
// belong to one site.
type look struct {
	Format        int                  `json:"format"`
	Theme         string               `json:"theme"`
	Style         string               `json:"style,omitempty"`
	GalleryLayout domain.GalleryLayout `json:"gallery_layout,omitempty"`
	PhotoLayout   domain.PhotoLayout   `json:"photo_layout,omitempty"`
	Tokens        map[string]string    `json:"tokens,omitempty"`
}

func logoURL(id domain.LogoID) string { return "/logo/" + string(id) + ".png" }

// logo serves a logo or the icon of the portfolio. The address changes with the file: it is kept for good.
func (s *server) logo(w http.ResponseWriter, r *http.Request, p domain.Portfolio) {
	id, ok := strings.CutSuffix(r.PathValue("file"), ".png")
	if !ok {
		http.NotFound(w, r)
		return
	}
	f, err := s.opts.Logos.Find(r.Context(), p.ID, domain.LogoID(id))
	if errors.Is(err, app.ErrLogoNotFound) {
		http.NotFound(w, r)
		return
	}
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	w.Header().Set("Content-Type", "image/png")
	w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	http.ServeContent(w, r, "", f.CreatedAt, bytes.NewReader(f.PNG))
}

// logoLost tells whether a logo with a transparent background can hardly be seen on the color of the
// site: less than half of what is drawn stands out. A logo with its own background always does.
func logoLost(file []byte, background string) bool {
	img, err := png.Decode(bytes.NewReader(file))
	if err != nil {
		return false
	}
	const minimum = 1.5 // a large and simple shape stays visible well below the contrast of a text
	b := img.Bounds()
	drawn, seen, clear := 0, 0, false
	contrasts := map[color.NRGBA]bool{}
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			c := color.NRGBAModel.Convert(img.At(x, y)).(color.NRGBA)
			if c.A < 128 {
				clear = true
				continue
			}
			c.A = 255
			ok, known := contrasts[c]
			if !known {
				ok = contrastRatio(fmt.Sprintf("#%02x%02x%02x", c.R, c.G, c.B), background) >= minimum
				contrasts[c] = ok
			}
			drawn++
			if ok {
				seen++
			}
		}
	}
	return clear && drawn > 0 && seen*2 < drawn
}

// formFile reads a file of a form; nil: none was sent.
func formFile(r *http.Request, name string) ([]byte, error) {
	f, _, err := r.FormFile(name)
	if errors.Is(err, http.ErrMissingFile) || errors.Is(err, http.ErrNotMultipart) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return io.ReadAll(f)
}

func (s *server) adminLogoUpload(w http.ResponseWriter, r *http.Request, a adminRequest) {
	s.adminPictureUpload(w, r, a, s.opts.Admin.Appearance.UploadLogo)
}

func (s *server) adminIconUpload(w http.ResponseWriter, r *http.Request, a adminRequest) {
	s.adminPictureUpload(w, r, a, s.opts.Admin.Appearance.UploadIcon)
}

func (s *server) adminPictureUpload(w http.ResponseWriter, r *http.Request, a adminRequest,
	upload func(context.Context, domain.PortfolioID, []byte) (app.AppearanceState, error)) {
	data, err := formFile(r, "file")
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	st, err := upload(r.Context(), a.Portfolio.ID, data)
	msg := ""
	switch {
	case errors.Is(err, app.ErrUnreadableLogo):
		msg = a.T("This file is not a PNG or JPEG picture.")
	case errors.Is(err, app.ErrLogoTooLarge):
		msg = a.T("This picture is too large: 2,000 pixels wide at most.")
	case err != nil:
		s.serverError(w, r, err)
		return
	}
	if r.Header.Get("Accept") == "application/json" {
		if msg != "" {
			writeJSON(w, http.StatusUnprocessableEntity, appearanceReply{Error: msg})
			return
		}
		writeJSON(w, http.StatusOK, s.appearanceReply(s.appearanceView(r.Context(), a.translator, st), st.Draft))
		return
	}
	if msg != "" {
		s.refuseAppearance(w, r, a, msg)
		return
	}
	s.redirect(w, r, "/admin/appearance", http.StatusSeeOther)
}

// refuseAppearance shows the editor again, with the reason of a refusal.
func (s *server) refuseAppearance(w http.ResponseWriter, r *http.Request, a adminRequest, msg string) {
	st, err := s.opts.Admin.Appearance.State(r.Context(), a.Portfolio.ID)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	s.renderAppearance(w, r, http.StatusUnprocessableEntity, a, s.appearanceView(r.Context(), a.translator, st), msg)
}

func (s *server) adminLookExport(w http.ResponseWriter, r *http.Request, a adminRequest) {
	st, err := s.opts.Admin.Appearance.State(r.Context(), a.Portfolio.ID)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	d := st.Draft.Appearance()
	var buf bytes.Buffer
	if err := writeLook(&buf, look{Format: lookFormat, Theme: s.theme(d.Theme).name, Style: d.Style, GalleryLayout: d.GalleryLayout,
		PhotoLayout: d.PhotoLayout, Tokens: d.Tokens}, d.CustomCSS); err != nil {
		s.serverError(w, r, err)
		return
	}
	h := w.Header()
	h.Set("Content-Type", "application/zip")
	h.Set("Content-Disposition", `attachment; filename="`+a.Portfolio.Slug+`-appearance.zip"`)
	h.Set("Cache-Control", "no-store")
	_, _ = w.Write(buf.Bytes())
}

func writeLook(w io.Writer, l look, css string) error {
	z := zip.NewWriter(w)
	data, err := json.MarshalIndent(l, "", "  ")
	if err != nil {
		return err
	}
	for _, x := range []struct {
		name string
		data []byte
	}{{lookFile, append(data, '\n')}, {lookCSS, []byte(css)}} {
		f, err := z.Create(x.name)
		if err != nil {
			return err
		}
		if _, err := f.Write(x.data); err != nil {
			return err
		}
	}
	return z.Close()
}

var errInvalidLook = errors.New("not an appearance archive")

// readLook reads an archive. Only its two known files are opened, up to a fixed size.
func readLook(data []byte) (l look, css string, err error) {
	z, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return l, "", errInvalidLook
	}
	read := func(name string) ([]byte, bool) {
		i := slices.IndexFunc(z.File, func(f *zip.File) bool { return f.Name == name })
		if i < 0 {
			return nil, false
		}
		f, err := z.File[i].Open()
		if err != nil {
			return nil, false
		}
		defer f.Close()
		content, err := io.ReadAll(io.LimitReader(f, maxLookEntry+1))
		return content, err == nil && len(content) <= maxLookEntry
	}
	raw, ok := read(lookFile)
	if !ok || json.Unmarshal(raw, &l) != nil || l.Format != lookFormat {
		return l, "", errInvalidLook
	}
	content, _ := read(lookCSS)
	return l, string(content), nil
}

// valid tells whether every value of a set is one that the editor could have given.
func (d themeDesc) valid(set map[string]string) bool {
	for token, v := range set {
		if d.isColor(token) {
			if !domain.IsHexColor(v) {
				return false
			}
			continue
		}
		known := false
		for _, f := range d.Fonts {
			if f.Token == token {
				_, known = d.choice(v)
			}
			for _, x := range fontVariants {
				if f.Variants != "" && token == f.Variants+x.Suffix {
					known = v == x.On || v == x.Off
				}
			}
		}
		if !known {
			return false
		}
	}
	return true
}

func (s *server) adminLookImport(w http.ResponseWriter, r *http.Request, a adminRequest) {
	data, err := formFile(r, "file")
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	l, css, err := readLook(data)
	if err != nil {
		s.refuseAppearance(w, r, a, a.T("This file is not an appearance saved by Graphorama."))
		return
	}
	t, ok := s.themes[l.Theme]
	if !ok {
		s.refuseAppearance(w, r, a, a.T("This appearance needs the theme “%s”, which is not installed here.", l.Theme))
		return
	}
	if !t.desc.valid(l.Tokens) {
		s.refuseAppearance(w, r, a, a.T("Invalid appearance setting."))
		return
	}
	st, err := s.opts.Admin.Appearance.State(r.Context(), a.Portfolio.ID)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	in := st.Draft.Appearance()
	in.Theme, in.Style, in.GalleryLayout, in.PhotoLayout, in.CustomCSS = "", "", l.GalleryLayout, l.PhotoLayout, css
	if l.Theme != defaultTheme {
		in.Theme = l.Theme
	}
	if _, ok := t.desc.style(l.Style); ok {
		in.Style = t.desc.styleKey(l.Style)
	}
	in.Tokens = t.desc.overrides(t.desc.tokens(l.Tokens))
	st, removed, err := s.opts.Admin.Appearance.SaveDraft(r.Context(), a.Portfolio.ID, in)
	if err != nil {
		if msg := appearanceError(a.translator, in, err); msg != "" {
			s.refuseAppearance(w, r, a, msg)
			return
		}
		s.serverError(w, r, err)
		return
	}
	if len(removed) > 0 {
		v := s.appearanceView(r.Context(), a.translator, st)
		v.Removed = removedCSS(a.translator, removed)
		s.renderAppearance(w, r, http.StatusOK, a, v, "")
		return
	}
	s.redirect(w, r, "/admin/appearance", http.StatusSeeOther)
}
