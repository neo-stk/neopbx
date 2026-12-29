//go:build contract

package contract_test

import (
	"net/url"

	"github.com/neodeskapp/neopbx/neopbx-server/console/contract"
)

// API tokens: each turn proves its password, makes a read-only token, uses it without cookies,
// and revokes it. The token is a secret: it is masked in every answer.
func init() {
	bearer := map[string]string{"Authorization": "Bearer {secret:token}"}
	contract.Group("tokens",
		contract.Case{Name: "list", Path: "/api/tokens"},
		contract.Case{Name: "list-all", Path: "/api/tokens", Query: url.Values{"all": {"1"}}},
		contract.Case{Name: "current-session", Path: "/api/tokens/current"},
		contract.Case{
			Name: "create-without-name", Method: "POST", Path: "/api/tokens", StepUp: true,
			Body: map[string]any{"read_only": true}, BadBody: "name is required", Roles: contract.Roles("owner"),
		},
		contract.Case{
			Name: "create-expiry-too-far", Method: "POST", Path: "/api/tokens", StepUp: true,
			Body:  map[string]any{"name": "Wallboard script", "expires_at": "2099-01-01T00:00:00.000Z"},
			Roles: contract.Roles("owner"),
		},
		contract.Case{
			Name: "create-without-step-up", Method: "POST", Path: "/api/tokens",
			Body: map[string]any{"name": "Wallboard script", "permissions": []string{"account.view"}, "read_only": true},
		},
		contract.Case{
			Name: "create", Method: "POST", Path: "/api/tokens", StepUp: true,
			Body: map[string]any{
				"name": "Wallboard script", "permissions": []string{"account.view"}, "read_only": true,
			},
			Capture:       map[string]string{"token_id": "data.item.id"},
			CaptureSecret: map[string]string{"token": "data.token"},
		},
		contract.Case{
			Name: "current", Path: "/api/tokens/current", Headers: bearer, NoCookies: true,
		},
		contract.Case{
			Name: "use", Path: "/api/users", Query: url.Values{"limit": {"1"}}, Headers: bearer, NoCookies: true,
		},
		contract.Case{
			Name: "use-beyond-permissions", Path: "/api/departments", Headers: bearer, NoCookies: true,
		},
		contract.Case{
			Name: "use-to-write", Method: "PATCH", Path: "/api/me", Headers: bearer, NoCookies: true,
			Body: map[string]any{"first_name": "Script"},
		},
		contract.Case{
			Name: "bad-token", Path: "/api/tokens/current", NoCookies: true,
			Headers: map[string]string{"Authorization": "Bearer npt_not_a_token_of_this_server"},
			Roles:   contract.Roles("signed-out"),
		},
		contract.Case{Name: "revoke", Method: "DELETE", Path: "/api/tokens/{token_id}"},
		contract.Case{Name: "revoke-again", Method: "DELETE", Path: "/api/tokens/{token_id}"},
		contract.Case{Name: "current-revoked", Path: "/api/tokens/current", Headers: bearer, NoCookies: true},
		contract.Case{
			Name: "audit", Path: "/api/audit-log",
			Query: url.Values{"target_type": {"api_token"}, "limit": {"2"}},
		},
		contract.Case{
			Name: "audit-bad-time", Path: "/api/audit-log",
			Query: url.Values{"from": {"yesterday"}}, Roles: contract.Roles("owner"),
		},
	)
}
