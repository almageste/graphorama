package web

import (
	"net/http"
	"time"

	"github.com/almageste/graphorama/internal/app"
	"github.com/almageste/graphorama/internal/domain"
)

// ---- Master folders and where the photos come from (F-86, F-87) ----

type apiMaster struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	Photos    int       `json:"photos"`
	CreatedAt time.Time `json:"created_at"`
}

type apiLocation struct {
	Kind       string     `json:"kind"`
	Master     string     `json:"master,omitempty"`
	MasterName string     `json:"master_name,omitempty"`
	Path       string     `json:"path"`
	CheckedAt  *time.Time `json:"checked_at,omitempty"`
}

type apiSource struct {
	ExportDigest   string        `json:"export_digest"`
	OriginalDigest string        `json:"original_digest"`
	PushedAt       *time.Time    `json:"pushed_at,omitempty"`
	Locations      []apiLocation `json:"locations"`
}

func (s *server) apiListMasters(w http.ResponseWriter, r *http.Request, p domain.Portfolio) {
	list, err := s.opts.API.Sources.Masters(r.Context(), p.ID)
	if err != nil {
		s.apiError(w, r, err)
		return
	}
	out := make([]apiMaster, 0, len(list))
	for _, u := range list {
		out = append(out, apiMaster{ID: string(u.Master.ID), Name: u.Master.Name, Photos: u.Photos, CreatedAt: u.Master.CreatedAt})
	}
	writeJSON(w, http.StatusOK, map[string]any{"masters": out})
}

func (s *server) apiSaveMaster(w http.ResponseWriter, r *http.Request, p domain.Portfolio) {
	var in struct {
		Name string `json:"name"`
	}
	if !decodeJSON(w, r, &in) {
		return
	}
	m, err := s.opts.API.Sources.SaveMaster(r.Context(), p.ID, domain.MasterFolderID(r.PathValue("id")), in.Name)
	if err != nil {
		s.apiError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"id": string(m.ID), "name": m.Name})
}

func (s *server) apiDeleteMaster(w http.ResponseWriter, r *http.Request, p domain.Portfolio) {
	if err := s.opts.API.Sources.DeleteMaster(r.Context(), p.ID, domain.MasterFolderID(r.PathValue("id"))); err != nil {
		s.apiError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *server) apiRecordSource(w http.ResponseWriter, r *http.Request, p domain.Portfolio) {
	var in apiSource
	if !decodeJSON(w, r, &in) {
		return
	}
	src := domain.PhotoSource{ExportDigest: in.ExportDigest, OriginalDigest: in.OriginalDigest}
	for _, l := range in.Locations {
		src.Locations = append(src.Locations, domain.SourceLocation{Kind: domain.SourceKind(l.Kind), Master: domain.MasterFolderID(l.Master), Path: l.Path})
	}
	if err := s.opts.API.Sources.Record(r.Context(), p.ID, r.PathValue("ref"), src); err != nil {
		s.apiError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *server) apiGetSource(w http.ResponseWriter, r *http.Request, p domain.Portfolio) {
	ap, err := s.opts.API.Find.Execute(r.Context(), p.ID, r.PathValue("ref"))
	if err != nil {
		s.apiError(w, r, err)
		return
	}
	d, err := s.opts.API.Sources.Find(r.Context(), p.ID, ap.Photo.ID)
	if err != nil {
		s.apiError(w, r, err)
		return
	}
	out := apiSource{ExportDigest: d.ExportDigest, OriginalDigest: d.OriginalDigest, PushedAt: &d.PushedAt, Locations: []apiLocation{}}
	for _, list := range [][]app.NamedLocation{d.Originals, d.Exports} {
		for _, l := range list {
			out.Locations = append(out.Locations, apiLocation{Kind: string(l.Kind), Master: string(l.Master), MasterName: l.MasterName, Path: l.Path, CheckedAt: &l.CheckedAt})
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"photo": s.toAPIPhoto(p, ap), "source": out})
}
