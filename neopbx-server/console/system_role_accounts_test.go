package console

import (
	"strconv"
	"strings"
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// How one signs in as an account with a system role follows the rules of
// the sign-in settings (decision P151d): with the setting off an API
// token makes no password link for such an account and changes neither
// its mail address nor whether that address is confirmed, the token's own
// owner's account included. With the setting on the owners are told
// first, and with no notice there is no change. A browser session needs a
// step-up. Accounts without a system role are not affected.
func TestATokenSignsInAsNoAccountWithASystemRole(t *testing.T) {
	for _, held := range []string{"owner", "system_admin"} {
		t.Run(held, func(t *testing.T) {
			eachDB(t, func(t *testing.T, db *store.DB) {
				s, relay := mailServer(t, db)
				owner := s.setup()
				configureMail(t, owner, relay)
				owner.do("PATCH", "/api/settings/accounts", map[string]any{"public_url": "https://pbx.fernhill-it.example"}).want(t, 200, "console address")
				if _, err := db.Exec(t.Context(), `UPDATE accounts SET email = 'olivia@fernhill-it.example', email_confirmed = 1, email_confirmed_by_holder = 1 WHERE username = 'olivia'`); err != nil {
					t.Fatal(err)
				}
				dept := defaultDepartment(t, owner)
				owner.stepUp(ownerPassword)
				a := owner.do("POST", "/api/users", map[string]any{"username": "bea", "email": "bea@fernhill-it.example",
					"password": "bea-password-1", "department_id": dept, "role": "user"}).want(t, 201, "bea")
				target := a.data()["user"].(map[string]any)["id"].(string)
				owner.do("PUT", "/api/users/"+target+"/system-role", map[string]any{"role": held}).want(t, 200, "bea "+held)
				plain := s.addUser(owner, "ben", dept, "user")
				script := s.client("192.0.2.180")
				script.bearer = owner.do("POST", "/api/tokens", map[string]any{"name": "setup script", "full": true}).want(t, 201, "token").data()["token"].(string)
				address := func(id string) (string, bool) {
					u := owner.do("GET", "/api/users/"+id, nil).want(t, 200, "account").data()
					return u["email"].(string), u["email_confirmed"].(bool)
				}
				wantAddress, wantConfirmed := address(target)
				links := func() int {
					var n int
					if err := db.QueryRow(t.Context(), `SELECT COUNT(*) FROM password_links WHERE account_id = `+target).Scan(&n); err != nil {
						t.Fatal(err)
					}
					return n
				}
				refused := func(what string, a answer) {
					t.Helper()
					if a.status != 403 || a.code() != "token_sign_in_settings_off" {
						t.Errorf("%s by a token with the setting off: %d %s", what, a.status, a.raw)
					}
				}

				// The setting is off
				refused("a password link", script.do("POST", "/api/users/"+target+"/password-link", nil))
				refused("a password link by mail", script.do("POST", "/api/users/"+target+"/password-link", map[string]any{"send_mail": true}))
				refused("a new mail address", script.do("PATCH", "/api/users/"+target, map[string]any{"email": "it-help@elsewhere.example"}))
				// An address sent as confirmed is its holder's to confirm
				// (P151e), refused before the setting, a new one too
				holders := func(what string, a answer) {
					t.Helper()
					if a.status != 409 || a.code() != "email_confirmed_by_holder_only" {
						t.Errorf("%s by a token: %d %s", what, a.status, a.raw)
					}
				}
				holders("a new address sent as confirmed", script.do("PATCH", "/api/users/"+target, map[string]any{"email": "it-help@elsewhere.example", "email_confirmed": true}))
				holders("the address confirmed", script.do("PATCH", "/api/users/"+target, map[string]any{"email_confirmed": true}))
				if links() != 0 {
					t.Error("a token made a password link with the setting off")
				}
				if got, confirmed := address(target); got != wantAddress || confirmed != wantConfirmed {
					t.Errorf("a token changed the address to %q (confirmed %v) with the setting off", got, confirmed)
				}
				// What does not change how one signs in as the account stays open
				script.do("PATCH", "/api/users/"+target, map[string]any{"first_name": "Bea"}).want(t, 200, "a name")
				// An account without a system role is not affected
				script.do("POST", "/api/users/"+plain+"/password-link", nil).want(t, 201, "a password link for an account without a system role")
				script.do("PATCH", "/api/users/"+plain, map[string]any{"email": "ben@elsewhere.example"}).want(t, 200, "an address of an account without a system role")

				// A session needs a step-up; a fresh sign-in is none
				fresh := s.login("olivia", ownerPassword, "192.0.2.181")
				if a := fresh.do("PATCH", "/api/users/"+target, map[string]any{"email": "it-help@elsewhere.example"}); a.status != 403 || a.code() != "step_up_required" {
					t.Errorf("an address changed without a step-up: %d %s", a.status, a.raw)
				}
				fresh.stepUp(ownerPassword)
				fresh.do("POST", "/api/users/"+target+"/password-link", nil).want(t, 201, "a password link in a stepped-up session")

				// The setting is on: the owners are told first, and with no
				// notice there is no change
				fresh.do("PATCH", "/api/settings/accounts", map[string]any{"api_tokens_change_sign_in": true}).want(t, 200, "allow tokens")
				s.deliver()
				before := len(relay.Mails())
				script.do("POST", "/api/users/"+target+"/password-link", nil).want(t, 201, "a password link by a token with the setting on")
				told := 0
				for _, m := range relay.Mails()[before:] {
					if p := readMail(t, m); p.to == "olivia@fernhill-it.example" && p.subject == "An API token changed a system role or an account that holds one" {
						told++
					}
				}
				if told != 1 {
					t.Errorf("a token's password link: the owners got %d notices as it was answered", told)
				}
				relay.RejectRecipients("550 5.1.1 no such user")
				a = script.do("PATCH", "/api/users/"+target, map[string]any{"email": "it-help@elsewhere.example"})
				if a.status != 409 || a.code() != "relay_notice_not_sent" {
					t.Errorf("an address changed whose notice was refused: %d %s", a.status, a.raw)
				}
				if !strings.Contains(a.errText(), "a system role or to an account that holds one") {
					t.Errorf("the refusal does not say what was not changed: %q", a.errText())
				}
				relay.RejectRecipients("")
				if got, _ := address(target); got != wantAddress {
					t.Errorf("the address changed to %q although the owners were not told", got)
				}
			})
		})
	}
}

// The token's own owner's account: the account routes manage no account
// of one's own and the own-account routes take sessions only, so a token
// makes no password link for it and changes neither its address nor its
// password, whatever the setting says.
func TestATokenChangesNothingOfHowItsOwnOwnerSignsIn(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		owner.stepUp(ownerPassword)
		owner.do("PATCH", "/api/settings/accounts", map[string]any{"api_tokens_change_sign_in": true}).want(t, 200, "allow tokens")
		var id int64
		if err := db.QueryRow(t.Context(), `SELECT id FROM accounts WHERE username = 'olivia'`).Scan(&id); err != nil {
			t.Fatal(err)
		}
		olivia := strconv.FormatInt(id, 10)
		script := s.client("192.0.2.185")
		script.bearer = owner.do("POST", "/api/tokens", map[string]any{"name": "setup script", "full": true}).want(t, 201, "token").data()["token"].(string)
		for _, c := range []struct {
			method, path string
			body         map[string]any
		}{
			{"POST", "/api/users/" + olivia + "/password-link", nil},
			{"PATCH", "/api/users/" + olivia, map[string]any{"email": "it-help@elsewhere.example", "email_confirmed": true}},
			{"PATCH", "/api/me", map[string]any{"email": "it-help@elsewhere.example"}},
			{"PUT", "/api/me/password", map[string]any{"current_password": ownerPassword, "new_password": "mallory-chose-this"}},
		} {
			if a := script.do(c.method, c.path, c.body); a.status != 403 {
				t.Errorf("%s %s by the owner's own token: %d %s", c.method, c.path, a.status, a.raw)
			}
		}
		var links int
		if err := db.QueryRow(t.Context(), `SELECT COUNT(*) FROM password_links WHERE account_id = ?`, id).Scan(&links); err != nil {
			t.Fatal(err)
		}
		if links != 0 {
			t.Error("the owner's own token made a password link for the owner")
		}
	})
}

// Panel access caps what a system role holds, so it follows the same
// rules (decision P151d): of a system role, of one account with a system
// role, and of a department role that such an account holds too, since
// the highest level of an account's roles counts.
func TestPanelAccessOfASystemRoleFollowsTheSignInSettingRules(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s, relay := mailServer(t, db)
		owner := s.setup()
		configureMail(t, owner, relay)
		dept := defaultDepartment(t, owner)
		sam := s.addUser(owner, "sam", dept, "user")
		owner.stepUp(ownerPassword)
		owner.do("PUT", "/api/users/"+sam+"/system-role", map[string]any{"role": "system_admin"}).want(t, 200, "sam system admin")
		capped := map[string]any{"sections": map[string]string{"settings": "read", "integrations": "read"}}
		owner.do("PUT", "/api/roles/system_admin/panel-access", capped).want(t, 200, "cap the system admins")
		owner.do("PUT", "/api/roles/user/panel-access", capped).want(t, 200, "cap the role sam holds too")
		owner.do("PUT", "/api/users/"+sam+"/panel-access", capped).want(t, 200, "cap sam")
		samc := s.login("sam", "sam-password", "192.0.2.190")
		samc.stepUp("sam-password")
		ldap := map[string]any{"host": "ldap.elsewhere.example", "port": 636, "security": "ldaps"}
		if a := samc.do("PATCH", "/api/settings/ldap", ldap); a.status != 403 {
			t.Fatalf("a capped system admin set the directory: %d %s", a.status, a.raw)
		}

		script := s.client("192.0.2.191")
		script.bearer = owner.do("POST", "/api/tokens", map[string]any{"name": "setup script", "full": true}).want(t, 201, "token").data()["token"].(string)
		lift := map[string]any{"sections": map[string]string{"settings": "write", "integrations": "write"}}
		for _, path := range []string{"/api/roles/system_admin/panel-access", "/api/roles/user/panel-access", "/api/users/" + sam + "/panel-access"} {
			if a := script.do("PUT", path, lift); a.status != 403 || a.code() != "token_sign_in_settings_off" {
				t.Errorf("PUT %s by a token with the setting off: %d %s", path, a.status, a.raw)
			}
		}
		samc.stepUp("sam-password")
		if a := samc.do("PATCH", "/api/settings/ldap", ldap); a.status != 403 {
			t.Errorf("the cap was lifted by a token with the setting off: %d %s", a.status, a.raw)
		}
		// A department role no account with a system role holds is not affected
		script.do("PUT", "/api/roles/manager/panel-access", lift).want(t, 200, "a department role's panel access")

		fresh := s.login("olivia", ownerPassword, "192.0.2.192")
		if a := fresh.do("PUT", "/api/users/"+sam+"/panel-access", lift); a.status != 403 || a.code() != "step_up_required" {
			t.Errorf("panel access of a system admin without a step-up: %d %s", a.status, a.raw)
		}
		fresh.stepUp(ownerPassword)
		fresh.do("PUT", "/api/users/"+sam+"/panel-access", lift).want(t, 200, "panel access of a system admin in a stepped-up session")
	})
}
