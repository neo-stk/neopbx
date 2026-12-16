package console

import (
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// Everything about an account with a system role follows the rules of the
// sign-in settings, not only its role and how one signs in as it (decision
// P151d): its second factor, its sign-ins, its memberships and an app
// invitation for it. With the setting off a token changes none of these
// and nothing changes; a browser session needs a step-up; an account
// without a system role is not affected. Bulk address confirmation leaves
// such accounts out.
func TestATokenChangesNothingAboutAnAccountWithASystemRole(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		dept := defaultDepartment(t, owner)
		owner.stepUp(ownerPassword)
		bea := owner.do("POST", "/api/users", map[string]any{"username": "bea", "email": "bea@fernhill-it.example",
			"password": "bea-password-1", "department_id": dept, "role": "user"}).want(t, 201, "bea").data()["user"].(map[string]any)["id"].(string)
		owner.do("PUT", "/api/users/"+bea+"/system-role", map[string]any{"role": "system_admin"}).want(t, 200, "bea system admin")
		ben := s.addUser(owner, "ben", dept, "user")
		owner.do("PATCH", "/api/settings/accounts", map[string]any{"public_url": "https://pbx.fernhill-it.example"}).want(t, 200, "console address")
		script := s.client("192.0.2.200")
		script.bearer = owner.do("POST", "/api/tokens", map[string]any{"name": "setup script", "full": true}).want(t, 201, "token").data()["token"].(string)
		refused := func(what string, a answer) {
			t.Helper()
			if a.status != 403 || a.code() != "token_sign_in_settings_off" {
				t.Errorf("%s by a token with the setting off: %d %s", what, a.status, a.raw)
			}
		}

		// An app invitation, before bea ever signed in
		refused("an app invitation", script.do("POST", "/api/users/"+bea+"/app-invitations", map[string]any{"hours": 24}))

		s.login("bea", "bea-password-1", "192.0.2.201")
		s.login("ben", "ben-password", "192.0.2.202")
		sessions := func(id string) []any {
			return owner.do("GET", "/api/users/"+id+"/sessions", nil).want(t, 200, "sessions").items()
		}
		if len(sessions(bea)) != 1 {
			t.Fatalf("bea has %d sessions", len(sessions(bea)))
		}
		sid := sessions(bea)[0].(map[string]any)["id"].(string)
		if _, err := db.Exec(t.Context(), `UPDATE accounts SET second_factor = 'totp', totp_secret = 'sealed', recovery_codes = 'x' WHERE id = `+bea); err != nil {
			t.Fatal(err)
		}

		// Tokens never remove a second factor; the route says so first
		if a := script.do("DELETE", "/api/users/"+bea+"/second-factor", nil); a.status != 403 || a.code() != "token_not_allowed" {
			t.Errorf("the second factor removed by a token: %d %s", a.status, a.raw)
		}
		refused("every sign-in ended", script.do("DELETE", "/api/users/"+bea+"/sessions", nil))
		refused("one sign-in ended", script.do("DELETE", "/api/users/"+bea+"/sessions/"+sid, nil))
		refused("a membership changed", script.do("PUT", "/api/departments/"+dept+"/members/"+bea, map[string]any{"role": "manager"}))
		refused("a membership removed", script.do("DELETE", "/api/departments/"+dept+"/members/"+bea, nil))

		var factor, role string
		if err := db.QueryRow(t.Context(), `SELECT second_factor FROM accounts WHERE id = `+bea).Scan(&factor); err != nil || factor != "totp" {
			t.Errorf("the second factor is %q (%v)", factor, err)
		}
		if n := len(sessions(bea)); n != 1 {
			t.Errorf("bea has %d sessions after the refusals", n)
		}
		if err := db.QueryRow(t.Context(), `SELECT role FROM memberships WHERE account_id = `+bea).Scan(&role); err != nil || role != "user" {
			t.Errorf("bea's membership is %q (%v)", role, err)
		}
		var invitations int
		if err := db.QueryRow(t.Context(), `SELECT COUNT(*) FROM app_invitations WHERE account_id = `+bea).Scan(&invitations); err != nil || invitations != 0 {
			t.Errorf("%d app invitations for bea (%v)", invitations, err)
		}

		// An account without a system role is not affected
		script.do("DELETE", "/api/users/"+ben+"/sessions", nil).want(t, 200, "ben's sign-ins ended by a token")
		script.do("PUT", "/api/departments/"+dept+"/members/"+ben, map[string]any{"role": "manager"}).want(t, 200, "ben's membership by a token")

		// Bulk address confirmation leaves bea out
		got := script.do("POST", "/api/users/email-confirmations", map[string]any{"user_ids": []string{bea}}).want(t, 200, "confirmations").data()
		skipped := got["skipped"].([]any)
		if len(skipped) != 1 || skipped[0].(map[string]any)["code"] != "system_role_account" {
			t.Errorf("bulk confirmation of a system admin: %v", got)
		}

		// A session needs a step-up; after it the change goes through
		fresh := s.login("olivia", ownerPassword, "192.0.2.203")
		if a := fresh.do("DELETE", "/api/users/"+bea+"/sessions", nil); a.status != 403 || a.code() != "step_up_required" {
			t.Errorf("bea's sign-ins ended without a step-up: %d %s", a.status, a.raw)
		}
		fresh.stepUp(ownerPassword)
		fresh.do("DELETE", "/api/users/"+bea+"/sessions", nil).want(t, 200, "bea's sign-ins ended after a step-up")
		fresh.do("DELETE", "/api/users/"+bea+"/second-factor", nil).want(t, 200, "bea's second factor removed after a step-up")
		fresh.do("PUT", "/api/departments/"+dept+"/members/"+bea, map[string]any{"role": "manager"}).want(t, 200, "bea's membership after a step-up")
	})
}
