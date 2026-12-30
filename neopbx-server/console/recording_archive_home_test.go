package console

import (
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/recording"
)

// While the archive of the recordings cannot run, as with an S3 key that may
// not list the bucket, Admin home says so, or the recordings pile up on the
// server and nobody hears of it (#2811). Why is for who may see the targets.
func TestAdminHomeSaysThatRecordingsAreNotArchived(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		owner.stepUp(ownerPassword)
		tgt := owner.do("POST", "/api/backup-targets", map[string]any{"name": "NAS", "kind": "folder", "path": t.TempDir(), "own_disk": true}).want(t, 201, "target").data()
		archive := func(id any) {
			t.Helper()
			owner.do("PATCH", "/api/recordings/settings", map[string]any{"archive_target_id": id, "archive_after_days": 30}).want(t, 200, "the archive")
		}
		archive(tgt["id"])
		if err := store.PutConfig(t.Context(), db, "recording.archive_last_error", "S3 answered 403 AccessDenied", time.Now()); err != nil {
			t.Fatal(err)
		}
		limited := s.client("192.0.2.84")
		limited.bearer = owner.do("POST", "/api/tokens", map[string]any{"name": "Settings", "permissions": []string{"server.config"}}).want(t, 201, "token").data()["token"].(string)
		says := func(c *client) map[string]any {
			return homeAttentionMap(t, c.do("GET", "/api/console/home", nil).want(t, 200, "home").data())["recording_archive_failed"]
		}
		if item := says(owner); item == nil || item["details"].(map[string]any)["error"] != "S3 answered 403 AccessDenied" || item["href"] != "/admin/settings/recording" {
			t.Errorf("the owner reads %v", item)
		}
		if item := says(limited); item == nil || item["details"] != nil {
			t.Errorf("without backup.view one reads %v", item)
		}
		archive("")
		if item := says(owner); item != nil {
			t.Errorf("with the archive off: %v", item)
		}
	})
}

// Single recordings that cannot be archived while others go through are named
// with the oldest one's age and why, to who may see the backups (#2834).
func TestAdminHomeNamesRecordingsThatCannotBeArchived(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		owner.stepUp(ownerPassword)
		tgt := owner.do("POST", "/api/backup-targets", map[string]any{"name": "NAS", "kind": "folder", "path": t.TempDir(), "own_disk": true}).want(t, 201, "target").data()
		owner.do("PATCH", "/api/recordings/settings", map[string]any{"archive_target_id": tgt["id"], "archive_after_days": 30}).want(t, 200, "the archive")
		put := func(key, value string) {
			t.Helper()
			if err := store.PutConfig(t.Context(), db, key, value, time.Now()); err != nil {
				t.Fatal(err)
			}
		}
		put("recording.archive_failed", recording.NotArchived{Count: 2, OldestAt: httpx.TimeOf(time.Date(2026, 10, 1, 8, 0, 0, 0, time.UTC)), Error: "No space left on device"}.String())
		says := func(c *client) map[string]any {
			return homeAttentionMap(t, c.do("GET", "/api/console/home", nil).want(t, 200, "home").data())["recordings_not_archived"]
		}
		item := says(owner)
		if item == nil || item["count"].(float64) != 2 {
			t.Fatalf("the owner reads %v", item)
		}
		if d := item["details"].(map[string]any); d["oldest_at"] != "2026-10-01T08:00:00.000Z" || d["error"] != "No space left on device" {
			t.Errorf("the owner reads %v", d)
		}
		limited := s.client("192.0.2.84")
		limited.bearer = owner.do("POST", "/api/tokens", map[string]any{"name": "Settings", "permissions": []string{"server.config"}}).want(t, 201, "token").data()["token"].(string)
		if item := says(limited); item != nil {
			t.Errorf("without backup.view one reads %v", item)
		}
		put("recording.archive_last_error", "S3 answered 403 AccessDenied")
		if item := says(owner); item != nil {
			t.Errorf("while the whole archive stands still: %v", item)
		}
	})
}
