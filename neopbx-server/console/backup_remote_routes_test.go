package console

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/backup"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// Restoring from a target is for somebody with backup.restore who just
// confirmed their password, never for a token; wrong passphrases end after
// five and are written down without the passphrase.
func TestRestoringFromATargetNeedsTheRightAStepUpAndThePassphrase(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		if db.IsPostgres() {
			// Making the backup takes pg_dump, which the package backup's
			// tests have
			return
		}
		s := newServer(t, db, nil)
		owner := s.setup()
		dept := defaultDepartment(t, owner)
		owner.stepUp(ownerPassword)
		folder := t.TempDir()
		tgt := owner.do("POST", "/api/backup-targets", map[string]any{"name": "Offsite", "kind": "folder", "path": folder, "own_disk": true}).
			want(t, 201, "target").data()["id"].(string)
		const passphrase = "a passphrase of the test"
		info, err := backup.Create(context.Background(), backup.Env{Config: s.srv.deps.Config, Store: db, Version: s.srv.deps.Version},
			backup.CreateOptions{Passphrase: passphrase, Dir: folder})
		if err != nil {
			t.Fatal(err)
		}
		list := "/api/backup-targets/" + tgt + "/backups"
		restore := list + "/" + info.Manifest.ID + "/restore"

		page := owner.do("GET", list, nil).want(t, 200, "list")
		if it := page.items(); len(it) != 1 || it[0].(map[string]any)["opens_with"] != "passphrase" || page.data()["left_out"] != float64(0) {
			t.Fatalf("list %s", page.raw)
		}
		newSchemaCheck(t).want(page.data(), "RemoteBackupPage")

		sam := owner.do("POST", "/api/users", map[string]any{"username": "sam", "password": "sam-password-1", "department_id": dept, "role": "user"}).
			want(t, 201, "sam").data()["user"].(map[string]any)["id"].(string)
		owner.do("PUT", "/api/users/"+sam+"/system-role", map[string]any{"role": "system_admin"}).want(t, 200, "sam system admin")
		admin := s.login("sam", "sam-password-1", "192.0.2.61")
		admin.stepUp("sam-password-1")
		for _, w := range [][2]string{{"GET", list}, {"POST", restore}} {
			if a := admin.do(w[0], w[1], nil); a.status != 403 || a.code() != "permission_denied" {
				t.Errorf("%s by a system admin: %d %s", w[0], a.status, a.raw)
			}
		}
		if a := s.login("olivia", ownerPassword, "192.0.2.62").do("POST", restore, map[string]any{"passphrase": passphrase}); a.status != 403 || a.code() != "step_up_required" {
			t.Errorf("without a step-up: %d %s", a.status, a.raw)
		}
		if a := owner.do("POST", list+"/..%2F..%2Fetc%2Fpasswd/restore", nil); a.status != 404 {
			t.Errorf("a path as the id: %d %s", a.status, a.raw)
		}
		for i := range 5 {
			if a := owner.do("POST", restore, map[string]any{"passphrase": "a wrong passphrase"}); a.status != 422 || a.code() != "backup_passphrase_wrong" {
				t.Fatalf("wrong passphrase %d: %d %s", i, a.status, a.raw)
			}
		}
		if a := owner.do("POST", restore, map[string]any{"passphrase": passphrase}); a.status != 429 || a.code() != "backup_passphrase_limited" {
			t.Errorf("after five wrong ones: %d %s", a.status, a.raw)
		}
		if n := auditCountBy(t, db, "backup.passphrase_wrong", "olivia"); n != 5 {
			t.Errorf("%d entries of wrong passphrases, want 5", n)
		}
		// The limit is the person's: another owner restores
		other := owner.do("POST", "/api/users", map[string]any{"username": "otto", "password": "otto-password-1", "department_id": dept, "role": "user"}).
			want(t, 201, "otto").data()["user"].(map[string]any)["id"].(string)
		owner.do("PUT", "/api/users/"+other+"/system-role", map[string]any{"role": "owner"}).want(t, 200, "otto owner")
		otto := s.login("otto", "otto-password-1", "192.0.2.63")
		otto.stepUp("otto-password-1")
		otto.do("POST", restore, map[string]any{"passphrase": passphrase}).want(t, 202, "restore")
		var log strings.Builder
		rows, err := db.Query(context.Background(), `SELECT details FROM audit_log`)
		if err != nil {
			t.Fatal(err)
		}
		for rows.Next() {
			var d string
			_ = rows.Scan(&d)
			log.WriteString(d)
		}
		rows.Close()
		if strings.Contains(log.String(), "passphrase") && strings.Contains(log.String(), "a wrong") || strings.Contains(log.String(), passphrase) {
			t.Error("a passphrase is in the audit log")
		}
		if !strings.Contains(log.String(), `"target":"Offsite"`) {
			t.Error("the audit log does not name the target")
		}
		// It ends before the test's folders go
		for end := time.Now().Add(30 * time.Second); ; time.Sleep(20 * time.Millisecond) {
			st := owner.do("GET", "/api/backups/status", nil).want(t, 200, "status").data()
			if st["running"] == nil {
				if last := st["last"].(map[string]any); last["state"] != "restarting" || last["safety_backup_id"] == nil {
					t.Errorf("ended as %v", last)
				}
				break
			}
			if time.Now().After(end) {
				t.Fatal("the restore does not end")
			}
		}
		if _, err := os.Stat(filepath.Join(s.srv.deps.Config.BackupDir, backup.FileName(info.Manifest.ID))); err != nil {
			t.Errorf("the fetched backup: %v", err)
		}
	})
}

// Backups on the server count their wrong passphrases with those on targets
// (#2786), and one nothing vouches for asks for its name.
func TestRestoringABackupOnTheServerCountsWrongPassphrases(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		if db.IsPostgres() {
			return // Making the backup takes pg_dump
		}
		s := newServer(t, db, nil)
		owner := s.setup()
		owner.stepUp(ownerPassword)
		cfg := s.srv.deps.Config
		info, err := backup.Create(context.Background(), backup.Env{Config: cfg, Store: db, Version: s.srv.deps.Version},
			backup.CreateOptions{Passphrase: "a passphrase of the test", Dir: cfg.BackupDir})
		if err != nil {
			t.Fatal(err)
		}
		path := "/api/backups/" + info.Manifest.ID
		if got := owner.do("GET", path, nil).want(t, 200, "get").data(); got["signed"] != true {
			t.Errorf("the backup reads %v", got)
		}
		for i := range 5 {
			if a := owner.do("POST", path+"/restore", map[string]any{"passphrase": "a wrong passphrase"}); a.status != 422 || a.code() != "backup_passphrase_wrong" {
				t.Fatalf("wrong passphrase %d: %d %s", i, a.status, a.raw)
			}
		}
		if a := owner.do("POST", path+"/restore", map[string]any{"passphrase": "a passphrase of the test"}); a.status != 429 || a.code() != "backup_passphrase_limited" {
			t.Errorf("after five wrong ones: %d %s", a.status, a.raw)
		}
		if n := auditCountBy(t, db, "backup.passphrase_wrong", "olivia"); n != 5 {
			t.Errorf("%d entries of wrong passphrases, want 5", n)
		}
		if st := owner.do("GET", "/api/backups/status", nil).want(t, 200, "status").data(); st["running"] != nil {
			t.Errorf("a refused restore runs: %v", st["running"])
		}
	})
}
