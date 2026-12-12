//go:build contract

package contract_test

import (
	"net/url"

	"github.com/neodeskapp/neopbx/neopbx-server/console/contract"
)

// The routes of the Lines pages (docs/lines.md): the states of the lines,
// a line's connection test, its history and what its last calls carried.
// Each turn makes a line that signs in and removes it again. The stack
// runs without Asterisk, so the states say no_engine and the test answers
// engine_off; nothing is dialled and no provider is asked.
func init() {
	owner := contract.Role("owner")
	contract.Group("lines",
		contract.Case{
			Name: "line", Method: "POST", Path: "/api/trunks", As: owner,
			Body: map[string]any{"name": "Contract test line", "template_id": "generic", "transport": "udp",
				"password": "contract-not-a-login",
				"settings": map[string]any{"mode": "register", "host": "sip.provider.example.com", "port": 5060,
					"username": "contract-line", "from_user": "contract-line", "caller_id_mode": "pai"}},
			Capture: map[string]string{"line": "data.id"},
		},
		contract.Case{Name: "states", Path: "/api/trunks/states"},
		contract.Case{Name: "states-page", Path: "/api/trunks/states", Query: url.Values{"limit": {"1"}, "offset": {"1"}}, Roles: contract.Roles("owner")},
		contract.Case{Name: "status", Path: "/api/trunks/{line}/status"},
		contract.Case{Name: "test", Method: "POST", Path: "/api/trunks/{line}/test"},
		contract.Case{Name: "test-unknown", Method: "POST", Path: "/api/trunks/999999999/test", Roles: contract.Roles("owner")},
		contract.Case{Name: "history", Path: "/api/trunks/{line}/history"},
		contract.Case{Name: "history-bad-limit", Path: "/api/trunks/{line}/history", Query: url.Values{"limit": {"0"}}, Roles: contract.Roles("owner")},
		contract.Case{Name: "called-places", Path: "/api/trunks/{line}/called-places"},
		contract.Case{Name: "line-left", Method: "DELETE", Path: "/api/trunks/{line}", As: owner},
	)
}
