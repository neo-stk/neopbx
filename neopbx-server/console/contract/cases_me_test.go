//go:build contract

package contract_test

import (
	"net/url"

	"github.com/neodeskapp/neopbx/neopbx-server/console/contract"
)

// Your own account: profile, sessions, password, second factor, and the
// sign-in settings. Codes and step-ups count against a limit of ten per
// address in five minutes: the group sends two.
func init() {
	user := contract.Roles("user")
	owner := contract.Roles("owner")
	contract.Group("me",
		contract.Case{Name: "read", Path: "/api/me"},
		contract.Case{
			Name: "update", Method: "PATCH", Path: "/api/me",
			Body: map[string]any{"time_zone": "Europe/Berlin", "formats": "de-DE", "clock": "24h"},
		},
		contract.Case{
			Name: "update-bad-clock", Method: "PATCH", Path: "/api/me",
			Body: map[string]any{"clock": "36h"}, BadBody: "clock is 12h, 24h or empty", Roles: user,
		},
		contract.Case{
			Name: "update-back", Method: "PATCH", Path: "/api/me",
			Body: map[string]any{"time_zone": "", "formats": "", "clock": ""},
		},
		// A new address of one's own needs a step-up first; the seed's
		// addresses are confirmed, so no confirmation waits to be sent
		contract.Case{
			Name: "update-email-before-step-up", Method: "PATCH", Path: "/api/me",
			Body: map[string]any{"email": "someone.new@fernhill-it.example"}, Roles: user,
		},
		contract.Case{Name: "email-confirmation-send", Method: "POST", Path: "/api/me/email-confirmation"},
		contract.Case{Name: "email-confirmation-cancel", Method: "DELETE", Path: "/api/me/email-confirmation"},
		contract.Case{Name: "sessions", Path: "/api/me/sessions"},
		// Whatever this account did in the run so far; one entry, as a longer
		// list is compressed
		contract.Case{Name: "security-events", Path: "/api/me/security-events", Query: url.Values{"limit": {"1"}}, Volatile: []string{"data.items", "data.total", "data.limit"}},
		contract.Case{Name: "end-session-missing", Method: "DELETE", Path: "/api/me/sessions/999999999"},

		// The password: a wrong current one, then a change and back
		contract.Case{
			Name: "password-wrong", Method: "PUT", Path: "/api/me/password",
			Body: map[string]any{"current_password": "not the password at all", "new_password": "a long enough phrase for ben"},
		},
		contract.Case{
			Name: "password-change", Method: "PUT", Path: "/api/me/password", Roles: user,
			Body: map[string]any{"current_password": "{secret:e2e_password}", "new_password": "a long enough phrase for ben"},
		},
		contract.Case{
			Name: "password-back", Method: "PUT", Path: "/api/me/password", Roles: user,
			Body: map[string]any{"current_password": "a long enough phrase for ben", "new_password": "{secret:e2e_password}"},
		},

		// The second factor: start it and confirm with a wrong code; the
		// account keeps signing in without one
		contract.Case{Name: "totp-start", Method: "POST", Path: "/api/me/second-factor/totp"},
		contract.Case{
			Name: "totp-wrong-code", Method: "POST", Path: "/api/me/second-factor/totp/confirm",
			Body: map[string]any{"code": "000000"}, Roles: user,
		},
		contract.Case{Name: "second-factor-remove", Method: "DELETE", Path: "/api/me/second-factor"},
		contract.Case{Name: "recovery-codes", Method: "POST", Path: "/api/me/second-factor/recovery-codes"},

		// The sign-in settings need server.config, and a step-up to change
		contract.Case{Name: "settings", Path: "/api/settings/accounts"},
		contract.Case{
			Name: "settings-before-step-up", Method: "PATCH", Path: "/api/settings/accounts",
			Body: map[string]any{"login_max_failures": 10},
		},
		contract.Case{
			Name: "step-up", Method: "POST", Path: "/api/auth/step-up",
			Body: map[string]any{"password": "{secret:e2e_password}"}, Roles: owner,
		},
		contract.Case{
			Name: "settings-bad", Method: "PATCH", Path: "/api/settings/accounts",
			Body: map[string]any{"sessions_per_account": 0}, Roles: owner,
		},
		contract.Case{
			Name: "settings-save", Method: "PATCH", Path: "/api/settings/accounts",
			Body: map[string]any{"login_max_failures": 10}, Roles: owner,
		},
		contract.Case{Name: "recovery-codes-after-step-up", Method: "POST", Path: "/api/me/second-factor/recovery-codes", Roles: owner},
		contract.Case{Name: "sessions-page", Path: "/api/me/sessions", Query: url.Values{"limit": {"1"}, "offset": {"1000"}}, Volatile: []string{"data.total"}},
	)
}
