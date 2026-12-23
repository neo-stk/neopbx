//go:build contract

package contract_test

import (
	"net/url"

	"github.com/neodeskapp/neopbx/neopbx-server/console/contract"
)

// The mail settings, the test mail, the outbox and "Forgot password". The
// test stack writes every mail into a folder (NEOPBX_MAIL_SINK_DIR), and
// devseed saves settings for a made-up mail server, so a test mail goes
// out without a network. The outbox grows with the notices of every
// sign-in before this group, so its rows are not compared.
func init() {
	signedOut := contract.Roles("signed-out")
	owner := contract.Roles("owner")
	contract.Group("mail",
		contract.Case{Name: "settings", Path: "/api/settings/mail"},
		contract.Case{
			Name: "save-before-step-up", Method: "PUT", Path: "/api/settings/mail",
			Body: map[string]any{"host": "smtp.fernhill.example", "security": "starttls",
				"from_address": "telefonanlage@fernhill.example", "from_name": "Fernhill IT"},
		},
		contract.Case{
			Name: "outbox", Path: "/api/settings/mail/outbox", Query: url.Values{"limit": {"5"}},
			Volatile: []string{"data.items", "data.total"}, VolatileHeaders: []string{"?Content-Encoding", "?Vary"},
		},
		contract.Case{
			Name: "test-mail", Method: "POST", Path: "/api/settings/mail/test",
			Body: map[string]any{"to": "it@fernhill.example"},
		},
		contract.Case{
			Name: "test-mail-bad-address", Method: "POST", Path: "/api/settings/mail/test",
			Body: map[string]any{"to": "not an address"}, Roles: owner,
		},

		// The same answer whether an account fits or not
		contract.Case{
			Name: "password-reset-unknown", Method: "POST", Path: "/api/auth/password-reset",
			Body: map[string]any{"login": "nobody_at_fernhill"}, Roles: signedOut, NoSession: true,
		},
		contract.Case{
			Name: "password-reset-empty", Method: "POST", Path: "/api/auth/password-reset",
			Body: map[string]any{"login": " "}, Roles: signedOut, NoSession: true,
		},
	)
}
