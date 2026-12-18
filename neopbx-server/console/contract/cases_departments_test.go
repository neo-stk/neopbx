//go:build contract

package contract_test

import (
	"net/url"

	"github.com/neodeskapp/neopbx/neopbx-server/console/contract"
)

// Departments: each role's turn creates one, changes it, puts e2e_user in
// it and takes them out, and deletes it.
func init() {
	contract.Group("departments",
		contract.Case{Name: "list", Path: "/api/departments"},
		contract.Case{Name: "list-page", Path: "/api/departments", Query: url.Values{"limit": {"2"}, "offset": {"1"}}, Roles: contract.Roles("owner")},
		contract.Case{
			Name: "member-to-be", Path: "/api/users", Query: url.Values{"q": {"e2e_user"}}, As: "owner",
			Capture: map[string]string{"member": "data.items[0].id"},
		},
		contract.Case{
			Name: "create-without-name", Method: "POST", Path: "/api/departments",
			Body: map[string]any{"language": "de"}, BadBody: "name is required", Roles: contract.Roles("owner"),
		},
		contract.Case{
			Name: "create", Method: "POST", Path: "/api/departments",
			Body:    map[string]any{"name": "Night desk", "language": "de", "time_zone": "Europe/Berlin"},
			Capture: map[string]string{"department": "data.id"},
		},
		contract.Case{
			Name: "create-taken", Method: "POST", Path: "/api/departments",
			Body: map[string]any{"name": "Night desk"}, Roles: contract.Roles("owner"),
		},
		contract.Case{Name: "read", Path: "/api/departments/{department}"},
		contract.Case{
			Name: "update", Method: "PATCH", Path: "/api/departments/{department}",
			Body: map[string]any{"name": "Night desk Berlin", "number_range_start": "700", "number_range_end": "799"},
		},
		contract.Case{
			Name: "update-range-backwards", Method: "PATCH", Path: "/api/departments/{department}",
			Body: map[string]any{"number_range_start": "799", "number_range_end": "700"}, Roles: contract.Roles("owner"),
		},
		contract.Case{
			Name: "member-set", Method: "PUT", Path: "/api/departments/{department}/members/{member}",
			Body: map[string]any{"role": "receptionist"},
		},
		contract.Case{Name: "members", Path: "/api/departments/{department}/members"},
		contract.Case{Name: "delete-with-members", Method: "DELETE", Path: "/api/departments/{department}", Roles: contract.Roles("owner")},
		// The answer repeats the path's ids, which can share a number and
		// then read back as the other capture (#2224)
		contract.Case{Name: "member-removed", Method: "DELETE", Path: "/api/departments/{department}/members/{member}",
			Volatile: []string{"data.user_id", "data.department_id"}},
		contract.Case{Name: "delete", Method: "DELETE", Path: "/api/departments/{department}"},
		contract.Case{Name: "read-deleted", Path: "/api/departments/{department}", Roles: contract.Roles("owner")},
		contract.Case{Name: "member-left", Method: "DELETE", Path: "/api/departments/{department}/members/{member}", As: "owner"},
		contract.Case{Name: "delete-left", Method: "DELETE", Path: "/api/departments/{department}", As: "owner"},
	)
}

func departmentScopeCases(prefix, team, language string, roles []contract.Role) []contract.Case {
	path := "/api/departments/{" + team + "_department}"
	return []contract.Case{
		{Name: prefix + "read-department", Path: path, Roles: roles},
		{
			Name: prefix + "update-department", Method: "PATCH", Path: path, Roles: contract.Roles("group_admin"),
			Body: map[string]any{"language": language},
		},
	}
}
