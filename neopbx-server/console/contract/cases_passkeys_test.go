//go:build contract

package contract_test

import (
	"github.com/neodeskapp/neopbx/neopbx-server/console/contract"
)

// Passkeys. The suite reaches the server at 127.0.0.1 over plain HTTP,
// where browsers offer no passkeys and the server refuses every ceremony
// (passkey_unavailable), so the cases record the guards and refusals; the
// ceremonies themselves are tested in package console with a software
// authenticator and in the browser tests.
func init() {
	signedOut := contract.Roles("signed-out")
	contract.Group("passkeys",
		contract.Case{Name: "list", Path: "/api/me/passkeys"},
		contract.Case{Name: "options-before-step-up", Method: "POST", Path: "/api/me/passkeys/options"},
		contract.Case{
			Name: "add-unavailable", Method: "POST", Path: "/api/me/passkeys",
			Body: map[string]any{"ceremony": "no such ceremony", "name": "Laptop", "credential": map[string]any{"id": "x"}},
		},
		contract.Case{
			Name: "rename-missing", Method: "PATCH", Path: "/api/me/passkeys/999999999",
			Body: map[string]any{"name": "Laptop"},
		},
		contract.Case{Name: "remove-before-step-up", Method: "DELETE", Path: "/api/me/passkeys/999999999"},
		contract.Case{
			Name: "step-up", Method: "POST", Path: "/api/auth/step-up", Roles: contract.Roles("owner"),
			Body: map[string]any{"password": "{secret:e2e_password}"},
		},
		contract.Case{Name: "options", Method: "POST", Path: "/api/me/passkeys/options", Roles: contract.Roles("owner")},
		contract.Case{Name: "remove-missing", Method: "DELETE", Path: "/api/me/passkeys/999999999", Roles: contract.Roles("owner")},
		contract.Case{Name: "step-up-options", Method: "POST", Path: "/api/auth/step-up/passkey"},
		contract.Case{
			Name: "sign-in-options", Method: "POST", Path: "/api/auth/passkey/options",
			Body: map[string]any{}, Roles: signedOut, NoSession: true,
		},
		contract.Case{
			Name: "sign-in", Method: "POST", Path: "/api/auth/passkey",
			Body:  map[string]any{"ceremony": "no such ceremony", "credential": map[string]any{"id": "x"}},
			Roles: signedOut, NoSession: true,
		},
	)
}
