package web

import (
	"errors"
	"math"
	"net/http"
	"strconv"

	"github.com/almageste/graphorama/internal/app"
	"github.com/almageste/graphorama/internal/domain"
)

// Review queue of the tags suggested by AI (F-36, F-37).

// defaultThreshold is the threshold offered for “accept everything above”, as a percentage.
const defaultThreshold = 80

// SuggestionRow is a pending suggestion.
type SuggestionRow struct {
	ID, Label       string
	Confidence      int // percentage
	Provider, Model string
	// New: no tag of the vocabulary has this name; it will be created (can be renamed).
	New bool
	// Target: existing tag that the suggestion will apply, if it differs from the label (after a
	// merge).
	Target string
}

// AdminSuggestionGroup gathers the suggestions of a photo, next to its validated tags.
type AdminSuggestionGroup struct {
	PhotoID, Title, Thumb, Status, StatusLabel string
	Tags                                       []string
	Suggestions                                []SuggestionRow
	// CSRF and Back (“photo” or empty) serve the forms of the shared template.
	CSRF, Back string
	Threshold  int
}

// SuggestionStatRow is the record of a provider (F-37).
type SuggestionStatRow struct {
	Provider, Model             string
	Accepted, Rejected, Pending int
	// Rate: acceptance rate of the reviewed suggestions, “—” if there are none.
	Rate string
}

type AdminSuggestionsView struct {
	Groups     []*AdminSuggestionGroup
	Total      int
	Threshold  int
	Stats      []SuggestionStatRow
	Vocabulary []string
}

func (s *server) registerAdminSuggestions(admin *http.ServeMux) {
	if s.opts.Admin.Suggestions == nil {
		return
	}
	admin.HandleFunc("GET /admin/suggestions", s.withAdmin(s.adminSuggestions))
	admin.HandleFunc("POST /admin/suggestions/{id}/accept", s.withAdmin(s.adminSuggestionAccept))
	admin.HandleFunc("POST /admin/suggestions/{id}/reject", s.withAdmin(s.adminSuggestionReject))
	admin.HandleFunc("POST /admin/suggestions/threshold", s.withAdmin(s.adminSuggestionsThreshold))
	admin.HandleFunc("POST /admin/suggestions/photo/{id}/reject", s.withAdmin(s.adminSuggestionsRejectRest))
}

func tagLabels(tags []domain.Tag) []string {
	out := make([]string, len(tags))
	for i, t := range tags {
		out[i] = t.Label
	}
	return out
}

// suggestionGroup prepares the suggestions block of a photo (queue or photo page).
func (s *server) suggestionGroup(a adminRequest, p domain.Photo, onPhoto []domain.Tag, pending []domain.TagSuggestion, vocab []domain.Tag, back string) *AdminSuggestionGroup {
	g := &AdminSuggestionGroup{PhotoID: string(p.ID), Title: p.Title, Thumb: s.thumb(p.WebKeyPrefix, domain.WebWidths[0]),
		Status: string(p.Status), StatusLabel: a.T(statusLabels[p.Status]), Suggestions: suggestionRows(pending, tagLabels(vocab)),
		Tags: tagLabels(onPhoto), CSRF: a.Identity.Session.CSRFToken, Back: back, Threshold: defaultThreshold}
	withTargets(g.Suggestions, pending, vocab)
	return g
}

func suggestionRows(list []domain.TagSuggestion, vocabulary []string) []SuggestionRow {
	bySlug := map[string]string{}
	for _, l := range vocabulary {
		bySlug[domain.Slugify(l)] = l
	}
	rows := make([]SuggestionRow, 0, len(list))
	for _, sg := range list {
		row := SuggestionRow{ID: string(sg.ID), Label: sg.Label, Confidence: int(math.Round(sg.Confidence * 100)),
			Provider: sg.Provider, Model: sg.Model}
		if _, ok := bySlug[domain.Slugify(sg.Label)]; !ok && sg.ExistingTagID == "" {
			row.New = true
		}
		rows = append(rows, row)
	}
	return rows
}

// withTargets fills Target: the existing tag that a suggestion will apply (merged tags).
func withTargets(rows []SuggestionRow, list []domain.TagSuggestion, tags []domain.Tag) {
	byID := map[domain.TagID]domain.Tag{}
	for _, t := range tags {
		byID[t.ID] = t
	}
	for i, sg := range list {
		if t, ok := byID[sg.ExistingTagID]; ok && t.Slug != domain.Slugify(sg.Label) {
			rows[i].Target, rows[i].New = t.Label, false
		}
	}
}

func (s *server) adminSuggestions(w http.ResponseWriter, r *http.Request, a adminRequest) {
	rs := s.opts.Admin.Suggestions
	queue, err := rs.Queue(r.Context(), a.Portfolio.ID)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	tags, err := rs.Vocabulary(r.Context(), a.Portfolio.ID)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	stats, err := rs.Stats(r.Context(), a.Portfolio.ID)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	v := AdminSuggestionsView{Threshold: defaultThreshold, Vocabulary: tagLabels(tags)}
	for _, q := range queue {
		v.Total += len(q.Pending)
		v.Groups = append(v.Groups, s.suggestionGroup(a, q.Photo, q.Tags, q.Pending, tags, ""))
	}
	for _, st := range stats {
		row := SuggestionStatRow{Provider: st.Provider, Model: st.Model, Accepted: st.Accepted, Rejected: st.Rejected, Pending: st.Pending, Rate: "—"}
		if d := st.Accepted + st.Rejected; d > 0 {
			row.Rate = a.T("%d%%", int(math.Round(float64(st.Accepted)*100/float64(d))))
		}
		v.Stats = append(v.Stats, row)
	}
	data := s.adminPage(a, a.T("Suggestions"), "suggestions", v)
	data.Notice, data.Error = suggestionMessages(a.translator, r)
	s.renderAdmin(w, r, http.StatusOK, "suggestions", data)
}

// suggestionMessages translates the parameters set by the redirects below.
func suggestionMessages(tr *translator, r *http.Request) (notice, problem string) {
	q := r.URL.Query()
	switch q.Get("ok") {
	case "accepted":
		notice = tr.T("Tag added to the photo.")
	case "rejected":
		notice = tr.T("Suggestion dismissed: it will not be offered again for this photo.")
	case "threshold":
		n, _ := strconv.Atoi(q.Get("n"))
		notice = tr.N("%d tag added.|%d tags added.", n)
		if n == 0 {
			notice = tr.T("No suggestion reaches this threshold.")
		}
	case "rest-rejected":
		notice = tr.T("Remaining suggestions dismissed.")
	}
	switch q.Get("error") {
	case "label":
		problem = tr.T("This tag name is not valid: at least one letter or digit, 60 characters at most.")
	case "already-reviewed":
		problem = tr.T("This suggestion has already been handled.")
	case "threshold":
		problem = tr.T("The threshold is a percentage between 0 and 100.")
	}
	return notice, problem
}

// back redirects to the photo page or to the queue, depending on the “back” field.
func (s *server) back(w http.ResponseWriter, r *http.Request, photo domain.PhotoID, query string) {
	if r.PostFormValue("back") == "photo" && photo != "" {
		s.redirect(w, r, "/admin/photos/"+string(photo)+"?"+query+"#suggestions", http.StatusSeeOther)
		return
	}
	s.redirect(w, r, "/admin/suggestions?"+query, http.StatusSeeOther)
}

func (s *server) adminSuggestionAccept(w http.ResponseWriter, r *http.Request, a adminRequest) {
	rs := s.opts.Admin.Suggestions
	id := domain.TagSuggestionID(r.PathValue("id"))
	sg, err := rs.Suggestions.FindByID(r.Context(), a.Portfolio.ID, id)
	if errors.Is(err, app.ErrSuggestionNotFound) {
		s.back(w, r, "", "error=already-reviewed")
		return
	}
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	_, err = rs.Accept(r.Context(), a.Portfolio.ID, id, r.PostFormValue("label"))
	switch {
	case err == nil:
		s.back(w, r, sg.PhotoID, "ok=accepted")
	case errors.Is(err, app.ErrSuggestionNotFound):
		s.back(w, r, sg.PhotoID, "error=already-reviewed")
	case errors.Is(err, domain.ErrInvalidSlug), errors.Is(err, app.ErrTagTooLong), errors.Is(err, domain.ErrInvalidText):
		s.back(w, r, sg.PhotoID, "error=label")
	default:
		s.serverError(w, r, err)
	}
}

func (s *server) adminSuggestionReject(w http.ResponseWriter, r *http.Request, a adminRequest) {
	rs := s.opts.Admin.Suggestions
	id := domain.TagSuggestionID(r.PathValue("id"))
	sg, err := rs.Suggestions.FindByID(r.Context(), a.Portfolio.ID, id)
	if err == nil {
		err = rs.Reject(r.Context(), a.Portfolio.ID, id)
	}
	switch {
	case err == nil:
		s.back(w, r, sg.PhotoID, "ok=rejected")
	case errors.Is(err, app.ErrSuggestionNotFound):
		s.back(w, r, sg.PhotoID, "error=already-reviewed")
	default:
		s.serverError(w, r, err)
	}
}

func (s *server) adminSuggestionsThreshold(w http.ResponseWriter, r *http.Request, a adminRequest) {
	photo := domain.PhotoID(r.PostFormValue("photo"))
	pct, err := strconv.Atoi(r.PostFormValue("threshold"))
	if err != nil || pct < 0 || pct > 100 {
		s.back(w, r, photo, "error=threshold")
		return
	}
	n, err := s.opts.Admin.Suggestions.AcceptAbove(r.Context(), a.Portfolio.ID, photo, float64(pct)/100)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	s.back(w, r, photo, "ok=threshold&n="+strconv.Itoa(n))
}

func (s *server) adminSuggestionsRejectRest(w http.ResponseWriter, r *http.Request, a adminRequest) {
	photo := domain.PhotoID(r.PathValue("id"))
	if _, err := s.opts.Admin.Suggestions.RejectRest(r.Context(), a.Portfolio.ID, photo); err != nil {
		s.serverError(w, r, err)
		return
	}
	s.back(w, r, photo, "ok=rest-rejected")
}
