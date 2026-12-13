package console

import (
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

func TestCompanySettingsNeedServerWideDepartmentEdit(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		server := newServer(t, db, nil)
		owner := server.setup()
		sales := server.department(owner, "Sales")
		support := server.department(owner, "Support")
		groups := []struct{ user, own, other, prefix string }{
			{"sales", sales, support, "2"}, {"support", support, sales, "3"},
		}
		for _, group := range groups {
			server.addUser(owner, group.user, group.own, "group_admin")
			admin := server.login(group.user, group.user+"-password", "192.0.2.33")
			settings := map[string]any{"number_range_start": group.prefix + "00", "number_range_end": group.prefix + "99", "published": true}
			admin.do("PATCH", "/api/departments/"+group.other, settings).want(t, 404, "other department")
			admin.do("PATCH", "/api/departments/"+group.own, settings).want(t, 200, "own department")
		}
		owner.stepUp(ownerPassword)
		owner.do("PATCH", "/api/settings/accounts", map[string]any{"multi_company": true}).want(t, 200, "companies")
		for _, group := range groups {
			admin := server.login(group.user, group.user+"-password", "192.0.2.33")
			path := "/api/departments/" + group.own
			settings := map[string]any{"number_range_start": group.prefix + "10", "number_range_end": group.prefix + "90", "published": false}
			admin.do("PATCH", "/api/departments/"+group.other, settings).want(t, 404, "other company")
			owner.do("PATCH", path, settings).want(t, 200, "host sets company settings")
			settings["name"] = group.user + " team"
			settings["language"] = "de"
			settings["time_zone"] = "Europe/Berlin"
			admin.do("PATCH", path, settings).want(t, 200, "save profile with unchanged company settings")
			for _, change := range []map[string]any{
				{"number_range_start": group.prefix + "00"}, {"number_range_end": group.prefix + "99"},
				{"number_range_start": "", "number_range_end": ""}, {"published": true, "name": "Rejected"},
			} {
				if result := admin.do("PATCH", path, change); result.status != 403 {
					t.Errorf("company update %v: got %d, want 403", change, result.status)
				}
			}
			current := owner.do("GET", path, nil).want(t, 200, "company").data()
			for field, want := range settings {
				if current[field] != want {
					t.Errorf("%s: got %v, want %v", field, current[field], want)
				}
			}
		}
	})
}
