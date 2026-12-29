package main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/config"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
)

// A restore ends every open app invitation and password link: the backup's open one may have
// been used since, and the account in the backup would take it again.
func TestARestoreWithdrawsOpenAppInvitations(t *testing.T) {
	ctx := context.Background()
	db := storetest.Migrated(t)
	now := store.TimeValue(time.Date(2026, 12, 5, 9, 0, 0, 0, time.UTC))
	later := store.TimeValue(time.Date(2026, 12, 6, 9, 0, 0, 0, time.UTC))
	id, err := db.Insert(ctx, `INSERT INTO accounts (username, created_at, updated_at) VALUES ('nora', ?, ?)`, now, now)
	if err != nil {
		t.Fatal(err)
	}
	for i, state := range []string{"open", "used"} {
		if _, err := db.Exec(ctx, `INSERT INTO app_invitations (account_id, secret_hash, state, created_at, expires_at)
			VALUES (?, ?, ?, ?, ?)`, id, string(rune('a'+i)), state, now, later); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := db.Exec(ctx, `INSERT INTO password_links (token_hash, account_id, created_at, expires_at) VALUES ('h', ?, ?, ?)`, id, now, later); err != nil {
		t.Fatal(err)
	}
	dataDir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dataDir, "restore"), 0o700); err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(map[string]any{"requested_by": "olivia"})
	if err := os.WriteFile(filepath.Join(dataDir, "restore", "last.json.pending"), raw, 0o600); err != nil {
		t.Fatal(err)
	}
	if res := afterRestore(ctx, &config.Config{DataDir: dataDir}, db); res == nil {
		t.Fatal("no restore to finish")
	}
	var links int
	if err := db.QueryRow(ctx, `SELECT COUNT(*) FROM password_links`).Scan(&links); err != nil || links != 0 {
		t.Errorf("%d open password links after the restore %v", links, err)
	}
	rows, err := db.Query(ctx, `SELECT state, ended_at IS NOT NULL FROM app_invitations ORDER BY id`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var got []string
	for rows.Next() {
		var state string
		var ended bool
		if err := rows.Scan(&state, &ended); err != nil {
			t.Fatal(err)
		}
		if state == "withdrawn" && !ended {
			state += " without an end"
		}
		got = append(got, state)
	}
	if len(got) != 2 || got[0] != "withdrawn" || got[1] != "used" {
		t.Fatalf("invitations after the restore %v", got)
	}
}
