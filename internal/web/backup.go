package web

import (
	"errors"
	"net/http"
	"time"

	"github.com/almageste/graphorama/internal/app"
	"github.com/almageste/graphorama/internal/domain"
)

// Copies of the server outside it (F-69): JSON API, and section of the settings page.

type apiBackup struct {
	State       string     `json:"state"`
	At          time.Time  `json:"at"`
	LastSuccess *time.Time `json:"last_success,omitempty"`
}

func (s *server) apiBackupStatus(w http.ResponseWriter, r *http.Request, _ domain.Portfolio) {
	st, err := s.opts.API.Backups.Status(r.Context())
	s.writeBackup(w, r, http.StatusOK, st, err)
}

func (s *server) apiBackupStart(w http.ResponseWriter, r *http.Request, _ domain.Portfolio) {
	st, err := s.opts.API.Backups.Start(r.Context())
	s.writeBackup(w, r, http.StatusAccepted, st, err)
}

func (s *server) writeBackup(w http.ResponseWriter, r *http.Request, status int, st app.BackupStatus, err error) {
	if err != nil {
		s.apiError(w, r, err)
		return
	}
	out := apiBackup{State: string(st.State), At: st.At}
	if !st.LastSuccess.IsZero() {
		out.LastSuccess = &st.LastSuccess
	}
	writeJSON(w, status, out)
}

// BackupView is the section of the settings page about the copies; Last is empty without any
// successful copy.
type BackupView struct {
	Last, State string
	Failed      bool
	// CanStart is false while a copy is in progress.
	CanStart bool
}

// backupView returns nil if no copy is set up. An unreadable state must not close the settings page.
func (s *server) backupView(r *http.Request, a adminRequest) *BackupView {
	if s.opts.Admin.Backups == nil {
		return nil
	}
	st, err := s.opts.Admin.Backups.Status(r.Context())
	if err != nil {
		if !errors.Is(err, app.ErrNoBackup) {
			s.opts.Logger.ErrorContext(r.Context(), "state of the copies", "err", err)
		}
		return nil
	}
	v := &BackupView{CanStart: !st.State.InProgress()}
	if !st.LastSuccess.IsZero() {
		v.Last = a.Time(st.LastSuccess)
	}
	switch st.State {
	case app.BackupRequested:
		v.State = a.T("Copy requested on %s: it starts within a minute. Reload this page to follow it.", a.Time(st.At))
	case app.BackupRunning:
		v.State = a.T("Copy in progress since %s. Reload this page to follow it.", a.Time(st.At))
	case app.BackupFailed:
		v.Failed, v.State = true, a.T("The last copy failed on %s. The reason is in the log of the server.", a.Time(st.At))
	}
	return v
}

func (s *server) adminBackupStart(w http.ResponseWriter, r *http.Request, a adminRequest) {
	_, err := s.opts.Admin.Backups.Start(r.Context())
	switch {
	case errors.Is(err, app.ErrNoBackup):
		s.adminMessage(w, r, http.StatusNotFound, a, "Page not found", "This administration page does not exist.")
	case errors.Is(err, app.ErrBackupRecent):
		s.redirect(w, r, "/admin/settings?ok=backup-recent#backup", http.StatusSeeOther)
	case err != nil:
		s.serverError(w, r, err)
	default:
		s.redirect(w, r, "/admin/settings#backup", http.StatusSeeOther)
	}
}
