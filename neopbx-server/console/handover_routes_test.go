package console

import (
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// Deleting a person's account lets their extension go as an unassign
// does: their web caller is removed and an administrator's softphone gets a
// new password, each in the audit log, before the extension can go to the
// next person.
func TestDeletingAnAccountLetsItsExtensionGo(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		server := newServer(t, db, nil)
		owner := server.setup()
		owner.stepUp(ownerPassword)
		sales := server.department(owner, "Sales")
		ada := server.addUser(owner, "ada", sales, "user")
		ext := owner.do("POST", "/api/extensions", map[string]any{"number": "201", "name": "Ada", "department_id": sales, "account_id": ada}).
			want(t, 201, "extension").data()["id"].(string)
		web := owner.do("POST", "/api/devices", map[string]any{"extension_id": ext, "name": "Web", "kind": "web"}).want(t, 201, "web").data()["id"].(string)
		soft := owner.do("POST", "/api/devices", map[string]any{"extension_id": ext, "name": "Softphone", "kind": "sip"}).want(t, 201, "sip").data()["id"].(string)

		owner.do("DELETE", "/api/users/"+ada, nil).want(t, 200, "delete")
		if a := owner.do("GET", "/api/devices/"+web, nil); a.status != 404 {
			t.Errorf("the deleted person's web caller stays: %d", a.status)
		}
		owner.do("GET", "/api/devices/"+soft, nil).want(t, 200, "the softphone stays")
		for action, target := range map[string]string{"device.deleted": web, "device.password_regenerated": soft} {
			found := false
			for _, raw := range owner.do("GET", "/api/audit-log?action="+action, nil).want(t, 200, "audit").items() {
				e := raw.(map[string]any)
				if e["target_id"] == target && e["details"].(map[string]any)["reason"] == "extension_reassigned" {
					found = true
				}
			}
			if !found {
				t.Errorf("no %s entry for device %s", action, target)
			}
		}
	})
}
