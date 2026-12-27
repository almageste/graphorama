package contracttest

import (
	"context"
	"errors"
	"testing"

	"github.com/almageste/graphorama/internal/app"
)

// BackupRunner checks the contract of app.BackupRunner (F-69). newRunner returns a runner without any
// copy set up, and a function that plays the part of the machine.
func BackupRunner(t *testing.T, newRunner func(*testing.T) (app.BackupRunner, func(app.BackupState))) {
	ctx := context.Background()
	state := func(t *testing.T, r app.BackupRunner, want app.BackupState) app.BackupStatus {
		t.Helper()
		st, err := r.Status(ctx)
		if err != nil || st.State != want || st.At.IsZero() {
			t.Fatalf("status: %+v, %v; want %s", st, err, want)
		}
		return st
	}

	t.Run("nothing set up", func(t *testing.T) {
		r, _ := newRunner(t)
		if _, err := r.Status(ctx); !errors.Is(err, app.ErrNoBackup) {
			t.Errorf("status: %v", err)
		}
		if err := r.Request(ctx); !errors.Is(err, app.ErrNoBackup) {
			t.Errorf("request: %v", err)
		}
	})

	t.Run("a request waits for the machine", func(t *testing.T) {
		r, machine := newRunner(t)
		machine(app.BackupFailed)
		if st := state(t, r, app.BackupFailed); !st.LastSuccess.IsZero() {
			t.Errorf("success never seen: %+v", st)
		}
		for range 2 {
			if err := r.Request(ctx); err != nil {
				t.Fatal(err)
			}
		}
		state(t, r, app.BackupRequested)
		machine(app.BackupRunning)
		state(t, r, app.BackupRunning)
		machine(app.BackupDone)
		done := state(t, r, app.BackupDone)
		if done.LastSuccess.IsZero() {
			t.Error("success without a date")
		}
		// The date of the last success outlives a failure.
		machine(app.BackupFailed)
		if st := state(t, r, app.BackupFailed); !st.LastSuccess.Equal(done.LastSuccess) {
			t.Errorf("last success: %v, want %v", st.LastSuccess, done.LastSuccess)
		}
	})
}
