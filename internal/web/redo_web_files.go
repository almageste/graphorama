package web

import (
	"errors"
	"net/http"

	"github.com/almageste/graphorama/internal/app"
)

// RedoView is the section of the settings page that applies the watermark to the photos already online
// (F-93).
type RedoView struct {
	Ready, Without, State string
	Failed, CanStart      bool
}

// redoView returns nil without any photo. An unreadable state must not close the settings page.
func (s *server) redoView(r *http.Request, a adminRequest) *RedoView {
	uc := s.opts.Admin.Redo
	if uc == nil {
		return nil
	}
	ready, without, err := uc.Count(r.Context(), a.Portfolio.ID)
	if err != nil {
		s.opts.Logger.ErrorContext(r.Context(), "photos to make again", "err", err)
		return nil
	}
	if ready+without == 0 {
		return nil
	}
	st := uc.Status(a.Portfolio.ID)
	v := &RedoView{CanStart: ready > 0 && !st.Running}
	if ready > 0 {
		v.Ready = a.N("%d photo can receive the watermark saved above.|%d photos can receive the watermark saved above.", ready)
	}
	if without > 0 {
		v.Without = a.N("%d photo has no private copy without a watermark (sent before version 1.3.1, or with a logo): send it again once, for example with push --replace.|%d photos have no private copy without a watermark (sent before version 1.3.1, or with a logo): send them again once, for example with push --replace.", without)
	}
	switch {
	case st.Running:
		v.State = a.T("In progress: %d of %d. Reload this page to follow it.", st.Done, st.Total)
	case st.Interrupted:
		v.Failed, v.State = true, a.T("Interrupted after %d of %d. Start again to finish.", st.Done, st.Total)
	case st.Failed > 0:
		v.Failed, v.State = true, a.T("Finished on %s. %d of %d kept their former files: the reason is in the log of the server.", a.Time(st.FinishedAt), st.Failed, st.Total)
	case !st.FinishedAt.IsZero():
		v.State = a.T("Finished on %s. The public site shows the new files within a minute.", a.Time(st.FinishedAt))
	}
	return v
}

func (s *server) adminRedoStart(w http.ResponseWriter, r *http.Request, a adminRequest) {
	work, err := s.opts.Admin.Redo.Start(r.Context(), a.Portfolio)
	switch {
	case errors.Is(err, app.ErrRedoRunning):
		s.redirect(w, r, "/admin/settings?ok=redo-running#redo", http.StatusSeeOther)
	case errors.Is(err, app.ErrNothingToRedo):
		s.redirect(w, r, "/admin/settings#redo", http.StatusSeeOther)
	case err != nil:
		s.serverError(w, r, err)
	default:
		s.background(work)
		s.redirect(w, r, "/admin/settings#redo", http.StatusSeeOther)
	}
}
