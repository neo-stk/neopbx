//go:build contract

package contract_test

import (
	"net/url"

	"github.com/neodeskapp/neopbx/neopbx-server/console/contract"
)

// Statuses and forwarding. Every seeded e2e account has an extension, so
// each role works on its own extension first, and then on Clara
// Fernhill's extension 200, which the seed gave forwarding rules, two
// exceptions and a status schedule. Everything a turn changes it changes
// back.
func init() {
	owner := contract.Role("owner")
	contract.Group("statuses",
		contract.Case{
			Name: "seed-extension", Path: "/api/extensions", Query: url.Values{"q": {"200"}}, As: owner,
			Capture: map[string]string{"ext200": "data.items[0].id"},
		},
		contract.Case{Name: "mine", Path: "/api/me/status", Capture: map[string]string{"own": "data.extension_id"}},
		contract.Case{Name: "list", Path: "/api/statuses", Query: url.Values{"limit": {"5"}}},
		contract.Case{Name: "list-dnd", Path: "/api/statuses", Query: url.Values{"status": {"dnd"}}},
		contract.Case{Name: "list-bad-filter", Path: "/api/statuses", Query: url.Values{"status": {"lunch"}}, Roles: contract.Roles("owner")},
		contract.Case{Name: "own-status", Path: "/api/extensions/{own}/status"},
		contract.Case{
			Name: "own-status-set", Method: "PUT", Path: "/api/extensions/{own}/status",
			Body: map[string]any{"status": "custom_2", "message": "At a customer", "duration_seconds": 3600},
		},
		contract.Case{
			Name: "own-status-invalid", Method: "PUT", Path: "/api/extensions/{own}/status",
			Body: map[string]any{"status": "lunch"}, BadBody: "lunch is no status", Roles: contract.Roles("owner"),
		},
		contract.Case{Name: "own-status-back", Method: "PUT", Path: "/api/extensions/{own}/status", Body: map[string]any{"status": "available"}},
		contract.Case{Name: "own-forwarding", Path: "/api/extensions/{own}/forwarding"},
		contract.Case{
			Name: "own-forwarding-set", Method: "PATCH", Path: "/api/extensions/{own}/forwarding",
			Body: map[string]any{"mobile_number": "030 23125091", "mobile_confirm": true},
		},
		contract.Case{
			Name: "own-forwarding-emergency", Method: "PATCH", Path: "/api/extensions/{own}/forwarding",
			Body: map[string]any{"mobile_number": "112"}, Roles: contract.Roles("owner"),
		},
		contract.Case{
			Name: "own-forwarding-back", Method: "PATCH", Path: "/api/extensions/{own}/forwarding",
			Body: map[string]any{"mobile_number": "", "mobile_confirm": false},
		},
		contract.Case{
			Name: "own-phone-forwards-outside", Method: "PATCH", Path: "/api/extensions/{own}/forwarding",
			Body: map[string]any{"phone_forwards_outside": "on"}, Roles: contract.Roles("owner"),
		},
		contract.Case{
			Name: "own-call-forward", Method: "PUT", Path: "/api/extensions/{own}/forwarding/calls/no_answer",
			Body: map[string]any{"enabled": true, "number": "200"},
		},
		contract.Case{
			Name: "own-call-forward-emergency", Method: "PUT", Path: "/api/extensions/{own}/forwarding/calls/all",
			Body: map[string]any{"enabled": true, "number": "112"}, Roles: contract.Roles("owner"),
		},
		contract.Case{
			Name: "own-call-forward-off", Method: "PUT", Path: "/api/extensions/{own}/forwarding/calls/no_answer",
			Body: map[string]any{"enabled": false},
		},
		contract.Case{
			Name: "own-exception-create", Method: "POST", Path: "/api/extensions/{own}/forwarding/exceptions",
			Body: map[string]any{"name": "Hidden numbers", "caller_pattern": "anonymous",
				"hours":       map[string]any{"days": []int{1, 2, 3, 4, 5}, "from": "09:00", "to": "17:00"},
				"destination": map[string]any{"kind": "busy", "id": ""}},
			Roles: contract.Roles("owner"),
		},
		contract.Case{
			Name: "own-exception-add", Method: "POST", Path: "/api/extensions/{own}/forwarding/exceptions",
			Body: map[string]any{"name": "Hidden numbers", "caller_pattern": "anonymous",
				"hours":       map[string]any{"days": []int{1, 2, 3, 4, 5}, "from": "09:00", "to": "17:00"},
				"destination": map[string]any{"kind": "my_mobile", "id": ""}},
			Capture: map[string]string{"exc": "data.id"},
		},
		contract.Case{Name: "own-exceptions", Path: "/api/extensions/{own}/forwarding/exceptions"},
		contract.Case{
			Name: "own-exception-update", Method: "PATCH", Path: "/api/extensions/{own}/forwarding/exceptions/{exc}",
			Body: map[string]any{"caller_pattern": "+4940*", "rebound": true},
		},
		contract.Case{Name: "own-forward-targets", Path: "/api/extensions/{own}/forwarding/targets", Query: url.Values{"kind": {"queue"}}},
		contract.Case{Name: "own-exception-delete", Method: "DELETE", Path: "/api/extensions/{own}/forwarding/exceptions/{exc}"},
		contract.Case{
			Name: "own-schedule-add", Method: "POST", Path: "/api/extensions/{own}/status-schedule",
			Body:    map[string]any{"days": []int{1, 2, 3, 4, 5}, "time": "12:30", "status": "custom_1"},
			Capture: map[string]string{"entry": "data.id"},
		},
		contract.Case{Name: "own-schedule", Path: "/api/extensions/{own}/status-schedule"},
		contract.Case{
			Name: "own-schedule-bad-time", Method: "POST", Path: "/api/extensions/{own}/status-schedule",
			Body: map[string]any{"time": "25:00", "status": "away"}, Roles: contract.Roles("owner"),
		},
		contract.Case{Name: "own-schedule-delete", Method: "DELETE", Path: "/api/extensions/{own}/status-schedule/{entry}"},
		// Extension 200: Clara Fernhill's, in Fernhill IT. Who may read and
		// change it follows the permissions in that department.
		contract.Case{Name: "other-status", Path: "/api/extensions/{ext200}/status"},
		contract.Case{Name: "other-forwarding", Path: "/api/extensions/{ext200}/forwarding"},
		contract.Case{Name: "other-exceptions", Path: "/api/extensions/{ext200}/forwarding/exceptions"},
		contract.Case{Name: "other-schedule", Path: "/api/extensions/{ext200}/status-schedule"},
		contract.Case{Name: "other-status-set", Method: "PUT", Path: "/api/extensions/{ext200}/status", Body: map[string]any{"status": "away"}},
		contract.Case{Name: "other-status-back", Method: "PUT", Path: "/api/extensions/{ext200}/status", Body: map[string]any{"status": "available"}, As: owner},
		// The dial codes and the names of the statuses: a browser session
		// changes them after a step-up
		contract.Case{
			Name: "owner-step-up", Method: "POST", Path: "/api/auth/step-up", As: "owner",
			Body: map[string]any{"password": "{secret:e2e_password}"},
		},
		contract.Case{Name: "codes", Path: "/api/feature-codes", PlainIDs: true, Capture: map[string]string{"code": "data.items[0].id", "code_was": "data.items[0].code"}},
		contract.Case{Name: "code-update", Method: "PATCH", Path: "/api/feature-codes/{code}", Body: map[string]any{"code": "*70"}, PlainIDs: true},
		contract.Case{Name: "code-clash", Method: "PATCH", Path: "/api/feature-codes/{code}", Body: map[string]any{"code": "*31"}, Roles: contract.Roles("owner"), PlainIDs: true},
		contract.Case{Name: "code-back", Method: "PATCH", Path: "/api/feature-codes/{code}", Body: map[string]any{"code": "{code_was}"}, As: owner, PlainIDs: true},
		contract.Case{Name: "names", Path: "/api/status-settings"},
		contract.Case{Name: "names-set", Method: "PATCH", Path: "/api/status-settings", Body: map[string]any{"custom_1": "Lunch break"}},
		contract.Case{Name: "names-back", Method: "PATCH", Path: "/api/status-settings", Body: map[string]any{"custom_1": ""}, As: owner},
	)
}
