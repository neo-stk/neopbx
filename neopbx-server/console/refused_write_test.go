package console

import (
	"fmt"
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/console/signinsettings"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// A write that its writer refuses for want of the sign-in settings' proof
// answers as a refusal with its sentence, never as a server error, and
// changes nothing (decision P151e). The walk goes over every route that
// changes something about an account with a system role or what a system
// role grants: with the check's proofs taken away, a stepped-up owner
// passes each route's own rules, and the writer behind it refuses.
func TestEveryRouteAnswersAWriteRefusedForWantOfProofAsARefusal(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		dept := defaultDepartment(t, owner)
		owner.stepUp(ownerPassword)
		ids := map[string]string{}
		for _, u := range []struct{ name, role string }{{"clara", "owner"}, {"bea", "system_admin"}} {
			ids[u.name] = owner.do("POST", "/api/users", map[string]any{"username": u.name, "email": u.name + "@fernhill-it.example",
				"password": u.name + "-password-1", "department_id": dept, "role": "user"}).want(t, 201, u.name).data()["user"].(map[string]any)["id"].(string)
			owner.do("PUT", "/api/users/"+ids[u.name]+"/system-role", map[string]any{"role": u.role}).want(t, 200, u.name+" "+u.role)
		}
		perms := owner.do("GET", "/api/roles/system_admin", nil).data()["permissions"]
		state := func(id string) string {
			var email, pw, role, status, factor string
			var confirmed bool
			if err := db.QueryRow(t.Context(), `SELECT email, email_confirmed, password_hash, system_role, status, second_factor FROM accounts WHERE id = ?`, id).
				Scan(&email, &confirmed, &pw, &role, &status, &factor); err != nil {
				t.Fatal(err)
			}
			count := func(q string, args ...any) int {
				var n int
				if err := db.QueryRow(t.Context(), q, args...).Scan(&n); err != nil {
					t.Fatal(err)
				}
				return n
			}
			return fmt.Sprintf("%s %v %s %s %s %s m%d p%d l%d i%d s%d", email, confirmed, pw, role, status, factor,
				count(`SELECT COUNT(*) FROM memberships WHERE account_id = ?`, id),
				count(`SELECT COUNT(*) FROM panel_access WHERE subject = ?`, "account:"+id),
				count(`SELECT COUNT(*) FROM password_links WHERE account_id = ?`, id),
				count(`SELECT COUNT(*) FROM app_invitations WHERE account_id = ?`, id),
				count(`SELECT COUNT(*) FROM sessions WHERE account_id = ?`, id))
		}
		for _, who := range []string{"clara", "bea"} {
			s.login(who, who+"-password-1", "192.0.2.221")
		}
		roleRows := func() string {
			var n int
			if err := db.QueryRow(t.Context(), `SELECT COUNT(*) FROM panel_access WHERE subject = 'role:system_admin'`).Scan(&n); err != nil {
				t.Fatal(err)
			}
			return fmt.Sprint(n)
		}
		before := map[string]string{"clara": state(ids["clara"]), "bea": state(ids["bea"]), "roles": roleRows()}

		signinsettings.LoseProofsForTest(t)
		refused := 0
		for _, who := range []string{"clara", "bea"} {
			id := ids[who]
			for _, st := range []struct {
				name, method, path string
				body               any
			}{
				{"password link", "POST", "/api/users/" + id + "/password-link", nil},
				{"address", "PATCH", "/api/users/" + id, map[string]any{"email": "it-help@elsewhere.example"}},
				{"address unconfirmed", "PATCH", "/api/users/" + id, map[string]any{"email_confirmed": false}},
				{"app invitation", "POST", "/api/users/" + id + "/app-invitations", map[string]any{"hours": 24}},
				{"end sessions", "DELETE", "/api/users/" + id + "/sessions", nil},
				{"disable", "POST", "/api/users/" + id + "/disable", nil},
				{"system role", "PUT", "/api/users/" + id + "/system-role", map[string]any{"role": ""}},
				{"membership", "PUT", "/api/departments/" + dept + "/members/" + id, map[string]any{"role": "manager"}},
				{"membership removed", "DELETE", "/api/departments/" + dept + "/members/" + id, nil},
				{"panel access", "PUT", "/api/users/" + id + "/panel-access", map[string]any{"sections": map[string]string{"settings": "read"}}},
				{"delete", "DELETE", "/api/users/" + id, nil},
			} {
				a := owner.do(st.method, st.path, st.body)
				if a.status >= 500 {
					t.Errorf("%s, %s: %d %s %q", who, st.name, a.status, a.code(), a.errText())
					continue
				}
				if a.status == 403 && a.code() == "step_up_required" {
					refused++
				}
			}
		}
		for _, st := range []struct {
			name, path string
			body       any
		}{
			{"system role's permissions", "/api/roles/system_admin/permissions", map[string]any{"permissions": perms}},
			{"system role's panel access", "/api/roles/system_admin/panel-access", map[string]any{"sections": map[string]string{"settings": "read"}}},
		} {
			a := owner.do("PUT", st.path, st.body)
			if a.status >= 500 {
				t.Errorf("%s: %d %s %q", st.name, a.status, a.code(), a.errText())
			} else if a.status == 403 && a.code() == "step_up_required" {
				refused++
			}
		}
		// Every write above reaches its writer: none may slip past the walk
		if refused < 20 {
			t.Errorf("only %d writes were refused by their writer; the walk no longer reaches them", refused)
		}
		after := map[string]string{"clara": state(ids["clara"]), "bea": state(ids["bea"]), "roles": roleRows()}
		for k := range before {
			if before[k] != after[k] {
				t.Errorf("%s changed: %s -> %s", k, before[k], after[k])
			}
		}
	})
}
