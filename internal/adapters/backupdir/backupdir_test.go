package backupdir_test

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/almageste/graphorama/internal/adapters/backupdir"
	"github.com/almageste/graphorama/internal/app"
	"github.com/almageste/graphorama/internal/contracttest"
)

func folder(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	for _, sub := range []string{"status", "request"} {
		if err := os.Mkdir(filepath.Join(dir, sub), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func TestContract(t *testing.T) {
	contracttest.BackupRunner(t, func(t *testing.T) (app.BackupRunner, func(app.BackupState)) {
		dir := folder(t)
		var last int64
		// Same steps as the program of the machine.
		return backupdir.Runner{Dir: dir}, func(state app.BackupState) {
			now := time.Now().Unix()
			if state == app.BackupDone {
				last = now
			}
			body := fmt.Sprintf(`{"state":"%s","at":%d,"last_success":%d}`, state, now, last)
			if err := os.WriteFile(filepath.Join(dir, "status", "state.json"), []byte(body), 0o644); err != nil {
				t.Fatal(err)
			}
			if state == app.BackupRunning {
				_ = os.Remove(filepath.Join(dir, "request", "run"))
			}
		}
	})
}

func TestUnreadableState(t *testing.T) {
	for _, body := range []string{"", "{", `{"state":"sideways"}`} {
		dir := folder(t)
		if err := os.WriteFile(filepath.Join(dir, "status", "state.json"), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		if st, err := (backupdir.Runner{Dir: dir}).Status(context.Background()); err == nil {
			t.Errorf("%q accepted: %+v", body, st)
		}
	}
}
