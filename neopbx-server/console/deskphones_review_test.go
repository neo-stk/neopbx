package console

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// TestDeskPhonesReachEveryKindOfSignIn: the list, its search and its
// count, the by-hand values and Show password stay in the department for a
// manager's session and for each kind of API token the manager can make;
// a token that only sees devices reads no password; a phone whose
// extension moves to another department leaves the list of the first.
func TestDeskPhonesReachEveryKindOfSignIn(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServerWith(t, db, nil, nil)
		owner := s.setup()
		sales := s.department(owner, "Sales")
		support := s.department(owner, "Support")
		s.addUser(owner, "mia", sales, "manager")
		owner.stepUp(ownerPassword)
		salesHand := deskDevice(t, owner, sales, "201", "Anna Fischer", "desk_phone")
		supportHand := deskDevice(t, owner, support, "301", "Clara Weber", "desk_phone")
		supportAuto := deskDevice(t, owner, support, "302", "David Becker", "adapter")
		owner.stepUp(ownerPassword)
		owner.do("POST", "/api/phones", map[string]any{"mac": "001565aabb03", "model": "yealink-t54w", "device_id": supportAuto}).want(t, 201, "support phone")

		mia := s.login("mia", "mia-password", "192.0.2.61")
		mia.stepUp("mia-password")
		token := func(body map[string]any, ip string) *client {
			tok := mia.do("POST", "/api/tokens", body).want(t, 201, "token").data()["token"].(string)
			c := s.client(ip)
			c.bearer = tok
			return c
		}
		full := token(map[string]any{"name": "full", "full": true}, "192.0.2.62")
		viewer := token(map[string]any{"name": "viewer", "permissions": []string{"device.view"}}, "192.0.2.63")
		readOnly := token(map[string]any{"name": "ro", "full": true, "read_only": true}, "192.0.2.64")

		for name, c := range map[string]*client{"session": mia, "full token": full, "device.view token": viewer, "read-only token": readOnly} {
			items, total := deskItems(t, c, "")
			if total != 1 || len(items) != 1 || items[0]["device_id"] != salesHand {
				t.Errorf("%s sees %v", name, items)
			}
			for _, q := range []string{"?search=clara", "?search=301", "?search=00:15:65:aa:bb:03", "?search=t54w", "?setup=automatic", "?vendor=yealink"} {
				if items, total := deskItems(t, c, q); total != 0 || len(items) != 0 {
					t.Errorf("%s %s: total %v, %v", name, q, total, items)
				}
			}
			if items, total := deskItems(t, c, "?offset=1"); total != 1 || len(items) != 0 {
				t.Errorf("%s past the end: total %v, %v", name, total, items)
			}
			c.do("GET", "/api/devices/"+supportHand+"/sip", nil).want(t, 404, name+": Support's by-hand values")
			c.do("GET", "/api/devices/"+salesHand+"/sip", nil).want(t, 200, name+": Sales' by-hand values")
			if a := c.do("POST", "/api/devices/"+supportHand+"/password/reveal", nil); a.status != 404 && a.status != 403 {
				t.Errorf("%s: Support's password: %d %s", name, a.status, a.raw)
			}
		}
		if a := viewer.do("POST", "/api/devices/"+salesHand+"/password/reveal", nil); a.status != 403 {
			t.Errorf("a token that only sees devices reads a password: %d %s", a.status, a.raw)
		}
		if a := readOnly.do("POST", "/api/devices/"+salesHand+"/password/reveal", nil); a.status != 403 {
			t.Errorf("a read-only token reads a password: %d %s", a.status, a.raw)
		}
		nobody := s.client("192.0.2.65")
		if a := nobody.do("GET", "/api/desk-phones", nil); a.status != 401 {
			t.Errorf("the list without a sign-in: %d", a.status)
		}
		if a := nobody.do("GET", "/api/devices/"+salesHand+"/sip", nil); a.status != 401 {
			t.Errorf("the by-hand values without a sign-in: %d", a.status)
		}

		// A device added by hand on an extension of another department
		supportExt := owner.do("GET", "/api/devices/"+supportHand, nil).want(t, 200, "device").data()["extension_id"]
		if a := mia.do("POST", "/api/devices", map[string]any{"extension_id": supportExt, "name": "x", "kind": "desk_phone"}); a.status != 404 {
			t.Errorf("a device on Support's extension: %d %s", a.status, a.raw)
		}
		// Switching Support's device to automatic from Sales
		if a := mia.do("POST", "/api/phones", map[string]any{"mac": "001565aabb09", "model": "yealink-t54w", "device_id": supportHand}); a.status != 400 {
			t.Errorf("Support's device provisioned from Sales: %d %s", a.status, a.raw)
		}

		// The extension moves to Support: the phone leaves Sales' list
		salesExt := owner.do("GET", "/api/devices/"+salesHand, nil).want(t, 200, "device").data()["extension_id"].(string)
		owner.do("PATCH", "/api/extensions/"+salesExt, map[string]any{"department_id": support}).want(t, 200, "move")
		if items, total := deskItems(t, mia, ""); total != 0 {
			t.Errorf("after the move Sales sees %v", items)
		}
		mia.do("GET", "/api/devices/"+salesHand+"/sip", nil).want(t, 404, "the moved phone's values")
		mia.do("POST", "/api/devices/"+salesHand+"/password/reveal", nil).want(t, 404, "the moved phone's password")
	})
}

// TestTheSIPPasswordShowsOnlyBehindShowPassword: the password is in the
// answer that made the device and in Show password, in no other answer
// about the device, the list, the phone or the audit log, and every
// showing names who and which device.
func TestTheSIPPasswordShowsOnlyBehindShowPassword(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServerWith(t, db, nil, nil)
		owner := s.setup()
		head := defaultDepartment(t, owner)
		owner.stepUp(ownerPassword)
		ext := owner.do("POST", "/api/extensions", map[string]any{"number": "201", "name": "Anna Fischer", "department_id": head}).want(t, 201, "extension").data()
		made := owner.do("POST", "/api/devices", map[string]any{"extension_id": ext["id"], "name": "Desk phone", "kind": "desk_phone"}).want(t, 201, "device")
		dev := made.data()["id"].(string)
		password := made.data()["sip_password"].(string)
		if len(password) < 20 {
			t.Fatalf("the create answer: %s", made.raw)
		}
		if made.header.Get("Cache-Control") != "no-store" {
			t.Errorf("the create answer may be cached: %q", made.header.Get("Cache-Control"))
		}
		owner.do("PATCH", "/api/provisioning/settings", map[string]any{"base_url": "https://pbx.example/"}).want(t, 200, "settings")
		phone := owner.do("POST", "/api/phones", map[string]any{"mac": "00:15:65:aa:bb:46", "model": "yealink-t54w", "device_id": dev}).
			want(t, 201, "switch").data()["id"].(string)

		for _, path := range []string{"/api/desk-phones", "/api/devices", "/api/devices/" + dev, "/api/devices/" + dev + "/sip",
			"/api/phones", "/api/phones/" + phone, "/api/phones/" + phone + "/config", "/api/phones/" + phone + "/provisioning", "/api/extensions/" + ext["id"].(string),
			"/api/audit-log?limit=100"} {
			a := owner.do("GET", path, nil).want(t, 200, path)
			if strings.Contains(string(a.raw), password) {
				t.Errorf("%s holds the SIP password", path)
			}
		}
		shown := owner.do("POST", "/api/devices/"+dev+"/password/reveal", nil).want(t, 200, "reveal")
		if shown.data()["sip_password"] != password || shown.header.Get("Cache-Control") != "no-store" {
			t.Errorf("reveal: %s %q", shown.raw, shown.header.Get("Cache-Control"))
		}
		var found bool
		for _, it := range owner.do("GET", "/api/audit-log?action=device.password_revealed", nil).want(t, 200, "audit").items() {
			e := it.(map[string]any)
			raw, _ := json.Marshal(e)
			if strings.Contains(string(raw), password) {
				t.Errorf("the audit entry holds the password: %s", raw)
			}
			if e["target_id"] == dev && strings.Contains(string(raw), "olivia") {
				found = true
			}
		}
		if !found {
			t.Error("no audit entry names who showed which device's password")
		}
	})
}
