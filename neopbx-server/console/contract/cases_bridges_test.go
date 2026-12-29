//go:build contract

package contract_test

import (
	"encoding/base64"
	"encoding/json"

	"github.com/neodeskapp/neopbx/neopbx-server/console/contract"
)

// pairingCode is the code a made-up second server would hand over: it
// registers here as Bremen office. The server id is not this server's.
func pairingCode() string {
	b, _ := json.Marshal(map[string]any{
		"mode": "register", "name": "Bremen office", "host": "bremen.example.net", "port": 5060, "transport": "udp",
		"username": "brg-contract", "password": "sample-bridge-password", "server_id": "c0ffee00c0ffee00",
	})
	return "npbx1-" + base64.RawURLEncoding.EncodeToString(b)
}

// Bridges: each role's turn lists the seeded bridges, adds one the other
// side registers at, changes it, shows its code, gives it a new password
// and deletes it, and pairs one from a code. The pairing code
// and a new password need a step-up for a browser session, so the system
// admin shows the session's refusal and then asks with a token it makes
// and revokes. A code holds the bridge's password and this server's
// random id, so it is volatile.
func init() {
	admin := contract.Roles("system_admin")
	bearer := map[string]string{"Authorization": "Bearer {secret:bridge_token}"}
	code := []string{"?data.pairing_code"}
	contract.Group("bridges",
		contract.Case{Name: "list", Path: "/api/bridges"},
		contract.Case{
			Name: "create-overlapping-prefix", Method: "POST", Path: "/api/bridges", Roles: contract.Roles("owner"),
			Body: map[string]any{"name": "Leipzig office", "mode": "address", "host": "198.51.100.41", "prefix": "951"},
		},
		contract.Case{
			Name: "create", Method: "POST", Path: "/api/bridges", Volatile: code,
			Body: map[string]any{
				"name": "Leipzig office", "mode": "accept", "prefix": "66",
				"exposed": "200-209", "call_limit": 4,
			},
			Capture: map[string]string{"bridge": "data.id"},
		},
		contract.Case{Name: "read", Path: "/api/bridges/{bridge}"},
		contract.Case{Name: "status", Path: "/api/bridges/{bridge}/status"},
		contract.Case{
			Name: "update", Method: "PATCH", Path: "/api/bridges/{bridge}",
			Body: map[string]any{"share_presence": true, "call_limit": 2, "enabled": false, "send_prepend": "0"},
		},
		contract.Case{
			Name: "update-srtp-without-tls", Method: "PATCH", Path: "/api/bridges/{bridge}", Roles: contract.Roles("owner"),
			Body: map[string]any{"srtp": "required", "transport": "udp"},
		},
		contract.Case{
			Name: "outside-calls-without-step-up", Method: "PATCH", Path: "/api/bridges/{bridge}", Roles: contract.Roles("owner"),
			Body: map[string]any{"outside_calls": true, "outside_daily_minutes": 60},
		},
		contract.Case{Name: "code-without-step-up", Method: "POST", Path: "/api/bridges/{bridge}/code"},
		contract.Case{
			Name: "token", Method: "POST", Path: "/api/tokens", StepUp: true,
			Body:          map[string]any{"name": "Bridge script", "permissions": []string{"trunk.edit"}},
			Roles:         admin,
			Capture:       map[string]string{"bridge_token_id": "data.item.id"},
			CaptureSecret: map[string]string{"bridge_token": "data.token"},
		},
		contract.Case{
			Name: "outside-calls", Method: "PATCH", Path: "/api/bridges/{bridge}", Roles: admin, Headers: bearer, NoCookies: true,
			Body: map[string]any{"outside_calls": true, "outside_daily_minutes": 60},
		},
		contract.Case{
			Name: "code", Method: "POST", Path: "/api/bridges/{bridge}/code", Roles: admin, Headers: bearer, NoCookies: true,
			Volatile: code,
		},
		contract.Case{
			Name: "password", Method: "POST", Path: "/api/bridges/{bridge}/password", Roles: admin, Headers: bearer, NoCookies: true,
			Volatile: code,
		},
		contract.Case{Name: "token-revoke", Method: "DELETE", Path: "/api/tokens/{bridge_token_id}", Roles: admin},
		contract.Case{
			Name: "pair-not-a-code", Method: "POST", Path: "/api/bridges/pair", Roles: contract.Roles("owner"),
			Body: map[string]any{"code": "hello", "prefix": "55"},
		},
		contract.Case{
			Name: "pair", Method: "POST", Path: "/api/bridges/pair",
			Body:    map[string]any{"code": pairingCode(), "prefix": "55", "exposed": "200"},
			Capture: map[string]string{"paired": "data.id"},
		},
		contract.Case{Name: "delete-paired", Method: "DELETE", Path: "/api/bridges/{paired}"},
		contract.Case{Name: "delete", Method: "DELETE", Path: "/api/bridges/{bridge}"},
		contract.Case{Name: "read-deleted", Path: "/api/bridges/{bridge}", Roles: contract.Roles("owner")},
		contract.Case{Name: "delete-left", Method: "DELETE", Path: "/api/bridges/{bridge}", As: "owner"},
		contract.Case{Name: "delete-paired-left", Method: "DELETE", Path: "/api/bridges/{paired}", As: "owner"},
	)
}
