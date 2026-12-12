package console

import (
	"strings"
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/provisioning"
)

// TestABaseSetUpByHandShowsItsHandsetsLogins (#1121): the provisioning
// answer of a DECT base lists the login of every handset its file would
// carry, after the same step-up as the base's own, with the device whose
// password Show password asks for and no password (decision P91); a desk
// phone lists none, and a turned-off device none either.
func TestABaseSetUpByHandShowsItsHandsetsLogins(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s, phones := phoneServer(t, db)
		owner := s.setup()
		sales := s.department(owner, "Sales")
		for _, d := range []provisioning.Device{
			{ID: "1", DepartmentID: deptID(t, sales), Username: "dev-1", Password: "p1", Extension: "201", Enabled: true, Kind: "desk_phone"},
			{ID: "2", DepartmentID: deptID(t, sales), Username: "dev-2", Password: "p2-secret", Extension: "202", Enabled: true, Kind: "desk_phone"},
			{ID: "3", DepartmentID: deptID(t, sales), Username: "dev-3", Password: "p3-secret", Extension: "203", Enabled: true, Kind: "desk_phone"},
			{ID: "4", DepartmentID: deptID(t, sales), Username: "dev-4", Password: "p4", Extension: "204", Enabled: true, Kind: "desk_phone"},
		} {
			phones.AddDevice(d)
		}
		owner.stepUp(ownerPassword)
		owner.do("PATCH", "/api/provisioning/settings", map[string]any{"base_url": "https://pbx.example.com"}).want(t, 200, "base url")
		base := owner.do("POST", "/api/phones", map[string]any{"mac": "00005e005302", "model": "grandstream-dp752", "device_id": "1"}).want(t, 201, "base").data()["id"].(string)
		desk := owner.do("POST", "/api/phones", map[string]any{"mac": "00005e005304", "model": "grandstream-grp2602", "device_id": "4"}).want(t, 201, "desk").data()["id"].(string)
		owner.do("PUT", "/api/phones/"+base+"/handsets/2", map[string]any{"device_id": "2"}).want(t, 200, "handset 2")
		owner.do("PUT", "/api/phones/"+base+"/handsets/3", map[string]any{"device_id": "3"}).want(t, 200, "handset 3")
		// Handset 3's device is turned off: it has no line in the file
		phones.AddDevice(provisioning.Device{ID: "3", DepartmentID: deptID(t, sales), Username: "dev-3", Password: "p3-secret", Extension: "203", Enabled: false, Kind: "desk_phone"})

		a := owner.do("GET", "/api/phones/"+base+"/provisioning", nil).want(t, 200, "the base's provisioning")
		manual := a.data()["manual"].(map[string]any)
		hs := manual["handsets"].([]any)
		if len(hs) != 1 {
			t.Fatalf("handsets: %s", a.raw)
		}
		h := hs[0].(map[string]any)
		if h["slot"] != float64(2) || h["user"] != "dev-2" || h["device_id"] != "2" || h["extension_number"] != "202" {
			t.Fatalf("handset 2: %v", h)
		}
		for _, p := range []string{"p1", "p2-secret", "p3-secret"} {
			if strings.Contains(string(a.raw), `"`+p+`"`) {
				t.Errorf("a password is in the answer: %s", p)
			}
		}
		if got := owner.do("GET", "/api/phones/"+desk+"/provisioning", nil).want(t, 200, "desk").data()["manual"].(map[string]any)["handsets"].([]any); len(got) != 0 {
			t.Errorf("a desk phone lists handsets: %v", got)
		}
		// Without a step-up the handsets' logins stay hidden as the base's
		s.addUser(owner, "mia", sales, "manager")
		mia := s.login("mia", "mia-password", "192.0.2.62")
		if a := mia.do("GET", "/api/phones/"+base+"/provisioning", nil); a.status != 403 || strings.Contains(string(a.raw), "p2-secret") {
			t.Errorf("without a step-up: %d %s", a.status, a.raw)
		}
	})
}
