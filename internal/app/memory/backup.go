package memory

import (
	"context"
	"sync"
	"time"

	"github.com/almageste/graphorama/internal/app"
)

// BackupRunner is a machine that makes no copy by itself: Set plays its part. Without a first Set, no
// copy is set up.
type BackupRunner struct {
	Clock  app.Clock
	mu     sync.Mutex
	status app.BackupStatus
	// Requests counts the copies asked for.
	Requests int
}

var _ app.BackupRunner = (*BackupRunner)(nil)

// Set changes the state of the last copy, at the current time.
func (r *BackupRunner) Set(state app.BackupState) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.set(state)
}

func (r *BackupRunner) set(state app.BackupState) {
	r.status.State, r.status.At = state, r.Clock.Now().Truncate(time.Second)
	if state == app.BackupDone {
		r.status.LastSuccess = r.status.At
	}
}

func (r *BackupRunner) Status(context.Context) (app.BackupStatus, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.status.State == "" {
		return app.BackupStatus{}, app.ErrNoBackup
	}
	return r.status, nil
}

func (r *BackupRunner) Request(context.Context) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.status.State == "" {
		return app.ErrNoBackup
	}
	r.Requests++
	r.set(app.BackupRequested)
	return nil
}
