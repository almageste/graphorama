package web

import (
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/almageste/graphorama/internal/app"
	"github.com/almageste/graphorama/internal/domain"
)

// AdminPhotos groups the use cases of photo management (F-31).
type AdminPhotos struct {
	List   app.ListPhotos
	Find   app.FindPhoto
	Update app.UpdatePhoto
	Delete app.DeletePhoto
	Series app.ListAllSeries
}

// AdminPhotoRow is a row of the photo list.
type AdminPhotoRow struct {
	ID, Title, Thumb string
	Status           string
	StatusLabel      string
	Featured         bool
	Series, Tags     []string
	UpdatedAt        string
}

// StatusFilter is a filter tab of the list (all, published, hidden, drafts).
type StatusFilter struct {
	Key, Label string
	Count      int
	Active     bool
}

type AdminPhotosView struct {
	Photos  []AdminPhotoRow
	Filters []StatusFilter
	Total   int
	// CanUpload: photos can be uploaded from the admin (F-39).
	CanUpload bool
}

// SeriesChoice is a series checkbox in the edit page.
type SeriesChoice struct {
	Slug, Title string
	Checked     bool
}

// AdminPhotoEditView is the model of the edit page of a photo.
type AdminPhotoEditView struct {
	ID, Slug   string
	Title      string
	CaptionMD  string
	Tags       string
	Status     string
	Position   int
	Featured   bool
	Series     []SeriesChoice
	Image      string
	Width      int
	Height     int
	PublicURL  string
	TakenAt    string
	Technical  string
	ForSale    bool
	StatusList []StatusFilter
	// Pending suggestions of the photo (F-36), next to the validated tags; nil: none.
	Suggestions *AdminSuggestionGroup
	// Products: catalog, those offered by the photo are ticked (F-33); empty without a catalog.
	Products []ProductChoice
	// Artists: choice of the author (F-76); empty without artists.
	Artists []Option
	// Editions: limited sizes (F-70); nil: the photo offers no print.
	Editions   *PhotoEditionsView
	Vocabulary []string
	Threshold  int
	// Revision is the revision read when the page was opened (F-31). Overwrite lists the values
	// changed elsewhere that saving would replace: the page then asks for confirmation.
	Revision  int
	Overwrite []ChangeView
	// Source: where the original is (F-87); nil: not recorded by this server.
	Source *PhotoSourceView
}

// PhotoSourceView tells where the files of a photo are, on the disks of the photographer. It is only
// for the admin.
type PhotoSourceView struct {
	// Known: false for a photo uploaded from the browser, or before the record existed.
	Known    bool
	PushedAt string
	// Same: the pushed file is the original, Exports is empty.
	Same               bool
	Originals, Exports []PlaceView
}

// PlaceView is a place of a file; Master is empty outside the master folders.
type PlaceView struct{ Master, Path, CheckedAt string }

func (s *server) photoSource(r *http.Request, a adminRequest, id domain.PhotoID) (*PhotoSourceView, error) {
	d, err := s.opts.Admin.Sources.Find(r.Context(), a.Portfolio.ID, id)
	if errors.Is(err, app.ErrNoSource) {
		return &PhotoSourceView{}, nil
	}
	if err != nil {
		return nil, err
	}
	places := func(list []app.NamedLocation) (out []PlaceView) {
		for _, l := range list {
			out = append(out, PlaceView{Master: l.MasterName, Path: l.Path, CheckedAt: a.Date(l.CheckedAt)})
		}
		return out
	}
	v := &PhotoSourceView{Known: true, PushedAt: a.Date(d.PushedAt), Same: d.OriginalIsExport(), Originals: places(d.Originals)}
	if !v.Same {
		v.Exports = places(d.Exports)
	}
	return v, nil
}

// ChangeView is a value that saving would replace.
type ChangeView struct{ Field, Current, New string }

// changeView translates a change listed by the application: its field name, and its values
// when they are words of the interface (status, yes or no) rather than texts of the photo.
func changeView(tr *translator, c app.FieldChange) ChangeView {
	v := ChangeView{Field: tr.T(c.Field), Current: c.Current, New: c.New}
	if c.Field == app.FieldVisibility || c.Field == app.FieldFeatured {
		v.Current, v.New = tr.T(c.Current), tr.T(c.New)
	}
	return v
}

// statusLabels are message keys.
var statusLabels = map[domain.PhotoStatus]string{
	domain.PhotoPublished: msg("Published"), domain.PhotoHidden: msg("Hidden"), domain.PhotoDraft: msg("Draft"),
}

func (s *server) registerAdminPhotos(admin *http.ServeMux) {
	if s.opts.Admin.Photos == nil {
		return
	}
	admin.HandleFunc("GET /admin/photos", s.withAdmin(s.adminPhotos))
	admin.HandleFunc("GET /admin/photos/{id}", s.withAdmin(s.adminPhotoForm))
	admin.HandleFunc("POST /admin/photos/{id}", s.withAdmin(s.adminPhotoSave))
	admin.HandleFunc("GET /admin/photos/{id}/delete", s.withAdmin(s.adminPhotoDeleteForm))
	admin.HandleFunc("POST /admin/photos/{id}/delete", s.withAdmin(s.adminPhotoDelete))
}

func (s *server) thumb(prefix string, width int) string {
	if s.opts.Images == nil || prefix == "" {
		return ""
	}
	u, err := s.opts.Images.PublicURL(domain.WebKey(prefix, width))
	if err != nil {
		return ""
	}
	return u
}

func (s *server) adminPhotos(w http.ResponseWriter, r *http.Request, a adminRequest) {
	list, err := s.opts.Admin.Photos.List.Execute(r.Context(), a.Portfolio.ID)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	filter := r.URL.Query().Get("status")
	counts := map[string]int{"": len(list)}
	view := AdminPhotosView{Total: len(list), CanUpload: s.canUpload()}
	for _, ap := range list {
		counts[string(ap.Photo.Status)]++
		if filter != "" && string(ap.Photo.Status) != filter {
			continue
		}
		row := AdminPhotoRow{
			ID: string(ap.Photo.ID), Title: ap.Photo.Title, Thumb: s.thumb(ap.Photo.WebKeyPrefix, domain.WebWidths[0]),
			Status: string(ap.Photo.Status), StatusLabel: a.T(statusLabels[ap.Photo.Status]), Featured: ap.Photo.Featured,
			UpdatedAt: a.Date(ap.Photo.UpdatedAt),
		}
		for _, se := range ap.Series {
			row.Series = append(row.Series, se.Title)
		}
		for _, t := range ap.Tags {
			row.Tags = append(row.Tags, t.Label)
		}
		view.Photos = append(view.Photos, row)
	}
	for _, f := range []StatusFilter{{Key: "", Label: a.T("All")}, {Key: "published", Label: a.N("Published|Published", 2)}, {Key: "hidden", Label: a.N("Hidden|Hidden", 2)}, {Key: "draft", Label: a.T("Drafts")}} {
		f.Count, f.Active = counts[f.Key], f.Key == filter
		if f.Count > 0 || f.Key == "" || f.Active {
			view.Filters = append(view.Filters, f)
		}
	}
	data := s.adminPage(a, a.T("Photos"), "photos", view)
	switch r.URL.Query().Get("ok") {
	case "deleted":
		data.Notice = a.T("Photo deleted, along with its files.")
	}
	s.renderAdmin(w, r, http.StatusOK, "photos", data)
}

func (s *server) findAdminPhoto(w http.ResponseWriter, r *http.Request, a adminRequest) (app.AdminPhoto, bool) {
	ap, err := s.opts.Admin.Photos.Find.Execute(r.Context(), a.Portfolio.ID, r.PathValue("id"))
	if errors.Is(err, app.ErrPhotoNotFound) {
		s.adminMessage(w, r, http.StatusNotFound, a, "Photo not found", "This photo does not exist or has been deleted.")
		return app.AdminPhoto{}, false
	}
	if err != nil {
		s.serverError(w, r, err)
		return app.AdminPhoto{}, false
	}
	return ap, true
}

func (s *server) photoEditView(r *http.Request, a adminRequest, ap app.AdminPhoto) (AdminPhotoEditView, error) {
	p := ap.Photo
	v := AdminPhotoEditView{
		ID: string(p.ID), Slug: p.Slug, Title: p.Title, CaptionMD: p.CaptionMD, Status: string(p.Status),
		Position: p.Position, Featured: p.Featured, Image: s.thumb(p.WebKeyPrefix, 1200), Width: p.Width, Height: p.Height,
		PublicURL: s.path("/photos/" + p.Slug), ForSale: p.PrintKey != "", Revision: p.Revision,
	}
	var tags []string
	for _, t := range ap.Tags {
		tags = append(tags, t.Label)
	}
	v.Tags = strings.Join(tags, ", ")
	if p.TakenAt != nil {
		v.TakenAt = a.Date(*p.TakenAt)
	}
	var tech []string
	for _, part := range []string{p.Technical.Camera, p.Technical.Lens} {
		if part != "" {
			tech = append(tech, part)
		}
	}
	if p.Technical.FocalMM > 0 {
		tech = append(tech, a.Number(p.Technical.FocalMM)+" mm")
	}
	if p.Technical.Aperture > 0 {
		tech = append(tech, "f/"+a.Number(p.Technical.Aperture))
	}
	if p.Technical.Shutter != "" {
		tech = append(tech, p.Technical.Shutter+" s")
	}
	if p.Technical.ISO > 0 {
		tech = append(tech, fmt.Sprintf("ISO %d", p.Technical.ISO))
	}
	v.Technical = strings.Join(tech, " · ")
	all, err := s.opts.Admin.Photos.Series.Execute(r.Context(), a.Portfolio.ID)
	if err != nil {
		return v, err
	}
	for _, se := range all {
		v.Series = append(v.Series, SeriesChoice{Slug: se.Slug, Title: se.Title,
			Checked: slices.ContainsFunc(ap.Series, func(x domain.Series) bool { return x.ID == se.ID })})
	}
	for _, st := range []domain.PhotoStatus{domain.PhotoPublished, domain.PhotoHidden, domain.PhotoDraft} {
		v.StatusList = append(v.StatusList, StatusFilter{Key: string(st), Label: a.T(statusLabels[st]), Active: st == p.Status})
	}
	if c := s.opts.Admin.Catalog; c != nil {
		list, err := c.List(r.Context(), a.Portfolio.ID)
		if err != nil {
			return v, err
		}
		for _, u := range list {
			pr := u.Product
			v.Products = append(v.Products, ProductChoice{ID: string(pr.ID), Label: pr.Label, Price: a.Price(pr.PriceCents, pr.Currency),
				Active: pr.Active, Checked: slices.Contains(ap.Products, pr.ID), Numbered: pr.Kind == domain.ProductNumbered})
		}
		if s.opts.Admin.Editions != nil {
			if v.Editions, err = s.photoEditions(r, a, p, v.Products, list); err != nil {
				return v, err
			}
		}
	}
	if ar := s.opts.Admin.Artists; ar != nil {
		list, err := ar.List(r.Context(), a.Portfolio.ID)
		if err != nil {
			return v, err
		}
		for _, u := range list {
			// The default artist is the author of the photos that name nobody.
			o := Option{Value: string(u.Artist.ID), Label: u.Artist.Name, Selected: u.Artist.ID == p.ArtistID}
			if u.Artist.Default {
				v.Artists = append(v.Artists, Option{Label: a.T("Default author (%s)", u.Artist.Name), Selected: p.ArtistID == ""})
			}
			v.Artists = append(v.Artists, o)
		}
	}
	if s.opts.Admin.Sources != nil {
		if v.Source, err = s.photoSource(r, a, p.ID); err != nil {
			return v, err
		}
	}
	if rs := s.opts.Admin.Suggestions; rs != nil {
		pending, err := rs.ForPhoto(r.Context(), a.Portfolio.ID, p.ID)
		if err != nil {
			return v, err
		}
		if len(pending) > 0 {
			tags, err := rs.Vocabulary(r.Context(), a.Portfolio.ID)
			if err != nil {
				return v, err
			}
			v.Vocabulary = tagLabels(tags)
			v.Suggestions = s.suggestionGroup(a, p, ap.Tags, pending, tags, "photo")
			v.Threshold = defaultThreshold
		}
	}
	return v, nil
}

func (s *server) adminPhotoForm(w http.ResponseWriter, r *http.Request, a adminRequest) {
	ap, ok := s.findAdminPhoto(w, r, a)
	if !ok {
		return
	}
	v, err := s.photoEditView(r, a, ap)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	data := s.adminPage(a, ap.Photo.Title, "photos", v)
	data.Notice, data.Error = suggestionMessages(a.translator, r)
	if notice, msg := editionMessage(a.translator, r); notice != "" || msg != "" {
		data.Notice, data.Error = notice, msg
	}
	if r.URL.Query().Get("ok") == "saved" {
		data.Notice = a.T("Changes saved.")
	}
	s.renderAdmin(w, r, http.StatusOK, "photo", data)
}

// splitTags splits the input “a, b; c” into labels.
func splitTags(s string) []string {
	out := []string{}
	for _, part := range strings.FieldsFunc(s, func(r rune) bool { return r == ',' || r == ';' || r == '\n' }) {
		if part = strings.TrimSpace(part); part != "" {
			out = append(out, part)
		}
	}
	return out
}

func (s *server) adminPhotoSave(w http.ResponseWriter, r *http.Request, a adminRequest) {
	ap, ok := s.findAdminPhoto(w, r, a)
	if !ok {
		return
	}
	title, caption := r.PostFormValue("title"), r.PostFormValue("caption")
	status := domain.PhotoStatus(r.PostFormValue("status"))
	featured := r.PostFormValue("featured") == "1"
	tags := splitTags(r.PostFormValue("tags"))
	series := r.PostForm["series"]
	if series == nil {
		series = []string{}
	}
	patch := app.PhotoPatch{Title: &title, CaptionMD: &caption, Status: &status, Featured: &featured, Tags: &tags, Series: &series}
	// Products are only changed if the page showed them (non-empty catalog).
	var products []domain.ProductID
	if r.PostFormValue("products_shown") == "1" {
		for _, id := range r.PostForm["products"] {
			products = append(products, domain.ProductID(id))
		}
		if products == nil {
			products = []domain.ProductID{}
		}
		patch.Products = &products
	}
	if r.PostFormValue("artist_shown") == "1" {
		artist := domain.ArtistID(r.PostFormValue("artist"))
		patch.Artist = &artist
	}
	if rev, err := strconv.Atoi(r.PostFormValue("revision")); err == nil {
		patch.IfRevision = &rev
	}
	var formErr string
	var overwrite *app.OverwriteError
	pos, err := strconv.Atoi(strings.TrimSpace(r.PostFormValue("position")))
	if err != nil {
		formErr = a.T("The rank must be a whole number.")
	} else {
		patch.Position = &pos
	}
	// A ticked series must exist: the page does not create a series by mistake.
	known, err := s.opts.Admin.Photos.Series.Execute(r.Context(), a.Portfolio.ID)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	for _, slug := range series {
		if !slices.ContainsFunc(known, func(x domain.Series) bool { return x.Slug == slug }) {
			formErr = a.T("One of the ticked series no longer exists: reload the page.")
		}
	}
	if formErr == "" {
		_, err = s.opts.Admin.Photos.Update.Execute(r.Context(), a.Portfolio.ID, ap.Photo.ID, patch)
		switch {
		case err == nil:
			s.redirect(w, r, "/admin/photos/"+string(ap.Photo.ID)+"?ok=saved", http.StatusSeeOther)
			return
		case errors.Is(err, domain.ErrEmptyTitle):
			formErr = a.T("The title is required.")
		case errors.Is(err, domain.ErrInvalidSlug):
			formErr = a.T("A tag must contain at least one letter or digit.")
		case errors.Is(err, app.ErrInvalidPhotoStatus):
			formErr = a.T("Unknown publication status.")
		case errors.Is(err, app.ErrInvalidPosition):
			formErr = a.T("The rank must be a whole number from 0 to 1,000,000.")
		case errors.Is(err, domain.ErrInvalidText):
			formErr = a.T("The text contains an invisible character that is not allowed.")
		case errors.Is(err, app.ErrPrintFileRequired):
			formErr = a.T("This photo has no print file: publish it again with products from the command line, or delete it and upload it again with products, to put it on sale.")
		case errors.Is(err, app.ErrProductNotFound):
			formErr = a.T("One of the ticked products no longer exists: reload the page.")
		case errors.Is(err, app.ErrArtistNotFound):
			formErr = a.T("The chosen author no longer exists: reload the page.")
		case errors.Is(err, domain.ErrTextTooLong):
			formErr = a.T("Text too long: title of %d characters, caption of %d, tag of %d, and %d tags at most.",
				domain.MaxPhotoTitle, domain.MaxPhotoCaption, domain.MaxTagLabel, domain.MaxPhotoTags)
		case errors.As(err, &overwrite):
			formErr = a.T("This photo was changed elsewhere (command line or another tab) after you opened this page. Saving would replace the values below: check them, then confirm.")
		default:
			s.serverError(w, r, err)
			return
		}
	}
	// Error: the page is shown again with the input.
	v, err := s.photoEditView(r, a, ap)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	v.Title, v.CaptionMD, v.Tags, v.Status, v.Featured = title, caption, r.PostFormValue("tags"), string(status), featured
	for i := range v.Series {
		v.Series[i].Checked = slices.Contains(series, v.Series[i].Slug)
	}
	for i := range v.StatusList {
		v.StatusList[i].Active = v.StatusList[i].Key == string(status)
	}
	if patch.Products != nil {
		for i := range v.Products {
			v.Products[i].Checked = slices.Contains(products, domain.ProductID(v.Products[i].ID))
		}
	}
	if patch.Artist != nil {
		for i := range v.Artists {
			v.Artists[i].Selected = v.Artists[i].Value == string(*patch.Artist)
		}
	}
	if patch.Position != nil {
		v.Position = *patch.Position
	}
	if overwrite != nil {
		// The input is kept; sending back the current revision counts as confirmation.
		v.Revision = overwrite.Revision
		for _, c := range overwrite.Changes {
			v.Overwrite = append(v.Overwrite, changeView(a.translator, c))
		}
	} else if patch.IfRevision != nil {
		v.Revision = *patch.IfRevision
	}
	data := s.adminPage(a, ap.Photo.Title, "photos", v)
	data.Error = formErr
	s.renderAdmin(w, r, http.StatusUnprocessableEntity, "photo", data)
}

func (s *server) adminPhotoDeleteForm(w http.ResponseWriter, r *http.Request, a adminRequest) {
	ap, ok := s.findAdminPhoto(w, r, a)
	if !ok {
		return
	}
	v, err := s.photoEditView(r, a, ap)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	s.renderAdmin(w, r, http.StatusOK, "photo-delete", s.adminPage(a, a.T("Delete %s", ap.Photo.Title), "photos", v))
}

func (s *server) adminPhotoDelete(w http.ResponseWriter, r *http.Request, a adminRequest) {
	ap, ok := s.findAdminPhoto(w, r, a)
	if !ok {
		return
	}
	err := s.opts.Admin.Photos.Delete.Execute(r.Context(), a.Portfolio.ID, ap.Photo.ID)
	switch {
	case err == nil:
		s.redirect(w, r, "/admin/photos?ok=deleted", http.StatusSeeOther)
	case errors.Is(err, app.ErrCheckoutOpen):
		s.adminMessage(w, r, http.StatusConflict, a, "Cannot delete right now",
			"A visitor opened the payment of this photo less than 40 minutes ago: if they pay, the order must be recorded. Hide it now and delete it later.")
	case errors.Is(err, app.ErrPhotoHasOrders):
		s.adminMessage(w, r, http.StatusConflict, a, "Cannot delete", "This photo is part of orders, or has numbered prints: hide it instead of deleting it.")
	default:
		s.serverError(w, r, err)
	}
}
