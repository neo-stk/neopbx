package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/backup"
)

// writeRestoreFile puts one of the files a restore leaves into the data
// folder's restore folder.
func writeRestoreFile(t *testing.T, data, name string, v any) {
	t.Helper()
	raw, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(data, "restore"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(data, "restore", name), raw, 0o600); err != nil {
		t.Fatal(err)
	}
}

// neopbx-server restore --status says how the latest restore ended, from
// the data folder alone: what a PostgreSQL restore left out, or why one
// did not go through and what to do, without the backup's data (#1645).
func TestTheLocalCommandSaysHowTheLatestRestoreEnded(t *testing.T) {
	data := t.TempDir()
	t.Setenv("NEOPBX_DATA_DIR", data)
	run := func() (string, int) {
		var out, errOut strings.Builder
		code := runRestore([]string{"--status"}, strings.NewReader(""), &out, &errOut)
		return out.String() + errOut.String(), code
	}
	if out, code := run(); code != exitOK || !strings.Contains(out, "No restore was tried") {
		t.Errorf("no restore: %d %q", code, out)
	}
	at := time.Date(2026, 12, 15, 2, 0, 0, 0, time.UTC)
	writeRestoreFile(t, data, "attempt.json", backup.Attempt{BackupID: "neopbx-20261214-023000-scheduled-1a2b3c", At: at, Outcome: "restored",
		SkippedPostgresLines: map[string]int{"CREATE": 12, "COMMENT": 3}, AdjustedPostgresSequences: []string{"calls_id_seq"}})
	out, code := run()
	if code != exitOK || !strings.Contains(out, "was restored at 2026-12-15T02:00:00.000Z") ||
		!strings.Contains(out, "by kind: COMMENT 3, CREATE 12.") || !strings.Contains(out, "calls_id_seq") {
		t.Errorf("a restore with skipped lines: %d %q", code, out)
	}
	writeRestoreFile(t, data, "attempt.json", backup.Attempt{BackupID: "neopbx-20261214-023000-scheduled-1a2b3c", At: at.Add(time.Hour),
		Outcome: "rolled_back", Code: "restore_failed"})
	out, code = run()
	if code != exitFailed || !strings.Contains(out, "did not go through (restore_failed)") || !strings.Contains(out, "start the restore again") {
		t.Errorf("a failed restore after a good one: %d %q", code, out)
	}
}

// A backup that waits for the next start is named, also after an earlier
// restore.
func TestTheLocalCommandNamesThePreparedBackupAfterAnEarlierRestore(t *testing.T) {
	data := t.TempDir()
	t.Setenv("NEOPBX_DATA_DIR", data)
	writeRestoreFile(t, data, "attempt.json", backup.Attempt{BackupID: "neopbx-20261214-023000-scheduled-1a2b3c", Outcome: "rolled_back", Code: "restore_failed"})
	writeRestoreFile(t, data, "plan.json", backup.Plan{State: "prepared", Backup: backup.RestoredBackup{ID: "neopbx-20261215-023000-scheduled-1a2b3c"}})
	var out, errOut strings.Builder
	if code := runRestore([]string{"--status"}, strings.NewReader(""), &out, &errOut); code != exitOK || !strings.Contains(out.String(), "neopbx-20261215-023000-scheduled-1a2b3c is prepared") {
		t.Errorf("%d %q %q", code, out.String(), errOut.String())
	}
}
