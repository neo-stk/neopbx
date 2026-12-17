package console

import (
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// A backup with keys holds the server secret and a target is where backups
// leave the server: both need backup.restore, the owner's by default. A
// system admin (backup.run alone) makes backups without keys and sends them
// only to targets the owner set up (review 85 of #2254).
func TestABackupWithKeysAndTheTargetsNeedBackupRestore(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		dept := defaultDepartment(t, owner)
		owner.stepUp(ownerPassword)
		sam := owner.do("POST", "/api/users", map[string]any{"username": "sam", "password": "sam-password-1", "department_id": dept, "role": "user"}).
			want(t, 201, "sam").data()["user"].(map[string]any)["id"].(string)
		owner.do("PUT", "/api/users/"+sam+"/system-role", map[string]any{"role": "system_admin"}).want(t, 200, "sam system admin")
		admin := s.login("sam", "sam-password-1", "192.0.2.61")
		admin.stepUp("sam-password-1")

		refused := func(c *client, method, path string, body any, what string) {
			t.Helper()
			if a := c.do(method, path, body); a.status != 403 || a.code() != "permission_denied" {
				t.Errorf("%s: %d %s", what, a.status, a.raw)
			}
		}
		allowed := func(c *client, method, path string, body any, what string) {
			t.Helper()
			if a := c.do(method, path, body); a.status == 403 || a.status >= 500 {
				t.Errorf("%s: %d %s", what, a.status, a.raw)
			}
		}

		folder := t.TempDir()
		refused(admin, "POST", "/api/backup-targets", map[string]any{"name": "Mine", "kind": "folder", "path": folder}, "a target of the admin's own")
		tgt := owner.do("POST", "/api/backup-targets", map[string]any{"name": "Archive", "kind": "folder", "path": folder}).
			want(t, 201, "the owner's target").data()["id"].(string)
		refused(admin, "PATCH", "/api/backup-targets/"+tgt, map[string]any{"name": "Elsewhere"}, "the admin changes a target")
		refused(admin, "POST", "/api/backup-targets/"+tgt+"/test", nil, "the admin tests a target")
		refused(admin, "DELETE", "/api/backup-targets/"+tgt, nil, "the admin deletes a target")
		admin.do("GET", "/api/backup-targets", nil).want(t, 200, "the admin reads the targets")

		refused(admin, "POST", "/api/backups", map[string]any{"passphrase": "a long passphrase for keys"}, "the admin makes a backup with keys")
		refused(admin, "PUT", "/api/backups/schedule", map[string]any{"enabled": true, "frequency": "daily", "time": "02:00",
			"keep_count": 7, "passphrase": "a long passphrase for keys"}, "the admin gives the schedule a passphrase")
		allowed(admin, "PUT", "/api/backups/schedule", map[string]any{"enabled": true, "frequency": "daily", "time": "02:00",
			"keep_count": 7, "target_ids": []string{tgt}}, "the admin schedules backups without keys to the owner's target")
		allowed(admin, "POST", "/api/backups", map[string]any{"name": "Without keys", "target_ids": []string{tgt}}, "the admin makes a backup without keys for the owner's target")

		allowed(owner, "PUT", "/api/backups/schedule", map[string]any{"enabled": true, "frequency": "daily", "time": "02:00",
			"keep_count": 7, "passphrase": "a long passphrase for keys"}, "the owner gives the schedule a passphrase")
		allowed(owner, "POST", "/api/backups", map[string]any{"passphrase": "a long passphrase for keys"}, "the owner makes a backup with keys")
		allowed(owner, "PATCH", "/api/backup-targets/"+tgt, map[string]any{"name": "Archive 2"}, "the owner changes the target")
	})
}
