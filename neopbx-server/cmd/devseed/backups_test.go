package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/backup"
	"github.com/neodeskapp/neopbx/neopbx-server/console/config"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
)

// The backups step and the backups after it: a folder target next to the
// secrets folder, a daily schedule copying to it, and two backups, one
// encrypted with the passphrase in the secrets folder.
func TestSeedMakesATargetAScheduleAndTwoBackups(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	root := t.TempDir()
	cfg, err := config.Load(func(k string) string {
		return map[string]string{"NEOPBX_DATA_DIR": filepath.Join(root, "data"), "NEOPBX_SECRET": testSecret}[k]
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(cfg.DataDir, 0o700); err != nil {
		t.Fatal(err)
	}
	// Its own database file, as the backups need one
	storetest.CopyMigrated(t, cfg.DatabasePath)
	db, err := store.OpenSQLite(cfg.DatabasePath)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := mark(ctx, db); err != nil {
		t.Fatal(err)
	}
	secrets := filepath.Join(root, "secrets")
	var out bytes.Buffer
	if err := seed(ctx, db, testSecret, secrets, &out); err != nil {
		t.Fatal(err)
	}
	if err := seedBackupFiles(ctx, db, cfg, secrets, &out); err != nil {
		t.Fatal(err)
	}
	var name, settings string
	if err := db.QueryRow(ctx, `SELECT name, settings FROM backup_targets`).Scan(&name, &settings); err != nil {
		t.Fatal(err)
	}
	if name != OffsiteTarget || !strings.Contains(settings, filepath.Join(root, "offsite")) {
		t.Errorf("target %s %s", name, settings)
	}
	sch, _, _ := db.GetConfig(ctx, "backup.schedule")
	if !strings.Contains(sch, `"enabled":true`) || !strings.Contains(sch, `"target_ids":[1]`) {
		t.Errorf("schedule %s", sch)
	}
	list, err := backup.List(cfg.BackupDir)
	if err != nil || len(list) != 2 {
		t.Fatalf("backups %d %v", len(list), err)
	}
	if list[0].Manifest.Name != "Before the phone rollout" || !list[0].Manifest.Encrypted || list[1].Manifest.Encrypted {
		t.Errorf("backups %+v %+v", list[0].Manifest, list[1].Manifest)
	}
	pass := readSecret(t, secrets, BackupPassphraseFile)
	if strings.Contains(out.String(), pass) {
		t.Errorf("the output names the passphrase")
	}
	if _, err := backup.Stage(ctx, backup.Env{Config: cfg, Store: db, Version: "999.0.0"}, list[0].Path, backup.StageOptions{Passphrase: pass}); err != nil {
		t.Errorf("the seeded passphrase does not open the backup: %v", err)
	}
}
