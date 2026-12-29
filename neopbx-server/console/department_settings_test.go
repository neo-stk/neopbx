package console

import (
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/auth"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

func TestCompanySettingsNeedServerWideDepartmentEdit(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		server := newServer(t, db, nil)
		owner := server.setup()
		checkSettings := func(result answer, allowed bool) {
			t.Helper()
			if got := result.data()["can_edit_company_settings"]; got != allowed {
				t.Errorf("can_edit_company_settings = %v, want %v", got, allowed)
			}
		}
		sales := server.department(owner, "Sales")
		support := server.department(owner, "Support")
		receptionist, _ := auth.BuiltIn(auth.RoleReceptionist)
		owner.do("POST", "/api/roles", map[string]any{"key": "reader", "name": "Reader", "base_role": "receptionist", "permissions": receptionist.Defaults}).want(t, 201, "reader")
		server.addUser(owner, "manager", sales, "reader")
		manager := server.login("manager", "manager-password", "192.0.2.34")
		checkSettings(manager.do("GET", "/api/departments/"+sales, nil).want(t, 200, "view without edit"), false)
		manager.do("GET", "/api/departments/"+support, nil).want(t, 404, "other department")
		groups := []struct{ user, own, other, prefix string }{
			{"sales", sales, support, "2"}, {"support", support, sales, "3"},
		}
		for _, group := range groups {
			server.addUser(owner, group.user, group.own, "group_admin")
			admin := server.login(group.user, group.user+"-password", "192.0.2.33")
			settings := map[string]any{"number_range_start": group.prefix + "00", "number_range_end": group.prefix + "99", "published": true}
			admin.do("PATCH", "/api/departments/"+group.other, settings).want(t, 404, "other department")
			checkSettings(admin.do("GET", "/api/departments/"+group.own, nil).want(t, 200, "own department"), true)
			checkSettings(admin.do("PATCH", "/api/departments/"+group.own, settings).want(t, 200, "own department"), true)
		}
		owner.stepUp(ownerPassword)
		owner.do("PATCH", "/api/settings/accounts", map[string]any{"multi_company": true}).want(t, 200, "companies")
		for _, group := range groups {
			admin := server.login(group.user, group.user+"-password", "192.0.2.33")
			path := "/api/departments/" + group.own
			settings := map[string]any{"number_range_start": group.prefix + "10", "number_range_end": group.prefix + "90", "published": false}
			admin.do("PATCH", "/api/departments/"+group.other, settings).want(t, 404, "other company")
			checkSettings(owner.do("PATCH", path, settings).want(t, 200, "host sets company settings"), true)
			checkSettings(owner.do("GET", path, nil).want(t, 200, "host reads company"), true)
			checkSettings(admin.do("GET", path, nil).want(t, 200, "group reads company"), false)
			settings["name"] = group.user + " team"
			settings["language"] = "de"
			settings["time_zone"] = "Europe/Berlin"
			checkSettings(admin.do("PATCH", path, settings).want(t, 200, "save profile with unchanged company settings"), false)
			for _, change := range []map[string]any{
				{"number_range_start": group.prefix + "00"}, {"number_range_end": group.prefix + "99"},
				{"number_range_start": "", "number_range_end": ""}, {"published": true, "name": "Rejected"},
			} {
				result := admin.do("PATCH", path, change)
				if result.status != 403 || result.code() != "company_settings_admin_only" || result.body["error"] != "Only a server administrator can change a company's number range and publication." {
					t.Errorf("company update %v: %s", change, result.raw)
				}
			}
			current := owner.do("GET", path, nil).want(t, 200, "company").data()
			for field, want := range settings {
				if current[field] != want {
					t.Errorf("%s: got %v, want %v", field, current[field], want)
				}
			}
			// Hiding the number on outside calls is the company's own
			// preference: its administrator changes it (P161 (3)).
			if got := admin.do("PATCH", path, map[string]any{"hide_number": true}).want(t, 200, "group admin hides the number").data()["hide_number"]; got != true {
				t.Errorf("hide_number after the group admin's change: %v", got)
			}
			admin.do("PATCH", path, map[string]any{"hide_number": false}).want(t, 200, "group admin shows the number")
		}
	})
}

// Video calls between colleagues are on for a new department and its own
// administrator switches them, also in multi-company mode (#396).
func TestADepartmentsVideoCallsAreOnUntilItsAdministratorSwitchesThemOff(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		server := newServer(t, db, nil)
		owner := server.setup()
		owner.stepUp(ownerPassword)
		owner.do("PATCH", "/api/settings/accounts", map[string]any{"multi_company": true}).want(t, 200, "companies")
		sales := server.department(owner, "Sales")
		if got := owner.do("GET", "/api/departments/"+sales, nil).want(t, 200, "read").data()["video_calls"]; got != true {
			t.Fatalf("a new department's video_calls is %v, want true", got)
		}
		server.addUser(owner, "gina", sales, "group_admin")
		gina := server.login("gina", "gina-password", "192.0.2.35")
		if got := gina.do("PATCH", "/api/departments/"+sales, map[string]any{"video_calls": false}).want(t, 200, "switch off").
			data()["video_calls"]; got != false {
			t.Fatalf("after switching off video_calls is %v", got)
		}
		if got := owner.do("GET", "/api/departments/"+sales, nil).want(t, 200, "read again").data()["video_calls"]; got != false {
			t.Errorf("the switch did not stay off: %v", got)
		}
		created := owner.do("POST", "/api/departments", map[string]any{"name": "Support", "video_calls": false}).want(t, 201, "create off")
		if got := created.data()["video_calls"]; got != false {
			t.Errorf("a department made with video_calls false has %v", got)
		}
	})
}
