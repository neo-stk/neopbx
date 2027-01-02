package console

import (
	"testing"

	"github.com/neo-stk/neopbx/neopbx-server/console/store"
)

// POST /api/people, what "Add a person" sends (docs/people.md): the
// account, the extension, a desk phone and the voicemail box in one
// transaction, each part under the permission of its own route, and
// nothing left behind when a part is refused.

// hasUser says whether the owner finds an account with this username.
func hasUser(t *testing.T, owner *client, username string) bool {
	t.Helper()
	for _, it := range owner.do("GET", "/api/users?q="+username, nil).want(t, 200, "users").items() {
		if it.(map[string]any)["username"] == username {
			return true
		}
	}
	return false
}

func TestAddPersonMakesEveryPartOrNone(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		main := defaultDepartment(t, owner)
		sales := s.department(owner, "Sales")
		s.addUser(owner, "mira", sales, "manager")
		mira := s.login("mira", "mira-password", "192.0.2.171")
		s.addUser(owner, "gina", sales, "group_admin")
		gina := s.login("gina", "gina-password", "192.0.2.172")

		person := func(username, number string, more map[string]any) map[string]any {
			ext := map[string]any{"number": number}
			for k, v := range more {
				ext[k] = v
			}
			return map[string]any{"username": username, "first_name": "Ada", "last_name": username, "department_id": sales,
				"role": "user", "password": username + "-password", "extension": ext}
		}

		// The whole person in the manager's department
		made := mira.do("POST", "/api/people", person("lena", "301", nil)).want(t, 201, "lena").data()
		x, _ := made["extension"].(map[string]any)
		if made["user"].(map[string]any)["username"] != "lena" || x["number"] != "301" || made["voicemail_box_id"] == nil ||
			made["desk_phone_id"] != nil {
			t.Fatalf("lena %v", made)
		}
		one := mira.do("GET", "/api/people/"+made["user"].(map[string]any)["id"].(string), nil).want(t, 200, "lena page").data()
		if one["extension"].(map[string]any)["number"] != "301" || one["voicemail_box_id"] != made["voicemail_box_id"] {
			t.Fatalf("lena's page %v", one)
		}

		// Another department: refused, nothing made
		other := person("outsider", "205", nil)
		other["department_id"] = main
		if a := mira.do("POST", "/api/people", other); a.status != 403 {
			t.Fatalf("a person in another department: %d %s", a.status, a.raw)
		}
		if hasUser(t, owner, "outsider") {
			t.Fatal("the refused person's account exists")
		}

		// A number that is taken: the account goes too (#812)
		owner.do("POST", "/api/extensions", map[string]any{"number": "302", "name": "Sales desk", "department_id": sales}).
			want(t, 201, "302")
		if a := mira.do("POST", "/api/people", person("taken", "302", nil)); a.status != 409 || a.code() != "number_taken" {
			t.Fatalf("a taken number: %d %s", a.status, a.raw)
		}
		if hasUser(t, owner, "taken") {
			t.Fatal("an account without its extension was left behind")
		}

		// A desk phone hands out a SIP login: a browser session proves the
		// password first, and a refusal makes nothing
		if a := mira.do("POST", "/api/people", person("desk", "303", map[string]any{"desk_phone": true})); a.status != 403 ||
			a.code() != "step_up_required" {
			t.Fatalf("a desk phone without a step-up: %d %s", a.status, a.raw)
		}
		if hasUser(t, owner, "desk") {
			t.Fatal("an account without its desk phone was left behind")
		}
		mira.stepUp("mira-password")
		made = mira.do("POST", "/api/people", person("desk", "303", map[string]any{"desk_phone": true, "voicemail": false})).
			want(t, 201, "desk").data()
		phone, _ := made["desk_phone_id"].(string)
		if phone == "" {
			t.Fatalf("desk %v", made)
		}
		dev := mira.do("GET", "/api/devices/"+phone, nil).want(t, 200, "desk phone").data()
		if dev["kind"] != "desk_phone" || dev["extension_number"] != "303" && dev["extension_id"] != made["extension"].(map[string]any)["id"] {
			t.Fatalf("desk phone %v", dev)
		}
		box := mira.do("GET", "/api/voicemail/boxes/"+made["voicemail_box_id"].(string), nil).want(t, 200, "desk box").data()
		if box["enabled"] != false {
			t.Fatalf("the box of a person without voicemail: %v", box)
		}

		// Voicemail off needs voicemail.edit, which a group admin lacks
		if a := gina.do("POST", "/api/people", person("novm", "304", map[string]any{"voicemail": false})); a.status != 403 {
			t.Fatalf("voicemail off without voicemail.edit: %d %s", a.status, a.raw)
		}
		if hasUser(t, owner, "novm") {
			t.Fatal("the refused person's account exists")
		}
		// A role that may make accounts but not extensions, or extensions
		// but not devices, makes nothing of a person it may not make whole
		owner.do("POST", "/api/roles", map[string]any{"key": "hiring", "name": "Hiring", "base_role": "group_admin",
			"permissions": []string{"account.view", "account.create", "role.assign"}}).want(t, 201, "hiring role")
		owner.do("POST", "/api/roles", map[string]any{"key": "numbering", "name": "Numbering", "base_role": "group_admin",
			"permissions": []string{"account.view", "account.create", "role.assign", "extension.view", "extension.edit"}}).want(t, 201, "numbering role")
		s.addUser(owner, "hana", sales, "hiring")
		hana := s.login("hana", "hana-password", "192.0.2.173")
		s.addUser(owner, "nils", sales, "numbering")
		nils := s.login("nils", "nils-password", "192.0.2.174")
		if a := hana.do("POST", "/api/people", person("noext", "305", nil)); a.status != 403 || a.code() != "permission_denied" {
			t.Fatalf("an extension without extension.edit: %d %s", a.status, a.raw)
		}
		nils.stepUp("nils-password")
		if a := nils.do("POST", "/api/people", person("nodesk", "306", map[string]any{"desk_phone": true})); a.status != 403 ||
			a.code() != "permission_denied" {
			t.Fatalf("a desk phone without device.edit: %d %s", a.status, a.raw)
		}
		for _, u := range []string{"noext", "nodesk"} {
			if hasUser(t, owner, u) {
				t.Fatalf("the refused person %s's account exists", u)
			}
		}
		// The same people without the part they may not make go through
		nils.do("POST", "/api/people", person("withext", "306", nil)).want(t, 201, "withext")
		alone := person("alone", "", nil)
		delete(alone, "extension")
		hana.do("POST", "/api/people", alone).want(t, 201, "alone")

		// Without the extension part it is a plain account
		plain := person("plain", "", nil)
		delete(plain, "extension")
		made = gina.do("POST", "/api/people", plain).want(t, 201, "plain").data()
		if made["extension"] != nil || made["voicemail_box_id"] != nil {
			t.Fatalf("plain %v", made)
		}
	})
}
