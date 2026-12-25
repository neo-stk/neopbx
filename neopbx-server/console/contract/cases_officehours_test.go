//go:build contract

package contract_test

import (
	"net/url"

	"github.com/neodeskapp/neopbx/neopbx-server/console/contract"
)

// Office hours. The seed gives Fernhill IT its office hours with the
// Berlin holidays. Each turn adds office hours, reads them with their
// holidays, closes them by hand, opens them again and deletes them. The
// state now depends on the clock, so it is not compared.
func init() {
	owner := contract.Role("owner")
	state := []string{"data.state", "data.items[*].state"}
	weekdays := []any{}
	for _, d := range []string{"monday", "tuesday", "wednesday", "thursday", "friday"} {
		weekdays = append(weekdays, map[string]any{"day": d, "start": "08:00", "end": "17:00"})
	}
	contract.Group("officehours",
		contract.Case{Name: "list", Path: "/api/schedules", Query: url.Values{"limit": {"5"}}, Volatile: state},
		contract.Case{Name: "holiday-sets", Path: "/api/holiday-sets", Query: url.Values{"country": {"DE"}, "limit": {"3"}}},
		contract.Case{Name: "holiday-set", Path: "/api/holiday-sets/de-by", Query: url.Values{"year": {"2027"}}},
		contract.Case{Name: "holiday-set-missing", Path: "/api/holiday-sets/xx", Roles: contract.Roles("owner")},
		contract.Case{
			Name: "create", Method: "POST", Path: "/api/schedules",
			Body: map[string]any{"name": "Contract hours", "time_zone": "Europe/Berlin", "code": "9", "hours": weekdays,
				"breaks":       []any{map[string]any{"day": "monday", "start": "12:00", "end": "12:30"}},
				"holidays":     []any{map[string]any{"name": "Company outing", "date": "2027-06-09", "end_date": "", "yearly": false}},
				"holiday_sets": []string{"de", "de-be"},
				"open_days": []any{map[string]any{"name": "Advent Saturday", "date": "2027-12-18", "end_date": "", "yearly": true,
					"hours": []any{map[string]any{"start": "09:00", "end": "14:00"}}}}},
			Capture: map[string]string{"schedule": "data.id"}, Volatile: state,
		},
		contract.Case{
			Name: "create-bad-range", Method: "POST", Path: "/api/schedules", Roles: contract.Roles("owner"),
			Body: map[string]any{"name": "Bad", "hours": []any{map[string]any{"day": "monday", "start": "17:00", "end": "08:00"}}},
		},
		contract.Case{
			Name: "create-unknown-set", Method: "POST", Path: "/api/schedules", Roles: contract.Roles("owner"),
			Body: map[string]any{"name": "Bad", "holiday_sets": []string{"de-xx"}},
		},
		contract.Case{
			Name: "create-open-days-meet", Method: "POST", Path: "/api/schedules", Roles: contract.Roles("owner"),
			Body: map[string]any{"name": "Bad", "open_days": []any{
				map[string]any{"name": "Advent Saturday", "date": "2027-12-18", "end_date": "", "yearly": false,
					"hours": []any{map[string]any{"start": "09:00", "end": "14:00"}}},
				map[string]any{"name": "Inventory", "date": "2027-12-17", "end_date": "2027-12-19", "yearly": false,
					"hours": []any{map[string]any{"start": "10:00", "end": "12:00"}}}}},
		},
		contract.Case{Name: "read", Path: "/api/schedules/{schedule}", Volatile: state},
		contract.Case{Name: "holidays", Path: "/api/schedules/{schedule}/holidays", Query: url.Values{"year": {"2027"}}},
		contract.Case{
			Name: "update", Method: "PATCH", Path: "/api/schedules/{schedule}", Volatile: state,
			Body: map[string]any{"name": "Contract hours 2", "holiday_sets": []string{"de", "de-by"}},
		},
		contract.Case{
			Name: "override", Method: "PUT", Path: "/api/schedules/{schedule}/override",
			Body: map[string]any{"state": "closed", "until": nil}, Volatile: append(state, "data.override.set_at"),
		},
		contract.Case{
			Name: "override-bad-state", Method: "PUT", Path: "/api/schedules/{schedule}/override", Roles: contract.Roles("owner"),
			Body: map[string]any{"state": "lunch"}, BadBody: "a state that is none",
		},
		contract.Case{Name: "override-clear", Method: "DELETE", Path: "/api/schedules/{schedule}/override", Volatile: state},
		// A seeded DID follows the office hours: outside them its calls go
		// to extension 200. While it does, they cannot be deleted.
		contract.Case{
			Name: "seed-did", Path: "/api/dids", Query: url.Values{"limit": {"1"}}, As: owner,
			Capture: map[string]string{"did": "data.items[0].id"},
		},
		contract.Case{
			Name: "seed-extension", Path: "/api/extensions", Query: url.Values{"q": {"200"}}, As: owner,
			Capture: map[string]string{"ext200": "data.items[0].id"},
		},
		contract.Case{
			Name: "did-follows", Method: "PATCH", Path: "/api/dids/{did}",
			Body: map[string]any{"schedule_id": "{schedule}", "closed_destination": map[string]any{"kind": "extension", "id": "{ext200}"}},
		},
		contract.Case{
			Name: "did-closed-without-hours", Method: "PATCH", Path: "/api/dids/{did}", Roles: contract.Roles("owner"),
			Body: map[string]any{"schedule_id": "", "closed_destination": map[string]any{"kind": "extension", "id": "{ext200}"}},
		},
		contract.Case{Name: "delete-in-use", Method: "DELETE", Path: "/api/schedules/{schedule}", Roles: contract.Roles("owner")},
		contract.Case{Name: "did-back", Method: "PATCH", Path: "/api/dids/{did}", Body: map[string]any{"schedule_id": ""}, As: owner},
		contract.Case{Name: "delete", Method: "DELETE", Path: "/api/schedules/{schedule}"},
		contract.Case{Name: "delete-left", Method: "DELETE", Path: "/api/schedules/{schedule}", As: owner},
		contract.Case{Name: "missing", Path: "/api/schedules/999999999", Roles: contract.Roles("owner")},
	)
}
