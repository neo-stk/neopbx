//go:build contract

package contract_test

import (
	"github.com/neodeskapp/neopbx/neopbx-server/console/contract"
)

// The server's certificate. The test stack runs with HTTPS off, so ACME
// cannot answer a challenge and refuses to order. A browser session needs
// a step-up for the writes, an API token with server.config none: the
// system admin shows the refusal of the session, then writes with a token
// it makes and revokes. No step-up here, so later groups do not lean on
// one. The owner only reads: its step-up of the group auth may still
// count.
func init() {
	sysAdmin := contract.Roles("signed-out", "manager", "system_admin")
	admin := contract.Roles("system_admin")
	bearer := map[string]string{"Authorization": "Bearer {secret:certs_token}"}
	// Each server makes its own self-signed certificate
	volatile := []string{"data.active", "data.sources"}
	contract.Group("certificates",
		contract.Case{Name: "status", Path: "/api/certificates", Volatile: volatile},
		contract.Case{
			Name: "settings-without-step-up", Method: "PATCH", Path: "/api/certificates/settings",
			Body: map[string]any{"acme_email": "admin@example.com"}, Roles: sysAdmin,
		},
		contract.Case{
			Name: "upload-no-certificate", Method: "POST", Path: "/api/certificates/upload",
			Body:  map[string]any{"certificate_pem": "not a certificate", "private_key_pem": "not a key"},
			Roles: sysAdmin,
		},
		contract.Case{
			Name: "token", Method: "POST", Path: "/api/tokens", StepUp: true,
			Body:          map[string]any{"name": "Certificate script", "permissions": []string{"server.config"}},
			Roles:         admin,
			Capture:       map[string]string{"certs_token_id": "data.item.id"},
			CaptureSecret: map[string]string{"certs_token": "data.token"},
		},
		contract.Case{
			Name: "settings-bad-host", Method: "PATCH", Path: "/api/certificates/settings",
			Body: map[string]any{"public_host": "pbx_example"}, Roles: admin, Headers: bearer, NoCookies: true,
		},
		contract.Case{
			Name: "settings-save", Method: "PATCH", Path: "/api/certificates/settings",
			Body:  map[string]any{"acme_email": "admin@example.com"},
			Roles: admin, Headers: bearer, NoCookies: true, Volatile: volatile,
		},
		// An empty text removes the saved value again
		contract.Case{
			Name: "settings-clear", Method: "PATCH", Path: "/api/certificates/settings",
			Body:  map[string]any{"acme_email": ""},
			Roles: admin, Headers: bearer, NoCookies: true, Volatile: volatile,
		},
		contract.Case{
			Name: "source-unknown", Method: "POST", Path: "/api/certificates/source",
			Body: map[string]any{"source": "letsencrypt"}, BadBody: "source is acme, uploaded, files or self_signed",
			Roles: admin, Headers: bearer, NoCookies: true,
		},
		contract.Case{
			Name: "source-files-without-files", Method: "POST", Path: "/api/certificates/source",
			Body: map[string]any{"source": "files"}, Roles: admin, Headers: bearer, NoCookies: true,
		},
		contract.Case{
			Name: "source", Method: "POST", Path: "/api/certificates/source",
			Body: map[string]any{"source": "self_signed"}, Roles: admin, Headers: bearer, NoCookies: true,
			Volatile: volatile,
		},
		contract.Case{
			Name: "upload-wrong", Method: "POST", Path: "/api/certificates/upload",
			Body:  map[string]any{"certificate_pem": "not a certificate", "private_key_pem": "not a key"},
			Roles: admin, Headers: bearer, NoCookies: true,
		},
		contract.Case{
			Name: "use-now-without-step-up", Method: "POST", Path: "/api/certificates/use-now", Roles: sysAdmin,
		},
		contract.Case{
			Name: "use-now-nothing-waits", Method: "POST", Path: "/api/certificates/use-now",
			Roles: admin, Headers: bearer, NoCookies: true,
		},
		contract.Case{
			Name: "acme-order-no-challenge", Method: "POST", Path: "/api/certificates/acme/order",
			Body: map[string]any{"force": true}, Roles: sysAdmin,
		},
		contract.Case{
			Name: "acme-order-by-token", Method: "POST", Path: "/api/certificates/acme/order",
			Body: map[string]any{"force": true}, Roles: admin, Headers: bearer, NoCookies: true,
		},
		contract.Case{
			Name: "self-signed", Method: "POST", Path: "/api/certificates/self-signed",
			Roles: sysAdmin, Volatile: volatile,
		},
		contract.Case{
			Name: "self-signed-by-token", Method: "POST", Path: "/api/certificates/self-signed",
			Roles: admin, Headers: bearer, NoCookies: true, Volatile: volatile,
		},
		contract.Case{Name: "token-revoke", Method: "DELETE", Path: "/api/tokens/{certs_token_id}", Roles: admin},
	)
}
