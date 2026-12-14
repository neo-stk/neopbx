package console

import (
	"encoding/json"
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

func TestMailboxNamesAndCleanupAfterReassignment(t *testing.T) {
	for _, mode := range []string{"departments", "companies"} {
		t.Run(mode, func(t *testing.T) {
			eachDB(t, func(t *testing.T, db *store.DB) {
				server := newServer(t, db, nil)
				owner := server.setup()
				if mode == "companies" {
					owner.stepUp(ownerPassword)
					owner.do("PATCH", "/api/settings/accounts", map[string]any{"multi_company": true}).want(t, 200, "companies")
				}
				sales := defaultDepartment(t, owner)
				ben := server.addUser(owner, "ben", sales, "user")
				kim := server.addUser(owner, "kim", sales, "user")
				server.addUser(owner, "salesadmin", sales, "manager")
				server.addUser(owner, "otheradmin", server.department(owner, "Support"), "manager")
				manager := server.login("salesadmin", "salesadmin-password", "192.0.2.186")
				other := server.login("otheradmin", "otheradmin-password", "192.0.2.187")
				ext := owner.do("POST", "/api/extensions", map[string]any{"number": "201", "name": "Sales", "department_id": sales}).want(t, 201, "extension").data()["id"].(string)
				currentBox := func(t *testing.T) string {
					t.Helper()
					if err := server.srv.deps.Voicemail.Refresh(t.Context()); err != nil {
						t.Fatal(err)
					}
					items := manager.do("GET", "/api/voicemail/boxes?search=201", nil).want(t, 200, "extension mailbox").items()
					if len(items) != 1 || items[0].(map[string]any)["name"] != "Sales" {
						t.Fatalf("extension mailbox: %v", items)
					}
					return items[0].(map[string]any)["id"].(string)
				}
				vacant := currentBox(t)
				owner.do("PATCH", "/api/extensions/"+ext, map[string]any{"account_id": ben}).want(t, 200, "assign to Ben")
				personal := currentBox(t)
				owner.do("PATCH", "/api/extensions/"+ext, map[string]any{"account_id": kim}).want(t, 200, "assign to Kim")
				t.Run("cleanup reason", func(t *testing.T) {
					if _, err := server.srv.deps.Voicemail.Housekeeping(t.Context(), nil); err != nil {
						t.Fatal(err)
					}
					if currentBox(t) == vacant {
						t.Fatal("the extension kept the abandoned box")
					}
					var raw string
					if err := db.QueryRow(t.Context(), `SELECT details FROM audit_log WHERE action = 'voicemail.box_deleted' AND target_type = 'voicemail_box' AND target_id = ?`, vacant).Scan(&raw); err != nil {
						t.Fatal(err)
					}
					var details map[string]any
					if json.Unmarshal([]byte(raw), &details) != nil || details["reason"] != "orphaned" {
						t.Errorf("the extension still exists: %s", raw)
					}
				})
				t.Run("personal name", func(t *testing.T) {
					path := "/api/voicemail/boxes/" + personal
					if got := manager.do("GET", path, nil).want(t, 200, "username fallback").data(); got["name"] != "ben" || got["number"] != "" {
						t.Errorf("personal mailbox: %v %v", got["number"], got["name"])
					}
					owner.do("PATCH", "/api/users/"+ben, map[string]any{"first_name": "Ben", "last_name": "Schulz"}).want(t, 200, "name")
					const search = "/api/voicemail/boxes?search=SCHULZ"
					items := manager.do("GET", search, nil).want(t, 200, "search by name").items()
					if len(items) != 1 || items[0].(map[string]any)["id"] != personal || items[0].(map[string]any)["name"] != "Ben Schulz" {
						t.Errorf("mailboxes named Schulz: %v", items)
					}
					other.do("GET", path, nil).want(t, 404, "other department")
					if got := other.do("GET", search, nil).want(t, 200, "other department's search").data()["total"]; got != float64(0) {
						t.Errorf("other department matched %v boxes", got)
					}
				})
			})
		})
	}
}
