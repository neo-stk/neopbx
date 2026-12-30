package console

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// Admin home counts the recordings that wait for their drive (#2873), and names
// two backup targets at the same place to who may see the backups, as the list
// of targets does (#2874).
func TestAdminHomeNamesWaitingRecordingsAndTargetsAtOnePlace(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		owner.stepUp(ownerPassword)
		limited := s.client("192.0.2.84")
		limited.bearer = owner.do("POST", "/api/tokens", map[string]any{"name": "Settings", "permissions": []string{"server.config"}}).want(t, 201, "token").data()["token"].(string)
		home := func(c *client) map[string]map[string]any {
			return homeAttentionMap(t, c.do("GET", "/api/console/home", nil).want(t, 200, "home").data())
		}
		if h := home(owner); h["recordings_waiting"] != nil || h["backup_targets_same_place"] != nil {
			t.Fatalf("at first: %v", h)
		}

		now := store.TimeValue(time.Now())
		for _, id := range []string{"0000000000000501", "0000000000000502"} {
			if _, err := db.Exec(t.Context(), `INSERT INTO recordings (id, call_id, reason, started_at, state, file, size_bytes, channels, location, created_at)
				VALUES (?, 'c1', 'rule', ?, 'ready', ?, 50, 1, 'local', ?)`, id, now, "recordings-waiting/2026/12/"+id+".wav", now); err != nil {
				t.Fatal(err)
			}
		}
		if err := store.PutConfig(t.Context(), db, "recording.waiting_last_error", "no space left on device", time.Now()); err != nil {
			t.Fatal(err)
		}
		if item := home(limited)["recordings_waiting"]; item == nil || item["count"].(float64) != 2 || item["details"].(map[string]any)["error"] != "no space left on device" {
			t.Errorf("the recordings that wait: %v", item)
		}
		_, box := vmExtension(t, s, owner, "201", "Ben", defaultDepartment(t, owner), "")
		if _, err := db.Exec(t.Context(), `INSERT INTO voicemail_messages (box_id, received_at, duration_ms, size_bytes, file) VALUES (?, ?, 3000, 10, ?)`,
			vmID(t, box), now, "voicemail-waiting/"+box+"/0011223344556677.wav"); err != nil {
			t.Fatal(err)
		}
		if item := home(limited)["files_waiting"]; item == nil || item["count"].(float64) != 1 {
			t.Errorf("the messages that wait: %v", item)
		}

		dir := t.TempDir()
		if err := os.MkdirAll(filepath.Join(dir, "x"), 0o750); err != nil {
			t.Fatal(err)
		}
		first := owner.do("POST", "/api/backup-targets", map[string]any{"name": "Cellar", "kind": "folder", "path": dir, "own_disk": true}).want(t, 201, "target").data()
		if same := first["same_place_as"].([]any); len(same) != 0 {
			t.Errorf("one target is at the place of %v", same)
		}
		// As one saved before a second one at a place was refused
		second := owner.do("POST", "/api/backup-targets", map[string]any{"name": "Office", "kind": "folder", "path": filepath.Join(dir, "x"), "own_disk": true}).want(t, 201, "target").data()
		if _, err := db.Exec(t.Context(), `UPDATE backup_targets SET settings = (SELECT o.settings FROM backup_targets o WHERE o.name = 'Cellar') WHERE name = 'Office'`); err != nil {
			t.Fatal(err)
		}
		got := owner.do("GET", "/api/backup-targets/"+second["id"].(string), nil).want(t, 200, "target").data()
		if same := got["same_place_as"].([]any); len(same) != 1 || same[0] != "Cellar" {
			t.Errorf("the second one is at the place of %v", same)
		}
		if item := home(owner)["backup_targets_same_place"]; item == nil || item["details"].(map[string]any)["targets"] != "Cellar, Office" {
			t.Errorf("the owner reads %v", item)
		}
		if item := home(limited)["backup_targets_same_place"]; item != nil {
			t.Errorf("without backup.view one reads %v", item)
		}
	})
}
