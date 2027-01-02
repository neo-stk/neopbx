package console

import (
	"context"
	"slices"
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// mayOf is the may object of GET /api/people/{id} as the client reads it.
func mayOf(t *testing.T, c *client, id string) map[string]any {
	t.Helper()
	return c.do("GET", "/api/people/"+id, nil).want(t, 200, "person "+id).data()["may"].(map[string]any)
}

func checkMay(t *testing.T, stage string, got map[string]any, want map[string]bool) {
	t.Helper()
	for k, v := range want {
		if got[k] != v {
			t.Errorf("%s: may.%s is %v, want %v", stage, k, got[k], v)
		}
	}
}

// The person answer says what the reader may change of that person, per
// part, as the routes that change it decide for the person's departments
// (#883), and the directory entry release only to someone whose
// account.edit reaches every department (#1826). In one company and in
// two.
func TestThePersonAnswerSaysWhatTheReaderMayChange(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		sales := s.department(owner, "Sales")
		support := s.department(owner, "Support")
		mia := s.addUser(owner, "mia", sales, "manager")
		s.addUser(owner, "una", support, "manager")
		bea := s.addUser(owner, "bea", sales, "user")
		sam := s.addUser(owner, "sam", sales, "user")
		owner.do("PUT", "/api/departments/"+support+"/members/"+sam, map[string]any{"role": "user"}).want(t, 200, "sam joins Support")
		ext := func(number, account, dept string) string {
			return owner.do("POST", "/api/extensions", map[string]any{"number": number, "name": number, "account_id": account,
				"department_id": dept}).want(t, 201, "extension "+number).data()["id"].(string)
		}
		// Without an extension the flag says who may give them one, which is
		// what the page's Add extension waits for
		checkMay(t, "owner on bea without an extension", mayOf(t, owner, bea), map[string]bool{"edit_extension": true,
			"delete_extension": false, "edit_forwarding": false})
		checkMay(t, "mia on bea without an extension", mayOf(t, s.login("mia", "mia-password", "192.0.2.191"), bea),
			map[string]bool{"edit_extension": true})
		// Nobody can give one to a person in no department
		lea := s.addUser(owner, "lea", sales, "user")
		owner.do("DELETE", "/api/departments/"+sales+"/members/"+lea, nil).want(t, 200, "lea leaves Sales")
		checkMay(t, "owner on lea in no department", mayOf(t, owner, lea), map[string]bool{"edit_extension": false})
		beaExt, samExt := ext("301", bea, sales), ext("401", sam, support)
		if err := s.srv.Deps().Voicemail.Refresh(context.Background()); err != nil {
			t.Fatal(err)
		}
		miaC := s.login("mia", "mia-password", "192.0.2.191")
		unaC := s.login("una", "una-password", "192.0.2.192")

		all := map[string]bool{"edit_account": true, "delete_account": true, "edit_extension": true, "delete_extension": true,
			"edit_forwarding": true, "edit_voicemail": true}
		checkMay(t, "mia on bea", mayOf(t, miaC, bea), all)
		checkMay(t, "mia on bea", mayOf(t, miaC, bea), map[string]bool{"release_directory_entry": false})
		// Sam is in Support too and his extension is there: Mia manages
		// neither
		checkMay(t, "mia on sam", mayOf(t, miaC, sam), map[string]bool{"edit_account": false, "delete_account": false,
			"edit_extension": false, "delete_extension": false, "edit_forwarding": false, "edit_voicemail": false})
		// Una manages Support: the extension and its box, not the account
		checkMay(t, "una on sam", mayOf(t, unaC, sam), map[string]bool{"edit_account": false, "edit_extension": true,
			"edit_forwarding": true, "edit_voicemail": true})
		// Vic manages Sales and only reads Support: Sam's extension and box
		// show, and are not his to change
		owner.do("POST", "/api/roles", map[string]any{"key": "reader", "name": "Reader", "base_role": "group_admin",
			"permissions": []string{"account.view", "extension.view", "voicemail.view"}}).want(t, 201, "reader role")
		vic := s.addUser(owner, "vic", sales, "manager")
		owner.do("PUT", "/api/departments/"+support+"/members/"+vic, map[string]any{"role": "reader"}).want(t, 200, "vic reads Support")
		vicC := s.login("vic", "vic-password", "192.0.2.197")
		if p := vicC.do("GET", "/api/people/"+sam, nil).want(t, 200, "vic reads sam").data(); p["extension"] == nil || p["voicemail_box_id"] == "" {
			t.Fatalf("vic does not see sam's extension and box: %v", p)
		}
		checkMay(t, "vic on sam", mayOf(t, vicC, sam), map[string]bool{"edit_account": false, "edit_extension": false,
			"delete_extension": false, "edit_forwarding": false, "edit_voicemail": false})
		owner.do("DELETE", "/api/departments/"+support+"/members/"+vic, nil).want(t, 200, "vic leaves Support")
		checkMay(t, "owner on bea", mayOf(t, owner, bea), map[string]bool{"edit_account": true, "release_directory_entry": true})
		// The flags say what the routes do
		if a := miaC.do("PATCH", "/api/extensions/"+samExt, map[string]any{"name": "x"}); a.status == 200 {
			t.Errorf("mia changed sam's extension")
		}
		miaC.do("PATCH", "/api/extensions/"+beaExt, map[string]any{"name": "Bea"}).want(t, 200, "mia changes bea's extension")
		if a := miaC.do("POST", "/api/users/"+bea+"/directory-entry/release", nil); a.status != 403 {
			t.Errorf("mia let a directory entry go: %d %s", a.status, a.raw)
		}
		// One's own: forwarding yes, the account no
		checkMay(t, "mia on mia", mayOf(t, miaC, mia), map[string]bool{"edit_account": false, "delete_account": false})

		// Two companies: Sam leaves Sales first (one department each)
		owner.do("DELETE", "/api/departments/"+sales+"/members/"+sam, nil).want(t, 200, "sam leaves Sales")
		owner.stepUp(ownerPassword)
		owner.do("PATCH", "/api/settings/accounts", map[string]any{"multi_company": true}).want(t, 200, "multi-company mode on")
		checkMay(t, "mia on bea, two companies", mayOf(t, miaC, bea), all)
		checkMay(t, "mia on bea, two companies", mayOf(t, miaC, bea), map[string]bool{"release_directory_entry": false})
		miaC.do("GET", "/api/people/"+sam, nil).want(t, 404, "sam in another company")
		checkMay(t, "una on sam, two companies", mayOf(t, unaC, sam), map[string]bool{"edit_account": true, "edit_extension": true})
		checkMay(t, "owner on sam, two companies", mayOf(t, owner, sam), map[string]bool{"release_directory_entry": true})
	})
}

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
