package console

import (
	"strings"
	"testing"

	"github.com/neo-stk/neopbx/neopbx-server/console/store"
	"github.com/neo-stk/neopbx/neopbx-server/provisioning"
)

// TestAHandsetsLoginLeavesTheBasesFile: a DP752 base fetches its file
// through the guard with handset 2's login in it; the login is gone at
// the next fetch once the handset's device is turned off, moves to
// another department or the handset is removed. A manager of the other
// department never sees the base, and the base's own manager sees no
// name of the other department through it and can still change the base.
func TestAHandsetsLoginLeavesTheBasesFile(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s, phones := phoneServer(t, db)
		owner := s.setup()
		sales := s.department(owner, "Sales")
		support := s.department(owner, "Support")
		s.addUser(owner, "mia", sales, "manager")
		s.addUser(owner, "sam", support, "manager")
		handset := provisioning.Device{ID: "2", DepartmentID: deptID(t, sales), Username: "dev-2", Password: "sip-pass-2",
			Name: "Carla Weber", Extension: "202", Enabled: true, Kind: "desk_phone"}
		phones.AddDevice(provisioning.Device{ID: "1", DepartmentID: deptID(t, sales), Username: "dev-1", Password: "sip-pass-1",
			Extension: "201", Enabled: true, Kind: "desk_phone"})
		phones.AddDevice(handset)
		owner.stepUp(ownerPassword)
		owner.do("PATCH", "/api/provisioning/settings", map[string]any{"base_url": "https://pbx.example/"}).want(t, 200, "settings")
		base := owner.do("POST", "/api/phones", map[string]any{"mac": "00005e005302", "model": "grandstream-dp752", "device_id": "1"}).want(t, 201, "base").data()["id"].(string)

		mia := s.login("mia", "mia-password", "192.0.2.60")
		mia.stepUp("mia-password")
		mia.do("PUT", "/api/phones/"+base+"/handsets/2", map[string]any{"device_id": "2"}).want(t, 200, "handset 2")
		url := owner.do("GET", "/api/phones/"+base+"/provisioning", nil).want(t, 200, "provisioning").data()["url"].(string)
		path := strings.TrimPrefix(url, "https://pbx.example")

		fetch := func(what string) string {
			t.Helper()
			ph := s.client("198.51.100.20")
			ph.https = true
			ph.headers["User-Agent"] = "Grandstream DP752 1.0.21.33 00:00:5E:00:53:02"
			got := ph.send("GET", path+"cfg00005e005302.xml", nil, "")
			if got.status != 200 {
				t.Fatalf("%s: the base's file: %d %s", what, got.status, got.raw)
			}
			return string(got.raw)
		}
		if f := fetch("assigned"); !strings.Contains(f, "sip-pass-2") || !strings.Contains(f, "sip-pass-1") {
			t.Fatalf("the base's file lacks a login: %s", f)
		}
		// The wrong MAC address in the user agent is refused
		wrong := s.client("198.51.100.20")
		wrong.https = true
		wrong.headers["User-Agent"] = "Grandstream DP752 1.0.21.33 00:00:5E:00:53:09"
		if got := wrong.send("GET", path+"cfg00005e005302.xml", nil, ""); got.status == 200 || strings.Contains(string(got.raw), "sip-pass") {
			t.Errorf("another MAC address: %d", got.status)
		}

		// Support's manager neither finds the base nor lists it
		sam := s.login("sam", "sam-password", "192.0.2.61")
		sam.do("GET", "/api/phones/"+base, nil).want(t, 404, "a Sales base for Support")
		sam.do("GET", "/api/phones/"+base+"/config", nil).want(t, 404, "a Sales base's preview for Support")
		if list := sam.do("GET", "/api/phones", nil).want(t, 200, "list").items(); len(list) != 0 {
			t.Errorf("Support lists %v", list)
		}
		// The preview hides the handset's password like the base's
		if cfg := mia.do("GET", "/api/phones/"+base+"/config", nil).want(t, 200, "preview"); strings.Contains(string(cfg.raw), "sip-pass") {
			t.Errorf("the preview shows a password: %s", cfg.raw)
		}

		handset.Enabled = false
		phones.AddDevice(handset)
		if f := fetch("turned off"); strings.Contains(f, "sip-pass-2") || strings.Contains(f, "dev-2") {
			t.Error("a turned-off handset device stays in the base's file")
		}

		// The extension moves to Support: its login leaves the file, and
		// Sales sees nothing of Support's extension through the base
		handset.Enabled, handset.DepartmentID = true, deptID(t, support)
		phones.AddDevice(handset)
		if f := fetch("moved"); strings.Contains(f, "sip-pass-2") || strings.Contains(f, "dev-2") {
			t.Error("a handset device of another department stays in the base's file")
		}
		got := mia.do("GET", "/api/phones/"+base, nil).want(t, 200, "the base after the move")
		if strings.Contains(string(got.raw), "Carla Weber") || strings.Contains(string(got.raw), `"extension_number":"202"`) || strings.Contains(string(got.raw), `"device_id":"2"`) {
			t.Errorf("Sales sees Support's extension through the base: %s", got.raw)
		}
		// The base stays editable while the stray handset is on it
		mia.do("PATCH", "/api/phones/"+base, map[string]any{"settings": map[string]any{"voicemail_number": "*97"}}).want(t, 200, "a change of the base")

		mia.do("DELETE", "/api/phones/"+base+"/handsets/2", nil).want(t, 200, "remove the stray handset")
		handset.DepartmentID = deptID(t, sales)
		phones.AddDevice(handset)
		if f := fetch("removed"); strings.Contains(f, "sip-pass-2") {
			t.Error("a removed handset's login stays in the base's file")
		}
	})
}

// TestAHandsetsDeviceIsPartOfItsBase: the device of a DECT handset is no
// desk phone set up by hand in the list of desk phones, and its SIP page
// names the base it is on.
func TestAHandsetsDeviceIsPartOfItsBase(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServerWith(t, db, nil, nil)
		owner := s.setup()
		head := defaultDepartment(t, owner)
		owner.stepUp(ownerPassword)
		baseDevice := deskDevice(t, owner, head, "201", "Anna Fischer", "desk_phone")
		handset := deskDevice(t, owner, head, "202", "Carla Weber", "desk_phone")
		base := owner.do("POST", "/api/phones", map[string]any{"mac": "00005e005302", "model": "grandstream-dp752", "device_id": baseDevice}).
			want(t, 201, "base").data()["id"].(string)
		owner.do("PUT", "/api/phones/"+base+"/handsets/2", map[string]any{"device_id": handset}).want(t, 200, "handset 2")

		items, total := deskItems(t, owner, "")
		if total != 1 || len(items) != 1 || items[0]["phone_id"] != base {
			t.Errorf("the desk phones with a DECT base: %v", items)
		}
		if manual, _ := deskItems(t, owner, "?setup=manual"); len(manual) != 0 {
			t.Errorf("a handset's device is set up by hand: %v", manual)
		}
		if d := owner.do("GET", "/api/devices/"+handset+"/sip", nil).want(t, 200, "the handset's SIP page").data(); d["phone_id"] != base {
			t.Errorf("the handset's device does not name its base: %v", d)
		}
	})
}
