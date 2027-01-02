package console

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/backup"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// The backup status shows the latest restore: one that went through with
// what a PostgreSQL restore left out, and a later one that failed at the
// restart with why and what to do, not the earlier success (#1645).
func TestTheBackupStatusShowsTheLatestRestore(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		dir := filepath.Join(s.srv.Deps().Config.DataDir, "restore")
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		put := func(name string, v any) {
			raw, _ := json.Marshal(v)
			if err := os.WriteFile(filepath.Join(dir, name), raw, 0o600); err != nil {
				t.Fatal(err)
			}
		}
		at := time.Date(2026, 12, 15, 2, 0, 0, 0, time.UTC)
		restored := backup.RestoredBackup{ID: "neopbx-20261214-023000-scheduled-1a2b3c", CreatedAt: at.Add(-24 * time.Hour),
			SkippedPostgresLines: map[string]int{"CREATE": 12, "COMMENT": 3}, AdjustedPostgresSequences: []string{"calls_id_seq"}}
		put("last.json", backup.Result{Backup: restored, RestoredAt: at, RequestedBy: "olivia", NotCompared: []string{"passkeys"}})
		put("attempt.json", backup.Attempt{BackupID: restored.ID, At: at, Outcome: "restored", SkippedPostgresLines: restored.SkippedPostgresLines})
		last := func() map[string]any {
			return owner.do("GET", "/api/backups/status", nil).want(t, 200, "status").data()["last_restore"].(map[string]any)
		}
		lr := last()
		skipped, _ := lr["skipped_postgres_lines"].(map[string]any)
		if lr["outcome"] != "restored" || lr["error"] != nil || skipped["CREATE"] != float64(12) || skipped["COMMENT"] != float64(3) {
			t.Errorf("a restore that went through: %v", lr)
		}
		if parts, _ := lr["not_compared"].([]any); len(parts) != 1 || parts[0] != "passkeys" {
			t.Errorf("what could not be compared: %v", lr["not_compared"])
		}
		put("attempt.json", backup.Attempt{BackupID: restored.ID, At: at.Add(time.Hour), Outcome: "rolled_back", Code: "restore_failed", RequestedBy: "olivia"})
		lr = last()
		if lr["outcome"] != "rolled_back" || lr["error_code"] != "restore_failed" || lr["restored_at"] != nil {
			t.Errorf("a failed restore after a good one: %v", lr)
		}
		if text, _ := lr["error"].(string); text == "" || text == "api_errors.restore_failed" {
			t.Errorf("the failure says nothing: %q", text)
		}
	})
}
