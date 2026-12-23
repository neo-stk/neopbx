//go:build contract

package contract_test

import (
	"net/url"

	"github.com/neodeskapp/neopbx/neopbx-server/console/contract"
)

// Call queues. The seed gives Fernhill IT the queues 700, 710 and 720
// with agents; Ben Schulz (e2e_user, extension 301) is an agent of 810
// and of 820, where he is logged out. Each turn makes a queue, reads and
// changes it, logs an agent out and in, and removes it again. The stack
// runs without Asterisk, so the live state answers asterisk_off.
func init() {
	owner := contract.Role("owner")
	contract.Group("queues",
		contract.Case{
			Name: "seed-queue", Path: "/api/queues", Query: url.Values{"q": {"720"}}, As: owner,
			Capture: map[string]string{"q820": "data.items[0].id"},
		},
		contract.Case{
			Name: "seed-extension", Path: "/api/extensions", Query: url.Values{"q": {"301"}}, As: owner,
			Capture: map[string]string{"ext301": "data.items[0].id"},
		},
		contract.Case{Name: "list", Path: "/api/queues", Query: url.Values{"limit": {"2"}}},
		contract.Case{
			Name: "create", PlainIDs: true, Method: "POST", Path: "/api/queues",
			Body: map[string]any{"number": "870", "name": "Contract queue", "strategy": "hunt", "wrap_up_seconds": 10,
				"agents": []any{map[string]any{"extension_id": "{ext301}", "skill": 2}}},
			Capture: map[string]string{"queue": "data.id"},
		},
		contract.Case{
			Name: "create-bad-strategy", Method: "POST", Path: "/api/queues", Roles: contract.Roles("owner"),
			Body: map[string]any{"number": "871", "name": "Bad", "strategy": "loudest"}, BadBody: "strategy is not one of the list",
		},
		// A class that does not exist would play the default class without a word (#2297)
		contract.Case{
			Name: "create-unknown-music", Method: "POST", Path: "/api/queues", Roles: contract.Roles("owner"),
			Body: map[string]any{"number": "872", "name": "Jazz", "music_class": "jazz-night"},
		},
		contract.Case{Name: "read", PlainIDs: true, Path: "/api/queues/{queue}"},
		contract.Case{
			Name: "update", PlainIDs: true, Method: "PATCH", Path: "/api/queues/{queue}",
			Body: map[string]any{"name": "Contract queue 2", "sla_seconds": 20, "callback": "offer", "callback_key": "3",
				"timeout_destination": map[string]any{"kind": "extension", "id": "{ext301}"}},
		},
		// How the queue offers its chats (#523): a limit and chats during
		// calls, and a limit out of bounds.
		contract.Case{
			Name: "chat-settings", PlainIDs: true, Method: "PATCH", Path: "/api/queues/{queue}",
			Body: map[string]any{"chat_limit": 5, "chat_during_calls": true},
		},
		contract.Case{
			Name: "chat-limit-refused", Method: "PATCH", Path: "/api/queues/{queue}", Roles: contract.Roles("owner"),
			Body: map[string]any{"chat_limit": 101}, BadBody: "a chat limit above 100",
		},
		contract.Case{
			Name: "show-name", PlainIDs: true, Method: "PATCH", Path: "/api/queues/{queue}", Roles: contract.Roles("owner"),
			Body: map[string]any{"show_name": "before"},
		},
		contract.Case{
			Name: "show-name-refused", Method: "PATCH", Path: "/api/queues/{queue}", Roles: contract.Roles("owner"),
			Body: map[string]any{"show_name": "sideways"}, BadBody: "a place that is none",
		},
		contract.Case{Name: "live", Path: "/api/queues/{queue}/live"},
		contract.Case{Name: "counters-reset", Method: "POST", Path: "/api/queues/{queue}/counters/reset"},
		contract.Case{
			Name: "agent-logout", Method: "PATCH", Path: "/api/queues/{queue}/agents/{ext301}",
			Body: map[string]any{"logged_in": false},
		},
		contract.Case{Name: "delete", Method: "DELETE", Path: "/api/queues/{queue}"},
		contract.Case{Name: "delete-left", Method: "DELETE", Path: "/api/queues/{queue}", As: owner},

		// Configured break reasons.
		contract.Case{
			Name: "break-reasons-create", Method: "POST", Path: "/api/queues/break-reasons",
			Body:    map[string]any{"name": "Lunch", "position": 1},
			Capture: map[string]string{"break_reason": "data.id"},
		},
		contract.Case{Name: "break-reasons-list", Path: "/api/queues/break-reasons"},
		contract.Case{
			Name: "break-reasons-update", Method: "PATCH", Path: "/api/queues/break-reasons/{break_reason}",
			Body: map[string]any{"name": "Lunch break", "position": 2},
		},

		// An agent's own queues; only e2e_user has queues among the roles.
		contract.Case{Name: "my-queues", Path: "/api/me/queues"},
		contract.Case{Name: "my-login", Method: "PATCH", Path: "/api/me/queues/{q820}", Body: map[string]any{"logged_in": true}},
		contract.Case{Name: "my-logout", Method: "PATCH", Path: "/api/me/queues/{q820}", Body: map[string]any{"logged_in": false}},
		contract.Case{Name: "my-break-reasons", Path: "/api/me/agent/break-reasons"},
		contract.Case{Name: "my-agent", Path: "/api/me/agent"},
		contract.Case{Name: "my-break", Method: "PATCH", Path: "/api/me/agent", Body: map[string]any{"on_break": true, "reason_id": "{break_reason}"}},
		contract.Case{Name: "my-break-end", Method: "PATCH", Path: "/api/me/agent", Body: map[string]any{"on_break": false}},
		contract.Case{Name: "break-reasons-delete", Method: "DELETE", Path: "/api/queues/break-reasons/{break_reason}"},
		contract.Case{Name: "break-reasons-delete-left", Method: "DELETE", Path: "/api/queues/break-reasons/{break_reason}", As: owner},

		// The follow-up list of abandoned calls (#309): the seed has none
		contract.Case{Name: "followup-list", Path: "/api/me/queue-missed", Query: url.Values{"limit": {"10"}}},
		contract.Case{Name: "followup-handle-missing", Method: "POST", Path: "/api/me/queue-missed/none-such/handled", Body: map[string]any{}},
	)
}
