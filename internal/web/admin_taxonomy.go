package web

import (
	"errors"
	"net/http"
	"strings"

	"github.com/almageste/graphorama/internal/app"
	"github.com/almageste/graphorama/internal/domain"
)

// Series and tags in the admin (F-32).

// AdminSeriesRow is a series of the list.
type AdminSeriesRow struct {
	ID, Slug, Title  string
	Count, Published int
	Thumb            string
	First, Last      bool
}

type AdminSeriesListView struct {
	Series []AdminSeriesRow
	// Form keeps the input of the creation form after an error.
	Form SeriesFormView
}

type SeriesFormView struct {
	Title, Slug, DescriptionMD string
}

// AdminSeriesPhoto is a photo in the order of a series.
type AdminSeriesPhoto struct {
	ID, Title, Thumb, StatusLabel, Status string
	First, Last                           bool
}

type SeriesOption struct{ ID, Title string }

type AdminSeriesView struct {
	ID        string
	Form      SeriesFormView
	PublicURL string
	Photos    []AdminSeriesPhoto
	Others    []SeriesOption
}

// AdminTagRow is a tag of the vocabulary.
type AdminTagRow struct {
	ID, Slug, Label string
	Count           int
}

type AdminTagsView struct {
	Tags []AdminTagRow
	// Edit is the identifier of the tag whose input failed; Value its input.
	Edit, Value string
}

func (s *server) registerAdminTaxonomy(admin *http.ServeMux) {
	if s.opts.Admin.Taxonomy == nil {
		return
	}
	admin.HandleFunc("GET /admin/series", s.withAdmin(s.adminSeriesList))
	admin.HandleFunc("POST /admin/series", s.withAdmin(s.adminSeriesCreate))
	admin.HandleFunc("POST /admin/series/{id}/move", s.withAdmin(s.adminSeriesMove))
	admin.HandleFunc("GET /admin/series/{id}", s.withAdmin(s.adminSeriesForm))
	admin.HandleFunc("POST /admin/series/{id}", s.withAdmin(s.adminSeriesSave))
	admin.HandleFunc("POST /admin/series/{id}/photos", s.withAdmin(s.adminSeriesMovePhoto))
	admin.HandleFunc("POST /admin/series/{id}/merge", s.withAdmin(s.adminSeriesMerge))
	admin.HandleFunc("GET /admin/series/{id}/delete", s.withAdmin(s.adminSeriesDeleteForm))
	admin.HandleFunc("POST /admin/series/{id}/delete", s.withAdmin(s.adminSeriesDelete))
	admin.HandleFunc("GET /admin/tags", s.withAdmin(s.adminTags))
	admin.HandleFunc("POST /admin/tags/{id}", s.withAdmin(s.adminTagRename))
	admin.HandleFunc("POST /admin/tags/{id}/merge", s.withAdmin(s.adminTagMerge))
	admin.HandleFunc("POST /admin/tags/{id}/delete", s.withAdmin(s.adminTagDelete))
}

func delta(r *http.Request) int {
	if r.PostFormValue("direction") == "up" {
		return -1
	}
	return 1
}

// ---- Series -------------------------------------------------------------------------------

func (s *server) seriesListView(r *http.Request, a adminRequest) (AdminSeriesListView, error) {
	list, err := s.opts.Admin.Taxonomy.ListSeries(r.Context(), a.Portfolio.ID)
	if err != nil {
		return AdminSeriesListView{}, err
	}
	v := AdminSeriesListView{}
	for i, o := range list {
		row := AdminSeriesRow{ID: string(o.Series.ID), Slug: o.Series.Slug, Title: o.Series.Title, Count: o.Count, Published: o.Published,
			First: i == 0, Last: i == len(list)-1}
		if o.Cover != nil {
			row.Thumb = s.thumb(o.Cover.WebKeyPrefix, domain.WebWidths[0])
		}
		v.Series = append(v.Series, row)
	}
	return v, nil
}

func (s *server) adminSeriesList(w http.ResponseWriter, r *http.Request, a adminRequest) {
	v, err := s.seriesListView(r, a)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	data := s.adminPage(a, a.T("Series"), "series", v)
	switch r.URL.Query().Get("ok") {
	case "deleted":
		data.Notice = a.T("Series deleted. Its photos stay online.")
	case "merged":
		data.Notice = a.T("Series merged.")
	}
	s.renderAdmin(w, r, http.StatusOK, "series-list", data)
}

// seriesError translates an input error of a series; "": internal error.
func seriesError(tr *translator, err error) string {
	switch {
	case errors.Is(err, domain.ErrEmptyTitle):
		return tr.T("The title is required.")
	case errors.Is(err, domain.ErrInvalidSlug):
		return tr.T("The address of the series can only contain lowercase letters without accents, digits and hyphens.")
	case errors.Is(err, app.ErrDuplicateSlug):
		return tr.T("Another series already has this address: choose another one, or merge the two series.")
	case errors.Is(err, domain.ErrInvalidText):
		return tr.T("The text contains an invisible character that is not allowed.")
	}
	return ""
}

func seriesInput(r *http.Request) app.SeriesInput {
	return app.SeriesInput{Title: r.PostFormValue("title"), Slug: r.PostFormValue("slug"), DescriptionMD: r.PostFormValue("description")}
}

func (s *server) adminSeriesCreate(w http.ResponseWriter, r *http.Request, a adminRequest) {
	in := seriesInput(r)
	se, err := s.opts.Admin.Taxonomy.CreateSeries(r.Context(), a.Portfolio.ID, in)
	if err == nil {
		s.redirect(w, r, "/admin/series/"+string(se.ID)+"?ok=created", http.StatusSeeOther)
		return
	}
	msg := seriesError(a.translator, err)
	if msg == "" {
		s.serverError(w, r, err)
		return
	}
	v, verr := s.seriesListView(r, a)
	if verr != nil {
		s.serverError(w, r, verr)
		return
	}
	v.Form = SeriesFormView{Title: in.Title, Slug: in.Slug, DescriptionMD: in.DescriptionMD}
	data := s.adminPage(a, a.T("Series"), "series", v)
	data.Error = msg
	s.renderAdmin(w, r, http.StatusUnprocessableEntity, "series-list", data)
}

func (s *server) adminSeriesMove(w http.ResponseWriter, r *http.Request, a adminRequest) {
	id := domain.SeriesID(r.PathValue("id"))
	if err := s.opts.Admin.Taxonomy.MoveSeries(r.Context(), a.Portfolio.ID, id, delta(r)); err != nil {
		s.taxonomyError(w, r, a, err)
		return
	}
	s.redirect(w, r, "/admin/series#series-"+string(id), http.StatusSeeOther)
}

// taxonomyError answers for a series or tag not found (other portfolio, already deleted).
func (s *server) taxonomyError(w http.ResponseWriter, r *http.Request, a adminRequest, err error) {
	switch {
	case errors.Is(err, app.ErrSeriesNotFound):
		s.adminMessage(w, r, http.StatusNotFound, a, "Series not found", "This series does not exist or has been deleted.")
	case errors.Is(err, app.ErrTagNotFound):
		s.adminMessage(w, r, http.StatusNotFound, a, "Tag not found", "This tag does not exist or has been deleted.")
	case errors.Is(err, app.ErrPhotoNotFound):
		s.adminMessage(w, r, http.StatusNotFound, a, "Photo not found", "This photo is not in the series.")
	case errors.Is(err, app.ErrSameTarget):
		s.adminMessage(w, r, http.StatusUnprocessableEntity, a, "Cannot merge", "Choose a destination other than the item itself.")
	default:
		s.serverError(w, r, err)
	}
}

func (s *server) seriesView(r *http.Request, a adminRequest, id domain.SeriesID) (AdminSeriesView, error) {
	d, err := s.opts.Admin.Taxonomy.SeriesDetail(r.Context(), a.Portfolio.ID, id)
	if err != nil {
		return AdminSeriesView{}, err
	}
	v := AdminSeriesView{ID: string(d.Series.ID), PublicURL: s.path("/series/" + d.Series.Slug),
		Form: SeriesFormView{Title: d.Series.Title, Slug: d.Series.Slug, DescriptionMD: d.Series.DescriptionMD}}
	for i, p := range d.Photos {
		v.Photos = append(v.Photos, AdminSeriesPhoto{ID: string(p.ID), Title: p.Title, Thumb: s.thumb(p.WebKeyPrefix, domain.WebWidths[0]),
			Status: string(p.Status), StatusLabel: a.T(statusLabels[p.Status]), First: i == 0, Last: i == len(d.Photos)-1})
	}
	for _, o := range d.Others {
		v.Others = append(v.Others, SeriesOption{ID: string(o.ID), Title: o.Title})
	}
	return v, nil
}

func (s *server) adminSeriesForm(w http.ResponseWriter, r *http.Request, a adminRequest) {
	v, err := s.seriesView(r, a, domain.SeriesID(r.PathValue("id")))
	if err != nil {
		s.taxonomyError(w, r, a, err)
		return
	}
	data := s.adminPage(a, v.Form.Title, "series", v)
	switch r.URL.Query().Get("ok") {
	case "created":
		data.Notice = a.T("Series created. Add photos to it from their page, or with the “series” field of the command line.")
	case "saved":
		data.Notice = a.T("Changes saved.")
	}
	s.renderAdmin(w, r, http.StatusOK, "series", data)
}

func (s *server) adminSeriesSave(w http.ResponseWriter, r *http.Request, a adminRequest) {
	id := domain.SeriesID(r.PathValue("id"))
	in := seriesInput(r)
	_, err := s.opts.Admin.Taxonomy.UpdateSeries(r.Context(), a.Portfolio.ID, id, in)
	if err == nil {
		s.redirect(w, r, "/admin/series/"+string(id)+"?ok=saved", http.StatusSeeOther)
		return
	}
	msg := seriesError(a.translator, err)
	if msg == "" {
		s.taxonomyError(w, r, a, err)
		return
	}
	v, verr := s.seriesView(r, a, id)
	if verr != nil {
		s.taxonomyError(w, r, a, verr)
		return
	}
	v.Form = SeriesFormView{Title: in.Title, Slug: in.Slug, DescriptionMD: in.DescriptionMD}
	data := s.adminPage(a, v.Form.Title, "series", v)
	data.Error = msg
	s.renderAdmin(w, r, http.StatusUnprocessableEntity, "series", data)
}

func (s *server) adminSeriesMovePhoto(w http.ResponseWriter, r *http.Request, a adminRequest) {
	id := domain.SeriesID(r.PathValue("id"))
	photo := domain.PhotoID(r.PostFormValue("photo"))
	if err := s.opts.Admin.Taxonomy.MovePhotoInSeries(r.Context(), a.Portfolio.ID, id, photo, delta(r)); err != nil {
		s.taxonomyError(w, r, a, err)
		return
	}
	s.redirect(w, r, "/admin/series/"+string(id)+"#photo-"+string(photo), http.StatusSeeOther)
}

func (s *server) adminSeriesMerge(w http.ResponseWriter, r *http.Request, a adminRequest) {
	err := s.opts.Admin.Taxonomy.MergeSeries(r.Context(), a.Portfolio.ID, domain.SeriesID(r.PathValue("id")), domain.SeriesID(r.PostFormValue("into")))
	if err != nil {
		s.taxonomyError(w, r, a, err)
		return
	}
	s.redirect(w, r, "/admin/series/"+r.PostFormValue("into")+"?ok=saved", http.StatusSeeOther)
}

func (s *server) adminSeriesDeleteForm(w http.ResponseWriter, r *http.Request, a adminRequest) {
	v, err := s.seriesView(r, a, domain.SeriesID(r.PathValue("id")))
	if err != nil {
		s.taxonomyError(w, r, a, err)
		return
	}
	s.renderAdmin(w, r, http.StatusOK, "series-delete", s.adminPage(a, a.T("Delete %s", v.Form.Title), "series", v))
}

func (s *server) adminSeriesDelete(w http.ResponseWriter, r *http.Request, a adminRequest) {
	if err := s.opts.Admin.Taxonomy.DeleteSeries(r.Context(), a.Portfolio.ID, domain.SeriesID(r.PathValue("id"))); err != nil {
		s.taxonomyError(w, r, a, err)
		return
	}
	s.redirect(w, r, "/admin/series?ok=deleted", http.StatusSeeOther)
}

// ---- Tags ---------------------------------------------------------------------------------

func (s *server) tagsView(r *http.Request, a adminRequest) (AdminTagsView, error) {
	list, err := s.opts.Admin.Taxonomy.ListTags(r.Context(), a.Portfolio.ID)
	if err != nil {
		return AdminTagsView{}, err
	}
	v := AdminTagsView{}
	for _, u := range list {
		v.Tags = append(v.Tags, AdminTagRow{ID: string(u.Tag.ID), Slug: u.Tag.Slug, Label: u.Tag.Label, Count: u.Count})
	}
	return v, nil
}

func (s *server) adminTags(w http.ResponseWriter, r *http.Request, a adminRequest) {
	v, err := s.tagsView(r, a)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	data := s.adminPage(a, a.T("Tags"), "tags", v)
	switch r.URL.Query().Get("ok") {
	case "renamed":
		data.Notice = a.T("Tag renamed. Its public address follows the new name.")
	case "merged":
		data.Notice = a.T("Tags merged.")
	case "deleted":
		data.Notice = a.T("Tag deleted and removed from its photos.")
	}
	s.renderAdmin(w, r, http.StatusOK, "tags", data)
}

func (s *server) adminTagRename(w http.ResponseWriter, r *http.Request, a adminRequest) {
	id, label := r.PathValue("id"), r.PostFormValue("label")
	_, err := s.opts.Admin.Taxonomy.RenameTag(r.Context(), a.Portfolio.ID, domain.TagID(id), label)
	if err == nil {
		s.redirect(w, r, "/admin/tags?ok=renamed#tag-"+id, http.StatusSeeOther)
		return
	}
	var msg string
	switch {
	case errors.Is(err, app.ErrDuplicateSlug):
		msg = a.T("Another tag already has this name: use “Merge” to bring the two together.")
	case errors.Is(err, domain.ErrInvalidSlug):
		msg = a.T("A tag must contain at least one letter or digit.")
	case errors.Is(err, app.ErrTagTooLong):
		msg = a.T("A tag is at most 60 characters long.")
	case errors.Is(err, domain.ErrInvalidText):
		msg = a.T("The text contains an invisible character that is not allowed.")
	default:
		s.taxonomyError(w, r, a, err)
		return
	}
	v, verr := s.tagsView(r, a)
	if verr != nil {
		s.serverError(w, r, verr)
		return
	}
	v.Edit, v.Value = id, strings.TrimSpace(label)
	data := s.adminPage(a, a.T("Tags"), "tags", v)
	data.Error = msg
	s.renderAdmin(w, r, http.StatusUnprocessableEntity, "tags", data)
}

func (s *server) adminTagMerge(w http.ResponseWriter, r *http.Request, a adminRequest) {
	err := s.opts.Admin.Taxonomy.MergeTags(r.Context(), a.Portfolio.ID, domain.TagID(r.PathValue("id")), domain.TagID(r.PostFormValue("into")))
	if err != nil {
		s.taxonomyError(w, r, a, err)
		return
	}
	s.redirect(w, r, "/admin/tags?ok=merged#tag-"+r.PostFormValue("into"), http.StatusSeeOther)
}

func (s *server) adminTagDelete(w http.ResponseWriter, r *http.Request, a adminRequest) {
	if err := s.opts.Admin.Taxonomy.DeleteTag(r.Context(), a.Portfolio.ID, domain.TagID(r.PathValue("id"))); err != nil {
		s.taxonomyError(w, r, a, err)
		return
	}
	s.redirect(w, r, "/admin/tags?ok=deleted", http.StatusSeeOther)
}
