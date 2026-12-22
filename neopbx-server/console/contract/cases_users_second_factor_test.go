//go:build contract

package contract_test

import "github.com/neodeskapp/neopbx/neopbx-server/console/contract"

// The authenticator app from its start to a used-up recovery code (#2612):
// the owner makes an account for the signed-out role's turn, which signs in
// with it, turns the app on, signs in with a code and with a recovery code,
// and sees that code refused the second time. The account goes at the end;
// the roles' own accounts keep signing in without a second factor. Codes
// count against a limit of ten per address in five minutes (cases_auth): the
// group sends four.
func init() {
	signedOut := contract.Roles("signed-out")
	login := map[string]any{"username": "f.brandt", "password": "a long enough phrase for finn"}
	challenge := map[string]string{"challenge": "data.challenge"}
	contract.Group("users-second-factor",
		contract.Case{
			Name: "account", Method: "POST", Path: "/api/users", As: "owner", Roles: signedOut,
			Body: map[string]any{"username": "f.brandt", "password": "a long enough phrase for finn",
				"first_name": "Finn", "last_name": "Brandt", "role": "user"},
			Capture: map[string]string{"account": "data.user.id"},
		},
		// This session stays in the turn's browser for the setup
		contract.Case{Name: "sign-in", Method: "POST", Path: "/api/auth/login", Body: login, Roles: signedOut},
		contract.Case{
			Name: "app-start", Method: "POST", Path: "/api/me/second-factor/totp", Roles: signedOut,
			CaptureSecret: map[string]string{"app_secret": "data.secret"},
		},
		contract.Case{
			Name: "app-confirm", Method: "POST", Path: "/api/me/second-factor/totp/confirm", Roles: signedOut,
			Body:          map[string]any{"code": "{code}"},
			Compute:       map[string]string{"code": "totp(secret:app_secret)"},
			CaptureSecret: map[string]string{"recovery_code": "data.recovery_codes[0]"},
		},
		contract.Case{Name: "sign-out", Method: "POST", Path: "/api/auth/logout", Roles: signedOut},

		contract.Case{
			Name: "code-asked", Method: "POST", Path: "/api/auth/login", Body: login,
			Roles: signedOut, NoSession: true, CaptureSecret: challenge,
		},
		contract.Case{
			Name: "code", Method: "POST", Path: "/api/auth/login/second-factor",
			Body:    map[string]any{"challenge": "{secret:challenge}", "code": "{next_code}"},
			Compute: map[string]string{"next_code": "totp_next(secret:app_secret)"},
			Roles:   signedOut, NoSession: true,
		},
		contract.Case{
			Name: "recovery-code-asked", Method: "POST", Path: "/api/auth/login", Body: login,
			Roles: signedOut, NoSession: true, CaptureSecret: challenge,
		},
		contract.Case{
			Name: "recovery-code", Method: "POST", Path: "/api/auth/login/second-factor",
			Body:  map[string]any{"challenge": "{secret:challenge}", "code": "{secret:recovery_code}"},
			Roles: signedOut, NoSession: true,
		},
		contract.Case{
			Name: "recovery-code-asked-again", Method: "POST", Path: "/api/auth/login", Body: login,
			Roles: signedOut, NoSession: true, CaptureSecret: challenge,
		},
		contract.Case{
			Name: "recovery-code-used", Method: "POST", Path: "/api/auth/login/second-factor",
			Body:  map[string]any{"challenge": "{secret:challenge}", "code": "{secret:recovery_code}"},
			Roles: signedOut, NoSession: true,
		},
		contract.Case{Name: "delete-account", Method: "DELETE", Path: "/api/users/{account}", As: "owner", Roles: signedOut},
	)
}
