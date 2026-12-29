package console

import (
	"path/filepath"
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// A folder target on the server's own disk is asked about in the list of targets
// and on Admin home until somebody confirms it (#3469). The word holds for the
// path it was given for, also when a client that does not know the field saves.
func TestATargetOnTheOwnDiskAsksUntilSomebodyConfirms(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		owner.stepUp(ownerPassword)
		dir := t.TempDir()
		body := func(more map[string]any) map[string]any {
			b := map[string]any{"name": "Cellar", "kind": "folder", "path": dir}
			for k, v := range more {
				b[k] = v
			}
			return b
		}
		id := owner.do("POST", "/api/backup-targets", body(nil)).want(t, 201, "target").data()["id"].(string)
		is := func(what string, confirmed bool) {
			t.Helper()
			got := owner.do("GET", "/api/backup-targets/"+id, nil).want(t, 200, "target").data()
			item := homeAttentionMap(t, owner.do("GET", "/api/console/home", nil).want(t, 200, "home").data())["backup_target_own_disk"]
			if got["on_own_disk"] != true || got["own_disk"] != confirmed || (item == nil) != confirmed {
				t.Errorf("%s: on the own disk %v, confirmed %v, Admin home %v", what, got["on_own_disk"], got["own_disk"], item)
			}
		}
		is("after it was added", false)
		for _, step := range []struct {
			what      string
			more      map[string]any
			confirmed bool
		}{
			{"confirmed", map[string]any{"own_disk": true}, true},
			{"renamed without the field", map[string]any{"name": "Office"}, true},
			{"at another path", map[string]any{"path": filepath.Join(dir, "x")}, false},
			{"confirmed there", map[string]any{"path": filepath.Join(dir, "x"), "own_disk": true}, true},
			{"taken back", map[string]any{"path": filepath.Join(dir, "x"), "own_disk": false}, false},
		} {
			owner.do("PATCH", "/api/backup-targets/"+id, body(step.more)).want(t, 200, step.what)
			is(step.what, step.confirmed)
		}
	})
}
