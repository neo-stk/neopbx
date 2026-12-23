//go:build contract

package contract_test

import (
	"net/url"

	"github.com/neodeskapp/neopbx/neopbx-server/console/contract"
)

// The call centre's live tools (docs/supervisor.md). The seed makes Lena
// Meyer (203) and the manager (300) supervisors of the support line 700,
// and the wallboards "Support floor" (with a kiosk link) and "Sales team".
// The stack runs without Asterisk, so listen-in and divert answer
// asterisk_off or call_not_found. Each turn lists, makes, changes and
// deletes a wallboard; the supervisors and agent changes set what the seed
// already has, so the server stays as it was.
func init() {
	owner := contract.Role("owner")
	contract.Group("supervision",
		contract.Case{
			Name: "seed-queue", Path: "/api/queues", Query: url.Values{"q": {"700"}}, As: owner,
			Capture: map[string]string{"q700": "data.items[0].id", "dept": "data.items[0].department_id"},
		},
		contract.Case{
			Name: "seed-agent", Path: "/api/extensions", Query: url.Values{"q": {"201"}}, As: owner,
			Capture: map[string]string{"ext201": "data.items[0].id"},
		},
		contract.Case{
			Name: "seed-supervisor", Path: "/api/extensions", Query: url.Values{"q": {"203"}}, As: owner,
			Capture: map[string]string{"ext203": "data.items[0].id"},
		},
		contract.Case{
			Name: "seed-manager", Path: "/api/extensions", Query: url.Values{"q": {"300"}}, As: owner,
			Capture: map[string]string{"ext300": "data.items[0].id"},
		},

		contract.Case{Name: "supervisors", Path: "/api/queues/{q700}/supervisors"},
		contract.Case{
			Name: "supervisors-set", Method: "PUT", Path: "/api/queues/{q700}/supervisors",
			Body: map[string]any{"extension_ids": []any{"{ext203}", "{ext300}"}},
		},
		contract.Case{
			Name: "supervisors-unknown", Method: "PUT", Path: "/api/queues/{q700}/supervisors", Roles: contract.Roles("owner"),
			Body: map[string]any{"extension_ids": []any{"999999999"}},
		},
		contract.Case{Name: "monitor-queues", Path: "/api/supervisor/queues"},
		contract.Case{Name: "monitor-queue", Path: "/api/supervisor/queues/{q700}"},
		contract.Case{
			Name: "monitor-agent", Method: "PATCH", Path: "/api/supervisor/queues/{q700}/agents/{ext201}",
			Body: map[string]any{"logged_in": false},
		},

		contract.Case{Name: "sessions", Path: "/api/monitor/sessions"},
		contract.Case{Name: "monitor-start", Method: "POST", Path: "/api/calls/c1/monitor", Body: map[string]any{"mode": "listen"}},
		contract.Case{
			Name: "monitor-start-bad-mode", Method: "POST", Path: "/api/calls/c1/monitor", Roles: contract.Roles("owner"),
			Body: map[string]any{"mode": "spy"}, BadBody: "mode is not one of the list",
		},
		contract.Case{Name: "monitor-mode", Method: "PATCH", Path: "/api/monitor/sessions/c2", Body: map[string]any{"mode": "barge"}},
		contract.Case{Name: "monitor-end", Method: "DELETE", Path: "/api/monitor/sessions/c2"},
		contract.Case{Name: "divert", Method: "POST", Path: "/api/calls/c1/divert", Body: map[string]any{"number": "201"}},
		contract.Case{Name: "settings", Path: "/api/settings/monitor"},
		contract.Case{
			Name: "step-up", Method: "POST", Path: "/api/auth/step-up", Roles: contract.Roles("owner"),
			Body: map[string]any{"password": "{secret:e2e_password}"},
		},
		contract.Case{Name: "settings-set", Method: "PATCH", Path: "/api/settings/monitor", Body: map[string]any{"tone": false}},

		contract.Case{Name: "wallboards", Path: "/api/wallboards", Volatile: []string{"data.items[*].kiosk_hint"}},
		contract.Case{
			Name: "wallboard-create", Method: "POST", Path: "/api/wallboards",
			Body:    map[string]any{"name": "Contract board", "department_id": "{dept}", "queue_ids": []any{"{q700}"}},
			Capture: map[string]string{"board": "data.id"},
		},
		contract.Case{
			Name: "wallboard-create-empty", Method: "POST", Path: "/api/wallboards", Roles: contract.Roles("owner"),
			Body: map[string]any{"name": "Empty", "department_id": "{dept}", "queue_ids": []any{}},
		},
		contract.Case{Name: "wallboard-read", Path: "/api/wallboards/{board}"},
		contract.Case{Name: "wallboard-update", Method: "PATCH", Path: "/api/wallboards/{board}", Body: map[string]any{"name": "Contract board 2"}},
		contract.Case{Name: "wallboard-live", Path: "/api/wallboards/{board}/live", Volatile: []string{"data.at"}},
		contract.Case{Name: "kiosk-link", Method: "POST", Path: "/api/wallboards/{board}/kiosk-link"},
		contract.Case{Name: "kiosk-revoke", Method: "DELETE", Path: "/api/wallboards/{board}/kiosk-link"},
		contract.Case{Name: "wallboard-delete", Method: "DELETE", Path: "/api/wallboards/{board}"},
		contract.Case{Name: "wallboard-delete-left", Method: "DELETE", Path: "/api/wallboards/{board}", As: owner},
		contract.Case{
			Name: "kiosk-board", Path: "/api/kiosk/wallboard", NoSession: true, Roles: contract.Roles("owner"),
			Headers: map[string]string{"X-NeoPBX-Kiosk": "{secret:wallboard_kiosk_token}"}, Volatile: []string{"data.at"},
		},
		contract.Case{
			Name: "kiosk-board-bad", Path: "/api/kiosk/wallboard", NoSession: true, Roles: contract.Roles("owner"),
			Headers: map[string]string{"X-NeoPBX-Kiosk": "npk_000000000000_0000000000000000000000000000000000000000"},
		},

		contract.Case{Name: "live-board", Path: "/api/supervisor/live", Volatile: []string{"data.at"}},
		contract.Case{Name: "live-people", Path: "/api/supervisor/live/people", Query: url.Values{"limit": {"4"}}},
		contract.Case{Name: "live-people-search", Path: "/api/supervisor/live/people", Query: url.Values{"q": {"20"}, "limit": {"2"}, "offset": {"1"}}},
		contract.Case{Name: "live-people-bad-limit", Path: "/api/supervisor/live/people", Query: url.Values{"limit": {"1001"}}, Roles: contract.Roles("owner")},
		contract.Case{Name: "switchboard", Path: "/api/switchboard", Volatile: []string{"data.at"}},
	)
}
