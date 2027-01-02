//go:build contract

package contract_test

import (
	"net/url"

	"github.com/neo-stk/neopbx/neopbx-server/console/contract"
)

// Click to call: each turn pairs a browser extension, approves it with
// the role's session, uses the token it gets and revokes it; a second
// pairing is denied. The poll secrets are made up for the suite; the
// token is a secret and masked.
func init() {
	poll := map[string]string{"Authorization": "Bearer contract-poll-secret-of-the-extension-0000"}
	poll2 := map[string]string{"Authorization": "Bearer contract-poll-secret-of-the-extension-0001"}
	tok := map[string]string{"Authorization": "Bearer {secret:ctc_token}"}
	signedIn := contract.Roles("user", "receptionist", "group_admin", "manager", "system_admin", "owner")
	contract.Group("clicktocall",
		contract.Case{
			Name: "start", Method: "POST", Path: "/api/clicktocall/pairings", Headers: poll, NoCookies: true,
			Body:     map[string]any{"client_name": "Contract browser"},
			Capture:  map[string]string{"pairing": "data.id", "code": "data.code"},
			Volatile: []string{"data.code"},
		},
		contract.Case{
			Name: "start-without-secret", Method: "POST", Path: "/api/clicktocall/pairings", NoCookies: true,
			Headers: map[string]string{"Authorization": "Bearer short"},
			Body:    map[string]any{"client_name": "Contract browser"}, Roles: contract.Roles("signed-out"),
		},
		contract.Case{Name: "poll-pending", Method: "POST", Path: "/api/clicktocall/pairings/{pairing}/token", Headers: poll, NoCookies: true},
		contract.Case{
			Name: "poll-wrong-secret", Method: "POST", Path: "/api/clicktocall/pairings/{pairing}/token", Headers: poll2, NoCookies: true,
			Roles: contract.Roles("owner"),
		},
		contract.Case{Name: "check", Method: "POST", Path: "/api/clicktocall/pairings/check", Body: map[string]any{"code": "{code}"}},
		contract.Case{
			Name: "check-bad-code", Method: "POST", Path: "/api/clicktocall/pairings/check", Body: map[string]any{"code": "12"},
			Roles: contract.Roles("owner"),
		},
		contract.Case{Name: "approve", Method: "POST", Path: "/api/clicktocall/pairings/approve", Body: map[string]any{"code": "{code}"}},
		contract.Case{
			Name: "poll-delivered", Method: "POST", Path: "/api/clicktocall/pairings/{pairing}/token", Headers: poll, NoCookies: true,
			Capture: map[string]string{"ctc_token_id": "data.token_id"}, CaptureSecret: map[string]string{"ctc_token": "data.token"},
			Roles: signedIn,
		},
		contract.Case{Name: "poll-after-delivery", Method: "POST", Path: "/api/clicktocall/pairings/{pairing}/token", Headers: poll, NoCookies: true, Roles: signedIn},
		contract.Case{Name: "me", Path: "/api/clicktocall/me", Headers: tok, NoCookies: true, Roles: signedIn},
		contract.Case{Name: "me-session", Path: "/api/clicktocall/me"},
		contract.Case{Name: "calls", Path: "/api/clicktocall/calls", Query: url.Values{"limit": {"2"}}, Headers: tok, NoCookies: true, Roles: signedIn},
		contract.Case{
			Name: "call-no-number", Method: "POST", Path: "/api/clicktocall/call", Headers: tok, NoCookies: true,
			Body: map[string]any{"number": "call me"}, Roles: signedIn,
		},
		contract.Case{
			Name: "call", Method: "POST", Path: "/api/clicktocall/call", Headers: tok, NoCookies: true,
			Body: map[string]any{"number": "+49 30 23125 000"}, Roles: signedIn,
		},
		contract.Case{Name: "beyond-purpose", Path: "/api/users", Query: url.Values{"limit": {"1"}}, Headers: tok, NoCookies: true, Roles: signedIn},
		contract.Case{Name: "revoke", Method: "DELETE", Path: "/api/tokens/{ctc_token_id}", Headers: tok, NoCookies: true, Roles: signedIn},
		contract.Case{
			Name: "start-second", Method: "POST", Path: "/api/clicktocall/pairings", Headers: poll2, NoCookies: true,
			Body:     map[string]any{"client_name": "Another browser"},
			Capture:  map[string]string{"pairing2": "data.id", "code2": "data.code"},
			Volatile: []string{"data.code"},
		},
		contract.Case{Name: "deny", Method: "POST", Path: "/api/clicktocall/pairings/deny", Body: map[string]any{"code": "{code2}"}},
		contract.Case{Name: "poll-denied", Method: "POST", Path: "/api/clicktocall/pairings/{pairing2}/token", Headers: poll2, NoCookies: true},
		contract.Case{
			Name: "audit", Path: "/api/audit-log",
			Query: url.Values{"target_type": {"click_to_call_pairing"}, "limit": {"2"}},
		},
	)
}
