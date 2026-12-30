package console

import (
	"testing"
	"time"

	marks "github.com/neodeskapp/neopbx/neopbx-server/backup/copies"
	"github.com/neodeskapp/neopbx/neopbx-server/backup/target"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// Admin home and the target say that another server with the same id uses it,
// and only a signed-in person with backup.restore and the step-up says that
// this one goes on (#2924).
func TestAnAdminSaysWhichServerGoesOnAtATarget(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		ctx := t.Context()
		folder := t.TempDir()
		owner.stepUp(ownerPassword)
		id := owner.do("POST", "/api/backup-targets", map[string]any{"name": "NAS", "kind": "folder", "path": folder, "own_disk": true}).want(t, 201, "target").data()["id"].(string)
		look := func(dataDir string) error {
			return marks.Marks{DB: db, DataDir: dataDir, TargetID: vmID(t, id), Settings: target.Settings{Kind: target.KindFolder, Path: folder}, Now: s.clock.Now()}.Look(ctx, true)
		}
		// The other one has this server's database and a data folder of its own
		here, there := s.srv.deps.Config.DataDir, t.TempDir()
		if err := look(there); err != nil {
			t.Fatal(err)
		}
		says := func(c *client) (home, row any) {
			t.Helper()
			if item := homeAttentionMap(t, c.do("GET", "/api/console/home", nil).want(t, 200, "home").data())["backup_target_other_server"]; item != nil {
				home = item["details"].(map[string]any)["targets"]
			}
			return home, c.do("GET", "/api/backup-targets/"+id, nil).want(t, 200, "target").data()["other_server_since"]
		}
		if home, row := says(owner); home != nil || row != nil {
			t.Errorf("before the server looked: %v, %v", home, row)
		}
		if err := look(here); err == nil {
			t.Fatal("another server's mark counts as this one's")
		}
		if home, row := says(owner); home != "NAS" || row != s.clock.Now().UTC().Format("2006-01-02T15:04:05.000Z") {
			t.Errorf("after the server looked: %v, %v", home, row)
		}

		path := "/api/backup-targets/" + id + "/take-over"
		token := s.client("192.0.2.91")
		token.bearer = owner.do("POST", "/api/tokens", map[string]any{"name": "all", "full": true}).want(t, 201, "token").data()["token"].(string)
		if a := token.do("POST", path, nil); a.status != 403 || a.code() != "backup_target_needs_console" {
			t.Errorf("a token: %d %s", a.status, a.raw)
		}
		s.clock.Add(16 * time.Minute)
		if a := owner.do("POST", path, nil); a.status != 403 || a.code() != "step_up_required" {
			t.Errorf("without the step-up: %d %s", a.status, a.raw)
		}
		owner.stepUp(ownerPassword)
		if a := owner.do("POST", path, nil).want(t, 200, "take over"); a.data()["other_server_since"] != nil {
			t.Errorf("after it: %s", a.raw)
		}
		if home, row := says(owner); home != nil || row != nil {
			t.Errorf("after an admin's word: %v, %v", home, row)
		}
		if err := look(here); err != nil {
			t.Errorf("this server does not go on: %v", err)
		}
		if err := look(there); err == nil {
			t.Error("the other server goes on too")
		}
		var n int
		if err := db.QueryRow(ctx, `SELECT COUNT(*) FROM audit_log WHERE action = 'backup.target_taken_over' AND target_id = ? AND actor_name <> ''`, id).Scan(&n); err != nil || n != 1 {
			t.Errorf("the audit log says it %d times, %v", n, err)
		}
	})
}
