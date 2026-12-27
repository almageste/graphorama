// Package backupdir talks to the program of the machine that copies the server outside it (F-69),
// through a folder shared with the container:
//
//	status/state.json   {"state":"done","at":<seconds>,"last_success":<seconds>}, written by the machine
//	request/run         empty file, written here to ask for a copy, removed by the machine when it starts
//
// The application needs to write in request/ only. It gets no command to run on the machine and never
// sees the key of the copies.
package backupdir

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"time"

	"github.com/almageste/graphorama/internal/app"
)

// Runner reads and writes the shared folder.
type Runner struct{ Dir string }

var _ app.BackupRunner = Runner{}

func (r Runner) statePath() string   { return filepath.Join(r.Dir, "status", "state.json") }
func (r Runner) requestPath() string { return filepath.Join(r.Dir, "request", "run") }

func (r Runner) Status(context.Context) (app.BackupStatus, error) {
	b, err := os.ReadFile(r.statePath())
	if errors.Is(err, fs.ErrNotExist) {
		return app.BackupStatus{}, app.ErrNoBackup
	}
	if err != nil {
		return app.BackupStatus{}, fmt.Errorf("state of the copies: %w", err)
	}
	var in struct {
		State       app.BackupState `json:"state"`
		At          int64           `json:"at"`
		LastSuccess int64           `json:"last_success"`
	}
	if err := json.Unmarshal(b, &in); err != nil {
		return app.BackupStatus{}, fmt.Errorf("state of the copies: %w", err)
	}
	switch in.State {
	case app.BackupDone, app.BackupRunning, app.BackupFailed:
	default:
		return app.BackupStatus{}, fmt.Errorf("state of the copies: unknown state %q", in.State)
	}
	st := app.BackupStatus{State: in.State, At: time.Unix(in.At, 0).UTC()}
	if in.LastSuccess > 0 {
		st.LastSuccess = time.Unix(in.LastSuccess, 0).UTC()
	}
	// The machine announces the start of a copy before it removes the request.
	if st.State != app.BackupRunning {
		info, err := os.Lstat(r.requestPath())
		switch {
		case err == nil:
			st.State, st.At = app.BackupRequested, info.ModTime().UTC()
		case !errors.Is(err, fs.ErrNotExist):
			return app.BackupStatus{}, fmt.Errorf("request of a copy: %w", err)
		}
	}
	return st, nil
}

func (r Runner) Request(ctx context.Context) error {
	if _, err := r.Status(ctx); err != nil {
		return err
	}
	f, err := os.OpenFile(r.requestPath(), os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return fmt.Errorf("request of a copy: %w", err)
	}
	return f.Close()
}
