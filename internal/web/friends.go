package web

import (
	"errors"
	"net/http"
	"slices"

	"github.com/almageste/graphorama/internal/app"
	"github.com/almageste/graphorama/internal/domain"
)

// Friendly sites (F-92): the public page /friends and its section of the administration.

type FriendsView struct {
	Friends []FriendView
}

// FriendView is a link to the site of someone else. Host tells the visitor where it leads.
type FriendView struct {
	Name, URL, Host, Note string
}

func (s *server) friends(w http.ResponseWriter, r *http.Request, p domain.Portfolio) {
	if len(p.Settings.Friends) == 0 {
		s.notFound(w, r, p)
		return
	}
	var view FriendsView
	for _, f := range p.Settings.Friends {
		view.Friends = append(view.Friends, FriendView{Name: f.Name, URL: f.URL, Host: f.Host(), Note: f.Note})
	}
	data := s.newPage(p, s.tr(p).T("Friendly sites"), "")
	data.Nav, data.Body = "friends", view
	s.withOpenGraph(r, &data, p, nil)
	s.render(w, r, http.StatusOK, "friends", data)
}

// ---- Administration ---------------------------------------------------------------------

// AdminFriendRow is a site of the list.
type AdminFriendRow struct {
	ID, Name, Host, URL string
	First, Last         bool
}

// FriendFormView is the form of a site (creation or editing).
type FriendFormView struct {
	ID, Name, URL, Note string
}

type AdminFriendsView struct {
	Friends []AdminFriendRow
	Form    FriendFormView
}

func (s *server) registerAdminFriends(admin *http.ServeMux) {
	if s.opts.Admin.Friends == nil {
		return
	}
	admin.HandleFunc("GET /admin/friends", s.withAdmin(s.adminFriends))
	admin.HandleFunc("POST /admin/friends", s.withAdmin(s.adminFriendAdd))
	admin.HandleFunc("GET /admin/friends/{id}", s.withAdmin(s.adminFriendForm))
	admin.HandleFunc("POST /admin/friends/{id}", s.withAdmin(s.adminFriendSave))
	admin.HandleFunc("POST /admin/friends/{id}/move", s.withAdmin(s.adminFriendMove))
	admin.HandleFunc("POST /admin/friends/{id}/delete", s.withAdmin(s.adminFriendDelete))
}

func friendInput(r *http.Request) domain.Friend {
	return domain.Friend{ID: domain.FriendID(r.PathValue("id")), Name: r.PostFormValue("name"), URL: r.PostFormValue("url"), Note: r.PostFormValue("note")}
}

func friendForm(f domain.Friend) FriendFormView {
	return FriendFormView{ID: string(f.ID), Name: f.Name, URL: f.URL, Note: f.Note}
}

func friendError(tr *translator, err error) string {
	switch {
	case errors.Is(err, domain.ErrInvalidFriendName):
		return tr.T("The name of the site is required (%d characters at most).", domain.MaxFriendName)
	case errors.Is(err, domain.ErrInvalidFriendURL):
		return tr.T("Invalid address: copy the one of the site from your browser, for example https://photos.example.com.")
	case errors.Is(err, domain.ErrInvalidFriendNote):
		return tr.T("The description fits in %d characters at most.", domain.MaxFriendNote)
	case errors.Is(err, domain.ErrTooManyFriends):
		return tr.T("The list is full: %d sites at most.", domain.MaxFriends)
	}
	return ""
}

func (s *server) friendsPage(w http.ResponseWriter, r *http.Request, a adminRequest, status int, form FriendFormView, notice, msg string) {
	list, v := a.Portfolio.Settings.Friends, AdminFriendsView{Form: form}
	for i, f := range list {
		v.Friends = append(v.Friends, AdminFriendRow{ID: string(f.ID), Name: f.Name, Host: f.Host(), URL: f.URL, First: i == 0, Last: i == len(list)-1})
	}
	data := s.adminPage(a, a.T("Friendly sites"), "friends", v)
	data.Notice, data.Error = notice, msg
	s.renderAdmin(w, r, status, "friends", data)
}

func (s *server) adminFriends(w http.ResponseWriter, r *http.Request, a adminRequest) {
	notice := ""
	switch r.URL.Query().Get("ok") {
	case "saved":
		notice = a.T("Site saved. The public site shows it within a minute.")
	case "deleted":
		notice = a.T("Site removed from the list.")
	}
	s.friendsPage(w, r, a, http.StatusOK, FriendFormView{}, notice, "")
}

func (s *server) adminFriendAdd(w http.ResponseWriter, r *http.Request, a adminRequest) {
	in := friendInput(r)
	err := s.opts.Admin.Friends.Add(r.Context(), a.Portfolio.ID, in)
	if err == nil {
		s.redirect(w, r, "/admin/friends?ok=saved", http.StatusSeeOther)
		return
	}
	msg := friendError(a.translator, err)
	if msg == "" {
		s.serverError(w, r, err)
		return
	}
	s.friendsPage(w, r, a, http.StatusUnprocessableEntity, friendForm(in), "", msg)
}

func (s *server) friendFailed(w http.ResponseWriter, r *http.Request, a adminRequest, err error) {
	if errors.Is(err, app.ErrFriendNotFound) {
		s.adminMessage(w, r, http.StatusNotFound, a, "Site not found", "This site is not in the list, or no longer.")
		return
	}
	s.serverError(w, r, err)
}

func (s *server) friendPage(w http.ResponseWriter, r *http.Request, a adminRequest, status int, title string, form FriendFormView, msg string) {
	data := s.adminPage(a, title, "friends", form)
	data.Heading, data.Error = title, msg
	s.renderAdmin(w, r, status, "friend", data)
}

// storedFriend finds the site of the URL in the list of the portfolio.
func storedFriend(r *http.Request, a adminRequest) (domain.Friend, error) {
	list := a.Portfolio.Settings.Friends
	i := slices.IndexFunc(list, func(f domain.Friend) bool { return string(f.ID) == r.PathValue("id") })
	if i < 0 {
		return domain.Friend{}, app.ErrFriendNotFound
	}
	return list[i], nil
}

func (s *server) adminFriendForm(w http.ResponseWriter, r *http.Request, a adminRequest) {
	f, err := storedFriend(r, a)
	if err != nil {
		s.friendFailed(w, r, a, err)
		return
	}
	s.friendPage(w, r, a, http.StatusOK, f.Name, friendForm(f), "")
}

func (s *server) adminFriendSave(w http.ResponseWriter, r *http.Request, a adminRequest) {
	in := friendInput(r)
	err := s.opts.Admin.Friends.Update(r.Context(), a.Portfolio.ID, in)
	if err == nil {
		s.redirect(w, r, "/admin/friends?ok=saved", http.StatusSeeOther)
		return
	}
	msg := friendError(a.translator, err)
	old, findErr := storedFriend(r, a)
	if msg == "" || findErr != nil {
		s.friendFailed(w, r, a, err)
		return
	}
	s.friendPage(w, r, a, http.StatusUnprocessableEntity, old.Name, friendForm(in), msg)
}

func (s *server) adminFriendMove(w http.ResponseWriter, r *http.Request, a adminRequest) {
	if err := s.opts.Admin.Friends.Move(r.Context(), a.Portfolio.ID, domain.FriendID(r.PathValue("id")), delta(r)); err != nil {
		s.friendFailed(w, r, a, err)
		return
	}
	s.redirect(w, r, "/admin/friends", http.StatusSeeOther)
}

func (s *server) adminFriendDelete(w http.ResponseWriter, r *http.Request, a adminRequest) {
	if err := s.opts.Admin.Friends.Delete(r.Context(), a.Portfolio.ID, domain.FriendID(r.PathValue("id"))); err != nil {
		s.friendFailed(w, r, a, err)
		return
	}
	s.redirect(w, r, "/admin/friends?ok=deleted", http.StatusSeeOther)
}
