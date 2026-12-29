//go:build contract

package contract_test

import (
	"net/url"

	"github.com/neodeskapp/neopbx/neopbx-server/console/contract"
)

// Sign-in through an OpenID Connect provider or the directory, and their
// settings. The seed points the provider Fernhill Login and the directory
// at the fake ones of the test stack, on ports that change from run to
// run, so their addresses are volatile. A browser session needs a step-up
// to change them; the owner makes the changes with an API token instead,
// which needs none, so no step-up of this group reaches the groups after
// it.
func init() {
	signedOut := contract.Roles("signed-out")
	owner := contract.Roles("owner")
	bearer := map[string]string{"Authorization": "Bearer {secret:token}"}
	// The addresses of the fake provider and directory change per run
	providerAddresses := []string{"data.items[*].issuer_url"}
	const icon = `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 20 20"><path d="M10 1 19 10 10 19 1 10Z"/></svg>`
	contract.Group("identity",
		contract.Case{Name: "options", Path: "/api/auth/sign-in-options"},
		contract.Case{Name: "start-unknown", Path: "/api/auth/oidc/999999999/start", Roles: signedOut},
		contract.Case{
			Name: "callback-without-cookie", Path: "/api/auth/oidc/callback",
			Query: url.Values{"state": {"started-elsewhere"}, "code": {"a-code"}}, Roles: signedOut,
		},
		contract.Case{
			Name: "backchannel-logout-refused", Method: "POST", Path: "/api/auth/oidc/1/backchannel-logout", Roles: signedOut, NoCookies: true,
			RawBody: "logout_token=not-a-token", ContentType: "application/x-www-form-urlencoded",
		},
		contract.Case{Name: "step-up-local-account", Path: "/api/auth/oidc/step-up"},

		contract.Case{Name: "providers", Path: "/api/settings/oidc/providers", Volatile: providerAddresses},
		// The callback address a new provider is registered with: the
		// console address the stack sets (NEOPBX_PUBLIC_URL), for
		// integration.view only
		contract.Case{Name: "redirect-url", Path: "/api/settings/oidc/redirect-url"},
		contract.Case{Name: "directory", Path: "/api/settings/ldap", Volatile: []string{"data.port"}},
		contract.Case{
			Name: "create-before-step-up", Method: "POST", Path: "/api/settings/oidc/providers",
			Body: map[string]any{"name": "Contract Login", "issuer_url": "https://login.example.com", "client_id": "neopbx"},
		},
		contract.Case{
			Name: "token", Method: "POST", Path: "/api/tokens", StepUp: true,
			Body:  map[string]any{"name": "Identity script", "permissions": []string{"integration.view", "integration.edit"}},
			Roles: owner, Capture: map[string]string{"token_id": "data.item.id"},
			CaptureSecret: map[string]string{"token": "data.token"},
		},
		contract.Case{
			Name: "create-bad-issuer", Method: "POST", Path: "/api/settings/oidc/providers",
			Body:  map[string]any{"name": "Contract Login", "issuer_url": "ftp://login.example.com", "client_id": "neopbx"},
			Roles: owner, Headers: bearer, NoCookies: true,
		},
		contract.Case{
			Name: "create", Method: "POST", Path: "/api/settings/oidc/providers",
			Body: map[string]any{
				"name": "Contract Login", "issuer_url": "https://login.example.com", "client_id": "neopbx",
				"client_secret": "contract-client-secret",
			},
			Roles: owner, Headers: bearer, NoCookies: true, Capture: map[string]string{"provider": "data.id"},
		},
		contract.Case{Name: "read", Path: "/api/settings/oidc/providers/{provider}"},
		contract.Case{Name: "read-accounts-stopping", Path: "/api/settings/oidc/providers/{provider}", Query: url.Values{"if_fresh_sign_in_days": {"30"}}},
		contract.Case{
			Name: "change", Method: "PATCH", Path: "/api/settings/oidc/providers/{provider}",
			Body: map[string]any{"name": "Contract SSO", "client_secret": ""}, Roles: owner, Headers: bearer, NoCookies: true,
		},
		contract.Case{
			Name: "icon-before-step-up", Method: "PUT", Path: "/api/settings/oidc/providers/{provider}/icon",
			RawBody: icon, ContentType: "image/svg+xml", Roles: owner,
		},
		contract.Case{
			Name: "icon-invalid", Method: "PUT", Path: "/api/settings/oidc/providers/{provider}/icon",
			RawBody: "not an image", ContentType: "application/octet-stream", Roles: owner, Headers: bearer, NoCookies: true,
		},
		contract.Case{
			Name: "icon-upload", Method: "PUT", Path: "/api/settings/oidc/providers/{provider}/icon",
			RawBody: icon, ContentType: "application/octet-stream", Roles: owner, Headers: bearer, NoCookies: true,
		},
		contract.Case{
			Name: "icon-preview", Path: "/api/settings/oidc/providers/{provider}/icon",
			Roles: owner, Headers: bearer, NoCookies: true,
		},
		contract.Case{
			Name: "icon-preview-head", Method: "HEAD", Path: "/api/settings/oidc/providers/{provider}/icon",
			Roles: owner, Headers: bearer, NoCookies: true,
		},
		contract.Case{
			Name: "icon-disabled-provider", Path: "/api/auth/oidc/{provider}/icon", Roles: owner, NoCookies: true,
		},
		contract.Case{
			Name: "enable-with-icon", Method: "PATCH", Path: "/api/settings/oidc/providers/{provider}",
			Body: map[string]any{"enabled": true}, Roles: owner, Headers: bearer, NoCookies: true,
		},
		contract.Case{
			Name: "options-with-icon", Path: "/api/auth/sign-in-options", Roles: owner, NoCookies: true,
		},
		contract.Case{
			Name: "icon-public", Path: "/api/auth/oidc/{provider}/icon", Roles: owner, NoCookies: true,
		},
		contract.Case{
			Name: "icon-public-head", Method: "HEAD", Path: "/api/auth/oidc/{provider}/icon", Roles: owner, NoCookies: true,
		},
		contract.Case{
			Name: "icon-remove", Method: "DELETE", Path: "/api/settings/oidc/providers/{provider}/icon",
			Roles: owner, Headers: bearer, NoCookies: true,
		},
		contract.Case{
			Name: "icon-removed", Path: "/api/settings/oidc/providers/{provider}/icon", Roles: owner, Headers: bearer, NoCookies: true,
		},
		contract.Case{
			Name: "discover-private", Method: "POST", Path: "/api/settings/oidc/discover",
			Body: map[string]any{"issuer_url": "http://127.0.0.1:9/realms/x"}, Roles: owner, Headers: bearer, NoCookies: true,
		},
		contract.Case{Name: "delete", Method: "DELETE", Path: "/api/settings/oidc/providers/{provider}"},
		contract.Case{
			Name: "delete-by-token", Method: "DELETE", Path: "/api/settings/oidc/providers/{provider}",
			Roles: owner, Headers: bearer, NoCookies: true,
		},

		contract.Case{
			Name: "directory-bad", Method: "PATCH", Path: "/api/settings/ldap",
			Body: map[string]any{"security": "tls9"}, BadBody: "security is none, starttls or ldaps", Roles: owner, Headers: bearer, NoCookies: true,
		},
		contract.Case{
			Name: "directory-save", Method: "PATCH", Path: "/api/settings/ldap",
			Body: map[string]any{"timeout_seconds": 10}, Roles: owner, Headers: bearer, NoCookies: true, Volatile: []string{"data.port"},
		},
		contract.Case{
			Name: "directory-sync-dry", Method: "POST", Path: "/api/settings/ldap/sync", Body: map[string]any{"dry_run": true},
			Roles: owner, Headers: bearer, NoCookies: true, Volatile: []string{"data.at"},
		},
		contract.Case{
			Name: "directory-test-blocked", Method: "POST", Path: "/api/settings/ldap/test",
			Body: map[string]any{"host": "169.254.169.254", "port": 389, "security": "none", "bind_password": "test-only-bind"}, Roles: owner,
			Headers: bearer, NoCookies: true,
		},
		// Another server than the saved one: the stored bind password does
		// not go there (decision P151b)
		contract.Case{
			Name: "directory-test-elsewhere-needs-the-password", Method: "POST", Path: "/api/settings/ldap/test",
			Body: map[string]any{"host": "directory.elsewhere.example", "port": 636, "security": "ldaps"}, Roles: owner, Headers: bearer, NoCookies: true,
		},
		contract.Case{Name: "token-revoke", Method: "DELETE", Path: "/api/tokens/{token_id}", Roles: owner},
	)
}
