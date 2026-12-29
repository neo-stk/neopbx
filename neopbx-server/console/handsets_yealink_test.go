package console

import (
	"strings"
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/provisioning"
)

// TestAW70BBaseGivesEachHandsetItsOwnAccount: a Yealink W70B base on
// extension 201, extension 202 on handset 2 through the handset route;
// the base fetches its files, and handset 2 rings on and calls out with
// account 2, which holds 202's login, while handsets without an
// extension get no account.
func TestAW70BBaseGivesEachHandsetItsOwnAccount(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s, phones := phoneServer(t, db)
		owner := s.setup()
		head := defaultDepartment(t, owner)
		for _, d := range []provisioning.Device{
			{ID: "1", DepartmentID: deptID(t, head), Username: "dev-1", Password: "pw-1", Name: "Anna Fischer", Extension: "201", Enabled: true, Kind: "desk_phone"},
			{ID: "2", DepartmentID: deptID(t, head), Username: "dev-2", Password: "pw-2", Name: "Lager", Extension: "202", Enabled: true, Kind: "desk_phone"},
		} {
			phones.AddDevice(d)
		}
		owner.stepUp(ownerPassword)
		base := owner.do("POST", "/api/phones", map[string]any{"mac": "00:15:65:aa:bb:70", "model": "yealink-w70b", "device_id": "1"}).
			want(t, 201, "the W70B base").data()["id"].(string)
		owner.do("PUT", "/api/phones/"+base+"/handsets/2", map[string]any{"device_id": "2"}).want(t, 200, "handset 2")
		owner.do("PUT", "/api/phones/"+base+"/handsets/11", map[string]any{"device_id": "2"}).want(t, 404, "handset 11 of a ten-handset base")
		owner.do("PATCH", "/api/provisioning/settings", map[string]any{"base_url": "https://pbx.example/"}).want(t, 200, "settings")
		url := owner.do("GET", "/api/phones/"+base+"/provisioning", nil).want(t, 200, "provisioning").data()["url"].(string)
		path := strings.TrimPrefix(url, "https://pbx.example")

		ph := s.client("198.51.100.70")
		ph.https = true
		ph.headers["User-Agent"] = "Yealink W70B 146.85.0.20 00:15:65:aa:bb:70"
		common := ph.send("GET", path+"y000000000146.cfg", nil, "")
		file := ph.send("GET", path+"001565aabb70.cfg", nil, "")
		if common.status != 200 || file.status != 200 {
			t.Fatalf("the base's files: %d %d", common.status, file.status)
		}
		for _, want := range []string{"account.1.user_name = dev-1", "account.2.user_name = dev-2", "account.2.password = pw-2", "account.3.enable = 0"} {
			if !strings.Contains(string(file.raw), want) {
				t.Errorf("the MAC file lacks %q:\n%s", want, file.raw)
			}
		}
		for _, want := range []string{"handset.2.incoming_lines = 2", "handset.2.dial_out_default_line = 2", "handset.3.name = \n"} {
			if !strings.Contains(string(common.raw), want) {
				t.Errorf("the common file lacks %q:\n%s", want, common.raw)
			}
		}
		if strings.Contains(string(file.raw), ".auto_answer = ") || strings.Contains(string(common.raw), "\nlang.gui = ") {
			t.Error("the base's files hold settings a W70B does not have")
		}

		// Handset 2 taken away: the base's next file switches account 2 off
		// and empties its login, which the base would otherwise keep
		owner.do("DELETE", "/api/phones/"+base+"/handsets/2", nil).want(t, 200, "remove handset 2")
		common = ph.send("GET", path+"y000000000146.cfg", nil, "")
		file = ph.send("GET", path+"001565aabb70.cfg", nil, "")
		if common.status != 200 || file.status != 200 {
			t.Fatalf("the base's files after the removal: %d %d", common.status, file.status)
		}
		for _, want := range []string{"account.1.user_name = dev-1", "account.2.enable = 0", "account.2.user_name = %NULL%\n", "account.2.password = %NULL%\n"} {
			if !strings.Contains(string(file.raw), want) {
				t.Errorf("after the removal the MAC file lacks %q:\n%s", want, file.raw)
			}
		}
		if strings.Contains(string(file.raw), "dev-2") || strings.Contains(string(file.raw), "pw-2") || !strings.Contains(string(common.raw), "handset.2.name = \n") {
			t.Errorf("the removed handset keeps 202's login or name:\n%s\n%s", file.raw, common.raw)
		}
	})
}
