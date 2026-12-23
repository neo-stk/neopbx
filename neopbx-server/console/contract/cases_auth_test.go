//go:build contract

package contract_test

import (
	"net/url"
	"strings"

	"github.com/neodeskapp/neopbx/neopbx-server/console/contract"
)

// Sign-in, the second factor, step-up, password links, sign in as, and
// sign-out. The sign-ins of other accounts go without the session cookie
// and keep none of the answer's cookies, so the role's own browser stays
// as it is. Codes and step-ups count against a limit of ten per address
// in five minutes (console/limits): the group sends three.
func init() {
	signedOut := contract.Roles("signed-out")
	owner := contract.Roles("owner")
	contract.Group("auth",
		contract.Case{Name: "state", Path: "/api/auth/state"},
		contract.Case{Name: "verify", Path: "/api/auth/verify"},
		contract.Case{
			Name: "setup-done", Method: "POST", Path: "/api/setup",
			Body:  map[string]any{"username": "second_owner", "password": "a long enough phrase for nobody"},
			Roles: signedOut,
		},
		contract.Case{
			Name: "login-without-password", Method: "POST", Path: "/api/auth/login",
			Body: map[string]any{"username": "e2e_user"}, BadBody: "password is required",
			Roles: signedOut, NoSession: true,
		},
		contract.Case{
			Name: "login-wrong-password", Method: "POST", Path: "/api/auth/login",
			Body:  map[string]any{"username": "e2e_user", "password": "not the password at all"},
			Roles: signedOut, NoSession: true,
		},
		contract.Case{
			Name: "login-without-csrf", Method: "POST", Path: "/api/auth/login",
			Body:  map[string]any{"username": "e2e_user", "password": "{secret:e2e_password}"},
			Roles: signedOut, NoSession: true, NoCSRF: true,
		},
		contract.Case{
			Name: "login-second-factor-asked", Method: "POST", Path: "/api/auth/login",
			Body:  map[string]any{"username": "e2e_second_factor", "password": "{secret:e2e_password}"},
			Roles: signedOut, NoSession: true,
			CaptureSecret: map[string]string{"challenge": "data.challenge"},
		},
		contract.Case{
			Name: "login-second-factor", Method: "POST", Path: "/api/auth/login/second-factor",
			Body:    map[string]any{"challenge": "{secret:challenge}", "code": "{code}"},
			Compute: map[string]string{"code": "totp(secret:second_factor_totp_secret)"},
			Roles:   signedOut, NoSession: true,
		},
		contract.Case{
			Name: "login-second-factor-unknown", Method: "POST", Path: "/api/auth/login/second-factor",
			Body:  map[string]any{"challenge": "no such challenge", "code": "123456"},
			Roles: signedOut, NoSession: true,
		},

		// Password links: an expired one from the seed, and a new one of an
		// account the owner makes and deletes again
		contract.Case{Name: "link-expired", Path: "/api/auth/password-links/{secret:expired_password_link}", Roles: signedOut},
		contract.Case{
			Name: "link-account", Method: "POST", Path: "/api/users", As: "owner", Roles: signedOut,
			Body:          map[string]any{"username": "l.berger", "first_name": "Lina", "last_name": "Berger"},
			Capture:       map[string]string{"linked": "data.user.id"},
			CaptureSecret: map[string]string{"link": "data.password_link.url"},
		},
		contract.Case{
			Name: "link-peek", Path: "/api/auth/password-links/{secret:link_token}", Roles: signedOut,
			Compute: map[string]string{"link_token": "fragment(secret:link)"},
		},
		contract.Case{
			Name: "link-short-password", Method: "POST", Path: "/api/auth/password-links/{secret:link_token}",
			Body: map[string]any{"password": "short"}, Roles: signedOut, NoSession: true,
		},
		contract.Case{
			Name: "link-use", Method: "POST", Path: "/api/auth/password-links/{secret:link_token}",
			Body: map[string]any{"password": "a long enough phrase for lina"}, Roles: signedOut, NoSession: true,
		},
		contract.Case{
			Name: "link-used", Path: "/api/auth/password-links/{secret:link_token}", Roles: signedOut,
		},
		contract.Case{Name: "link-account-deleted", Method: "DELETE", Path: "/api/users/{linked}", As: "owner", Roles: signedOut},

		// A link that confirms a new address: an unknown one is refused
		// without saying more
		contract.Case{Name: "email-confirmation-unknown", Path: "/api/auth/email-confirmations/" + strings.Repeat("0", 64), Roles: signedOut},
		contract.Case{
			Name: "email-confirm-unknown", Method: "POST", Path: "/api/auth/email-confirmations/" + strings.Repeat("0", 64),
			Roles: signedOut, NoSession: true,
		},

		// Step-up and sign in as: the owner proves the password again,
		// signs in as e2e_user, extends and stops
		contract.Case{
			Name: "step-up-wrong", Method: "POST", Path: "/api/auth/step-up",
			Body: map[string]any{"password": "not the password at all"}, Roles: contract.Roles("signed-out", "owner"),
		},
		contract.Case{
			Name: "impersonation-before-step-up", Method: "POST", Path: "/api/impersonation/start",
			Body: map[string]any{"user_id": "999999999", "reason": "Checking a call forward"},
		},
		contract.Case{
			Name: "step-up", Method: "POST", Path: "/api/auth/step-up",
			Body: map[string]any{"password": "{secret:e2e_password}"}, Roles: owner,
		},
		contract.Case{
			Name: "impersonation-target", Path: "/api/users", Query: url.Values{"q": {"e2e_user"}}, Roles: owner,
			Capture: map[string]string{"target": "data.items[0].id"},
		},
		contract.Case{
			Name: "impersonation-without-reason", Method: "POST", Path: "/api/impersonation/start",
			Body: map[string]any{"user_id": "{target}", "reason": ""}, Roles: owner,
		},
		contract.Case{
			Name: "impersonation-start", Method: "POST", Path: "/api/impersonation/start",
			Body: map[string]any{"user_id": "{target}", "reason": "Checking a call forward"}, Roles: owner,
		},
		contract.Case{Name: "impersonation-me", Path: "/api/me", Roles: owner},
		contract.Case{Name: "impersonation-extend", Method: "POST", Path: "/api/impersonation/extend"},
		contract.Case{Name: "impersonation-stop", Method: "POST", Path: "/api/impersonation/stop"},

		// Sign-out last: the cases after it see the session gone
		contract.Case{Name: "logout-everywhere", Method: "POST", Path: "/api/auth/logout-everywhere", Volatile: []string{"?data.ended"}},
		contract.Case{Name: "verify-after-logout-everywhere", Path: "/api/auth/verify"},
		contract.Case{Name: "logout", Method: "POST", Path: "/api/auth/logout"},
	)
}
