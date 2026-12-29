//go:build contract

package contract_test

import (
	"github.com/neodeskapp/neopbx/neopbx-server/console/contract"
)

// Route points, the live state, DTMF and the MCP endpoint. The seed gives
// Fernhill IT and Support the route points 265 and 266. The test stack runs without
// Asterisk, so no call waits and DTMF finds no call.
func init() {
	owner := contract.Role("owner")
	bearer := map[string]string{"Authorization": "Bearer {secret:mcp_token}"}
	modern := map[string]any{"io.modelcontextprotocol/protocolVersion": "2026-07-28", "io.modelcontextprotocol/clientCapabilities": map[string]any{}}
	contract.Group("callcontrol",
		contract.Case{Name: "route-points", Path: "/api/route-points", Capture: map[string]string{"seeded": "data.items[0].id"}},
		contract.Case{
			Name: "route-point-create", Method: "POST", Path: "/api/route-points",
			Body:    map[string]any{"number": "252", "name": "Contract router", "timeout_seconds": 5},
			Capture: map[string]string{"rp": "data.id"},
		},
		contract.Case{
			Name: "route-point-taken", Method: "POST", Path: "/api/route-points", Roles: contract.Roles("owner"),
			Body: map[string]any{"number": "265", "name": "Taken"},
		},
		contract.Case{
			Name: "route-point-bad-timeout", Method: "POST", Path: "/api/route-points", Roles: contract.Roles("owner"),
			Body: map[string]any{"number": "253", "name": "Slow", "timeout_seconds": 900}, BadBody: "timeout_seconds is above 300",
		},
		contract.Case{Name: "route-point-read", Path: "/api/route-points/{rp}"},
		contract.Case{Name: "route-point-missing", Path: "/api/route-points/999999999", Roles: contract.Roles("owner")},
		contract.Case{
			Name: "route-point-update", Method: "PATCH", Path: "/api/route-points/{rp}",
			Body: map[string]any{"name": "Contract router 2", "fallback": nil},
		},
		contract.Case{Name: "route-point-calls", Path: "/api/route-points/{seeded}/calls"},
		contract.Case{
			Name: "route-point-route-not-waiting", Method: "POST", Path: "/api/route-points/{seeded}/calls/c1/route",
			Body: map[string]any{"number": "202"},
		},
		contract.Case{
			Name: "route-point-route-no-target", Method: "POST", Path: "/api/route-points/{seeded}/calls/c1/route", Roles: contract.Roles("owner"),
			Body: map[string]any{},
		},
		contract.Case{Name: "route-point-reject-not-waiting", Method: "POST", Path: "/api/route-points/{seeded}/calls/c1/reject"},
		contract.Case{Name: "route-point-delete", Method: "DELETE", Path: "/api/route-points/{rp}"},
		contract.Case{Name: "route-point-delete-left", Method: "DELETE", Path: "/api/route-points/{rp}", As: owner},

		contract.Case{Name: "state", Path: "/api/call-control/state"},
		contract.Case{Name: "dtmf-no-call", Method: "POST", Path: "/api/calls/c1/dtmf", Body: map[string]any{"digits": "12#"}},
		contract.Case{Name: "pickup-nothing", Method: "POST", Path: "/api/calls/pickup", Body: map[string]any{"call_id": "c1"}},

		contract.Case{
			Name: "mcp-session", Method: "POST", Path: "/api/mcp",
			Body: map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/list", "params": map[string]any{"_meta": modern}},
		},
		contract.Case{
			Name: "mcp-token", Method: "POST", Path: "/api/tokens", StepUp: true, Roles: contract.Roles("owner"),
			Body: map[string]any{"name": "MCP agent", "permissions": []string{"extension.view"}}, Capture: map[string]string{"mcp_token_id": "data.item.id"},
			CaptureSecret: map[string]string{"mcp_token": "data.token"},
		},
		contract.Case{
			Name: "mcp-call", Method: "POST", Path: "/api/mcp", Roles: contract.Roles("owner"), Headers: bearer, NoCookies: true,
			Body: map[string]any{"jsonrpc": "2.0", "id": 2, "method": "tools/call",
				"params": map[string]any{"name": "server_health", "arguments": map[string]any{}, "_meta": modern}},
			Volatile: []string{"result.content", "result._meta"},
		},
		contract.Case{
			Name: "mcp-bad-version", Method: "POST", Path: "/api/mcp", Roles: contract.Roles("owner"), NoCookies: true,
			Headers: map[string]string{"Authorization": "Bearer {secret:mcp_token}", "MCP-Protocol-Version": "2024-01-01"},
			Body:    map[string]any{"jsonrpc": "2.0", "id": 3, "method": "tools/list"},
		},
		contract.Case{Name: "mcp-revoke", Method: "DELETE", Path: "/api/tokens/{mcp_token_id}", Roles: contract.Roles("owner")},
	)
}
