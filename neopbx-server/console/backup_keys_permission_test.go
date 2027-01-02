package console

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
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
			"keep_count": 7, "target_ids": []string{tgt}, "passphrase": "a long passphrase for keys"}, "the owner gives the schedule a passphrase")
		allowed(owner, "POST", "/api/backups", map[string]any{"passphrase": "a long passphrase for keys"}, "the owner makes a backup with keys")
		allowed(owner, "PATCH", "/api/backup-targets/"+tgt, map[string]any{"name": "Archive 2"}, "the owner changes the target")

		// With the passphrase saved, the scheduled backups hold the keys:
		// the admin may change the schedule but not where it sends them
		other := owner.do("POST", "/api/backup-targets", map[string]any{"name": "Other", "kind": "folder", "path": t.TempDir()}).
			want(t, 201, "a second target").data()["id"].(string)
		schedule := func(targets ...string) map[string]any {
			return map[string]any{"enabled": true, "frequency": "daily", "time": "03:00", "keep_count": 7, "target_ids": targets}
		}
		refused(admin, "PUT", "/api/backups/schedule", schedule(tgt, other), "the admin adds a target while a passphrase is saved")
		refused(admin, "PUT", "/api/backups/schedule", schedule(), "the admin takes the targets away while a passphrase is saved")
		allowed(admin, "PUT", "/api/backups/schedule", schedule(tgt), "the admin changes the time and keeps the targets")
		allowed(owner, "PUT", "/api/backups/schedule", schedule(other), "the owner changes the targets while a passphrase is saved")

		// Removing the passphrase needs no other right, and the log tells it
		// apart from setting one
		body := schedule(other)
		body["passphrase"] = ""
		allowed(admin, "PUT", "/api/backups/schedule", body, "the admin removes the passphrase")
		if n := auditCountBy(t, db, "backup.schedule_passphrase_removed", "sam"); n != 1 {
			t.Errorf("%d backup.schedule_passphrase_removed entries by sam, want 1", n)
		}
		allowed(admin, "PUT", "/api/backups/schedule", schedule(tgt), "the admin changes the targets once the passphrase is gone")
	})
}

// auditCountBy counts the audit entries of one action by one account.
func auditCountBy(t *testing.T, db *store.DB, action, actor string) int {
	t.Helper()
	var n int
	if err := db.QueryRow(context.Background(), `SELECT COUNT(*) FROM audit_log WHERE action = ? AND actor_name = ?`, action, actor).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// A change of the scheduled backups' targets by an admin without
// backup.restore stays refused when one read of the settings fails.
func TestTheSchedulesTargetsStayWhenAReadFails(t *testing.T) {
	db := storetest.Migrated(t)
	s := newServer(t, db, nil)
	owner := s.setup()
	dept := defaultDepartment(t, owner)
	owner.stepUp(ownerPassword)
	sam := owner.do("POST", "/api/users", map[string]any{"username": "sam", "password": "sam-password-1", "department_id": dept, "role": "user"}).
		want(t, 201, "sam").data()["user"].(map[string]any)["id"].(string)
	owner.do("PUT", "/api/users/"+sam+"/system-role", map[string]any{"role": "system_admin"}).want(t, 200, "sam system admin")
	admin := s.login("sam", "sam-password-1", "192.0.2.61")
	admin.stepUp("sam-password-1")
	tgt := owner.do("POST", "/api/backup-targets", map[string]any{"name": "Archive", "kind": "folder", "path": t.TempDir()}).
		want(t, 201, "a target").data()["id"].(string)
	body := map[string]any{"enabled": false, "frequency": "daily", "time": "02:00", "keep_count": 7, "target_ids": []string{},
		"passphrase": "a long passphrase for keys"}
	owner.do("PUT", "/api/backups/schedule", body).want(t, 200, "a schedule with a passphrase")
	delete(body, "passphrase")
	body["target_ids"] = []string{tgt}

	type own struct{}
	ctx := context.WithValue(context.Background(), own{}, true)
	for fail, failed := 1, true; failed; fail++ {
		var mu sync.Mutex
		reads, away := 0, false
		failed = false
		restore := db.SetQueryHook(func(c context.Context, query string) {
			if c.Value(own{}) != nil {
				return
			}
			mu.Lock()
			defer mu.Unlock()
			rename := ""
			if away {
				rename, away = `ALTER TABLE server_config_away RENAME TO server_config`, false
			} else if strings.Contains(query, "SELECT value FROM server_config") {
				if reads++; reads == fail {
					rename, away, failed = `ALTER TABLE server_config RENAME TO server_config_away`, true, true
				}
			}
			if rename != "" {
				if _, err := db.Exec(ctx, rename); err != nil {
					t.Error(err)
				}
			}
		})
		if a := admin.do("PUT", "/api/backups/schedule", body); a.status < 400 {
			t.Errorf("read %d fails: %d %s, want a refusal", fail, a.status, a.raw)
		}
		restore()
		if away {
			if _, err := db.Exec(ctx, `ALTER TABLE server_config_away RENAME TO server_config`); err != nil {
				t.Fatal(err)
			}
		}
	}
}

// A browser session proves its password before a backup with keys, a new or
// changed target, and a passphrase or other targets of the schedule, as
// before a download. An API token needs none (decision P26).
func TestABackupWithKeysAndItsTargetsAskForAStepUp(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		script := s.client("192.0.2.62")
		script.bearer = owner.do("POST", "/api/tokens", map[string]any{"name": "Backup script", "full": true}).
			want(t, 201, "token").data()["token"].(string)
		tgt := script.do("POST", "/api/backup-targets", map[string]any{"name": "Archive", "kind": "folder", "path": t.TempDir()}).
			want(t, 201, "a target by the script").data()["id"].(string)

		schedule := func(more map[string]any, targets ...string) map[string]any {
			body := map[string]any{"enabled": true, "frequency": "daily", "time": "02:00", "keep_count": 7, "target_ids": targets}
			for k, v := range more {
				body[k] = v
			}
			return body
		}
		passphrase := map[string]any{"passphrase": "a long passphrase for keys"}
		folder := t.TempDir()
		// In the order they work in after the step-up
		requests := []struct {
			what, method, path string
			body               any
			status             int
		}{
			{"a new target", "POST", "/api/backup-targets", map[string]any{"name": "Other", "kind": "folder", "path": folder}, 201},
			{"another place for a target", "PATCH", "/api/backup-targets/" + tgt, map[string]any{"name": "Archive", "kind": "folder", "path": t.TempDir()}, 200},
			{"a target for the schedule", "PUT", "/api/backups/schedule", schedule(nil, tgt), 200},
			{"a passphrase for the schedule", "PUT", "/api/backups/schedule", schedule(passphrase), 200},
			{"a backup with keys", "POST", "/api/backups", map[string]any{"passphrase": "a long passphrase for keys", "target_ids": []string{tgt}}, 202},
		}
		for _, r := range requests {
			if a := owner.do(r.method, r.path, r.body); a.status != 403 || a.code() != "step_up_required" {
				t.Errorf("%s without a step-up: %d %s", r.what, a.status, a.raw)
			}
		}
		// These need none
		owner.do("PUT", "/api/backups/schedule", schedule(map[string]any{"time": "04:00"})).want(t, 200, "another time")
		owner.do("PUT", "/api/backups/schedule", schedule(map[string]any{"passphrase": ""})).want(t, 200, "no passphrase, and none is saved")
		script.do("PUT", "/api/backups/schedule", schedule(passphrase)).want(t, 200, "the script sets a passphrase")
		if a := owner.do("PUT", "/api/backups/schedule", schedule(map[string]any{"passphrase": ""})); a.status != 403 || a.code() != "step_up_required" {
			t.Errorf("the saved passphrase removed without a step-up: %d %s", a.status, a.raw)
		}
		if got := owner.do("GET", "/api/backups/schedule", nil).want(t, 200, "schedule").data(); got["passphrase_set"] != true {
			t.Errorf("after the refusal: %v", got)
		}

		owner.stepUp(ownerPassword)
		for _, r := range requests {
			owner.do(r.method, r.path, r.body).want(t, r.status, r.what+" after the step-up")
		}
		owner.do("PUT", "/api/backups/schedule", schedule(map[string]any{"passphrase": ""})).want(t, 200, "the passphrase removed after the step-up")
		backupEnds(t, owner)
		script.do("PUT", "/api/backups/schedule", schedule(map[string]any{"passphrase": ""})).want(t, 200, "the passphrase left empty by the script")
		script.do("PUT", "/api/backups/schedule", schedule(passphrase, tgt)).want(t, 200, "the script's schedule")
		// The backup writes into folders that go with the test
		for end := time.Now().Add(time.Minute); owner.do("GET", "/api/backups/status", nil).want(t, 200, "status").data()["running"] != nil; {
			if time.Now().After(end) {
				t.Fatal("the backup is still running")
			}
			time.Sleep(20 * time.Millisecond)
		}
	})
}

// backupEnds waits for a backup made by hand: it works beside the request, in
// folders that go with the test.
func backupEnds(t *testing.T, c *client) {
	t.Helper()
	for end := time.Now().Add(60 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		if st := c.do("GET", "/api/backups/status", nil).want(t, 200, "backup status").data(); st["running"] == nil && st["last"] != nil {
			return
		}
		if time.Now().After(end) {
			t.Fatal("the backup does not end")
		}
	}
}
