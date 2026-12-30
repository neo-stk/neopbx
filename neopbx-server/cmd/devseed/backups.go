package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"github.com/neodeskapp/neopbx/neopbx-server/console/signinproof"
	"io"
	"os"
	"path/filepath"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/backup"
	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/config"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/internal/productversion"
)

// BackupPassphraseFile holds the passphrase of the seeded encrypted
// backup; the browser tests restore it.
const BackupPassphraseFile = "backup_passphrase"

// OffsiteTarget is the name of the seeded folder target.
const OffsiteTarget = "Fernhill NAS"

// offsiteDir is the folder the seeded target copies to: next to the data
// folder, so the test stack removes it with the instance.
func offsiteDir(cfg *config.Config) string {
	return filepath.Join(filepath.Dir(cfg.DataDir), "offsite")
}

// seedBackupSettings is the "backups" step: a folder target and the
// schedule (daily at 02:30, seven kept for 30 days, copied to the
// target). Its directory is made by seedBackupFiles.
func seedBackupSettings(ctx context.Context, s *seeder, tx *store.Tx) (string, error) {
	settings, err := json.Marshal(map[string]any{"kind": "folder", "path": s.offsite, "own_disk": true})
	if err != nil {
		return "", err
	}
	now := store.TimeValue(s.now)
	if err := signinproof.Require(signinproof.Server(signinproof.DevSeed)); err != nil {
		return "", err
	}
	id, err := tx.Insert(ctx, `INSERT INTO backup_targets (name, kind, enabled, settings, secrets, created_at, updated_at)
		VALUES (?, 'folder', 1, ?, '', ?, ?)`, OffsiteTarget, string(settings), now, now)
	if err != nil {
		return "", err
	}
	sch := backup.DefaultSchedule()
	sch.Enabled = true
	sch.TargetIDs = []int64{id}
	raw, err := json.Marshal(sch)
	if err != nil {
		return "", err
	}
	if err := store.PutConfig(ctx, tx, "backup.schedule", string(raw), s.now); err != nil {
		return "", err
	}
	if err := auditlog.Write(ctx, tx, actor, auditlog.Entry{Action: "devseed.backups_seeded", TargetType: "backup_target",
		TargetID: fmt.Sprint(id), Details: map[string]any{"name": OffsiteTarget, "kind": "folder"}}); err != nil {
		return "", err
	}
	return fmt.Sprintf("the folder target %s and a daily schedule at 02:30", OffsiteTarget), nil
}

// seedBackupFiles makes two backups after the steps: an encrypted one by
// hand, whose passphrase goes into the secrets folder, and one of the
// schedule without keys.
func seedBackupFiles(ctx context.Context, db *store.DB, cfg *config.Config, secrets string, out io.Writer) error {
	if err := os.MkdirAll(offsiteDir(cfg), 0o700); err != nil {
		return err
	}
	pass, err := readOrMakeBackupPassphrase(filepath.Join(secrets, BackupPassphraseFile))
	if err != nil {
		return err
	}
	env := backup.Env{Config: cfg, Store: db, Version: productversion.Product()}
	made := []struct {
		kind, name, pass string
	}{
		{backup.KindScheduled, "", ""},
		{backup.KindManual, "Before the phone rollout", pass},
	}
	for i, m := range made {
		// One second apart, so the two have their order in the list
		at := time.Now().Add(time.Duration(i-len(made)) * time.Second)
		env.Now = func() time.Time { return at }
		info, err := backup.Create(ctx, env, backup.CreateOptions{Kind: m.kind, Name: m.name, Passphrase: m.pass})
		if err != nil {
			return fmt.Errorf("the sample backup: %w", err)
		}
		fmt.Fprintf(out, "devseed: backups: %s\n", info.Manifest.ID)
	}
	return nil
}

func readOrMakeBackupPassphrase(path string) (string, error) {
	if b, err := os.ReadFile(path); err == nil {
		return string(trimLine(b)), nil
	}
	raw := make([]byte, 12)
	if _, err := rand.Read(raw); err != nil {
		return "", err
	}
	pass := hex.EncodeToString(raw)
	return pass, writeSecret(path, pass)
}

func trimLine(b []byte) []byte {
	for len(b) > 0 && (b[len(b)-1] == '\n' || b[len(b)-1] == '\r') {
		b = b[:len(b)-1]
	}
	return b
}
