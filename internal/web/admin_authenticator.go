package web

import (
	"crypto/subtle"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/almageste/graphorama/internal/app"
	"github.com/almageste/graphorama/internal/domain"
)

// Set-up of a new authenticator app (S-03). The page is reached with a session that opens nothing
// else: after a rescue code, or from “My account” once the password is typed again. It always shows
// a new secret, never the one in use, and like the whole admin it is never cached.

// EnrollView is the model of the page.
type EnrollView struct {
	Email string
	// QRPath is the data of an SVG path in a square of QRSize units; empty: no drawing.
	QRPath string
	QRSize int
	// Secret goes back with the code; Spaced is the same one, in groups of 4, to type by hand.
	Secret, Spaced string
}

func (s *server) enrolling(w http.ResponseWriter, r *http.Request, p domain.Portfolio) (app.AdminIdentity, bool) {
	who, err := s.opts.Admin.Enroll.Session(r.Context(), p.ID, s.sessionSecret(r))
	switch {
	case err == nil:
		return who, true
	case errors.Is(err, app.ErrSessionNotFound):
		s.redirect(w, r, "/admin/login?reason=enroll-expired", http.StatusSeeOther)
	default:
		s.serverError(w, r, err)
	}
	return app.AdminIdentity{}, false
}

func (s *server) renderEnroll(w http.ResponseWriter, r *http.Request, status int, p domain.Portfolio, who app.AdminIdentity, secret, message string) {
	tr := s.tr(p)
	v := EnrollView{Email: who.User.Email, Secret: secret}
	for i := 0; i < len(secret); i += 4 {
		v.Spaced += secret[i:min(i+4, len(secret))] + " "
	}
	v.Spaced = strings.TrimSpace(v.Spaced)
	if s.opts.Admin.QRCode != nil {
		var err error
		if v.QRSize, v.QRPath, err = s.opts.Admin.QRCode(domain.TOTPURI(secret, "Graphorama", p.Slug+" · "+who.User.Email)); err != nil {
			s.serverError(w, r, err)
			return
		}
	}
	data := adminData{Title: tr.T("New authenticator app") + " · " + tr.T("Administration"), Portfolio: s.portfolioView(&p),
		CSRF: who.Session.CSRFToken, Body: v, Error: message}
	s.renderAdmin(w, r, status, "authenticator", data)
}

func (s *server) adminEnrollForm(w http.ResponseWriter, r *http.Request, p domain.Portfolio) {
	who, ok := s.enrolling(w, r, p)
	if !ok {
		return
	}
	secret, err := domain.NewTOTPSecret()
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	s.renderEnroll(w, r, http.StatusOK, p, who, secret, "")
}

func (s *server) adminEnroll(w http.ResponseWriter, r *http.Request, p domain.Portfolio) {
	r.Body = http.MaxBytesReader(w, r.Body, 4<<10)
	who, ok := s.enrolling(w, r, p)
	if !ok {
		return
	}
	secret := r.PostFormValue("secret")
	if subtle.ConstantTimeCompare([]byte(r.PostFormValue("csrf")), []byte(who.Session.CSRFToken)) != 1 || !domain.IsTOTPSecret(secret) {
		http.Error(w, s.tr(p).T("Expired or invalid form: reload the page and try again."), http.StatusForbidden)
		return
	}
	session, sess, err := s.opts.Admin.Enroll.Confirm(r.Context(), who, secret, r.PostFormValue("code"))
	switch {
	case err == nil:
		s.setSession(w, session, sess.ExpiresAt.Sub(sess.CreatedAt))
		s.redirect(w, r, "/admin/account?ok=authenticator", http.StatusSeeOther)
	case errors.Is(err, app.ErrInvalidCredentials):
		s.renderEnroll(w, r, http.StatusUnauthorized, p, who, secret,
			s.tr(p).T("Wrong code. Enter the code that the app shows for this new entry, and check that the clock of your phone is right."))
	default:
		s.serverError(w, r, err)
	}
}

// adminStartEnroll leaves “My account” for the set-up page, once the password is typed again.
func (s *server) adminStartEnroll(w http.ResponseWriter, r *http.Request, a adminRequest) {
	session, sess, err := s.opts.Admin.Enroll.Start(r.Context(), a.Identity, r.PostFormValue("password"))
	if err == nil {
		s.setSession(w, session, sess.ExpiresAt.Sub(sess.CreatedAt))
		s.redirect(w, r, "/admin/login/authenticator", http.StatusSeeOther)
		return
	}
	data := s.adminPage(a, a.T("My account"), "account", AccountView{Email: a.Identity.User.Email, MinChars: domain.MinPasswordLength})
	status := http.StatusUnprocessableEntity
	switch {
	case errors.Is(err, app.ErrInvalidCredentials):
		data.Error = a.T("Wrong current password.")
	case errors.Is(err, app.ErrTooManyAttempts):
		status = http.StatusTooManyRequests
		w.Header().Set("Retry-After", fmt.Sprint(int(app.ThrottleWindow.Seconds())))
		data.Error = a.T("Too many tries of the current password: try again in 15 minutes.")
	default:
		s.serverError(w, r, err)
		return
	}
	s.renderAdmin(w, r, status, "account", data)
}
