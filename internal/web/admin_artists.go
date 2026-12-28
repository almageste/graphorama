package web

import (
	"errors"
	"net/http"

	"github.com/almageste/graphorama/internal/app"
	"github.com/almageste/graphorama/internal/domain"
)

// Artists of the portfolio (F-76).

// AdminArtistRow is an artist of the list.
type AdminArtistRow struct {
	ID, Name            string
	Default, HasAddress bool
	Photos              int
}

// ArtistFormView is the form of an artist (creation or editing).
type ArtistFormView struct {
	ID, Name string
	Address  AddressForm
	Default  bool
	Photos   int
}

type AdminArtistsView struct {
	Artists []AdminArtistRow
	Form    ArtistFormView
}

func (s *server) registerAdminArtists(admin *http.ServeMux) {
	if s.opts.Admin.Artists == nil {
		return
	}
	admin.HandleFunc("GET /admin/artists", s.withAdmin(s.adminArtists))
	admin.HandleFunc("POST /admin/artists", s.withAdmin(s.adminArtistCreate))
	admin.HandleFunc("GET /admin/artists/{id}", s.withAdmin(s.adminArtistForm))
	admin.HandleFunc("POST /admin/artists/{id}", s.withAdmin(s.adminArtistSave))
	admin.HandleFunc("POST /admin/artists/{id}/delete", s.withAdmin(s.adminArtistDelete))
}

func artistInput(r *http.Request) app.ArtistInput {
	return app.ArtistInput{Name: r.PostFormValue("name"), Default: r.PostFormValue("default") == "1",
		Address: domain.Address{Name: r.PostFormValue("ship_name"), Line1: r.PostFormValue("line1"), Line2: r.PostFormValue("line2"),
			PostalCode: r.PostFormValue("postal_code"), City: r.PostFormValue("city"), Country: r.PostFormValue("country")}}
}

func artistForm(id, name string, d domain.Address, isDefault bool) ArtistFormView {
	return ArtistFormView{ID: id, Name: name, Default: isDefault,
		Address: AddressForm{Name: d.Name, Line1: d.Line1, Line2: d.Line2, PostalCode: d.PostalCode, City: d.City, Country: d.Country}}
}

func artistError(tr *translator, err error) string {
	switch {
	case errors.Is(err, domain.ErrInvalidArtistName):
		return tr.T("The name of the artist is required (%d characters at most).", domain.MaxArtistField)
	case errors.Is(err, domain.ErrInvalidArtistAddress):
		return tr.T("Incomplete address: enter at least the street, the city and the country in two letters (FR, BE…), or leave everything empty.")
	}
	return ""
}

func (s *server) artistsPage(w http.ResponseWriter, r *http.Request, a adminRequest, status int, f ArtistFormView, notice, msg string) {
	list, err := s.opts.Admin.Artists.List(r.Context(), a.Portfolio.ID)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	v := AdminArtistsView{Form: f}
	for _, u := range list {
		v.Artists = append(v.Artists, AdminArtistRow{ID: string(u.Artist.ID), Name: u.Artist.Name, Default: u.Artist.Default,
			HasAddress: u.Artist.Address != domain.Address{}, Photos: u.Photos})
	}
	data := s.adminPage(a, a.T("Artists"), "artists", v)
	data.Notice, data.Error = notice, msg
	s.renderAdmin(w, r, status, "artists", data)
}

func (s *server) adminArtists(w http.ResponseWriter, r *http.Request, a adminRequest) {
	notice := ""
	switch r.URL.Query().Get("ok") {
	case "saved":
		notice = a.T("Artist saved.")
	case "deleted":
		notice = a.T("Artist deleted.")
	}
	s.artistsPage(w, r, a, http.StatusOK, ArtistFormView{}, notice, "")
}

func (s *server) adminArtistCreate(w http.ResponseWriter, r *http.Request, a adminRequest) {
	in := artistInput(r)
	_, err := s.opts.Admin.Artists.Create(r.Context(), a.Portfolio.ID, in)
	if err == nil {
		s.redirect(w, r, "/admin/artists?ok=saved", http.StatusSeeOther)
		return
	}
	msg := artistError(a.translator, err)
	if msg == "" {
		s.serverError(w, r, err)
		return
	}
	s.artistsPage(w, r, a, http.StatusUnprocessableEntity, artistForm("", in.Name, in.Address, in.Default), "", msg)
}

func (s *server) artistPage(w http.ResponseWriter, r *http.Request, a adminRequest, status int, f ArtistFormView, msg string) {
	data := s.adminPage(a, f.Name, "artists", f)
	data.Error = msg
	s.renderAdmin(w, r, status, "artist", data)
}

func (s *server) artistNotFound(w http.ResponseWriter, r *http.Request, a adminRequest, err error) {
	if errors.Is(err, app.ErrArtistNotFound) {
		s.adminMessage(w, r, http.StatusNotFound, a, "Artist not found", "This artist does not exist or has been deleted.")
		return
	}
	s.serverError(w, r, err)
}

func (s *server) adminArtistForm(w http.ResponseWriter, r *http.Request, a adminRequest) {
	u, err := s.opts.Admin.Artists.Find(r.Context(), a.Portfolio.ID, domain.ArtistID(r.PathValue("id")))
	if err != nil {
		s.artistNotFound(w, r, a, err)
		return
	}
	msg := ""
	switch r.URL.Query().Get("error") {
	case "photos":
		msg = a.T("This artist is the author of photos: choose another author on their pages first. An artist whose limited prints were sold stays in the list.")
	case "default":
		msg = a.T("This artist is the default author: choose another default artist first.")
	}
	f := artistForm(string(u.Artist.ID), u.Artist.Name, u.Artist.Address, u.Artist.Default)
	f.Photos = u.Photos
	s.artistPage(w, r, a, http.StatusOK, f, msg)
}

func (s *server) adminArtistSave(w http.ResponseWriter, r *http.Request, a adminRequest) {
	id, in := domain.ArtistID(r.PathValue("id")), artistInput(r)
	_, err := s.opts.Admin.Artists.Update(r.Context(), a.Portfolio.ID, id, in)
	if err == nil {
		s.redirect(w, r, "/admin/artists?ok=saved", http.StatusSeeOther)
		return
	}
	msg := artistError(a.translator, err)
	if msg == "" {
		s.artistNotFound(w, r, a, err)
		return
	}
	u, err := s.opts.Admin.Artists.Find(r.Context(), a.Portfolio.ID, id)
	if err != nil {
		s.artistNotFound(w, r, a, err)
		return
	}
	f := artistForm(string(id), in.Name, in.Address, u.Artist.Default || in.Default)
	f.Photos = u.Photos
	s.artistPage(w, r, a, http.StatusUnprocessableEntity, f, msg)
}

func (s *server) adminArtistDelete(w http.ResponseWriter, r *http.Request, a adminRequest) {
	id := r.PathValue("id")
	err := s.opts.Admin.Artists.Delete(r.Context(), a.Portfolio.ID, domain.ArtistID(id))
	switch {
	case err == nil:
		s.redirect(w, r, "/admin/artists?ok=deleted", http.StatusSeeOther)
	case errors.Is(err, app.ErrArtistHasPhotos):
		s.redirect(w, r, "/admin/artists/"+id+"?error=photos", http.StatusSeeOther)
	case errors.Is(err, app.ErrDefaultArtist):
		s.redirect(w, r, "/admin/artists/"+id+"?error=default", http.StatusSeeOther)
	default:
		s.artistNotFound(w, r, a, err)
	}
}
