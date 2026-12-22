//go:build contract

package contract_test

import (
	"net/url"

	"github.com/neodeskapp/neopbx/neopbx-server/console/contract"
)

// Roles: the catalogue, the built-in roles, and a custom role each turn
// creates, changes and deletes.
func init() {
	contract.Group("roles",
		contract.Case{Name: "permissions", Path: "/api/permissions"},
		contract.Case{Name: "list", Path: "/api/roles"},
		contract.Case{Name: "read-built-in", Path: "/api/roles/manager"},
		contract.Case{Name: "read-missing", Path: "/api/roles/captain", Roles: contract.Roles("owner")},
		contract.Case{Name: "panel-access-built-in", Path: "/api/roles/manager/panel-access"},
		contract.Case{
			Name: "update-built-in", Method: "PATCH", Path: "/api/roles/manager",
			Body: map[string]any{"name": "Team lead"}, Roles: contract.Roles("owner"),
		},
		contract.Case{
			Name: "create-bad-key", Method: "POST", Path: "/api/roles",
			Body:  map[string]any{"key": "Night Shift", "name": "Night shift", "base_role": "user"},
			Roles: contract.Roles("owner"),
		},
		contract.Case{
			Name: "create", Method: "POST", Path: "/api/roles",
			Body: map[string]any{
				"key": "night_shift", "name": "Night shift", "description": "Answers the phones at night",
				"base_role": "receptionist", "permissions": []string{"account.view"},
			},
		},
		contract.Case{Name: "read", Path: "/api/roles/night_shift"},
		contract.Case{
			Name: "update", Method: "PATCH", Path: "/api/roles/night_shift",
			Body: map[string]any{"name": "Night shift desk", "description": "Answers the phones from 22:00"},
		},
		contract.Case{
			Name: "permissions-set", Method: "PUT", Path: "/api/roles/night_shift/permissions",
			Body: map[string]any{"permissions": []string{"account.view", "department.view"}},
		},
		contract.Case{
			Name: "permissions-unknown", Method: "PUT", Path: "/api/roles/night_shift/permissions",
			Body: map[string]any{"permissions": []string{"phone.fly"}}, Roles: contract.Roles("owner"),
		},
		contract.Case{Name: "panel-access", Path: "/api/roles/night_shift/panel-access"},
		contract.Case{
			Name: "panel-access-set", Method: "PUT", Path: "/api/roles/night_shift/panel-access",
			Body: map[string]any{"sections": map[string]any{"users": "read", "departments": "none"}},
		},
		contract.Case{Name: "delete", Method: "DELETE", Path: "/api/roles/night_shift"},
		contract.Case{Name: "delete-left", Method: "DELETE", Path: "/api/roles/night_shift", As: "owner"},
		contract.Case{Name: "list-page", Path: "/api/roles", Query: url.Values{"limit": {"2"}, "offset": {"1"}}},
		contract.Case{Name: "list-page-invalid", Path: "/api/roles", Query: url.Values{"limit": {"0"}}, Roles: contract.Roles("owner")},
	)
}
