//go:build contract

package contract_test

import (
	"github.com/neo-stk/neopbx/neopbx-server/console/contract"
)

// The link to Asterisk. The test stack runs without Asterisk
// (NEOPBX_ASTERISK=off), so the writes answer that.
func init() {
	sysAdmin := contract.Roles("signed-out", "manager", "system_admin")
	contract.Group("pbx",
		contract.Case{Name: "status", Path: "/api/pbx/status", Roles: sysAdmin},
		contract.Case{Name: "apply", Method: "POST", Path: "/api/pbx/apply", Roles: sysAdmin},
		contract.Case{
			Name: "restart", Method: "POST", Path: "/api/pbx/restart",
			Body: map[string]any{"when": "idle"}, Roles: sysAdmin,
		},
		contract.Case{
			Name: "restart-bad-when", Method: "POST", Path: "/api/pbx/restart",
			Body: map[string]any{"when": "tomorrow"}, BadBody: "when is idle or now", Roles: contract.Roles("system_admin"),
		},
	)
}
