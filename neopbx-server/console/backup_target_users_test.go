package console

import (
	"context"
	"strings"
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// A backup target is refused for deletion while something still writes
// to it or reads from it, each refusal saying where to change that, and
// deleted once nothing does (#2296).
func TestABackupTargetInUseIsNotDeleted(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		main := defaultDepartment(t, owner)
		owner.stepUp(ownerPassword)
		newTarget := func(name string) string {
			t.Helper()
			return owner.do("POST", "/api/backup-targets", map[string]any{"name": name, "kind": "folder", "path": t.TempDir()}).
				want(t, 201, name).data()["id"].(string)
		}
		refused := func(id, code, text, what string) {
			t.Helper()
			if a := owner.do("DELETE", "/api/backup-targets/"+id, nil); a.status != 409 || a.code() != code || !strings.Contains(a.errText(), text) {
				t.Errorf("%s: %d %s", what, a.status, a.raw)
			}
		}
		deleted := func(id, what string) {
			t.Helper()
			owner.do("DELETE", "/api/backup-targets/"+id, nil).want(t, 200, what)
		}

		// The schedule
		sched := newTarget("Schedule")
		owner.do("PUT", "/api/backups/schedule", map[string]any{"enabled": true, "frequency": "daily", "time": "02:00",
			"keep_count": 7, "target_ids": []string{sched}}).want(t, 200, "schedule")
		refused(sched, "backup_target_in_use", "Take it out of the schedule first", "the schedule's target")
		owner.do("PUT", "/api/backups/schedule", map[string]any{"enabled": true, "frequency": "daily", "time": "02:00",
			"keep_count": 7, "target_ids": []string{}}).want(t, 200, "schedule without targets")
		deleted(sched, "the target the schedule no longer copies to")

		// The chat archive: refused while it writes there, free once it
		// moves to another target or is turned off
		chatA, chatB := newTarget("Chat A"), newTarget("Chat B")
		owner.do("PATCH", "/api/chat/settings", map[string]any{"archive_target_id": chatA}).want(t, 200, "archive to A")
		refused(chatA, "backup_target_used_by_chat_archive", "Chat settings", "the chat archive's target")
		owner.do("PATCH", "/api/chat/settings", map[string]any{"archive_target_id": chatB}).want(t, 200, "archive to B")
		deleted(chatA, "the target the chat archive moved away from")
		refused(chatB, "backup_target_used_by_chat_archive", "Chat settings", "the chat archive's new target")
		owner.do("PATCH", "/api/chat/settings", map[string]any{"archive_target_id": ""}).want(t, 200, "archive off")
		deleted(chatB, "the target of the archive turned off")

		// The recordings archive: refused while the setting names the
		// target, and while recordings moved there are kept only there;
		// recordings copied there are still on the server
		rec := newTarget("Recordings")
		owner.do("PATCH", "/api/recordings/settings", map[string]any{"archive_target_id": rec, "archive_after_days": 1, "archive_mode": "move"}).
			want(t, 200, "recordings archive")
		refused(rec, "backup_target_used_by_recordings_archive", "Settings > Recordings", "the recordings archive's target")
		addRecording(t, s, "00000000000000e1", main)
		ctx := context.Background()
		if _, err := db.Exec(ctx, `UPDATE recordings SET started_at = '2020-01-01T00:00:00.000Z' WHERE id = '00000000000000e1'`); err != nil {
			t.Fatal(err)
		}
		if n, err := s.srv.deps.Recording.RunArchive(ctx, nil); err != nil || n != 1 {
			t.Fatalf("archived %d: %v", n, err)
		}
		owner.do("PATCH", "/api/recordings/settings", map[string]any{"archive_target_id": "", "archive_after_days": 0}).want(t, 200, "no archive")
		refused(rec, "backup_target_holds_recordings", "would no longer play", "the target holding moved recordings")
		if _, err := db.Exec(ctx, `UPDATE recordings SET location = 'both' WHERE id = '00000000000000e1'`); err != nil {
			t.Fatal(err)
		}
		deleted(rec, "the target holding copies only")

		// The standby server
		standby := newTarget("Standby")
		owner.do("PUT", "/api/system/standby", map[string]any{"role": "standby", "active_url": "https://pbx.fernhill-it.example",
			"target_id": standby, "passphrase": "standby passphrase"}).want(t, 200, "standby")
		refused(standby, "backup_target_used_by_standby", "Settings > Backup and updates", "the standby's target")
		owner.do("PUT", "/api/system/standby", map[string]any{"role": "active"}).want(t, 200, "active again")
		deleted(standby, "the target of a server that is no standby any more")
	})
}
