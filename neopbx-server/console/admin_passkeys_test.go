package console

import (
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/console/passkeys/passkeytest"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// withPasskeys signs the account in and adds a passkey for each name.
func withPasskeys(t *testing.T, s *server, username, ip string, names ...string) *client {
	t.Helper()
	c := secureClient(s, ip)
	c.do("POST", "/api/auth/login", map[string]any{"username": username, "password": username + "-password"}).want(t, 200, "login "+username)
	c.stepUp(username + "-password")
	for _, name := range names {
		addPasskey(t, c, passkeytest.New(pbxOrigin), name).want(t, 201, "add "+name)
	}
	return c
}

// passkeyIDs are the account's passkeys as the client sees them, by name.
func passkeyIDs(t *testing.T, c *client, account string) map[string]map[string]any {
	t.Helper()
	out := map[string]map[string]any{}
	for _, raw := range c.do("GET", "/api/users/"+account+"/passkeys", nil).want(t, 200, "passkeys").items() {
		p := raw.(map[string]any)
		out[p["name"].(string)] = p
	}
	return out
}

// An admin sees a person's passkeys and removes one, after a step-up; the
// others keep signing in. The person's departments get the audit entry,
// and an account's only way to sign in goes only when the admin says so
// (#188).
func TestAnAdminRemovesOnePasskey(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		owner.https = true
		ben := s.addUser(owner, "ben", "", "user")
		benC := withPasskeys(t, s, "ben", "192.0.2.80", "Laptop", "Phone")

		got := passkeyIDs(t, owner, ben)
		if len(got) != 2 || got["Phone"]["only_sign_in"] != false {
			t.Fatalf("passkeys %v", got)
		}
		phone := "/api/users/" + ben + "/passkeys/" + got["Phone"]["id"].(string)
		fresh := s.login("olivia", ownerPassword, "192.0.2.81")
		if a := fresh.do("DELETE", phone, nil); a.status != 403 || a.code() != "step_up_required" {
			t.Fatalf("removed without a step-up: %d %s", a.status, a.raw)
		}
		owner.stepUp(ownerPassword)
		owner.do("DELETE", phone, nil).want(t, 200, "remove Phone")
		if a := owner.do("DELETE", phone, nil); a.status != 404 || a.code() != "passkey_not_found" {
			t.Errorf("removed twice: %d %s", a.status, a.raw)
		}
		if left := benC.do("GET", "/api/me/passkeys", nil).items(); len(left) != 1 || left[0].(map[string]any)["name"] != "Laptop" {
			t.Errorf("ben has %v", left)
		}
		var entries int
		if err := db.QueryRow(t.Context(), `SELECT COUNT(*) FROM audit_log WHERE action = 'account.passkey_removed' AND target_id = ?
			AND actor_name = 'olivia' AND department_id IS NOT NULL AND details LIKE '%"name":"Phone"%'`, ben).Scan(&entries); err != nil || entries != 1 {
			t.Errorf("%d audit entries (%v)", entries, err)
		}

		// Without a password the last passkey is the only way in
		if _, err := db.Exec(t.Context(), `UPDATE accounts SET password_hash = '' WHERE id = `+ben); err != nil {
			t.Fatal(err)
		}
		last := passkeyIDs(t, owner, ben)["Laptop"]
		if last["only_sign_in"] != true {
			t.Fatalf("the only passkey of an account without a password: %v", last)
		}
		laptop := "/api/users/" + ben + "/passkeys/" + last["id"].(string)
		if a := owner.do("DELETE", laptop, nil); a.status != 409 || a.code() != "passkey_only_sign_in" {
			t.Fatalf("the only way in removed without a word: %d %s", a.status, a.raw)
		}
		owner.do("DELETE", laptop+"?allow_no_sign_in=true", nil).want(t, 200, "remove Laptop")
		if u := owner.do("GET", "/api/users/"+ben, nil).want(t, 200, "ben").data(); u["second_factor"] != "" {
			t.Errorf("the second factor is still %v", u["second_factor"])
		}
	})
}

// A manager reaches the passkeys of the people of their own department and
// company alone, also in multi-company mode; a user reaches none; and one
// account's passkey is never removed through another account's address.
func TestPasskeysOfOthersFollowTheDepartment(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		owner.https = true
		sales, support := s.department(owner, "Sales"), s.department(owner, "Support")
		s.addUser(owner, "mia", sales, "manager")
		s.addUser(owner, "una", support, "manager")
		bea, sam := s.addUser(owner, "bea", sales, "user"), s.addUser(owner, "sam", support, "user")
		beaC := withPasskeys(t, s, "bea", "192.0.2.82", "Laptop", "Phone")
		withPasskeys(t, s, "sam", "192.0.2.83", "Key")
		// Mia sees Max, a manager like her, and may not change his account
		max := s.addUser(owner, "max", sales, "manager")
		withPasskeys(t, s, "max", "192.0.2.86", "Tablet")
		maxKey := passkeyIDs(t, owner, max)["Tablet"]["id"].(string)
		manager := func(name, ip string) *client {
			c := secureClient(s, ip)
			c.do("POST", "/api/auth/login", map[string]any{"username": name, "password": name + "-password"}).want(t, 200, "login "+name)
			c.stepUp(name + "-password")
			return c
		}
		mia, una := manager("mia", "192.0.2.84"), manager("una", "192.0.2.85")
		samKey := passkeyIDs(t, owner, sam)["Key"]["id"].(string)
		check := func(stage, beaKey string) {
			t.Helper()
			if a := una.do("GET", "/api/users/"+bea+"/passkeys", nil); a.status != 404 {
				t.Errorf("%s: another department's manager lists: %d %s", stage, a.status, a.raw)
			}
			if a := una.do("DELETE", "/api/users/"+bea+"/passkeys/"+beaKey, nil); a.status != 404 {
				t.Errorf("%s: another department's manager removes: %d %s", stage, a.status, a.raw)
			}
			if a := beaC.do("GET", "/api/users/"+sam+"/passkeys", nil); a.status != 403 {
				t.Errorf("%s: a user lists: %d %s", stage, a.status, a.raw)
			}
			if a := mia.do("DELETE", "/api/users/"+bea+"/passkeys/"+samKey, nil); a.status != 404 {
				t.Errorf("%s: sam's passkey through bea's address: %d %s", stage, a.status, a.raw)
			}
			for _, method := range []string{"GET", "DELETE"} {
				path := "/api/users/" + max + "/passkeys"
				if method == "DELETE" {
					path += "/" + maxKey
				}
				if a := mia.do(method, path, nil); a.status != 403 {
					t.Errorf("%s: %s the passkeys of an account she sees and may not change: %d %s", stage, method, a.status, a.raw)
				}
			}
			if n := len(passkeyIDs(t, owner, sam)); n != 1 {
				t.Errorf("%s: sam has %d passkeys", stage, n)
			}
			mia.do("DELETE", "/api/users/"+bea+"/passkeys/"+beaKey, nil).want(t, 200, stage+": the own department's manager")
		}
		check("one company", passkeyIDs(t, mia, bea)["Laptop"]["id"].(string))
		owner.stepUp(ownerPassword)
		owner.do("PATCH", "/api/settings/accounts", map[string]any{"multi_company": true}).want(t, 200, "multi-company mode on")
		check("two companies", passkeyIDs(t, mia, bea)["Phone"]["id"].(string))
	})
}
