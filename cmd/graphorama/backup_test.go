package main

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/almageste/graphorama/internal/app"
)

func TestBackup(t *testing.T) {
	defer func(d time.Duration) { backupPoll = d }(backupPoll)
	backupPoll = 10 * time.Millisecond

	s := startGallery(t)
	if _, err := cli(t, s, nil, "", "backup"); !errors.Is(err, app.ErrNoBackup) {
		t.Fatalf("no copy set up: %v", err)
	}
	// machine makes the copy asked for, as the server would.
	machine := func(result app.BackupState) {
		for !requested(s) {
			time.Sleep(time.Millisecond)
		}
		s.backups.Set(app.BackupRunning)
		time.Sleep(5 * backupPoll)
		s.backups.Set(result)
	}

	s.backups.Set(app.BackupFailed)
	go machine(app.BackupDone)
	out, err := cli(t, s, nil, "", "backup")
	if err != nil || !strings.Contains(out, "Copy in progress") || !strings.Contains(out, "✓ copy finished") {
		t.Fatalf("copy: %v\n%s", err, out)
	}
	if _, err := cli(t, s, nil, "", "backup"); !errors.Is(err, app.ErrBackupRecent) {
		t.Errorf("second copy at once: %v", err)
	}
	if out, err := cli(t, s, nil, "", "backup", "--status"); err != nil || !strings.Contains(out, "State: done") || !strings.Contains(out, "Last successful copy: ") {
		t.Errorf("status: %v\n%s", err, out)
	}

	s.backups.Set(app.BackupFailed)
	go machine(app.BackupFailed)
	if _, err := cli(t, s, nil, "", "backup"); err == nil || !strings.Contains(err.Error(), "the copy failed") {
		t.Errorf("failed copy: %v", err)
	}
}

func requested(s galleryServer) bool {
	st, err := s.backups.Status(context.Background())
	return err == nil && st.State == app.BackupRequested
}
