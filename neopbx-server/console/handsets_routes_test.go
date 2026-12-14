package console

import (
	"context"
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/provisioning"
)

// TestHandsetsStayInTheirBasesDepartment: a manager of Sales puts Sales
// devices on the handsets of a Sales base, steps up first, and gets a new
// URL for the base when a handset's device is replaced; a device of
// Support, a Support base, a slot the base lacks and a base move to
// Support while it has handsets are refused.
func TestHandsetsStayInTheirBasesDepartment(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s, phones := phoneServer(t, db)
		owner := s.setup()
		sales := s.department(owner, "Sales")
		support := s.department(owner, "Support")
		s.addUser(owner, "mia", sales, "manager")
		for _, d := range []provisioning.Device{
			{ID: "1", DepartmentID: deptID(t, sales), Username: "dev-1", Password: "p1", Extension: "201", Enabled: true, Kind: "desk_phone"},
			{ID: "2", DepartmentID: deptID(t, sales), Username: "dev-2", Password: "p2", Extension: "202", Enabled: true, Kind: "desk_phone"},
			{ID: "3", DepartmentID: deptID(t, sales), Username: "dev-3", Password: "p3", Extension: "203", Enabled: true, Kind: "desk_phone"},
			{ID: "4", DepartmentID: deptID(t, sales), Username: "dev-4", Password: "p4", Extension: "204", Enabled: true, Kind: "web"},
			{ID: "8", DepartmentID: deptID(t, support), Username: "dev-8", Password: "p8", Extension: "301", Enabled: true, Kind: "desk_phone"},
			{ID: "9", DepartmentID: deptID(t, support), Username: "dev-9", Password: "p9", Extension: "302", Enabled: true, Kind: "desk_phone"},
		} {
			phones.AddDevice(d)
		}
		owner.stepUp(ownerPassword)
		base := owner.do("POST", "/api/phones", map[string]any{"mac": "00005e005302", "model": "grandstream-dp752", "device_id": "1"}).want(t, 201, "sales base").data()["id"].(string)
		supportBase := owner.do("POST", "/api/phones", map[string]any{"mac": "00005e005303", "model": "grandstream-dp752", "device_id": "8"}).want(t, 201, "support base").data()["id"].(string)
		desk := owner.do("POST", "/api/phones", map[string]any{"mac": "00005e005304", "model": "grandstream-grp2602", "device_id": "3"}).want(t, 201, "desk phone").data()["id"].(string)

		mia := s.login("mia", "mia-password", "192.0.2.60")
		mia.do("PUT", "/api/phones/"+base+"/handsets/2", map[string]any{"device_id": "2"}).want(t, 403, "a handset without a step-up")
		mia.stepUp("mia-password")
		set := mia.do("PUT", "/api/phones/"+base+"/handsets/2", map[string]any{"device_id": "2"}).want(t, 200, "handset 2")
		hs := set.data()["handsets"].([]any)
		if len(hs) != 1 || hs[0].(map[string]any)["slot"] != float64(2) || hs[0].(map[string]any)["extension_number"] != "202" {
			t.Errorf("handsets: %s", set.raw)
		}
		for _, c := range []struct {
			what, path string
			body       map[string]any
			status     int
			code       string
		}{
			{"a device of Support", "/api/phones/" + base + "/handsets/3", map[string]any{"device_id": "8"}, 400, "device_not_found"},
			{"a web caller device", "/api/phones/" + base + "/handsets/3", map[string]any{"device_id": "4"}, 400, "device_kind"},
			{"the base's own device", "/api/phones/" + base + "/handsets/3", map[string]any{"device_id": "1"}, 409, "device_taken"},
			{"a desk phone's device", "/api/phones/" + base + "/handsets/3", map[string]any{"device_id": "3"}, 409, "device_taken"},
			{"handset 1", "/api/phones/" + base + "/handsets/1", map[string]any{"device_id": "3"}, 404, "handset_not_found"},
			{"handset 6 of a five-handset base", "/api/phones/" + base + "/handsets/6", map[string]any{"device_id": "3"}, 404, "handset_not_found"},
			{"a handset of a desk phone", "/api/phones/" + desk + "/handsets/2", map[string]any{"device_id": "2"}, 404, "handset_not_found"},
			{"a handset of a Support base", "/api/phones/" + supportBase + "/handsets/2", map[string]any{"device_id": "2"}, 404, "phone_not_found"},
			{"no device and no new device", "/api/phones/" + base + "/handsets/3", map[string]any{}, 400, "device_choice"},
		} {
			if a := mia.do("PUT", c.path, c.body); a.status != c.status || a.code() != c.code {
				t.Errorf("%s: %d %s", c.what, a.status, a.raw)
			}
		}
		// The owner reaches both departments, but a Support device stays off
		// a Sales base
		if a := owner.do("PUT", "/api/phones/"+base+"/handsets/3", map[string]any{"device_id": "9"}); a.status != 400 || a.code() != "handset_department" {
			t.Errorf("a Support device on a Sales base by the owner: %d %s", a.status, a.raw)
		}
		// Moving the base to Support would leave its handsets behind
		if a := owner.do("PATCH", "/api/phones/"+base, map[string]any{"device_id": "9"}); a.status != 400 || a.code() != "handset_department" {
			t.Errorf("a base with handsets moved to Support: %d %s", a.status, a.raw)
		}

		before, _ := phones.Phone(context.Background(), base)
		mia.do("PUT", "/api/phones/"+base+"/handsets/2", map[string]any{"device_id": "2"}).want(t, 200, "the same device again")
		if again, _ := phones.Phone(context.Background(), base); again.TokenGeneration != before.TokenGeneration {
			t.Error("the same device on its handset gave the base a new URL")
		}
		phones.AddDevice(provisioning.Device{ID: "5", DepartmentID: deptID(t, sales), Username: "dev-5", Password: "p5", Extension: "205", Enabled: true, Kind: "desk_phone"})
		mia.do("PUT", "/api/phones/"+base+"/handsets/2", map[string]any{"device_id": "5"}).want(t, 200, "another device on handset 2")
		if after, _ := phones.Phone(context.Background(), base); after.TokenGeneration != before.TokenGeneration+1 {
			t.Error("another device on a handset kept the base's URL")
		}

		mia.do("DELETE", "/api/phones/"+base+"/handsets/3", nil).want(t, 404, "a handset that has no device")
		gone := mia.do("DELETE", "/api/phones/"+base+"/handsets/2", nil).want(t, 200, "remove handset 2")
		if len(gone.data()["handsets"].([]any)) != 0 {
			t.Errorf("after the removal: %s", gone.raw)
		}
		var actions []string
		rows, err := db.Query(context.Background(), `SELECT action FROM audit_log WHERE action LIKE 'phone.handset%' ORDER BY id`)
		if err != nil {
			t.Fatal(err)
		}
		for rows.Next() {
			var a string
			_ = rows.Scan(&a)
			actions = append(actions, a)
		}
		rows.Close()
		if len(actions) != 8 || actions[6] != "phone.handset_removed" || actions[7] != "phone.handset_resync" {
			t.Errorf("audit log: %v", actions)
		}
	})
}
