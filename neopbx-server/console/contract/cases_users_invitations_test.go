//go:build contract

package contract_test

import "github.com/neo-stk/neopbx/neopbx-server/console/contract"

// App invitations (docs/app-sign-in.md, Invitation): the owner makes a new
// account without a password in every role's turn, each role tries to
// invite it, and the owner's turn goes through the app's whole path: whose
// invitation it is, the sign-in, the routes refused before the setup, the
// own password, and what a used, withdrawn or unknown code answers.
func init() {
	version := map[string]string{"X-NeoPBX-App-Version": "1"}
	install := map[string]any{"kind": "mobile", "name": "Contract phone"}
	app := map[string]string{"X-NeoPBX-App-Version": "1", "Authorization": "DPoP {secret:inv_access}"}
	owner := contract.Roles("owner")
	times := []string{"data.invitation.created_at", "data.invitation.expires_at"}
	listTimes := []string{"data.items[*].created_at", "data.items[*].expires_at", "data.items[*].ended_at"}
	contract.Group("users-invitations",
		contract.Case{
			Name: "new-account", Method: "POST", Path: "/api/users", As: "owner",
			Body:          map[string]any{"username": "n.berg", "first_name": "Nora", "last_name": "Berg", "role": "user"},
			Capture:       map[string]string{"newcomer": "data.user.id"},
			CaptureSecret: map[string]string{"newcomer_link": "data.password_link.url"},
		},
		contract.Case{
			Name: "step-up", Method: "POST", Path: "/api/auth/step-up",
			Body: map[string]any{"password": "{secret:e2e_password}"}, Roles: owner,
		},
		contract.Case{
			Name: "invite-unknown-hours", Method: "POST", Path: "/api/users/{newcomer}/app-invitations",
			Body: map[string]any{"hours": 5}, BadBody: "hours is 1, 24, 72 or 168", Roles: owner,
		},
		contract.Case{
			Name: "invite", Method: "POST", Path: "/api/users/{newcomer}/app-invitations",
			Body:          map[string]any{"hours": 24},
			CaptureSecret: map[string]string{"invite_link": "data.link"},
			Volatile:      times,
		},
		contract.Case{Name: "list", Path: "/api/users/{newcomer}/app-invitations", Volatile: listTimes},
		contract.Case{Name: "list-head", Method: "HEAD", Path: "/api/users/{newcomer}/app-invitations", Roles: owner},
		contract.Case{
			Name: "app-peek", Method: "POST", Path: "/api/app/invitation", Roles: owner,
			NoCookies: true,
			Compute:   map[string]string{"invite_secret": "enrol_secret(secret:invite_link)"},
			Body:      map[string]any{"secret": "{secret:invite_secret}"},
			Volatile:  []string{"data.expires_at"},
		},
		contract.Case{
			Name: "browser-peek", Method: "POST", Path: "/api/auth/invitation", Roles: owner,
			Body: map[string]any{"secret": "{secret:invite_secret}"}, Volatile: []string{"data.expires_at"},
		},
		contract.Case{
			Name: "redeem", Method: "POST", Path: "/api/app/sign-in/invitation", Roles: owner,
			Headers: version, NoCookies: true, InstallProof: &contract.InstallProof{},
			Body:          map[string]any{"secret": "{secret:invite_secret}", "install": install},
			CaptureSecret: map[string]string{"inv_access": "data.access_token"},
			Volatile:      []string{"data.session_id", "data.access_expires_at", "data.refresh_expires_at"},
		},
		contract.Case{
			Name: "redeem-again", Method: "POST", Path: "/api/app/sign-in/invitation", Roles: owner,
			Headers: version, NoCookies: true, InstallProof: &contract.InstallProof{},
			Body: map[string]any{"secret": "{secret:invite_secret}", "install": install},
		},
		contract.Case{
			Name: "setup-state", Path: "/api/app/setup", Roles: owner,
			Headers: app, NoCookies: true, InstallProof: &contract.InstallProof{Token: "inv_access"},
		},
		contract.Case{
			Name: "before-setup", Method: "POST", Path: "/api/app/sip-credentials", Roles: owner,
			Headers: app, NoCookies: true, InstallProof: &contract.InstallProof{Token: "inv_access"},
		},
		contract.Case{
			Name: "setup-password-too-short", Method: "POST", Path: "/api/app/setup/password", Roles: owner,
			Headers: app, NoCookies: true, InstallProof: &contract.InstallProof{Token: "inv_access"},
			Body: map[string]any{"password": "short"},
		},
		contract.Case{
			Name: "setup-password", Method: "POST", Path: "/api/app/setup/password", Roles: owner,
			Headers: app, NoCookies: true, InstallProof: &contract.InstallProof{Token: "inv_access"},
			Body: map[string]any{"password": "a long enough phrase for nora"},
		},
		contract.Case{
			Name: "setup-passkey-options-after-setup", Method: "POST", Path: "/api/app/setup/passkey/options", Roles: owner,
			Headers: app, NoCookies: true, InstallProof: &contract.InstallProof{Token: "inv_access"},
		},
		contract.Case{
			Name: "setup-passkey-after-setup", Method: "POST", Path: "/api/app/setup/passkey", Roles: owner,
			Headers: app, NoCookies: true, InstallProof: &contract.InstallProof{Token: "inv_access"},
			Body: map[string]any{"ceremony": "unused", "credential": map[string]any{}, "name": "Contract phone"},
		},
		contract.Case{
			Name: "after-setup", Path: "/api/app/setup", Roles: owner,
			Headers: app, NoCookies: true, InstallProof: &contract.InstallProof{Token: "inv_access"},
		},
		contract.Case{Name: "list-after-use", Path: "/api/users/{newcomer}/app-invitations", Roles: owner, Volatile: listTimes},
		contract.Case{Name: "invite-after-use", Method: "POST", Path: "/api/users/{newcomer}/app-invitations", Roles: owner},
		contract.Case{
			Name: "browser-password-used", Method: "POST", Path: "/api/auth/invitation/password", Roles: owner,
			Body: map[string]any{"secret": "{secret:invite_secret}", "password": "another long phrase for nora"},
		},
		// A second new account: its invitation is withdrawn
		contract.Case{
			Name: "second-account", Method: "POST", Path: "/api/users", As: "owner",
			Body:    map[string]any{"username": "l.berg", "first_name": "Lena", "last_name": "Berg", "role": "user"},
			Capture: map[string]string{"second": "data.user.id"},
		},
		contract.Case{
			Name: "invite-second", Method: "POST", Path: "/api/users/{second}/app-invitations", Roles: owner,
			Body:          map[string]any{"hours": 1},
			Capture:       map[string]string{"second_invitation": "data.invitation.id"},
			CaptureSecret: map[string]string{"second_link": "data.link"},
			Volatile:      times,
		},
		contract.Case{Name: "withdraw", Method: "DELETE", Path: "/api/users/{second}/app-invitations/{second_invitation}"},
		contract.Case{Name: "withdraw-again", Method: "DELETE", Path: "/api/users/{second}/app-invitations/{second_invitation}", Roles: owner},
		contract.Case{
			Name: "browser-peek-withdrawn", Method: "POST", Path: "/api/auth/invitation", Roles: owner,
			Compute: map[string]string{"second_secret": "enrol_secret(secret:second_link)"},
			Body:    map[string]any{"secret": "{secret:second_secret}"},
		},
		contract.Case{
			Name: "browser-password-unknown", Method: "POST", Path: "/api/auth/invitation/password", Roles: contract.Roles("signed-out"),
			Body: map[string]any{"secret": "0000000000000000000000000000000000000000000000000000000000000000", "password": "a long enough phrase"},
		},
		contract.Case{
			Name: "app-peek-unknown", Method: "POST", Path: "/api/app/invitation", Roles: contract.Roles("signed-out"),
			NoCookies: true,
			Body:      map[string]any{"secret": "0000000000000000000000000000000000000000000000000000000000000000"},
		},
		contract.Case{Name: "delete-second", Method: "DELETE", Path: "/api/users/{second}", As: "owner"},
		contract.Case{Name: "delete-account", Method: "DELETE", Path: "/api/users/{newcomer}", As: "owner"},
	)
}
