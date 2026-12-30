package console

import (
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// Setting somebody's status is a right of its own, apart from changing where
// their calls go (#2722): for every role, for custom roles and for tokens.
func TestWhoSetsAStatusAndWhoChangesForwarding(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		main := defaultDepartment(t, owner)
		for key, permissions := range map[string][]string{
			"setter": {"presence.view", "account.view", "extension.view", "status.edit"}, "mover": {"presence.view", "account.view", "extension.view", "forwarding.edit"},
		} {
			owner.do("POST", "/api/roles", map[string]any{"key": key, "name": key, "base_role": "user", "permissions": permissions}).want(t, 201, key)
		}
		uma := s.addUser(owner, "uma", main, "user")
		x := owner.do("POST", "/api/extensions", map[string]any{"number": "201", "name": "Uma", "account_id": uma}).want(t, 201, "extension").data()["id"].(string)
		admin := s.addUser(owner, "ada", main, "user")
		owner.stepUp(ownerPassword)
		owner.do("PUT", "/api/users/"+admin+"/system-role", map[string]any{"role": "system_admin"}).want(t, 200, "system admin")
		who := map[string]*client{"owner": owner, "system_admin": s.login("ada", "ada-password", "192.0.2.150")}
		for i, role := range []string{"manager", "group_admin", "receptionist", "user", "setter", "mover"} {
			s.addUser(owner, "p-"+role, main, role)
			who[role] = s.login("p-"+role, "p-"+role+"-password", "192.0.2."+string(rune('1'+i))+"5")
		}
		script := func(name string, permissions ...string) {
			c := s.client("192.0.2.160")
			c.bearer = who["manager"].do("POST", "/api/tokens", map[string]any{"name": name, "permissions": permissions}).want(t, 201, name).data()["token"].(string)
			who[name] = c
		}
		script("a token for the status", "status.edit")
		script("a token for forwarding", "forwarding.edit")

		base := "/api/extensions/" + x
		named := owner.do("POST", "/api/extensions", map[string]any{"number": "202", "name": "Named"}).want(t, 201, "a colleague").data()["id"].(string)
		owner.do("POST", base+"/forwarding/exceptions", map[string]any{"destination": map[string]any{"kind": "extension", "id": named}}).want(t, 201, "a rule that names her")
		for name, may := range map[string]struct{ status, forwarding, read bool }{
			"owner": {true, true, true}, "system_admin": {true, true, true}, "manager": {true, true, true},
			"group_admin":  {true, true, true}, // extension.edit
			"receptionist": {true, false, true}, "setter": {true, false, true}, "a token for the status": {true, false, true},
			"mover": {false, true, true}, "a token for forwarding": {false, true, true},
			"user": {},
		} {
			c := who[name]
			check := func(what string, a answer, allowed bool) {
				t.Helper()
				if ok := a.status < 300; ok != allowed || !ok && a.status != 403 {
					t.Errorf("%s, %s: %d %s", name, what, a.status, a.raw)
				}
			}
			check("status", c.do("PUT", base+"/status", map[string]any{"status": "away"}), may.status)
			check("read the rules", c.do("GET", base+"/forwarding", nil), may.read)
			check("forwarding", c.do("PATCH", base+"/forwarding", map[string]any{"mobile_number": "+493023125090"}), may.forwarding)
			check("targets", c.do("GET", base+"/forwarding/targets", nil), may.forwarding)
			// Who only reads the rules learns the names in them, and no others
			a := c.do("GET", base+"/forwarding/targets?ref=extension:"+x+"&ref=extension:"+named, nil)
			check("the names in the rules", a, may.read)
			if want := map[bool]int{true: 2, false: 1}[may.forwarding]; may.read && len(a.items()) != want {
				t.Errorf("%s reads %d names, want %d: %s", name, len(a.items()), want, a.raw)
			}
			exception := c.do("POST", base+"/forwarding/exceptions", map[string]any{"caller_pattern": "anonymous", "destination": map[string]any{"kind": "my_mobile", "id": ""}})
			check("an exception", exception, may.forwarding)
			entry := c.do("POST", base+"/status-schedule", map[string]any{"days": []int{1}, "time": "12:00", "status": "away"})
			check("the schedule", entry, may.forwarding)
			if may.forwarding {
				check("no exception", c.do("DELETE", base+"/forwarding/exceptions/"+exception.data()["id"].(string), nil), true)
				check("no schedule", c.do("DELETE", base+"/status-schedule/"+entry.data()["id"].(string), nil), true)
			}
			if name == "setter" || name == "manager" || name == "mover" {
				checkMay(t, name, mayOf(t, c, uma), map[string]bool{"edit_status": may.status, "edit_forwarding": may.forwarding})
			}
		}
	})
}
