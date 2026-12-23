package console

import (
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// While the archive of the recordings cannot run, as with an S3 key that may
// not list the bucket, Admin home says so, or the recordings pile up on the
// server and nobody hears of it (#2811). Why is for who may see the targets.
func TestAdminHomeSaysThatRecordingsAreNotArchived(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		owner.stepUp(ownerPassword)
		tgt := owner.do("POST", "/api/backup-targets", map[string]any{"name": "NAS", "kind": "folder", "path": t.TempDir()}).want(t, 201, "target").data()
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
