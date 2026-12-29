//go:build contract

package contract_test

import (
	"net/url"

	"github.com/neodeskapp/neopbx/neopbx-server/console/contract"
)

// Lookup providers (docs/lookup.md). The seed adds the provider "NeoDesk"
// pointed at the test stack's fake NeoDesk, on a port that changes from
// run to run, so its addresses and the links it answers are volatile.
// Changes need a step-up from a browser session; the owner makes them with
// an API token instead, so no step-up of this group reaches the groups
// after it. The provider the cases add points at this machine without an
// allowed network, so its test is refused by the address guard and never
// leaves the machine.
func init() {
	owner := contract.Roles("owner")
	bearer := map[string]string{"Authorization": "Bearer {secret:token}"}
	seeded := []string{"data.items[*].base_url", "data.items[*].status"}
	links := []string{"data.items[*].open_url", "data.items[*].devices[*].open_url", "data.contact.open_url", "data.contact.devices[*].open_url"}
	contract.Group("lookup",
		contract.Case{Name: "templates", Path: "/api/lookup/templates"},
		contract.Case{Name: "providers", Path: "/api/lookup/providers", Query: url.Values{"limit": {"10"}}, Volatile: seeded},
		contract.Case{
			Name: "create-before-step-up", Method: "POST", Path: "/api/lookup/providers",
			Body: map[string]any{"name": "Contract CRM", "template": "rest_json", "base_url": "https://crm.example.com"},
		},
		contract.Case{
			Name: "token", Method: "POST", Path: "/api/tokens", StepUp: true,
			Body:  map[string]any{"name": "Lookup script", "permissions": []string{"integration.view", "integration.edit"}},
			Roles: owner, Capture: map[string]string{"token_id": "data.item.id"},
			CaptureSecret: map[string]string{"token": "data.token"},
		},
		contract.Case{
			Name: "create-bad-url", Method: "POST", Path: "/api/lookup/providers",
			Body:  map[string]any{"name": "Contract CRM", "template": "rest_json", "base_url": "ftp://crm.example.com"},
			Roles: owner, Headers: bearer, NoCookies: true,
		},
		contract.Case{
			Name: "create", Method: "POST", Path: "/api/lookup/providers",
			Body: map[string]any{"name": "Contract CRM", "template": "rest_json", "base_url": "https://127.0.0.1:9",
				"secret": "contract-api-key", "log_calls": true, "timeout_ms": 1000},
			Roles: owner, Headers: bearer, NoCookies: true, Capture: map[string]string{"provider": "data.id"},
		},
		contract.Case{Name: "redirect-url", Path: "/api/lookup/redirect-url", Volatile: []string{"data.redirect_url", "data.redirect_key"}},
		contract.Case{
			Name: "create-oauth-without-client", Method: "POST", Path: "/api/lookup/providers",
			Body:  map[string]any{"name": "Contract OAuth", "template": "rest_json", "base_url": "https://127.0.0.1:9", "auth_kind": "oauth2"},
			Roles: owner, Headers: bearer, NoCookies: true,
		},
		contract.Case{
			Name: "create-oauth", Method: "POST", Path: "/api/lookup/providers",
			Body: map[string]any{"name": "Contract OAuth", "template": "rest_json", "base_url": "https://127.0.0.1:9", "auth_kind": "oauth2",
				"secret": "contract-client-secret", "enabled": false, "oauth": map[string]any{"grant": "authorization_code", "client_id": "neopbx",
					"authorize_url": "https://127.0.0.1:9/authorize", "token_url": "https://127.0.0.1:9/token", "scopes": "contacts.read",
					"issuer": "https://127.0.0.1:9", "revoke_url": "https://127.0.0.1:9/revoke", "redirect_key": "contract"}},
			Roles: owner, Headers: bearer, NoCookies: true, Capture: map[string]string{"oauth": "data.id"},
		},
		contract.Case{Name: "sign-in-before-step-up", Method: "POST", Path: "/api/lookup/providers/{oauth}/sign-in"},
		contract.Case{
			Name: "sign-in-by-token", Method: "POST", Path: "/api/lookup/providers/{oauth}/sign-in",
			Roles: owner, Headers: bearer, NoCookies: true,
		},
		contract.Case{
			Name: "sign-out-by-token", Method: "DELETE", Path: "/api/lookup/providers/{oauth}/sign-in",
			Roles: owner, Headers: bearer, NoCookies: true,
		},
		contract.Case{
			Name: "callback-of-a-provider-without-a-sign-in", Path: "/api/lookup/callback/contract",
			Query: url.Values{"state": {"made-up"}, "code": {"made-up"}}, Roles: owner,
		},
		contract.Case{
			Name: "delete-oauth", Method: "DELETE", Path: "/api/lookup/providers/{oauth}",
			Roles: owner, Headers: bearer, NoCookies: true,
		},
		contract.Case{Name: "read", Path: "/api/lookup/providers/{provider}"},
		contract.Case{
			Name: "change", Method: "PATCH", Path: "/api/lookup/providers/{provider}",
			Body: map[string]any{"name": "Contract CRM 2", "cache_seconds": 60}, Roles: owner, Headers: bearer, NoCookies: true,
		},
		contract.Case{
			Name: "change-host-without-secret", Method: "PATCH", Path: "/api/lookup/providers/{provider}",
			Body: map[string]any{"base_url": "https://127.0.0.2:9"}, Roles: owner, Headers: bearer, NoCookies: true,
		},
		contract.Case{
			Name: "test-refused-address", Method: "POST", Path: "/api/lookup/providers/{provider}/test",
			Body: map[string]any{"number": "030 23125700"}, Roles: owner, Headers: bearer, NoCookies: true,
			Volatile: []string{"data.duration_ms", "data.requests[*].duration_ms"},
		},
		contract.Case{
			Name: "test-bad-number", Method: "POST", Path: "/api/lookup/providers/{provider}/test",
			Body: map[string]any{"number": "hello"}, Roles: owner, Headers: bearer, NoCookies: true,
		},
		contract.Case{
			Name: "test-no-email-lookup", Method: "POST", Path: "/api/lookup/providers/{provider}/test",
			Body: map[string]any{"email": "pia@fernhill-it.example"}, Roles: owner, Headers: bearer, NoCookies: true,
			Volatile: []string{"data.duration_ms", "data.requests[*].duration_ms"},
		},
		contract.Case{
			Name: "order-incomplete", Method: "PUT", Path: "/api/lookup/providers/order",
			Body: map[string]any{"ids": []string{"{provider}"}}, Roles: owner, Headers: bearer, NoCookies: true,
		},
		contract.Case{Name: "search", Path: "/api/lookup/search", Query: url.Values{"q": {"vogel"}}, Volatile: links},
		contract.Case{Name: "search-providers", Path: "/api/lookup/search/providers"},
		contract.Case{Name: "search-short", Path: "/api/lookup/search", Query: url.Values{"q": {"v"}}, Roles: owner},
		contract.Case{Name: "lookup-without-a-call", Path: "/api/phonebook/lookup", Query: url.Values{"number": {"+493023125700"}}},
		contract.Case{Name: "lookup-own-call", Path: "/api/phonebook/lookup", Query: url.Values{"number": {"300"}}, Roles: contract.Roles("user")},
		contract.Case{
			Name: "create-contact-refused-address", Method: "POST", Path: "/api/lookup/providers/{provider}/contacts",
			Body: map[string]any{"number": "030 23125799", "first_name": "Pia"},
		},
		contract.Case{Name: "delete", Method: "DELETE", Path: "/api/lookup/providers/{provider}"},
		contract.Case{
			Name: "delete-by-token", Method: "DELETE", Path: "/api/lookup/providers/{provider}",
			Roles: owner, Headers: bearer, NoCookies: true,
		},
		contract.Case{Name: "token-revoke", Method: "DELETE", Path: "/api/tokens/{token_id}", Roles: owner},
	)
}
