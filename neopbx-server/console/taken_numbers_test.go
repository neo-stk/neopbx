package console

import (
	"strings"
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// A new line whose numbers are taken names them only to someone who sees
// every number (#2700).
func TestANewLineNamesTakenNumbersOnlyToWhoSeesThemAll(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		sales := s.department(owner, "Sales")
		line := func(name, host string, numbers ...string) map[string]any {
			return map[string]any{"name": name, "template_id": "generic", "transport": "udp", "numbers": numbers,
				"settings": map[string]any{"mode": "address", "host": host}}
		}
		owner.do("POST", "/api/trunks", line("First", "192.0.2.10", "+493023125405")).want(t, 201, "the first line")
		owner.do("POST", "/api/roles", map[string]any{"key": "lines", "name": "Lines", "base_role": "system_admin",
			"permissions": []string{"trunk.view", "trunk.edit"}}).want(t, 201, "a role for lines alone")
		id := s.addUser(owner, "lina", sales, "user")
		if _, err := db.Exec(t.Context(), `UPDATE accounts SET system_role = 'lines' WHERE id = ?`, id); err != nil {
			t.Fatal(err)
		}
		lina := s.login("lina", "lina-password", "192.0.2.175")
		lina.stepUp("lina-password")
		again := line("Second", "192.0.2.11", "+493023125405", "+493023125406")
		if a := lina.do("POST", "/api/trunks", again); a.code() != "did_taken" || strings.Contains(string(a.raw), "125405") {
			t.Errorf("without number.view: %d %s", a.status, a.raw)
		}
		if a := owner.do("POST", "/api/trunks", again); a.code() != "did_taken" || !strings.Contains(string(a.raw), "125405") {
			t.Errorf("the owner: %d %s", a.status, a.raw)
		}
		if n := len(owner.do("GET", "/api/trunks", nil).want(t, 200, "lines").items()); n != 1 {
			t.Errorf("%d lines, want the first alone", n)
		}
	})
}
