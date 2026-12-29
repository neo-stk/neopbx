package console

import (
	"strings"
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/auth"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// Whoever signs in as a person has their extension, so managing how somebody
// who can open a door signs in takes door.edit too (#2799), for every role.
// Everything else about the account, and everybody else, stays as it was.
func TestManagingTheSignInOfSomebodyWhoOpensADoorNeedsTheDoorRight(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		main := defaultDepartment(t, owner)
		manager, _ := auth.BuiltIn("manager")
		admin, _ := auth.BuiltIn("system_admin")
		clerk := []string{}
		for _, p := range admin.Defaults {
			if p != "door.edit" {
				clerk = append(clerk, p)
			}
		}
		owner.stepUp(ownerPassword)
		owner.do("POST", "/api/roles", map[string]any{"key": "porter", "name": "Porter", "base_role": "manager",
			"permissions": append([]string{"door.edit"}, manager.Defaults...)}).want(t, 201, "porter")
		owner.do("POST", "/api/roles", map[string]any{"key": "clerk", "name": "Clerk", "base_role": "system_admin", "permissions": clerk}).want(t, 201, "clerk")
		ext := func(number, account string) string {
			in := map[string]any{"number": number, "name": number}
			if account != "" {
				in["account_id"] = account
			}
			return owner.do("POST", "/api/extensions", in).want(t, 201, number).data()["id"].(string)
		}
		// Uma opens the door, Vic does not
		uma, vic := s.addUser(owner, "uma", main, "user"), s.addUser(owner, "vic", main, "user")
		theirs, door := ext("201", uma), ext("211", "")
		ext("202", vic)
		who := map[string]*client{"owner": owner}
		for i, role := range []string{"manager", "group_admin", "receptionist", "user", "porter"} {
			s.addUser(owner, "p-"+role, main, role)
			who[role] = secureClient(s, "192.0.2."+string(rune('1'+i))+"6")
		}
		for i, role := range []string{"system_admin", "clerk"} {
			id := s.addUser(owner, "p-"+role, main, "user")
			owner.do("PUT", "/api/users/"+id+"/system-role", map[string]any{"role": role}).want(t, 200, role)
			who[role] = secureClient(s, "192.0.2."+string(rune('1'+i))+"7")
		}
		for role, c := range who {
			c.https = true
			if role != "owner" {
				c.do("POST", "/api/auth/login", map[string]any{"username": "p-" + role, "password": "p-" + role + "-password"}).want(t, 200, "login "+role)
				c.stepUp("p-" + role + "-password")
			}
		}
		link := func(c *client, id string) string {
			t.Helper()
			url := c.do("POST", "/api/users/"+id+"/password-link", nil).want(t, 201, "link").data()["url"].(string)
			_, token, _ := strings.Cut(url, "#")
			return token
		}
		peek := func(token string) int {
			return s.client("192.0.2.99").do("GET", "/api/auth/password-links/"+token, nil).status
		}
		before, ofVic := link(who["manager"], uma), link(who["manager"], vic)
		if peek(before) != 200 {
			t.Fatal("the manager's link does not work before the door")
		}
		owner.do("PUT", "/api/doors/"+door, map[string]any{"code": "7391", "people": []string{theirs}}).want(t, 200, "door")
		if got := peek(before); got != 404 {
			t.Errorf("the manager's link after the person got onto the list: %d", got)
		}
		if got := peek(ofVic); got != 200 {
			t.Errorf("the manager's link for somebody else: %d", got)
		}

		type path struct {
			name, method, url string
			body              map[string]any
			system            bool // account.edit in every department
		}
		paths := func(role, id string) []path {
			u := "/api/users/" + id
			return []path{
				{"a password link", "POST", u + "/password-link", nil, false},
				{"an app invitation", "POST", u + "/app-invitations", nil, false},
				{"another address", "PATCH", u, map[string]any{"email": role + "-" + id + "@fernhill-it.example"}, false},
				{"the second factor", "DELETE", u + "/second-factor", nil, false},
				{"the sign-in source", "PUT", u + "/sign-in-source", map[string]any{"source": "local"}, true},
				{"the directory entry", "POST", u + "/directory-entry/release", nil, true},
			}
		}
		for role, may := range map[string]struct{ manage, door, system bool }{
			"owner": {true, true, true}, "system_admin": {true, true, true}, "clerk": {true, false, true},
			"porter": {true, true, false}, "manager": {true, false, false}, "group_admin": {true, false, false},
			"receptionist": {}, "user": {},
		} {
			c := who[role]
			for _, person := range []struct {
				id    string
				opens bool
			}{{uma, true}, {vic, false}} {
				for _, x := range paths(role, person.id) {
					a := c.do(x.method, x.url, x.body)
					switch refused := a.code() == "account_opens_door"; {
					case !may.manage:
						if a.status != 403 && a.status != 404 || refused {
							t.Errorf("%s, %s: %d %s", role, x.name, a.status, a.raw)
						}
					case x.system && !may.system:
						if a.status != 403 || refused {
							t.Errorf("%s, %s: %d %s", role, x.name, a.status, a.raw)
						}
					case refused != (person.opens && !may.door) || refused && a.status != 403:
						t.Errorf("%s, %s, somebody who opens a door %v: %d %s", role, x.name, person.opens, a.status, a.raw)
					case !refused && a.status == 403:
						t.Errorf("%s, %s: %d %s", role, x.name, a.status, a.raw)
					}
				}
				if !may.manage {
					continue
				}
				checkMay(t, role, mayOf(t, c, person.id), map[string]bool{"edit_account": true, "manage_sign_in": may.door || !person.opens})
				// The rest of the account
				c.do("PATCH", "/api/users/"+person.id, map[string]any{"first_name": "Uma"}).want(t, 200, role+" changes a name")
				c.do("POST", "/api/users/"+person.id+"/disable", nil).want(t, 200, role+" disables")
				c.do("POST", "/api/users/"+person.id+"/enable", nil).want(t, 200, role+" enables")
			}
		}

		// Confirming an address the person has, alone and for many at once
		owner.do("PATCH", "/api/users/"+uma, map[string]any{"email": "uma@fernhill-it.example", "email_confirmed": false}).want(t, 200, "unconfirmed")
		if a := who["manager"].do("PATCH", "/api/users/"+uma, map[string]any{"email_confirmed": true}); a.code() != "account_opens_door" {
			t.Errorf("confirm the address: %d %s", a.status, a.raw)
		}
		many := who["manager"].do("POST", "/api/users/email-confirmations", map[string]any{"user_ids": []string{uma}}).want(t, 200, "confirm many").data()
		if skipped := many["skipped"].([]any); len(skipped) != 1 || skipped[0].(map[string]any)["code"] != "account_opens_door" {
			t.Errorf("confirm many: %v", many)
		}

		// A passkey that is the second factor goes only with the right; one of two goes
		key := func(name string) {
			t.Helper()
			if _, err := db.Exec(t.Context(), `INSERT INTO passkeys (account_id, credential_id, rp_id, name, record, passwordless, created_at)
				VALUES (?, ?, 'pbx.example.com', ?, '{}', 1, '2026-12-05T09:00:00Z')`, mustID(t, uma), name, name); err != nil {
				t.Fatal(err)
			}
		}
		key("one")
		key("two")
		if _, err := db.Exec(t.Context(), `UPDATE accounts SET second_factor = 'passkey' WHERE id = ?`, mustID(t, uma)); err != nil {
			t.Fatal(err)
		}
		drop := func() answer {
			t.Helper()
			for _, k := range passkeyIDs(t, who["manager"], uma) {
				return who["manager"].do("DELETE", "/api/users/"+uma+"/passkeys/"+k["id"].(string), nil)
			}
			t.Fatal("no passkey left")
			return answer{}
		}
		drop().want(t, 200, "one of two passkeys")
		if a := drop(); a.status != 403 || a.code() != "account_opens_door" {
			t.Errorf("the last passkey: %d %s", a.status, a.raw)
		}

		// A row of somebody who had the extension before opens nothing for Uma
		holder := func(id string) {
			t.Helper()
			if _, err := db.Exec(t.Context(), `UPDATE door_people SET account_id = ? WHERE extension_id = ?`, mustID(t, id), mustID(t, theirs)); err != nil {
				t.Fatal(err)
			}
		}
		holder(vic)
		checkMay(t, "listed for somebody else", mayOf(t, who["manager"], uma), map[string]bool{"manage_sign_in": true})
		holder(uma)
		checkMay(t, "listed for her", mayOf(t, who["manager"], uma), map[string]bool{"manage_sign_in": false})

		// Off the list again, the manager helps as before
		owner.do("DELETE", "/api/doors/"+door, nil).want(t, 200, "no door")
		link(who["manager"], uma)
	})
}

// Whoever is signed in as somebody acts as them, so for somebody who can open a
// door that takes door.edit too: at the start, and while it runs, should the person
// get onto a door's list meanwhile (#2799).
func TestSigningInAsSomebodyWhoOpensADoorNeedsTheDoorRight(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		main := defaultDepartment(t, owner)
		owner.stepUp(ownerPassword)
		makeClerk(t, s, owner, main)
		uma, vic := s.addUser(owner, "uma", main, "user"), s.addUser(owner, "vic", main, "user")
		ext := func(number, account string) string {
			in := map[string]any{"number": number, "name": number}
			if account != "" {
				in["account_id"] = account
			}
			return owner.do("POST", "/api/extensions", in).want(t, 201, number).data()["id"].(string)
		}
		theirs, door := ext("201", uma), ext("211", "")
		his := ext("202", vic)
		c := s.login("clerk", "clerk-password", "192.0.2.181")
		c.stepUp("clerk-password")
		as := func(c *client, id string) answer {
			return c.do("POST", "/api/impersonation/start", map[string]any{"user_id": id, "reason": "Help with the app"})
		}
		me := func(c *client) string {
			t.Helper()
			return c.do("GET", "/api/me", nil).want(t, 200, "me").data()["username"].(string)
		}
		forward := func(c *client) answer {
			return c.do("PATCH", "/api/extensions/"+theirs+"/forwarding", map[string]any{"mobile_number": "+493023125090"})
		}

		// It runs before Uma gets onto the list
		as(c, uma).want(t, 200, "before the door")
		if me(c) != "uma" {
			t.Fatal("not signed in as uma")
		}
		owner.do("PUT", "/api/doors/"+door, map[string]any{"code": "7391", "outside": true, "people": []string{theirs}}).want(t, 200, "door")
		// The page still shows Uma's view: it is told, and nothing happens
		c.headers["X-NeoPBX-Viewing-As"] = "1"
		if a := forward(c); a.status != 409 || a.code() != "impersonation_ended" {
			t.Errorf("a running session: %d %s", a.status, a.raw)
		}
		delete(c.headers, "X-NeoPBX-Viewing-As")
		if a := c.do("POST", "/api/impersonation/extend", nil); a.status != 409 || a.code() != "impersonation_ended" {
			t.Errorf("extend: %d %s", a.status, a.raw)
		}
		if got := me(c); got != "clerk" {
			t.Errorf("signed in as %s", got)
		}
		if a := forward(c); a.status != 403 || a.code() != "extension_opens_door" {
			t.Errorf("as the admin: %d %s", a.status, a.raw)
		}
		c.stepUp("clerk-password")
		if a := as(c, uma); a.status != 403 || a.code() != "account_opens_door" {
			t.Errorf("start: %d %s", a.status, a.raw)
		}

		// Somebody else, and an admin with the right
		as(c, vic).want(t, 200, "somebody who opens no door")
		c.do("POST", "/api/impersonation/extend", nil).want(t, 200, "extend")
		if me(c) != "vic" {
			t.Error("not signed in as vic")
		}
		owner.stepUp(ownerPassword)
		as(owner, uma).want(t, 200, "with the right")
		if me(owner) != "uma" {
			t.Error("the owner is not signed in as uma")
		}
		forward(owner).want(t, 200, "forwarding with the right")

		// Vic got the extension after it was listed: it opens nothing for him yet,
		// and where its calls go still takes the admin's own door right
		if _, err := db.Exec(t.Context(), `INSERT INTO door_people (door_id, extension_id, account_id) VALUES (?, ?, ?)`,
			mustID(t, door), mustID(t, his), mustID(t, uma)); err != nil {
			t.Fatal(err)
		}
		if me(c) != "vic" {
			t.Fatal("not signed in as vic any more")
		}
		if a := c.do("PATCH", "/api/extensions/"+his+"/forwarding", map[string]any{"mobile_number": "+493023125091"}); a.status != 403 || a.code() != "extension_opens_door" {
			t.Errorf("signed in as vic without the right: %d %s", a.status, a.raw)
		}
	})
}

// makeClerk adds the account clerk: a system admin without door.edit.
func makeClerk(t *testing.T, s *server, owner *client, department string) {
	t.Helper()
	admin, _ := auth.BuiltIn("system_admin")
	var permissions []string
	for _, p := range admin.Defaults {
		if p != "door.edit" {
			permissions = append(permissions, p)
		}
	}
	owner.do("POST", "/api/roles", map[string]any{"key": "clerk", "name": "Clerk", "base_role": "system_admin", "permissions": permissions}).want(t, 201, "clerk's role")
	id := s.addUser(owner, "clerk", department, "user")
	owner.do("PUT", "/api/users/"+id+"/system-role", map[string]any{"role": "clerk"}).want(t, 200, "clerk")
}

// Whoever may set up doors can let anybody in, so managing how they sign in, and
// signing in as them, takes that right in their departments too, whether or not a
// door lists them (#2799).
func TestManagingTheSignInOfSomebodyWhoSetsUpDoorsNeedsTheDoorRight(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		main := defaultDepartment(t, owner)
		other := s.department(owner, "Support")
		owner.stepUp(ownerPassword)
		makeClerk(t, s, owner, main)
		manager, _ := auth.BuiltIn("manager")
		owner.do("POST", "/api/roles", map[string]any{"key": "porter", "name": "Porter", "base_role": "manager",
			"permissions": append([]string{"door.edit"}, manager.Defaults...)}).want(t, 201, "porter")
		pat, uma := s.addUser(owner, "pat", other, "porter"), s.addUser(owner, "uma", main, "user")
		ada := s.addUser(owner, "ada", main, "user")
		owner.do("PUT", "/api/users/"+ada+"/system-role", map[string]any{"role": "system_admin"}).want(t, 200, "system admin")
		admin, clerk := s.login("ada", "ada-password", "192.0.2.183"), s.login("clerk", "clerk-password", "192.0.2.184")
		admin.stepUp("ada-password")
		clerk.stepUp("clerk-password")
		as := func(c *client, id string) answer {
			return c.do("POST", "/api/impersonation/start", map[string]any{"user_id": id, "reason": "Help with the app"})
		}
		refused := func(what string, a answer) {
			t.Helper()
			if a.status != 403 || a.code() != "account_opens_door" {
				t.Errorf("%s: %d %s", what, a.status, a.raw)
			}
		}
		link := func(c *client, id string) answer { return c.do("POST", "/api/users/"+id+"/password-link", nil) }
		refused("a link", link(clerk, pat))
		refused("sign in as", as(clerk, pat))
		checkMay(t, "clerk on pat", mayOf(t, clerk, pat), map[string]bool{"edit_account": true, "manage_sign_in": false})
		// Switched off, the account still has the right once it is on again
		owner.do("POST", "/api/users/"+pat+"/disable", nil).want(t, 200, "disable")
		refused("a link while the account is off", link(clerk, pat))
		owner.do("POST", "/api/users/"+pat+"/enable", nil).want(t, 200, "enable")
		link(admin, pat).want(t, 201, "a system admin's link")
		link(owner, pat).want(t, 201, "the owner's link")
		as(admin, pat).want(t, 200, "a system admin signs in as pat")
		as(owner, pat).want(t, 200, "the owner signs in as pat")
		owner.do("POST", "/api/impersonation/stop", nil).want(t, 200, "stop")
		owner.stepUp(ownerPassword)

		// Uma gets the role while the clerk is signed in as her, and has a link
		_, token, _ := strings.Cut(link(clerk, uma).want(t, 201, "a link before").data()["url"].(string), "#")
		as(clerk, uma).want(t, 200, "sign in as before")
		who := func() string {
			return clerk.do("GET", "/api/me", nil).want(t, 200, "me").data()["username"].(string)
		}
		if got := who(); got != "uma" {
			t.Fatalf("signed in as %s", got)
		}
		owner.do("PUT", "/api/departments/"+main+"/members/"+uma, map[string]any{"role": "porter"}).want(t, 200, "uma sets up doors")
		if got := who(); got != "clerk" {
			t.Errorf("a running session goes on as %s", got)
		}
		if a := s.client("192.0.2.185").do("GET", "/api/auth/password-links/"+token, nil); a.status != 404 {
			t.Errorf("the link from before: %d", a.status)
		}
	})
}
