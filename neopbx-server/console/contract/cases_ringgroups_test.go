//go:build contract

package contract_test

import (
	"net/url"

	"github.com/neodeskapp/neopbx/neopbx-server/console/contract"
)

// Ring groups, paging groups and intercom. The seed gives Fernhill IT two
// ring groups (600, 601) and a paging group (650). Each turn makes a ring
// group and a paging group with the seeded extension 200, changes, reads
// and deletes them, and reads and sets the intercom settings.
func init() {
	owner := contract.Role("owner")
	contract.Group("ringgroups",
		contract.Case{
			Name: "seed-extension", Path: "/api/extensions", Query: url.Values{"q": {"200"}}, As: owner,
			Capture: map[string]string{"ext200": "data.items[0].id"},
		},
		contract.Case{Name: "ring-groups", Path: "/api/ring-groups", Query: url.Values{"limit": {"2"}}},
		contract.Case{Name: "ring-groups-search", Path: "/api/ring-groups", Query: url.Values{"q": {"support"}}},
		contract.Case{
			Name: "ring-group-create", Method: "POST", Path: "/api/ring-groups",
			Body:    map[string]any{"number": "660", "name": "Contract group", "strategy": "prioritised_hunt", "ring_seconds": 15, "member_ids": []string{"{ext200}"}},
			Capture: map[string]string{"rg": "data.id"},
		},
		contract.Case{
			Name: "ring-group-bad-strategy", Method: "POST", Path: "/api/ring-groups", Roles: contract.Roles("owner"),
			Body:    map[string]any{"number": "661", "name": "Bad", "strategy": "random"},
			BadBody: "strategy is not one of the enum",
		},
		contract.Case{
			Name: "ring-group-number-taken", Method: "POST", Path: "/api/ring-groups", Roles: contract.Roles("owner"),
			Body: map[string]any{"number": "200", "name": "Taken"},
		},
		contract.Case{Name: "ring-group-read", Path: "/api/ring-groups/{rg}"},
		contract.Case{
			Name: "ring-group-update", Method: "PATCH", Path: "/api/ring-groups/{rg}",
			Body: map[string]any{"name": "Contract group 2", "no_answer_destination": map[string]any{"kind": "extension", "id": "{ext200}"}},
		},
		contract.Case{
			Name: "ring-group-loop", Method: "PATCH", Path: "/api/ring-groups/{rg}", Roles: contract.Roles("owner"),
			Body: map[string]any{"no_answer_destination": map[string]any{"kind": "ring_group", "id": "{rg}"}},
		},
		contract.Case{Name: "ring-group-missing", Path: "/api/ring-groups/999999999", Roles: contract.Roles("owner")},
		contract.Case{Name: "ring-group-delete", Method: "DELETE", Path: "/api/ring-groups/{rg}"},
		contract.Case{Name: "ring-group-delete-left", Method: "DELETE", Path: "/api/ring-groups/{rg}", As: owner},

		contract.Case{Name: "paging-groups", Path: "/api/paging-groups", Query: url.Values{"limit": {"2"}}},
		contract.Case{
			Name: "paging-group-create", Method: "POST", Path: "/api/paging-groups",
			Body: map[string]any{"number": "670", "name": "Contract paging", "member_ids": []string{"{ext200}"},
				"senders": "listed", "sender_ids": []string{"{ext200}"}, "max_seconds": 60},
			Capture: map[string]string{"pg": "data.id"},
		},
		contract.Case{
			Name: "paging-group-bad-senders", Method: "POST", Path: "/api/paging-groups", Roles: contract.Roles("owner"),
			Body:    map[string]any{"number": "671", "name": "Bad", "senders": "nobody"},
			BadBody: "senders is not one of the enum",
		},
		contract.Case{Name: "paging-group-read", Path: "/api/paging-groups/{pg}"},
		contract.Case{
			Name: "paging-group-update", Method: "PATCH", Path: "/api/paging-groups/{pg}",
			Body: map[string]any{"senders": "everyone", "include_busy": true},
		},
		contract.Case{Name: "paging-group-delete", Method: "DELETE", Path: "/api/paging-groups/{pg}"},
		contract.Case{Name: "paging-group-delete-left", Method: "DELETE", Path: "/api/paging-groups/{pg}", As: owner},

		contract.Case{Name: "intercom", Path: "/api/intercom/settings"},
		contract.Case{Name: "intercom-set", Method: "PATCH", Path: "/api/intercom/settings", Body: map[string]any{"code": "#8", "scope": "everyone"}},
		contract.Case{
			Name: "intercom-bad-code", Method: "PATCH", Path: "/api/intercom/settings", Roles: contract.Roles("owner"),
			Body: map[string]any{"code": "8"},
		},
		contract.Case{
			Name: "intercom-restore", Method: "PATCH", Path: "/api/intercom/settings", As: owner,
			Body: map[string]any{"code": "*90", "scope": "department"},
		},
	)
}
