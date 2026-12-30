package console

import (
	"maps"
	"path/filepath"
	"strings"
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// A folder target on the server's own disk is refused until somebody confirms it,
// with a sentence that names the folder (#3469). One that is stored already is
// refused for no other change, and the list of targets and Admin home ask.
func TestATargetOnTheOwnDiskNeedsAWord(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		owner.stepUp(ownerPassword)
		dir := t.TempDir()
		other := filepath.Join(dir, "x")
		body := func(path string, more map[string]any) map[string]any {
			b := map[string]any{"name": "Cellar", "kind": "folder", "path": path}
			maps.Copy(b, more)
			return b
		}
		refused := func(what string, a answer, path string) {
			t.Helper()
			if text := a.errText(); a.status != 409 || a.code() != "backup_target_own_disk" || !strings.Contains(text, path) || !strings.Contains(text, "--own-disk") {
				t.Errorf("%s: %d %s", what, a.status, a.raw)
			}
		}
		refused("a new target", owner.do("POST", "/api/backup-targets", body(dir, nil)), dir)
		if n := owner.do("GET", "/api/backup-targets", nil).want(t, 200, "list").data()["total"]; n != float64(0) {
			t.Errorf("%v targets after the refusal", n)
		}
		id := owner.do("POST", "/api/backup-targets", body(dir, map[string]any{"own_disk": true})).want(t, 201, "confirmed").data()["id"].(string)
		change := func(b map[string]any) answer { return owner.do("PATCH", "/api/backup-targets/"+id, b) }
		is := func(what string, confirmed bool) {
			t.Helper()
			got := owner.do("GET", "/api/backup-targets/"+id, nil).want(t, 200, "target").data()
			item := homeAttentionMap(t, owner.do("GET", "/api/console/home", nil).want(t, 200, "home").data())["backup_target_own_disk"]
			if got["on_own_disk"] != true || got["own_disk"] != confirmed || (item == nil) != confirmed {
				t.Errorf("%s: on the own disk %v, confirmed %v, Admin home %v", what, got["on_own_disk"], got["own_disk"], item)
			}
		}
		is("confirmed", true)
		change(body(dir, map[string]any{"name": "Office"})).want(t, 200, "renamed without the field")
		is("renamed without the field", true)
		refused("another path", change(body(other, nil)), other)
		is("after the refusal", true)
		change(body(other, map[string]any{"own_disk": true})).want(t, 200, "another path, confirmed")
		is("at another path", true)
		// As one stored before anybody asked
		change(body(other, map[string]any{"own_disk": false})).want(t, 200, "taken back")
		is("taken back", false)
		change(body(other, map[string]any{"name": "Cellar", "enabled": true})).want(t, 200, "another change")
		is("after another change", false)
	})
}
