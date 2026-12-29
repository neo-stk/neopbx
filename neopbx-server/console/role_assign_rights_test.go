package console

import (
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/auth"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// Each department role holds by default what the ones below it hold, so nobody
// gives a role with more than their own. A role made or changed otherwise is
// given only by whoever holds all of it, a system role or the owner.
func TestARoleIsGivenOnlyByWhoHoldsItsRights(t *testing.T) {
	for i, r := range auth.Roles[2:] {
		above := auth.NewSet(auth.Roles[i+1].Defaults...)
		for _, p := range r.Defaults {
			if auth.Roles[i+1].Key != auth.RoleSystemAdmin && !above.Has(p) {
				t.Errorf("%s holds %s, %s above it does not", r.Key, p, auth.Roles[i+1].Key)
			}
		}
	}
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		main := defaultDepartment(t, owner)
		owner.stepUp(ownerPassword)
		admin, _ := auth.BuiltIn(auth.RoleGroupAdmin)
		owner.do("POST", "/api/roles", map[string]any{"key": "porter", "name": "Porter", "base_role": "group_admin",
			"permissions": append([]string{"door.edit"}, admin.Defaults...)}).want(t, 201, "porter")
		uma := s.addUser(owner, "uma", main, "user")
		pat := s.addUser(owner, "pat", main, "porter")
		s.addUser(owner, "mia", main, "manager")
		mia := s.login("mia", "mia-password", "192.0.2.201")
		member := func(c *client, id, role string) answer {
			return c.do("PUT", "/api/departments/"+main+"/members/"+id, map[string]any{"role": role})
		}
		refused := func(what string, a answer) {
			t.Helper()
			if a.status != 403 || a.code() != "permission_denied" {
				t.Errorf("%s: %d %s", what, a.status, a.raw)
			}
		}
		for _, role := range []string{"group_admin", "receptionist", "user"} {
			member(mia, uma, role).want(t, 200, "a manager gives "+role)
			s.addUser(mia, "new-"+role, main, role)
		}
		refused("a member with more", member(mia, uma, "porter"))
		refused("a new account with more", mia.do("POST", "/api/users", map[string]any{"username": "new", "password": "new-password-1", "role": "porter", "department_id": main}))
		refused("several with more", mia.do("POST", "/api/users/bulk/update", map[string]any{"ids": []string{uma}, "department_id": main, "role": "porter"}))
		member(mia, pat, "porter").want(t, 200, "the role Pat has")

		ada := s.addUser(owner, "ada", main, "user")
		owner.do("PUT", "/api/users/"+ada+"/system-role", map[string]any{"role": "system_admin"}).want(t, 200, "system admin")
		member(s.login("ada", "ada-password", "192.0.2.202"), uma, "manager").want(t, 200, "a system admin gives manager")
		member(owner, uma, "porter").want(t, 200, "the owner")
		member(owner, uma, "user").want(t, 200, "back to user")

		// A system role of the owner's own making gives what it holds
		owner.do("POST", "/api/roles", map[string]any{"key": "helper", "name": "Helper", "base_role": "system_admin",
			"permissions": []string{"account.view", "account.create", "department.view", "department.members", "role.view", "role.assign"}}).want(t, 201, "helper")
		hal := s.addUser(owner, "hal", main, "user")
		owner.do("PUT", "/api/users/"+hal+"/system-role", map[string]any{"role": "helper"}).want(t, 200, "helper")
		helper := s.login("hal", "hal-password", "192.0.2.203")
		refused("a system role with less, a member", member(helper, uma, "manager"))
		refused("a system role with less, a new account", helper.do("POST", "/api/users", map[string]any{"username": "newer", "password": "newer-password-1", "role": "manager", "department_id": main}))
		s.addUser(helper, "newest", main, "user")
	})
}
