package main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/backup"
	"github.com/neodeskapp/neopbx/neopbx-server/console/config"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
)

// A standby's takeover is written into the database its restore brought
// in, with who asked for it, and the event log has it (#644): the entries
// the standby wrote before the restart went with its database.
func TestTheStartWritesTheTakeoverIntoTheRestoredDatabase(t *testing.T) {
	ctx := context.Background()
	db := storetest.Migrated(t)
	dataDir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dataDir, "restore"), 0o700); err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(backup.Result{Backup: backup.RestoredBackup{ID: "neopbx-20261221-090000-scheduled-abcdef"},
		RequestedBy: "failover (manual)", TakeOver: &backup.TakeOverNote{Why: "manual", ActorName: "olivia", Via: "session"}})
	if err := os.WriteFile(filepath.Join(dataDir, "restore", "last.json.pending"), raw, 0o600); err != nil {
		t.Fatal(err)
	}
	if res := afterRestore(ctx, &config.Config{DataDir: dataDir}, db); res == nil {
		t.Fatal("no restore to finish")
	}
	var actor, details string
	var actorID *int64
	if err := db.QueryRow(ctx, `SELECT actor_name, actor_id, details FROM audit_log WHERE action = 'standby.take_over'`).Scan(&actor, &actorID, &details); err != nil {
		t.Fatalf("no audit entry of the takeover: %v", err)
	}
	var d map[string]any
	_ = json.Unmarshal([]byte(details), &d)
	if actor != "olivia" || d["outcome"] != "taken_over" || d["reason"] != "manual" {
		t.Errorf("the entry: %s %s", actor, details)
	}
	if actorID != nil {
		// The standby's account id names another account here
		t.Errorf("the entry names account %d of the restored database", *actorID)
	}
	var events int
	if err := db.QueryRow(ctx, `SELECT COUNT(*) FROM event_log WHERE code = 'failover.took_over'`).Scan(&events); err != nil || events != 1 {
		t.Errorf("events of the takeover: %d %v", events, err)
	}
}
