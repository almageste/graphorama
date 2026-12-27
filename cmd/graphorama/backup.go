package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"time"

	"github.com/almageste/graphorama/internal/app"
)

// backupPoll is the time between two looks at a copy in progress.
var backupPoll = 5 * time.Second

// runBackup asks the server for a copy outside it (F-69) and waits for the result.
func runBackup(ctx context.Context, args []string, e env) error {
	fs := flag.NewFlagSet("backup", flag.ContinueOnError)
	fs.SetOutput(e.stderr)
	statusOnly := fs.Bool("status", false, "only show the last copy")
	if err := fs.Parse(args); err != nil {
		return errUsage
	}
	if fs.NArg() > 0 {
		return fmt.Errorf("backup takes no argument: %w", errUsage)
	}
	client, err := e.client()
	if err != nil {
		return err
	}
	if *statusOnly {
		st, err := client.BackupStatus(ctx)
		if err != nil {
			return err
		}
		fmt.Fprintf(e.stdout, "State: %s since %s\n", st.State, localTime(st.At))
		if st.LastSuccess.IsZero() {
			fmt.Fprintln(e.stdout, "No successful copy yet")
		} else {
			fmt.Fprintf(e.stdout, "Last successful copy: %s\n", localTime(st.LastSuccess))
		}
		return nil
	}
	st, err := client.StartBackup(ctx)
	if err != nil {
		return err
	}
	fmt.Fprintln(e.stdout, "Copy requested: it starts within a minute (Ctrl+C stops the wait, not the copy)")
	shown := st.State
	for st.State.InProgress() {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(backupPoll):
		}
		if st, err = client.BackupStatus(ctx); err != nil {
			return err
		}
		if st.State == app.BackupRunning && shown != st.State {
			fmt.Fprintln(e.stdout, "Copy in progress…")
		}
		shown = st.State
	}
	if st.State != app.BackupDone {
		return errors.New("the copy failed: the reason is in the log of the server")
	}
	fmt.Fprintf(e.stdout, "✓ copy finished on %s\n", localTime(st.LastSuccess))
	return nil
}

func localTime(t time.Time) string { return t.Local().Format("2 January 2006 at 15:04") }
