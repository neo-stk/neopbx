package console

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// The chat archive that falls behind (#519): Admin home lists it after
// one failed day, with how many days are not written, and the last
// run's error in full only for backup.view from a system role; it goes
// once the archive caught up. Chat settings counts the days with chats
// not written yet, which turning the archive off leaves to retention, and
// the API turns it off without a confirm.
func TestChatArchiveBehindIsOnAdminHome(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newLiveServer(t, db)
		ctx := t.Context()
		owner := s.setup()
		main := defaultDepartment(t, owner)
		owner.stepUp(ownerPassword)
		dir := t.TempDir()
		tgt := owner.do("POST", "/api/backup-targets", map[string]any{"name": "Chat archive", "kind": "folder", "path": dir, "own_disk": true}).
			want(t, 201, "target").data()["id"].(string)
		owner.do("PATCH", "/api/chat/settings", map[string]any{"archive_target_id": tgt, "archive_team_chats": true}).want(t, 200, "archive on")
		s.addUser(owner, "mara-behind", main, "manager")
		var mara *client
		// later moves the clock and signs in again: a day ends the
		// sessions.
		later := func(d time.Duration) {
			s.clock.Add(d)
			owner = s.login("olivia", ownerPassword, "192.0.2.10")
			owner.stepUp(ownerPassword)
			mara = s.login("mara-behind", "mara-behind-password", "192.0.2.233")
		}
		benID := s.addUser(owner, "ben-behind", main, "user")
		c := owner.do("POST", "/api/chat/conversations", map[string]any{"kind": "direct", "account_id": benID}).want(t, 201, "start").data()
		send := func(body string) {
			owner.do("POST", "/api/chat/conversations/"+c["id"].(string)+"/messages", map[string]any{"body": body}).want(t, 201, "send")
		}
		item := func(cl *client) map[string]any {
			return homeAttentionMap(t, cl.do("GET", "/api/console/home", nil).want(t, 200, "home").data())["chat_archive_behind"]
		}
		notArchived := func() any {
			return owner.do("GET", "/api/chat/settings", nil).want(t, 200, "settings").data()["archive"].(map[string]any)["not_archived_days"]
		}
		run := func() error {
			_, err := s.srv.Chat().RunArchive(ctx)
			return err
		}
		// A file where the archive's folder goes makes the target fail,
		// with its path in the error.
		block, away := filepath.Join(dir, "chat-archive"), filepath.Join(dir, "away")
		breakTarget := func() {
			if err := os.Rename(block, away); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(block, []byte("in the way"), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		fixTarget := func() {
			if err := os.Remove(block); err != nil {
				t.Fatal(err)
			}
			if err := os.Rename(away, block); err != nil {
				t.Fatal(err)
			}
		}

		send("the first day")
		later(24 * time.Hour)
		if err := run(); err != nil {
			t.Fatalf("the archive: %v", err)
		}
		if it := item(owner); it != nil {
			t.Errorf("the archive is current and Admin home lists %v", it)
		}
		send("the second day")
		breakTarget()
		later(24 * time.Hour)
		if err := run(); err == nil {
			t.Fatal("the archive wrote to a target that fails")
		}
		it := item(owner)
		if it == nil {
			t.Fatal("one failed day is not on Admin home")
		}
		d := it["details"].(map[string]any)
		if it["count"] != float64(1) || it["href"] != "/admin/messaging" || d["days"] != "1" || d["failed"] != "true" ||
			!strings.Contains(d["error"].(string), dir) {
			t.Errorf("the owner's entry %v", it)
		}
		mi := item(mara)
		if mi == nil {
			t.Fatal("a department manager, who opens Chat settings, does not see the entry")
		}
		if md := mi["details"].(map[string]any); md["error"] != nil || md["failed"] != "true" || md["days"] != "1" {
			t.Errorf("the manager's entry holds the error: %v", mi)
		}
		if n := notArchived(); n != float64(1) {
			t.Errorf("%v days not archived, want 1", n)
		}
		// Two days later three days are not written, but only one holds
		// chats.
		later(48 * time.Hour)
		if it := item(owner); it == nil || it["count"] != float64(3) || it["details"].(map[string]any)["days"] != "3" {
			t.Errorf("three days behind: %v", it)
		}
		if n := notArchived(); n != float64(1) {
			t.Errorf("%v days not archived, want 1", n)
		}
		fixTarget()
		if err := run(); err != nil {
			t.Fatalf("the archive after the target came back: %v", err)
		}
		if it := item(owner); it != nil {
			t.Errorf("the archive caught up and Admin home lists %v", it)
		}
		if n := notArchived(); n != float64(0) {
			t.Errorf("%v days not archived after the catch-up", n)
		}

		// Behind again, the API turns it off without asking.
		send("never archived")
		breakTarget()
		later(24 * time.Hour)
		_ = run()
		if n := notArchived(); n != float64(1) {
			t.Errorf("%v days not archived before turning it off, want 1", n)
		}
		st := owner.do("PATCH", "/api/chat/settings", map[string]any{"archive_target_id": ""}).want(t, 200, "turned off").data()
		if a := st["archive"].(map[string]any); a["not_archived_days"] != float64(0) {
			t.Errorf("the archive off still counts %v", a)
		}
		if log := string(owner.do("GET", "/api/audit-log?limit=1", nil).want(t, 200, "audit").raw); !strings.Contains(log, `"not_archived_days":1`) {
			t.Errorf("the audit log does not say how many days get no archive: %s", log)
		}
		if it := item(owner); it != nil {
			t.Errorf("the archive is off and Admin home lists %v", it)
		}
	})
}
