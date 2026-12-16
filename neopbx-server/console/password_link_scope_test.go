package console

import (
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/authn"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// linkToken is the token of a password link's address.
func linkToken(t *testing.T, url any) string {
	t.Helper()
	s, _ := url.(string)
	_, token, ok := strings.Cut(s, "/set-password#")
	if !ok || len(token) != 64 {
		t.Fatalf("password link %q", s)
	}
	return token
}

// A password link an admin made sets the password of the account for
// whoever holds it, so it works only while its maker may still manage the
// account: not once the account outranks the maker or left the maker's
// departments, nor once the maker lost the role, was disabled or deleted.
// Every refusal is the answer of a link that does not exist.
func TestPasswordLinkFollowsTheMakersReach(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		owner.stepUp(ownerPassword)
		sales := s.department(owner, "Sales")
		support := s.department(owner, "Support")
		mid := s.addUser(owner, "mia", sales, "manager")
		mia := s.login("mia", "mia-password", "192.0.2.161")
		mia.stepUp("mia-password")
		anon := s.client("203.0.113.20")

		link := func(by *client, id string) string {
			t.Helper()
			return linkToken(t, by.do("POST", "/api/users/"+id+"/password-link", nil).want(t, 201, "password link").data()["url"])
		}
		works := func(token, what string) {
			t.Helper()
			anon.do("GET", "/api/auth/password-links/"+token, nil).want(t, 200, what)
		}
		dead := func(token, what string) {
			t.Helper()
			if a := anon.do("GET", "/api/auth/password-links/"+token, nil); a.status != 404 || a.code() != "link_invalid" {
				t.Errorf("%s: peek %d %s", what, a.status, a.raw)
			}
			if a := anon.do("POST", "/api/auth/password-links/"+token, map[string]any{"password": "taken-over-password-1"}); a.status != 404 ||
				a.code() != "link_invalid" {
				t.Errorf("%s: use %d %s", what, a.status, a.raw)
			}
		}

		// The account gets a system role
		nora := s.addUser(owner, "nora", sales, "user")
		token := link(mia, nora)
		works(token, "the manager's link")
		owner.do("PUT", "/api/users/"+nora+"/system-role", map[string]any{"role": "system_admin"}).want(t, 200, "promote")
		dead(token, "a link for an account above its maker")
		owner.do("PUT", "/api/users/"+nora+"/system-role", map[string]any{"role": ""}).want(t, 200, "demote")
		// The promotion ended the link for good (P151e): a new one from here
		dead(token, "a link the promotion ended, also once the role is gone")
		token = link(mia, nora)
		works(token, "a new link back in the manager's reach")

		// The account gets the maker's rank in the department
		owner.do("PUT", "/api/departments/"+sales+"/members/"+nora, map[string]any{"role": "manager"}).want(t, 200, "same rank")
		dead(token, "a link for an account of the maker's rank")
		owner.do("PUT", "/api/departments/"+sales+"/members/"+nora, map[string]any{"role": "user"}).want(t, 200, "back to user")
		works(token, "a user again")

		// The account moves to a department the maker does not manage
		owner.do("PUT", "/api/departments/"+support+"/members/"+nora, map[string]any{"role": "user"}).want(t, 200, "also in support")
		dead(token, "a link for an account that is also in another department")
		owner.do("DELETE", "/api/departments/"+sales+"/members/"+nora, nil).want(t, 200, "out of sales")
		dead(token, "a link for an account that moved to another department")
		owner.do("PUT", "/api/departments/"+sales+"/members/"+nora, map[string]any{"role": "user"}).want(t, 200, "back to sales")
		owner.do("DELETE", "/api/departments/"+support+"/members/"+nora, nil).want(t, 200, "out of support")
		works(token, "back in the maker's department")

		// A link made with an API token is the token account's link
		full := mia.do("POST", "/api/tokens", map[string]any{"name": "script", "full": true}).want(t, 201, "token").data()["token"].(string)
		script := s.client("192.0.2.163")
		script.bearer = full
		ulf := s.addUser(owner, "ulf", sales, "user")
		byToken := linkToken(t, script.do("POST", "/api/users/"+ulf+"/password-link", nil).want(t, 201, "a token makes a link").data()["url"])
		works(byToken, "the token's link")
		owner.do("PUT", "/api/users/"+ulf+"/system-role", map[string]any{"role": "system_admin"}).want(t, 200, "promote ulf")
		dead(byToken, "a token's link for an account above the token's account")

		// The first link of a new account is its maker's too
		made := mia.do("POST", "/api/users", map[string]any{"username": "lena", "department_id": sales, "role": "user"}).want(t, 201, "mia adds lena")
		first := linkToken(t, made.data()["password_link"].(map[string]any)["url"])
		works(first, "the link of a new account")
		lena := made.data()["user"].(map[string]any)["id"].(string)
		owner.do("PUT", "/api/users/"+lena+"/system-role", map[string]any{"role": "system_admin"}).want(t, 200, "promote lena")
		dead(first, "the first link of an account that got a system role")

		// The maker loses the role
		owner.do("PUT", "/api/departments/"+sales+"/members/"+mid, map[string]any{"role": "user"}).want(t, 200, "demote the maker")
		dead(token, "a link of a maker who lost the role")
		owner.do("PUT", "/api/departments/"+sales+"/members/"+mid, map[string]any{"role": "manager"}).want(t, 200, "the maker is manager again")
		works(token, "the maker has the role again")

		// The maker is disabled
		owner.do("POST", "/api/users/"+mid+"/disable", nil).want(t, 200, "disable the maker")
		dead(token, "a link of a disabled maker")
		owner.do("POST", "/api/users/"+mid+"/enable", nil).want(t, 200, "enable the maker")
		works(token, "the maker is active again")

		// The maker is deleted
		owner.do("DELETE", "/api/users/"+mid, nil).want(t, 200, "delete the maker")
		dead(token, "a link of a deleted maker")

		// A link the owner made still works and sets the password
		owned := link(owner, nora)
		anon.do("POST", "/api/auth/password-links/"+owned, map[string]any{"password": "nora-new-password-1"}).want(t, 200, "use the owner's link")
		s.login("nora", "nora-new-password-1", "192.0.2.164")
	})
}

// Making a password link for another account in a browser needs a
// step-up, as an app invitation does; an API token needs none.
func TestPasswordLinkNeedsAStepUp(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		nora := s.addUser(owner, "nora", "", "user")
		if a := owner.do("POST", "/api/users/"+nora+"/password-link", nil); a.status != 403 || a.code() != "step_up_required" {
			t.Fatalf("a link without a step-up: %d %s", a.status, a.raw)
		}
		var n int
		id, _ := strconv.ParseInt(nora, 10, 64)
		if err := db.QueryRow(t.Context(), `SELECT COUNT(*) FROM password_links WHERE account_id = ?`, id).Scan(&n); err != nil || n != 0 {
			t.Fatalf("%d links after the refusal (%v)", n, err)
		}
		owner.stepUp(ownerPassword)
		owner.do("POST", "/api/users/"+nora+"/password-link", nil).want(t, 201, "a link after the step-up")
		tok := owner.do("POST", "/api/tokens", map[string]any{"name": "script", "full": true}).want(t, 201, "token").data()["token"].(string)
		script := s.client("192.0.2.170")
		script.bearer = tok
		script.do("POST", "/api/users/"+nora+"/password-link", nil).want(t, 201, "a token needs no step-up")
		// Adding a person answers the first link without a step-up
		s.clock.Add(authn.StepUpWindow + time.Second)
		owner.do("POST", "/api/users", map[string]any{"username": "lena", "role": "user"}).want(t, 201, "add lena")
		if a := owner.do("POST", "/api/users/"+nora+"/password-link", nil); a.status != 403 || a.code() != "step_up_required" {
			t.Fatalf("a link after the step-up ran out: %d %s", a.status, a.raw)
		}
	})
}
