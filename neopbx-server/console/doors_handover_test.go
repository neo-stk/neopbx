package console

import (
	"context"
	"fmt"
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/auth"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/doors"
	"github.com/neodeskapp/neopbx/neopbx-server/provisioning"
)

// Whoever has an extension of a door's list opens the door, so no way to
// hand one out works without door.edit: giving it to a person, adding a
// phone to it, showing or renewing its login, logging it in at a shared
// phone without its PIN, setting that PIN, and sending its calls to a mobile
// the door lets in. Each is refused with its own code and changes nothing;
// with door.edit it works. What a person does for themselves, and every
// other extension, stays as it was.
func TestADoorNeedsARightOfItsOwnForEveryHandover(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServerWith(t, db, nil, func(options *Options) {
			options.PhoneRedirector = func(context.Context, string) (provisioning.Redirector, error) {
				return provisioning.NewFakeRedirector(), nil
			}
		})
		owner := s.setup()
		main := defaultDepartment(t, owner)
		manager, _ := auth.BuiltIn("manager")
		owner.do("POST", "/api/roles", map[string]any{"key": "porter", "name": "Porter", "base_role": "manager",
			"permissions": append([]string{"door.edit"}, manager.Defaults...)}).want(t, 201, "role")
		mia, uma, vic := s.addUser(owner, "mia", main, "manager"), s.addUser(owner, "uma", main, "user"), s.addUser(owner, "vic", main, "user")
		lead, zoe := s.addUser(owner, "max", main, "manager"), s.addUser(owner, "zoe", main, "user")
		s.addUser(owner, "pat", main, "porter")
		ext := func(number, account string) string {
			in := map[string]any{"number": number, "name": "Extension " + number}
			if account != "" {
				in["account_id"] = account
			}
			return owner.do("POST", "/api/extensions", in).want(t, 201, number).data()["id"].(string)
		}
		door, theirs, desk, own, free := ext("211", ""), ext("201", uma), ext("202", ""), ext("203", mia), ext("204", "")
		owner.stepUp(ownerPassword)
		device := func(x, kind string) string {
			return owner.do("POST", "/api/devices", map[string]any{"extension_id": x, "name": "Phone", "kind": kind}).want(t, 201, "device").data()["id"].(string)
		}
		dev, spare, freeDev, shared, baseDev := device(theirs, "desk_phone"), device(theirs, "desk_phone"), device(free, "desk_phone"), device(free, "desk_phone"), device(free, "desk_phone")
		owner.do("PATCH", "/api/provisioning/settings", map[string]any{"base_url": "https://pbx.fernhill.example"})
		phone := owner.do("POST", "/api/phones", map[string]any{"mac": "001565aabb01", "model": "yealink-t54w", "device_id": dev}).want(t, 201, "their phone").data()["id"].(string)
		other := owner.do("POST", "/api/phones", map[string]any{"mac": "001565aabb02", "model": "yealink-t54w", "device_id": freeDev}).want(t, 201, "a free phone").data()["id"].(string)
		base := owner.do("POST", "/api/phones", map[string]any{"mac": "001565aabb03", "model": "yealink-w80dm", "device_id": baseDev}).want(t, 201, "a DECT manager").data()["id"].(string)
		owner.do("PUT", "/api/hotdesk/devices/"+shared, nil).want(t, 200, "share")
		for _, x := range []string{theirs, free} {
			owner.do("PATCH", "/api/extensions/"+x+"/hotdesk", map[string]any{"allowed": true}).want(t, 200, "allow")
		}
		save := func(outside bool) {
			t.Helper()
			owner.do("PUT", "/api/doors/"+door, map[string]any{"code": "7391", "outside": outside, "people": []string{theirs, desk, own}}).want(t, 200, "door")
		}
		save(true)
		c, p := s.login("mia", "mia-password", "192.0.2.171"), s.login("pat", "pat-password", "192.0.2.172")
		c.stepUp("mia-password")
		p.stepUp("pat-password")

		type path struct {
			name, method, url string
			body              map[string]any
		}
		profile := map[string]any{"status": "available", "no_answer_seconds": 15}
		paths := []path{
			{"give one that is nobody's", "PATCH", "/api/extensions/" + desk, map[string]any{"account_id": vic}},
			{"give to somebody else", "PATCH", "/api/extensions/" + theirs, map[string]any{"account_id": zoe}},
			{"add a phone", "POST", "/api/devices", map[string]any{"extension_id": theirs, "name": "Mine", "kind": "sip"}},
			{"show the login", "POST", "/api/devices/" + dev + "/password/reveal", nil},
			{"renew the login", "POST", "/api/devices/" + dev + "/password", nil},
			{"renew several logins", "POST", "/api/devices/passwords", map[string]any{"extension_ids": []string{free, theirs}}},
			{"a phone on a new device", "POST", "/api/phones", map[string]any{"mac": "001565aabb04", "model": "yealink-t54w", "new_device": map[string]any{"extension_id": theirs}}},
			{"a phone on their device", "PATCH", "/api/phones/" + other, map[string]any{"device_id": spare}},
			{"their phone's files for another phone", "PATCH", "/api/phones/" + phone, map[string]any{"mac": "001565aabb05"}},
			{"the phone's address", "GET", "/api/phones/" + phone + "/provisioning", nil},
			{"the phone's address as a picture", "GET", "/api/phones/" + phone + "/provisioning/qr", nil},
			{"a new address for the phone", "POST", "/api/phones/" + phone + "/provisioning/rotate", nil},
			{"the phone's window", "POST", "/api/phones/" + phone + "/provisioning/window", nil},
			{"the phone's redirect", "POST", "/api/phones/" + phone + "/redirect", nil},
			{"a DECT handset", "PUT", "/api/phones/" + base + "/handsets/2", map[string]any{"new_device": map[string]any{"extension_id": theirs}, "ipui": "02A1B2C3D4"}},
			{"a login at a shared phone", "POST", "/api/hotdesk/devices/" + shared + "/login", map[string]any{"extension_id": theirs}},
			{"a PIN for them", "PATCH", "/api/extensions/" + theirs + "/hotdesk", map[string]any{"pin": "5931"}},
			{"their mobile", "PATCH", "/api/extensions/" + theirs + "/forwarding", map[string]any{"mobile_number": "+493023125090"}},
			{"an exception", "POST", "/api/extensions/" + theirs + "/forwarding/exceptions", map[string]any{"caller_pattern": "anonymous", "destination": map[string]any{"kind": "my_mobile", "id": ""}}},
			{"forwarding of several", "POST", "/api/extensions/bulk/update", map[string]any{"ids": []string{free, theirs}, "forwarding": profile}},
		}
		state := func() string {
			t.Helper()
			var out string
			for _, q := range []string{
				`SELECT COUNT(*) FROM devices`, `SELECT COUNT(*) FROM phones`, `SELECT COUNT(*) FROM phone_handsets`,
				`SELECT COUNT(*) FROM hotdesk_devices WHERE extension_id IS NOT NULL`, `SELECT COALESCE(SUM(login_generation), 0) FROM devices`, `SELECT COALESCE(SUM(token_generation), 0) FROM phones`,
				`SELECT COUNT(*) FROM extension_status WHERE mobile_number <> ''`, `SELECT COUNT(*) FROM hotdesk_users WHERE pin_hash <> ''`,
				`SELECT COALESCE(SUM(account_id * id), 0) FROM extensions`,
			} {
				var n int64
				if err := db.QueryRow(t.Context(), q).Scan(&n); err != nil {
					t.Fatalf("%s: %v", q, err)
				}
				out += fmt.Sprintf("%s: %d\n", q, n)
			}
			return out
		}
		before := state()
		for _, x := range paths {
			if a := c.do(x.method, x.url, x.body); a.status != 403 || a.code() != "extension_opens_door" {
				t.Errorf("%s: %d %s", x.name, a.status, a.raw)
			}
		}
		// Nor may a manager take one for themselves, here or with a token
		m := s.login("max", "max-password", "192.0.2.173")
		script := s.client("192.0.2.174")
		script.bearer = m.do("POST", "/api/tokens", map[string]any{"name": "script", "full": true}).want(t, 201, "token").data()["token"].(string)
		for _, x := range []*client{m, script} {
			if a := x.do("PATCH", "/api/extensions/"+desk, map[string]any{"account_id": lead}); a.status != 403 || a.code() != "extension_opens_door" {
				t.Errorf("for oneself: %d %s", a.status, a.raw)
			}
		}
		// These cannot name whose an existing extension is
		if a := c.do("POST", "/api/extensions/bulk/update", map[string]any{"ids": []string{desk}, "account_id": lead}); a.status < 400 {
			t.Errorf("a bulk change took a person: %d %s", a.status, a.raw)
		}
		if a := c.do("POST", "/api/extensions/bulk", map[string]any{"items": []any{map[string]any{"number": "202", "name": "Mine", "account_id": lead}}}); a.status < 400 {
			t.Errorf("adding took an existing extension: %d %s", a.status, a.raw)
		}
		c.importCSV("/api/extensions/import", "Number,FirstName\n202,Mia\n")
		if after := state(); after != before {
			t.Errorf("a refused request changed something:\n%s\n%s", before, after)
		}

		// Their own, and an extension no door lists
		c.do("POST", "/api/devices", map[string]any{"extension_id": own, "name": "Mine", "kind": "sip"}).want(t, 201, "a phone of one's own")
		c.do("PATCH", "/api/extensions/"+own+"/hotdesk", map[string]any{"pin": "5931"}).want(t, 200, "one's own PIN")
		c.do("PATCH", "/api/extensions/"+own+"/forwarding", map[string]any{"mobile_number": "+493023125091"}).want(t, 200, "one's own mobile")
		c.do("POST", "/api/devices", map[string]any{"extension_id": free, "name": "Other", "kind": "sip"}).want(t, 201, "a phone no door knows")
		c.do("PATCH", "/api/extensions/"+theirs, map[string]any{"name": "Reception"}).want(t, 200, "another change of a listed extension")
		// Forwarding matters only while the door lets a mobile in
		save(false)
		c.do("PATCH", "/api/extensions/"+theirs+"/forwarding", map[string]any{"mobile_number": "+493023125090"}).want(t, 200, "a mobile the door does not let in")
		save(true)

		for _, x := range paths {
			if a := p.do(x.method, x.url, x.body); a.status >= 300 {
				t.Errorf("with door.edit, %s: %d %s", x.name, a.status, a.raw)
			}
		}
	})
}

// A listed extension opens the door for the person it was listed for. It
// opens nothing once their account is deleted or off, or the extension is
// nobody's, whoever did that, and nothing leaves the list; it opens again
// with the account, when somebody with door.edit gives it on, or when they
// save the door.
func TestAnExtensionWithoutItsPersonOpensNoDoor(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		main := defaultDepartment(t, owner)
		uma, vic := s.addUser(owner, "uma", main, "user"), s.addUser(owner, "vic", main, "user")
		s.addUser(owner, "mia", main, "manager")
		ext := func(number, account string) string {
			in := map[string]any{"number": number, "name": "Extension " + number}
			if account != "" {
				in["account_id"] = account
			}
			return owner.do("POST", "/api/extensions", in).want(t, 201, number).data()["id"].(string)
		}
		door, theirs, desk := ext("211", ""), ext("201", uma), ext("202", "")
		owner.stepUp(ownerPassword)
		owner.do("PUT", "/api/doors/"+door, map[string]any{"code": "7391", "people": []string{theirs, desk}}).want(t, 200, "door")
		mia := s.login("mia", "mia-password", "192.0.2.171")
		mia.stepUp("mia-password")
		ds := doors.For(s.srv.Deps().Calling)
		check := func(when string, opens bool, blocked string) {
			t.Helper()
			d, _ := ds.Engine(door)
			if d.People[theirs] != opens || !d.People[desk] {
				t.Errorf("%s: opens %v, want %v; the desk without a person opens %v", when, d.People[theirs], opens, d.People[desk])
			}
			for _, x := range owner.do("GET", "/api/doors/"+door, nil).want(t, 200, "door").data()["people"].([]any) {
				if x := x.(map[string]any); x["extension_id"] == theirs {
					if x["blocked"] != blocked {
						t.Errorf("%s: blocked %q, want %q", when, x["blocked"], blocked)
					}
					return
				}
			}
			t.Errorf("%s: the extension left the list", when)
		}
		check("listed", true, "")
		owner.do("POST", "/api/users/"+uma+"/disable", nil).want(t, 200, "disable")
		check("the account is off", false, "off")
		owner.do("POST", "/api/users/"+uma+"/enable", nil).want(t, 200, "enable")
		check("the account is on again", true, "")
		// The manager may take it from its person, not give it back
		mia.do("PATCH", "/api/extensions/"+theirs, map[string]any{"account_id": ""}).want(t, 200, "take")
		check("nobody's", false, "holder")
		if a := mia.do("PATCH", "/api/extensions/"+theirs, map[string]any{"account_id": uma}); a.status != 403 || a.code() != "extension_opens_door" {
			t.Errorf("give it back: %d %s", a.status, a.raw)
		}
		owner.do("PATCH", "/api/extensions/"+theirs, map[string]any{"account_id": vic}).want(t, 200, "give")
		check("given on by the owner", true, "")
		owner.do("DELETE", "/api/users/"+vic, nil).want(t, 200, "delete")
		check("the account is deleted", false, "holder")
		owner.do("PUT", "/api/doors/"+door, map[string]any{"open_key": "5"}).want(t, 200, "another change")
		check("another change of the door", false, "holder")
		owner.do("PUT", "/api/doors/"+door, map[string]any{"people": []string{theirs, desk}}).want(t, 200, "save the list")
		check("the list saved again", true, "")
	})
}

// The door station itself needs the right too: its login and its phone's
// file bring the door's code, and the department it is in says who may set
// it up. An extension with the number of a deleted one is not the listed one.
func TestADoorStationItselfNeedsTheRightOfItsDoor(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		main := defaultDepartment(t, owner)
		sales := owner.do("POST", "/api/departments", map[string]any{"name": "Sales", "number_range_start": "300", "number_range_end": "399"}).want(t, 201, "sales").data()["id"].(string)
		manager, _ := auth.BuiltIn("manager")
		owner.do("POST", "/api/roles", map[string]any{"key": "porter", "name": "Porter", "base_role": "manager",
			"permissions": append([]string{"door.edit"}, manager.Defaults...)}).want(t, 201, "role")
		mia := s.addUser(owner, "mia", main, "manager")
		owner.do("PUT", "/api/departments/"+sales+"/members/"+mia, map[string]any{"role": "porter"}).want(t, 200, "door.edit in the other department")
		uma := s.addUser(owner, "uma", main, "user")
		ext := func(number, account string) string {
			in := map[string]any{"number": number, "name": "Extension " + number}
			if account != "" {
				in["account_id"] = account
			}
			return owner.do("POST", "/api/extensions", in).want(t, 201, number).data()["id"].(string)
		}
		door, listed, plain := ext("211", ""), ext("201", uma), ext("212", "")
		owner.stepUp(ownerPassword)
		owner.do("PATCH", "/api/provisioning/settings", map[string]any{"base_url": "https://pbx.fernhill.example"})
		dev := owner.do("POST", "/api/devices", map[string]any{"extension_id": door, "name": "Station", "kind": "desk_phone"}).want(t, 201, "device").data()["id"].(string)
		phone := owner.do("POST", "/api/phones", map[string]any{"mac": "c074ad000001", "model": "grandstream-gds3710", "device_id": dev}).want(t, 201, "station").data()["id"].(string)
		owner.do("PUT", "/api/doors/"+door, map[string]any{"code": "7391", "people": []string{listed}}).want(t, 200, "door")
		c := s.login("mia", "mia-password", "192.0.2.171")
		c.stepUp("mia-password")
		for _, x := range []struct {
			name, method, url string
			body              map[string]any
		}{
			{"its login", "POST", "/api/devices/" + dev + "/password/reveal", nil},
			{"its phone's address", "GET", "/api/phones/" + phone + "/provisioning", nil},
			{"another device", "POST", "/api/devices", map[string]any{"extension_id": door, "name": "Second", "kind": "sip"}},
			{"a person for it", "PATCH", "/api/extensions/" + door, map[string]any{"account_id": mia}},
			{"another department", "PATCH", "/api/extensions/" + door, map[string]any{"department_id": sales, "number": "311"}},
		} {
			if a := c.do(x.method, x.url, x.body); a.status != 403 || a.code() != "extension_opens_door" {
				t.Errorf("%s: %d %s", x.name, a.status, a.raw)
			}
		}
		c.do("PATCH", "/api/extensions/"+plain, map[string]any{"department_id": sales, "number": "312"}).want(t, 200, "an extension that is no door moves")

		owner.do("DELETE", "/api/extensions/"+listed, nil).want(t, 200, "delete the listed extension")
		again := ext("201", uma)
		if d, _ := doors.For(s.srv.Deps().Calling).Engine(door); len(d.People) != 0 || d.People[again] {
			t.Errorf("a new extension with the number opens the door: %v", d.People)
		}
		if n := len(owner.do("GET", "/api/doors/"+door, nil).want(t, 200, "door").data()["people"].([]any)); n != 0 {
			t.Errorf("the door still lists %d people", n)
		}
	})
}
