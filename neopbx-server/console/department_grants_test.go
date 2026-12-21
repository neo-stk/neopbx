package console

import (
	"context"
	"slices"
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// The bootstrap says which permissions reach every department and what
// the account holds in each of its departments, so the console offers a
// dialog a custom role with a permission in every department may use
// (#367), and picks a department for Add account without department.view
// (#150).
func TestTheBootstrapSaysWhereEachPermissionHolds(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		sales := s.department(owner, "Sales")
		s.addUser(owner, "mia", sales, "manager")
		owner.do("POST", "/api/roles", map[string]any{"key": "paging_admin", "name": "Paging admin", "base_role": "system_admin",
			"permissions": []string{"ringgroup.view", "ringgroup.edit"}}).want(t, 201, "system role")
		pia := s.addUser(owner, "pia", sales, "user")
		if _, err := db.Exec(t.Context(), `UPDATE accounts SET system_role = 'paging_admin' WHERE id = ?`, pia); err != nil {
			t.Fatal(err)
		}
		grants := func(c *client) (everywhere []string, departments map[string][]string) {
			t.Helper()
			g := c.do("GET", "/api/console/bootstrap", nil).want(t, 200, "bootstrap").data()["grants"].(map[string]any)
			for _, p := range g["everywhere"].([]any) {
				everywhere = append(everywhere, p.(string))
			}
			departments = map[string][]string{}
			for _, d := range g["departments"].([]any) {
				m := d.(map[string]any)
				var perms []string
				for _, p := range m["permissions"].([]any) {
					perms = append(perms, p.(string))
				}
				departments[m["name"].(string)] = perms
			}
			return
		}
		every, deps := grants(s.login("mia", "mia-password", "192.0.2.193"))
		if len(every) != 0 || !slices.Contains(deps["Sales"], "ringgroup.edit") || !slices.Contains(deps["Sales"], "account.create") || len(deps) != 1 {
			t.Errorf("mia's grants: everywhere %v, departments %v", every, deps)
		}
		every, _ = grants(s.login("pia", "pia-password", "192.0.2.194"))
		if !slices.Equal(every, []string{"ringgroup.edit", "ringgroup.view"}) {
			t.Errorf("the paging admin's permissions everywhere: %v", every)
		}
		if every, _ := grants(owner); !slices.Contains(every, "ringgroup.edit") || !slices.Contains(every, "server.config") {
			t.Errorf("the owner's permissions everywhere: %v", every)
		}
	})
}

// Add account without a department puts the account into the creator's
// only department where it may create accounts when that is not the
// default one (#150), in one company and in two. Someone with that right
// in two other departments still names one.
func TestAddAccountWithoutADepartmentTakesTheCreatorsOnlyOne(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		sales := s.department(owner, "Sales")
		support := s.department(owner, "Support")
		owner.do("POST", "/api/roles", map[string]any{"key": "hiring", "name": "Hiring", "base_role": "group_admin",
			"permissions": []string{"account.view", "account.create", "role.assign"}}).want(t, 201, "hiring role")
		s.addUser(owner, "hana", sales, "hiring")
		hana := s.login("hana", "hana-password", "192.0.2.195")
		departmentOf := func(c *client, username string) string {
			t.Helper()
			u := c.do("POST", "/api/users", map[string]any{"username": username, "password": username + "-password-1"}).
				want(t, 201, "add "+username).data()["user"].(map[string]any)
			ms := u["memberships"].([]any)
			if len(ms) != 1 {
				t.Fatalf("%s has %d memberships", username, len(ms))
			}
			return ms[0].(map[string]any)["department_id"].(string)
		}
		if got := departmentOf(hana, "nora"); got != sales {
			t.Errorf("hana's account without a department went to %s, want Sales %s", got, sales)
		}
		hiring2 := s.addUser(owner, "hugo", sales, "hiring")
		owner.do("PUT", "/api/departments/"+support+"/members/"+hiring2, map[string]any{"role": "hiring"}).want(t, 200, "hugo joins Support")
		hugo := s.login("hugo", "hugo-password", "192.0.2.196")
		if a := hugo.do("POST", "/api/users", map[string]any{"username": "olaf", "password": "olaf-password-1"}); a.status != 403 {
			t.Errorf("hugo, hiring in two departments, made an account without naming one: %d %s", a.status, a.raw)
		}
		owner.do("DELETE", "/api/departments/"+support+"/members/"+hiring2, nil).want(t, 200, "hugo leaves Support")
		if err := db.SetConfig(context.Background(), access.MultiCompanyKey, "1"); err != nil {
			t.Fatal(err)
		}
		if got := departmentOf(hana, "nina"); got != sales {
			t.Errorf("in two companies hana's account went to %s, want Sales %s", got, sales)
		}
	})
}
