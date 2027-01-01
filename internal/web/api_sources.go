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
	// Checked is only read, by apiCorrectSources: the file was seen there now.
	Checked bool `json:"checked,omitempty"`
}

type apiSource struct {
	ExportDigest   string        `json:"export_digest"`
	OriginalDigest string        `json:"original_digest"`
	SpecDigest     string        `json:"spec_digest,omitempty"`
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
	src := in.source()
	for i, l := range in.Locations {
		if l.CheckedAt != nil {
			src.Locations[i].CheckedAt = *l.CheckedAt // seen before, on a disk that is not plugged in now
		}
	}
	if in.PushedAt != nil {
		src.PushedAt = in.PushedAt.UTC()
	}
	if err := s.opts.API.Sources.Record(r.Context(), p.ID, r.PathValue("ref"), src); err != nil {
		s.apiError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (in apiSource) source() domain.PhotoSource {
	src := domain.PhotoSource{ExportDigest: in.ExportDigest, OriginalDigest: in.OriginalDigest, SpecDigest: in.SpecDigest}
	for _, l := range in.Locations {
		loc := domain.SourceLocation{Kind: domain.SourceKind(l.Kind), Master: domain.MasterFolderID(l.Master), Path: l.Path}
		if l.Checked {
			loc.CheckedAt = time.Now()
		}
		src.Locations = append(src.Locations, loc)
	}
	return src
}

// apiCorrectSources replaces the places of several photos after a check of the disks (F-89). Those
// that could not be corrected are listed in the answer.
func (s *server) apiCorrectSources(w http.ResponseWriter, r *http.Request, p domain.Portfolio) {
	var in struct {
		Photos []struct {
			Photo string `json:"photo"`
			apiSource
		} `json:"photos"`
	}
	if !decodeJSON(w, r, &in) {
		return
	}
	list := make([]domain.PhotoSource, 0, len(in.Photos))
	for _, x := range in.Photos {
		src := x.source()
		src.PhotoID = domain.PhotoID(x.Photo)
		list = append(list, src)
	}
	failed, err := s.opts.API.Sources.CorrectAll(r.Context(), p.ID, list)
	if err != nil {
		s.apiError(w, r, err)
		return
	}
	out := map[string]string{}
	for id, err := range failed {
		out[string(id)] = err.Error()
	}
	writeJSON(w, http.StatusOK, map[string]any{"errors": out})
}

// apiListSources describes every photo with its record, for a check against the disks (F-89).
func (s *server) apiListSources(w http.ResponseWriter, r *http.Request, p domain.Portfolio) {
	pub := s.opts.API.Publish
	var web app.PublicFileStore
	var print app.PrivateFileStore
	if r.URL.Query().Get("files") != "" {
		web, print = pub.WebFiles, pub.PrintFiles
	}
	list, err := s.opts.API.Sources.List(r.Context(), p.ID, pub.Products, web, print)
	if err != nil {
		s.apiError(w, r, err)
		return
	}
	type item struct {
		Photo        apiPhoto   `json:"photo"`
		Products     []string   `json:"products"`
		Source       *apiSource `json:"source"`
		FilesMissing bool       `json:"files_missing"`
	}
	out := make([]item, 0, len(list))
	for _, x := range list {
		it := item{Photo: s.toAPIPhoto(p, x.Photo), Products: x.Products, FilesMissing: x.FilesMissing}
		if x.Products == nil {
			it.Products = []string{}
		}
		if src := x.Source; src != nil {
			it.Source = &apiSource{ExportDigest: src.ExportDigest, OriginalDigest: src.OriginalDigest, SpecDigest: src.SpecDigest, PushedAt: &src.PushedAt, Locations: []apiLocation{}}
			for _, l := range src.Locations {
				it.Source.Locations = append(it.Source.Locations, apiLocation{Kind: string(l.Kind), Master: string(l.Master), Path: l.Path, CheckedAt: &l.CheckedAt})
			}
		}
		out = append(out, it)
	}
	writeJSON(w, http.StatusOK, map[string]any{"photos": out})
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
	out := apiSource{ExportDigest: d.ExportDigest, OriginalDigest: d.OriginalDigest, SpecDigest: d.SpecDigest, PushedAt: &d.PushedAt, Locations: []apiLocation{}}
	for _, list := range [][]app.NamedLocation{d.Originals, d.Exports} {
		for _, l := range list {
			out.Locations = append(out.Locations, apiLocation{Kind: string(l.Kind), Master: string(l.Master), MasterName: l.MasterName, Path: l.Path, CheckedAt: &l.CheckedAt})
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"photo": s.toAPIPhoto(p, ap), "source": out})
}
