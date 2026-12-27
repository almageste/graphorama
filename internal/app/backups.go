package app

import (
	"context"
	"errors"
	"time"
)

// Copies of the server outside it (F-69). The application cannot make them: it has no access to the
// machine nor to the key of the copies. It only asks the machine for one and shows how it went.

// BackupState is the state of the last copy.
type BackupState string

const (
	BackupDone      BackupState = "done"
	BackupRequested BackupState = "requested" // asked for, not started yet
	BackupRunning   BackupState = "running"
	BackupFailed    BackupState = "failed"
)

// InProgress reports whether a copy is about to start or under way.
func (s BackupState) InProgress() bool { return s == BackupRequested || s == BackupRunning }

// BackupStatus describes the last copy. At is when it entered its state; LastSuccess is zero until a
// first copy succeeds.
type BackupStatus struct {
	State           BackupState
	At, LastSuccess time.Time
}

// BackupRunner is the program of the machine that copies the server outside it.
type BackupRunner interface {
	// Status fails with ErrNoBackup as long as no copy is set up on the machine.
	Status(ctx context.Context) (BackupStatus, error)
	// Request asks for a copy and returns at once. Asking twice before it starts makes one copy.
	Request(ctx context.Context) error
}

const (
	// BackupMinInterval is the time between a successful copy and the next request.
	BackupMinInterval = 10 * time.Minute
	// backupMaxDuration: a copy still running after that was interrupted, by a restart of the machine
	// for example.
	backupMaxDuration = 6 * time.Hour
)

var (
	ErrNoBackup     = errors.New("no copy outside the server is set up")
	ErrBackupRecent = errors.New("the last copy is less than 10 minutes old")
)

// Backups shows the copies outside the server and starts one on demand (F-69). A copy holds the whole
// server, whatever the portfolio of the admin who asks for it.
type Backups struct {
	Runner BackupRunner
	Clock  Clock
}

func (uc Backups) Status(ctx context.Context) (BackupStatus, error) {
	st, err := uc.Runner.Status(ctx)
	if err == nil && st.State == BackupRunning && uc.Clock.Now().Sub(st.At) > backupMaxDuration {
		st.State = BackupFailed
	}
	return st, err
}

// Start asks for a copy. If one is already in progress, it is the one returned.
func (uc Backups) Start(ctx context.Context) (BackupStatus, error) {
	st, err := uc.Status(ctx)
	if err != nil || st.State.InProgress() {
		return st, err
	}
	if st.State == BackupDone && uc.Clock.Now().Sub(st.LastSuccess) < BackupMinInterval {
		return st, ErrBackupRecent
	}
	if err := uc.Runner.Request(ctx); err != nil {
		return BackupStatus{}, err
	}
	return uc.Status(ctx)
}
