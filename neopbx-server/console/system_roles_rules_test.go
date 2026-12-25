package console

import (
	"strings"
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// Who holds a system role decides who may change the server's settings,
// integrations and roles, so it follows the rules of the sign-in settings
// (decision P151c). An API token gives or takes a system role, changes
// what one holds, or disables, enables or deletes an account that has
// one, only while the server lets tokens change sign-in settings, and the
// owners are told before it takes effect. A browser session needs a
// step-up. Department roles and accounts without a system role are not
// affected.
func TestASystemRoleChangesOnlyUnderTheSignInSettingRules(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s, relay := mailServer(t, db)
		owner := s.setup()
		configureMail(t, owner, relay)
		owner.do("PATCH", "/api/settings/accounts", map[string]any{"public_url": "https://pbx.fernhill-it.example"}).want(t, 200, "console address")
		if _, err := db.Exec(t.Context(), `UPDATE accounts SET email = 'olivia@fernhill-it.example', email_confirmed = 1, email_confirmed_by_holder = 1 WHERE username = 'olivia'`); err != nil {
			t.Fatal(err)
		}
		dept := defaultDepartment(t, owner)
		account := func(username string) string {
			a := owner.do("POST", "/api/users", map[string]any{"username": username, "department_id": dept, "role": "user"}).want(t, 201, "account")
			return a.data()["user"].(map[string]any)["id"].(string)
		}
		ben, clara := account("ben"), account("clara")
		role := func(id string) string {
			return owner.do("GET", "/api/users/"+id, nil).want(t, 200, "account").data()["system_role"].(string)
		}
		script := s.client("192.0.2.150")
		script.bearer = owner.do("POST", "/api/tokens", map[string]any{"name": "provisioning", "full": true}).want(t, 201, "token").data()["token"].(string)
		permissions := func(role string) []any {
			return owner.do("GET", "/api/roles/"+role, nil).want(t, 200, "role").data()["permissions"].([]any)
		}
		notices := func(from int) int {
			n := 0
			for _, m := range relay.Mails()[from:] {
				got := readMail(t, m)
				if got.to == "olivia@fernhill-it.example" && got.subject == "An API token changed a system role or an account that holds one" &&
					strings.Contains(got.text, "system roles, which decide who may change server settings") {
					n++
				}
			}
			return n
		}
		refused := func(what string, a answer) {
			t.Helper()
			if a.status != 403 || a.code() != "token_sign_in_settings_off" {
				t.Errorf("%s by a token with the setting off: %d %s", what, a.status, a.raw)
			}
		}

		// The setting is off: a token touches no system role
		refused("owner role given", script.do("PUT", "/api/users/"+ben+"/system-role", map[string]any{"role": "owner"}))
		refused("system admin role given", script.do("PUT", "/api/users/"+ben+"/system-role", map[string]any{"role": "system_admin"}))
		refused("a system role's permissions", script.do("PUT", "/api/roles/system_admin/permissions", map[string]any{"permissions": permissions("system_admin")}))
		if got := role(ben); got != "" {
			t.Fatalf("a token gave the system role %q with the setting off", got)
		}
		// What does not change who holds a system role stays as it was
		script.do("PUT", "/api/roles/manager/permissions", map[string]any{"permissions": permissions("manager")}).want(t, 200, "a department role's permissions")
		script.do("POST", "/api/users/"+clara+"/disable", nil).want(t, 200, "an account without a system role disabled")
		script.do("POST", "/api/users/"+clara+"/enable", nil).want(t, 200, "an account without a system role enabled")

		// A session needs a step-up; a fresh sign-in is none
		fresh := s.login("olivia", ownerPassword, "192.0.2.151")
		if a := fresh.do("PUT", "/api/users/"+ben+"/system-role", map[string]any{"role": "system_admin"}); a.status != 403 || a.code() != "step_up_required" {
			t.Fatalf("a system role given without a step-up: %d %s", a.status, a.raw)
		}
		fresh.stepUp(ownerPassword)
		fresh.do("PUT", "/api/users/"+ben+"/system-role", map[string]any{"role": "system_admin"}).want(t, 200, "system admin given after a step-up")
		if role(ben) != "system_admin" {
			t.Fatal("the system role was not given")
		}

		// An account with a system role is not disabled or deleted by a token
		refused("a system admin disabled", script.do("POST", "/api/users/"+ben+"/disable", nil))
		refused("a system admin deleted", script.do("DELETE", "/api/users/"+ben, nil))
		refused("a system role taken", script.do("PUT", "/api/users/"+ben+"/system-role", map[string]any{"role": ""}))
		if role(ben) != "system_admin" {
			t.Fatal("a token changed a system admin with the setting off")
		}
		fresh.do("POST", "/api/users/"+ben+"/disable", nil).want(t, 200, "a system admin disabled in a stepped-up session")
		refused("a system admin enabled", script.do("POST", "/api/users/"+ben+"/enable", nil))
		fresh.do("POST", "/api/users/"+ben+"/enable", nil).want(t, 200, "a system admin enabled in a stepped-up session")

		// The setting is on: the owners are told before the change
		fresh.do("PATCH", "/api/settings/accounts", map[string]any{"api_tokens_change_sign_in": true}).want(t, 200, "allow tokens")
		s.deliver()
		before := len(relay.Mails())
		script.do("PUT", "/api/users/"+clara+"/system-role", map[string]any{"role": "owner"}).want(t, 200, "owner given by a token")
		if got := notices(before); got != 1 {
			t.Errorf("an owner given by a token: the owners got %d notices as it was answered", got)
		}
		before = len(relay.Mails())
		script.do("PUT", "/api/roles/system_admin/permissions", map[string]any{"permissions": permissions("system_admin")}).want(t, 200, "a system role's permissions by a token")
		if got := notices(before); got != 1 {
			t.Errorf("a system role's permissions by a token: the owners got %d notices", got)
		}
		// No notice, no change
		relay.RejectRecipients("550 5.1.1 no such user")
		if a := script.do("PUT", "/api/users/"+clara+"/system-role", map[string]any{"role": ""}); a.status != 409 || a.code() != "relay_notice_not_sent" {
			t.Errorf("an owner role taken whose notice was refused: %d %s", a.status, a.raw)
		}
		if a := script.do("DELETE", "/api/users/"+ben, nil); a.status != 409 || a.code() != "relay_notice_not_sent" {
			t.Errorf("a system admin deleted whose notice was refused: %d %s", a.status, a.raw)
		}
		relay.RejectRecipients("")
		if role(clara) != "owner" || role(ben) != "system_admin" {
			t.Errorf("a system role changed although the owners were not told: clara %q, ben %q", role(clara), role(ben))
		}
	})
}

// A session's change of a system role needs the step-up and is not held
// back by mail. The other owners are told with it whenever mail works, the
// one who made it is not; with mail off it goes through, and the event
// log has it and one entry that says the owners could not be told
// (decisions P151c, P151d).
func TestASessionsSystemRoleChangeIsToldToTheOtherOwners(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s, relay := mailServer(t, db)
		owner := s.setup()
		owner.stepUp(ownerPassword)
		configureMail(t, owner, relay)
		dept := defaultDepartment(t, owner)
		account := func(username string) string {
			a := owner.do("POST", "/api/users", map[string]any{"username": username, "department_id": dept, "role": "user"}).want(t, 201, "account")
			return a.data()["user"].(map[string]any)["id"].(string)
		}
		clara, ben := account("clara"), account("ben")
		for user, addr := range map[string]string{"olivia": "olivia@fernhill-it.example", "clara": "clara@fernhill-it.example"} {
			if _, err := db.Exec(t.Context(), `UPDATE accounts SET email = ?, email_confirmed = 1 WHERE username = ?`, addr, user); err != nil {
				t.Fatal(err)
			}
		}
		owner.do("PUT", "/api/users/"+clara+"/system-role", map[string]any{"role": "owner"}).want(t, 200, "second owner")
		s.deliver()
		notices := func(from int) map[string]int {
			got := map[string]int{}
			for _, m := range relay.Mails()[from:] {
				if p := readMail(t, m); p.subject == "A system role changed" {
					if !strings.Contains(p.text, "olivia changed the system roles, which decide who may change server settings") {
						t.Errorf("the notice does not say who changed what:\n%s", p.text)
					}
					got[p.to]++
				}
			}
			return got
		}

		before := len(relay.Mails())
		owner.do("PUT", "/api/users/"+ben+"/system-role", map[string]any{"role": "system_admin"}).want(t, 200, "system admin given")
		s.deliver()
		if got := notices(before); len(got) != 1 || got["clara@fernhill-it.example"] != 1 {
			t.Errorf("with mail on, the notices of a session's change: %v, want one to clara", got)
		}
		if n := auditCount(t, db, "security.owners_not_told"); n != 0 {
			t.Errorf("with mail on, %d entries say the owners were not told", n)
		}

		// The other owners hear of it also when the browser does not wait
		// for the answer
		before = len(relay.Mails())
		owner.hangUp = true
		owner.do("PUT", "/api/users/"+ben+"/system-role", map[string]any{"role": ""}).want(t, 200, "system admin taken")
		owner.do("PUT", "/api/users/"+ben+"/system-role", map[string]any{"role": "system_admin"}).want(t, 200, "system admin given again")
		owner.hangUp = false
		s.deliver()
		if got := notices(before); len(got) != 1 || got["clara@fernhill-it.example"] != 2 {
			t.Errorf("the notices of two changes whose caller hung up: %v, want two to clara", got)
		}

		// Mail off: the change is not held back, and the audit log has it
		owner.do("PUT", "/api/settings/mail", map[string]any{"host": "", "from_address": "pbx@fernhill-it.example"}).want(t, 200, "mail off")
		changes := auditCount(t, db, "account.system_role_changed")
		before = len(relay.Mails())
		owner.do("PUT", "/api/users/"+ben+"/system-role", map[string]any{"role": ""}).want(t, 200, "system admin taken with mail off")
		s.deliver()
		if auditCount(t, db, "account.system_role_changed") != changes+1 {
			t.Error("the change with mail off is not in the audit log")
		}
		if got := notices(before); len(got) != 0 {
			t.Errorf("notices went out with mail off: %v", got)
		}
		if n := auditCount(t, db, "security.owners_not_told"); n != 1 {
			t.Errorf("with mail off, %d entries say the owners were not told, want 1", n)
		}
	})
}
