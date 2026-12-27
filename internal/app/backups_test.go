package app_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/almageste/graphorama/internal/app"
	"github.com/almageste/graphorama/internal/app/memory"
)

func TestBackups(t *testing.T) {
	ctx := context.Background()
	clock := memory.NewClock(time.Date(2026, 12, 26, 20, 0, 0, 0, time.UTC))
	r := &memory.BackupRunner{Clock: clock}
	uc := app.Backups{Runner: r, Clock: clock}
	start := func(want app.BackupState, wantErr error, requests int) {
		t.Helper()
		st, err := uc.Start(ctx)
		if !errors.Is(err, wantErr) || st.State != want || r.Requests != requests {
			t.Fatalf("start: %+v, %v, %d requests; want %s, %v, %d", st, err, r.Requests, want, wantErr, requests)
		}
	}
	start("", app.ErrNoBackup, 0)
	r.Set(app.BackupDone)
	start(app.BackupDone, app.ErrBackupRecent, 0)
	clock.Advance(app.BackupMinInterval)
	start(app.BackupRequested, nil, 1)
	start(app.BackupRequested, nil, 1)
	r.Set(app.BackupRunning)
	start(app.BackupRunning, nil, 1)
	// The machine restarted during the copy.
	clock.Advance(7 * time.Hour)
	if st, err := uc.Status(ctx); err != nil || st.State != app.BackupFailed {
		t.Fatalf("interrupted copy: %+v, %v", st, err)
	}
	// A failure can be tried again at once.
	r.Set(app.BackupFailed)
	start(app.BackupRequested, nil, 2)
}
