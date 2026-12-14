//go:build contract

package contract_test

import (
	"net/url"

	"github.com/neodeskapp/neopbx/neopbx-server/console/contract"
)

// Call flows. The seed gives Fernhill IT its order line on 680. Each turn
// adds a flow on 880 from the ready-made menu, saves its draft back,
// publishes it, tests it with a caller who presses 1, publishes again,
// rolls back, keeps and removes a secret, and deletes the flow.
func init() {
	owner := contract.Role("owner")
	minimal := map[string]any{"format": "neopbx.call_flow", "version": 1, "time_zone": "", "language": "", "variables": []any{},
		"nodes": []any{
			map[string]any{"id": "start", "type": "start", "label": "", "x": 0, "y": 0, "config": map[string]any{}},
			map[string]any{"id": "bye", "type": "disconnect", "label": "", "x": 0, "y": 160,
				"config": map[string]any{"prompts": []any{map[string]any{"prompt": "general.goodbye"}}}},
		},
		"edges":  []any{map[string]any{"from": "start", "port": "next", "to": "bye"}},
		"limits": map[string]any{"max_steps": 0, "max_seconds": 0, "max_requests": 0, "max_mails": 0, "max_calls": 0}, "fallback": nil}
	contract.Group("callflows",
		contract.Case{Name: "list", Path: "/api/call-flows", Query: url.Values{"limit": {"5"}}},
		contract.Case{Name: "search", Path: "/api/call-flows", Query: url.Values{"q": {"order"}}},
		contract.Case{Name: "components", Path: "/api/call-flows/components"},
		contract.Case{Name: "schema", Path: "/api/call-flows/schema"},
		contract.Case{Name: "templates", Path: "/api/call-flows/templates"},
		contract.Case{
			Name: "check", Method: "POST", Path: "/api/call-flows/check",
			Body: map[string]any{"document": map[string]any{"format": "neopbx.call_flow", "version": 1, "time_zone": "", "language": "",
				"variables": []any{}, "nodes": []any{
					map[string]any{"id": "start", "type": "start", "label": "", "x": 0, "y": 0, "config": map[string]any{}}},
				"edges": []any{}, "fallback": nil,
				"limits": map[string]any{"max_steps": 0, "max_seconds": 0, "max_requests": 0, "max_mails": 0, "max_calls": 0}}},
		},
		contract.Case{
			Name: "create", Method: "POST", Path: "/api/call-flows",
			Body:    map[string]any{"number": "880", "name": "Contract flow", "description": "Made by the contract suite", "template": "menu"},
			Capture: map[string]string{"flow": "data.id"},
		},
		contract.Case{
			Name: "create-number-taken", Method: "POST", Path: "/api/call-flows", Roles: contract.Roles("owner"),
			Body: map[string]any{"number": "200", "name": "Twin"},
		},
		contract.Case{
			Name: "create-from-document", Method: "POST", Path: "/api/call-flows", Roles: contract.Roles("owner"),
			Body:    map[string]any{"number": "881", "name": "Imported", "document": minimal},
			Capture: map[string]string{"imported": "data.id"},
		},
		contract.Case{Name: "delete-imported", Method: "DELETE", Path: "/api/call-flows/{imported}", As: owner, Roles: contract.Roles("owner")},
		contract.Case{Name: "read", Path: "/api/call-flows/{flow}"},
		contract.Case{
			Name: "update", Method: "PATCH", Path: "/api/call-flows/{flow}",
			Body: map[string]any{"name": "Contract flow 2"},
		},
		contract.Case{
			Name: "save-draft", Method: "PUT", Path: "/api/call-flows/{flow}/draft",
			Body: map[string]any{"document": minimal},
		},
		contract.Case{
			Name: "save-draft-broken", Method: "PUT", Path: "/api/call-flows/{flow}/draft", Roles: contract.Roles("owner"),
			Body: map[string]any{"document": map[string]any{"format": "neopbx.call_flow", "nodes": "none"}}, BadBody: "nodes is no list",
		},
		contract.Case{
			Name: "publish", Method: "POST", Path: "/api/call-flows/{flow}/publish",
			Body: map[string]any{"note": "First version"},
		},
		contract.Case{
			Name: "test", Method: "POST", Path: "/api/call-flows/{flow}/test",
			Body:     map[string]any{"source": "published", "script": map[string]any{"inputs": []any{}, "start_at": "2027-03-03T10:00:00Z"}},
			Volatile: []string{"data.duration_ms"},
		},
		contract.Case{
			Name: "test-bad-script", Method: "POST", Path: "/api/call-flows/{flow}/test", Roles: contract.Roles("owner"),
			Body: map[string]any{"script": map[string]any{"inputs": []any{"12x"}}},
		},
		contract.Case{Name: "publish-again", Method: "POST", Path: "/api/call-flows/{flow}/publish"},
		contract.Case{Name: "versions", Path: "/api/call-flows/{flow}/versions"},
		contract.Case{Name: "version", Path: "/api/call-flows/{flow}/versions/1"},
		contract.Case{
			Name: "rollback", Method: "POST", Path: "/api/call-flows/{flow}/versions/1/publish",
			Body: map[string]any{"note": "Back to the first"},
		},
		contract.Case{Name: "restore", Method: "POST", Path: "/api/call-flows/{flow}/versions/1/restore"},
		contract.Case{Name: "version-missing", Path: "/api/call-flows/{flow}/versions/99", Roles: contract.Roles("owner")},
		contract.Case{
			Name: "set-secret", Method: "PUT", Path: "/api/call-flows/{flow}/secrets/api_key",
			Body: map[string]any{"value": "contract-only-value", "host": "crm.example.com"},
		},
		contract.Case{Name: "secrets", Path: "/api/call-flows/{flow}/secrets"},
		contract.Case{Name: "delete-secret", Method: "DELETE", Path: "/api/call-flows/{flow}/secrets/api_key"},
		contract.Case{Name: "settings", Path: "/api/call-flows/settings"},
		contract.Case{
			Name: "settings-without-step-up", Method: "PATCH", Path: "/api/call-flows/settings", Roles: contract.Roles("owner"),
			Body: map[string]any{"allow_http": false},
		},
		// A voice menu turned into a flow (#956): the seed's main menu on a
		// new number, without moving its numbers; the flow goes again after
		contract.Case{
			Name: "seed-menu", Path: "/api/ivr-menus", Query: url.Values{"q": {"Main menu"}}, As: owner,
			Capture: map[string]string{"mainmenu": "data.items[0].id"},
		},
		contract.Case{
			Name: "from-menu", Method: "POST", Path: "/api/call-flows/from-menu", Roles: contract.Roles("owner"),
			Body:    map[string]any{"menu_id": "{mainmenu}", "number": "882"},
			Capture: map[string]string{"converted": "data.id"},
		},
		contract.Case{Name: "delete-converted", Method: "DELETE", Path: "/api/call-flows/{converted}", As: owner, Roles: contract.Roles("owner")},
		// The real calls of the flow (#954): none yet on the contract's server;
		// 7 days unless 30 are asked for, and no other period
		contract.Case{Name: "figures", Path: "/api/call-flows/{flow}/figures"},
		contract.Case{Name: "figures-month", Path: "/api/call-flows/{flow}/figures", Query: url.Values{"days": {"30"}}, Roles: contract.Roles("owner")},
		contract.Case{Name: "figures-bad-days", Path: "/api/call-flows/{flow}/figures", Query: url.Values{"days": {"5"}}, Roles: contract.Roles("owner")},
		// Calling the draft from one's own phone: the contract's server has no
		// phone system, so it answers why it cannot
		contract.Case{Name: "call-me", Method: "POST", Path: "/api/call-flows/{flow}/call-me", Roles: contract.Roles("owner")},
		contract.Case{Name: "delete", Method: "DELETE", Path: "/api/call-flows/{flow}"},
		contract.Case{Name: "delete-left", Method: "DELETE", Path: "/api/call-flows/{flow}", As: owner},
	)
}
