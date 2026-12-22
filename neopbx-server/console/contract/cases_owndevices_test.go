//go:build contract

package contract_test

import (
	"net/url"

	"github.com/neodeskapp/neopbx/neopbx-server/console/contract"
)

// A person's own devices (docs/own-devices.md). Each turn a browser of
// the role asks for its login with a client id of the suite, which makes
// a device of its own; the role lists its devices, renames that one,
// lists its live calls (none: the stack runs without Asterisk), and moves
// and takes a call that does not exist; then it removes the device and a
// desk phone an admin made is refused. A role without an extension gets
// no_extension everywhere.
func init() {
	contract.Group("owndevices",
		contract.Case{
			Name: "credentials", Method: "POST", Path: "/api/webcaller/credentials",
			Body:     map[string]any{"client_id": "contract-browser-000001", "client_kind": "web"},
			Capture:  map[string]string{"own_device": "data.device_id"},
			Volatile: []string{"?data.password", "?data.username", "?data.expires_at"},
		},
		contract.Case{
			Name: "credentials-bad-client", Method: "POST", Path: "/api/webcaller/credentials",
			Body: map[string]any{"client_id": "short"}, BadBody: "the client id is too short", Roles: contract.Roles("owner"),
		},
		contract.Case{
			// Each role's extension holds its own devices (desk phones,
			// devseed's clients, the one of the case before), so the golden
			// keeps each role's whole list
			Name: "list", Path: "/api/me/devices", Query: url.Values{"limit": {"50"}},
		},
		contract.Case{
			Name: "rename", Method: "PATCH", Path: "/api/me/devices/{own_device}",
			Body: map[string]any{"name": "Contract browser"}, Volatile: []string{"?data.last_seen_at"},
		},
		contract.Case{
			Name: "rename-bad-name", Method: "PATCH", Path: "/api/me/devices/{own_device}",
			Body: map[string]any{"name": "bad<name"}, Roles: contract.Roles("owner"),
		},
		contract.Case{Name: "calls", Path: "/api/me/calls", Query: url.Values{"limit": {"10"}}},
		// The numbers an outside call of the role may show (#402)
		contract.Case{Name: "caller-ids", Path: "/api/me/caller-ids"},
		contract.Case{Name: "shown-number", Method: "POST", Path: "/api/me/caller-ids/shown", Body: map[string]any{"number": "030 23125123"}},
		contract.Case{Name: "shown-number-none", Method: "POST", Path: "/api/me/caller-ids/shown",
			Body: map[string]any{"number": ""}, Roles: contract.Roles("owner")},
		contract.Case{
			Name: "move-unknown-call", Method: "POST", Path: "/api/me/calls/0000000000000000/move",
			Body: map[string]any{"device_id": "{own_device}"},
		},
		contract.Case{
			Name: "move-no-target", Method: "POST", Path: "/api/me/calls/0000000000000000/move",
			Body: map[string]any{}, Roles: contract.Roles("owner"),
		},
		contract.Case{
			Name: "take-unknown-call", Method: "POST", Path: "/api/me/calls/0000000000000000/take",
			Body: map[string]any{"device_id": "{own_device}"}, Roles: contract.Roles("owner"),
		},
		contract.Case{
			Name: "answer-unknown-call", Method: "POST", Path: "/api/me/calls/0000000000000000/answer",
			Body: map[string]any{"device_id": "{own_device}"},
		},
		contract.Case{
			Name: "answer-no-target", Method: "POST", Path: "/api/me/calls/0000000000000000/answer",
			Body: map[string]any{}, BadBody: "device_id is required", Roles: contract.Roles("owner"),
		},
		contract.Case{
			Name: "voicemail-unknown-call", Method: "POST", Path: "/api/me/calls/0000000000000000/voicemail",
		},
		contract.Case{
			Name: "reply-unknown-call", Method: "POST", Path: "/api/me/calls/0000000000000000/reply",
			Body: map[string]any{"body": "I will call you back shortly."},
		},
		contract.Case{
			Name: "reply-empty-body", Method: "POST", Path: "/api/me/calls/0000000000000000/reply",
			Body: map[string]any{"body": "   "}, Roles: contract.Roles("owner"),
		},
		contract.Case{
			Name: "credentials-mobile", Method: "POST", Path: "/api/webcaller/credentials",
			Body:     map[string]any{"client_id": "contract-mobile-0000001", "client_kind": "mobile", "client_name": "Pixel 8"},
			Capture:  map[string]string{"app_device": "data.device_id"},
			Volatile: []string{"?data.password", "?data.username", "?data.expires_at"},
		},
		contract.Case{Name: "remove-mobile", Method: "DELETE", Path: "/api/me/devices/{app_device}"},
		contract.Case{Name: "remove", Method: "DELETE", Path: "/api/me/devices/{own_device}"},
		contract.Case{Name: "remove-again", Method: "DELETE", Path: "/api/me/devices/{own_device}", Roles: contract.Roles("owner")},
	)
}
