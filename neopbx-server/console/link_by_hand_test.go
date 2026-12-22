package console

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// lastAudit is the details of the newest audit entry of the action.
func lastAudit(t *testing.T, db *store.DB, action string) (actor string, details map[string]any) {
	t.Helper()
	var raw string
	if err := db.QueryRow(t.Context(), `SELECT actor_name, details FROM audit_log WHERE action = ? ORDER BY id DESC LIMIT 1`, action).Scan(&actor, &raw); err != nil {
		t.Fatalf("no audit entry %s: %v", action, err)
	}
	if err := json.Unmarshal([]byte(raw), &details); err != nil {
		t.Fatal(err)
	}
	return actor, details
}

// An admin links a local account to a person of a provider by hand: every
// way in from before ends, only that person signs in to it from then on,
// the audit log names who linked what, and a person has one account
// (#181). Unlinked, it needs a password link.
func TestAnAdminLinksAnAccountToAProviderByHand(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		owner.stepUp(ownerPassword)
		p := idp(t, s)
		id := addProvider(t, owner, p, map[string]any{"auto_provision": false, "group_map": []any{}})
		lea, tom := s.addUser(owner, "lea", "", "user"), s.addUser(owner, "tom", "", "user")
		leaC := s.login("lea", "lea-password", "192.0.2.40")

		// The refused sign-in leaves the person's id for the admin
		if a := providerSignIn(t, s.client("192.0.2.41"), p, id, ben); a.header.Get("Location") != "/login?error=no_account" {
			t.Fatalf("before the link: %s", a.header.Get("Location"))
		}
		if _, d := lastAudit(t, db, "auth.provider_sign_in_failed"); d["subject"] != ben.Subject || d["username"] != "ben.schulz" {
			t.Errorf("audit of the refused sign-in: %v", d)
		}

		body := map[string]any{"source": "oidc", "provider_id": id, "subject": ben.Subject}
		fresh := s.login("olivia", ownerPassword, "192.0.2.42")
		if a := fresh.do("PUT", "/api/users/"+lea+"/sign-in-source", body); a.status != 403 || a.code() != "step_up_required" {
			t.Fatalf("linked without a step-up: %d %s", a.status, a.raw)
		}
		u := owner.do("PUT", "/api/users/"+lea+"/sign-in-source", body).want(t, 200, "link").data()
		if u["identity_source"] != "oidc" || u["identity_provider_id"] != id || u["has_password"] != false {
			t.Fatalf("linked account %v", u)
		}
		if a := leaC.do("GET", "/api/me", nil); a.status != 401 {
			t.Errorf("a session from before the link still works: %d", a.status)
		}
		if a := s.client("192.0.2.43").do("POST", "/api/auth/login", map[string]any{"username": "lea", "password": "lea-password"}); a.status == 200 {
			t.Error("the password from before the link still works")
		}
		actor, d := lastAudit(t, db, "account.identity_linked")
		if actor != "olivia" || d["subject"] != ben.Subject || d["provider_id"] != id || d["previous_source"] != "local" || d["sessions_ended"] != float64(1) {
			t.Errorf("audit of the link: %s %v", actor, d)
		}
		benC := s.client("192.0.2.44")
		if a := providerSignIn(t, benC, p, id, ben); a.status != http.StatusFound || a.header.Get("Location") != "/users" {
			t.Fatalf("the linked person: %s", a.header.Get("Location"))
		}
		if me := benC.do("GET", "/api/me", nil).want(t, 200, "me").data(); me["id"] != lea {
			t.Errorf("signed in to %v, want lea", me["username"])
		}
		// The same again changes nothing and ends nothing
		owner.do("PUT", "/api/users/"+lea+"/sign-in-source", body).want(t, 200, "link again")
		benC.do("GET", "/api/me", nil).want(t, 200, "ben after the same link again")

		for _, no := range []struct {
			what, user string
			body       map[string]any
			status     int
			code       string
		}{
			{"a person with an account", tom, body, 409, "provider_subject_taken"},
			{"no subject", tom, map[string]any{"source": "oidc", "provider_id": id, "subject": " "}, 400, "provider_subject_invalid"},
			{"another provider", tom, map[string]any{"source": "oidc", "provider_id": "999", "subject": "x"}, 404, "provider_not_found"},
			{"no such source", tom, map[string]any{"source": "saml"}, 400, "sign_in_source_invalid"},
			{"the directory while it is off", tom, map[string]any{"source": "ldap"}, 409, "directory_off"},
		} {
			if a := owner.do("PUT", "/api/users/"+no.user+"/sign-in-source", no.body); a.status != no.status || a.code() != no.code {
				t.Errorf("%s: %d %s", no.what, a.status, a.raw)
			}
		}

		u = owner.do("PUT", "/api/users/"+lea+"/sign-in-source", map[string]any{"source": "local"}).want(t, 200, "unlink").data()
		if u["identity_source"] != "local" || u["has_password"] != false {
			t.Errorf("unlinked account %v", u)
		}
		if a := benC.do("GET", "/api/me", nil); a.status != 401 {
			t.Errorf("the provider's session after the unlink: %d", a.status)
		}
		if a := providerSignIn(t, s.client("192.0.2.45"), p, id, ben); a.header.Get("Location") != "/login?error=no_account" {
			t.Errorf("the provider's person after the unlink: %s", a.header.Get("Location"))
		}
		owner.do("POST", "/api/users/"+lea+"/password-link", nil).want(t, 201, "a password link after the unlink")
	})
}

// Linking names people of the whole server's providers, so it takes
// account.edit in every department: no department manager links, in one
// company or two. An owner stays who signs in with a password here, and a
// token links an account with a system role only with the server's setting
// for sign-in settings on.
func TestWhoLinksAnAccountByHand(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		owner.stepUp(ownerPassword)
		p := idp(t, s)
		id := addProvider(t, owner, p, map[string]any{"group_map": []any{}})
		link := func(subject string) map[string]any {
			return map[string]any{"source": "oidc", "provider_id": id, "subject": subject}
		}
		sales, support := s.department(owner, "Sales"), s.department(owner, "Support")
		s.addUser(owner, "mia", sales, "manager")
		s.addUser(owner, "una", support, "manager")
		bea := s.addUser(owner, "bea", sales, "user")
		mia, una := s.login("mia", "mia-password", "192.0.2.46"), s.login("una", "una-password", "192.0.2.47")
		mia.stepUp("mia-password")
		una.stepUp("una-password")
		check := func(stage string) {
			t.Helper()
			if a := mia.do("PUT", "/api/users/"+bea+"/sign-in-source", link("sub-of-mia")); a.status != 403 {
				t.Errorf("%s: the own department's manager links: %d %s", stage, a.status, a.raw)
			}
			if a := una.do("PUT", "/api/users/"+bea+"/sign-in-source", link("sub-of-una")); a.status != 404 {
				t.Errorf("%s: another department's manager links: %d %s", stage, a.status, a.raw)
			}
			if u := owner.do("GET", "/api/users/"+bea, nil).want(t, 200, "bea").data(); u["identity_source"] != "local" {
				t.Errorf("%s: bea signs in through %v", stage, u["identity_source"])
			}
		}
		check("one company")
		owner.do("PATCH", "/api/settings/accounts", map[string]any{"multi_company": true}).want(t, 200, "multi-company mode on")
		check("two companies")

		// The last owner with a password here keeps it
		dept := defaultDepartment(t, owner)
		second := s.addUser(owner, "omar", dept, "user")
		owner.do("PUT", "/api/users/"+second+"/system-role", map[string]any{"role": "owner"}).want(t, 200, "omar is an owner")
		omar := s.login("omar", "omar-password", "192.0.2.48")
		omar.stepUp("omar-password")
		olivia := owner.do("GET", "/api/me", nil).data()["id"].(string)
		omar.do("PUT", "/api/users/"+olivia+"/sign-in-source", link("sub-olivia")).want(t, 200, "olivia signs in at the provider")
		oliviaC := s.client("192.0.2.49")
		at := mira
		at.Subject, at.Username = "sub-olivia", "olivia"
		providerSignIn(t, oliviaC, p, id, at)
		script := s.client("192.0.2.200")
		script.bearer = omar.do("POST", "/api/tokens", map[string]any{"name": "setup script", "full": true}).want(t, 201, "token").data()["token"].(string)
		if a := script.do("PUT", "/api/users/"+olivia+"/sign-in-source", map[string]any{"source": "local"}); a.status != 403 || a.code() != "token_sign_in_settings_off" {
			t.Errorf("a token links an owner: %d %s", a.status, a.raw)
		}
		script.do("PUT", "/api/users/"+bea+"/sign-in-source", link("sub-bea")).want(t, 200, "a token links bea")
		if _, err := db.Exec(t.Context(), `UPDATE sessions SET step_up_at = created_at WHERE account_id = `+olivia); err != nil {
			t.Fatal(err)
		}
		if a := oliviaC.do("PUT", "/api/users/"+second+"/sign-in-source", link("sub-omar")); a.status != 409 || a.code() != "last_local_owner" {
			t.Errorf("the last owner with a password here: %d %s", a.status, a.raw)
		}
		// An owner put back to a password has none until a password link is
		// used, so omar is still the last
		omar.do("PUT", "/api/users/"+olivia+"/sign-in-source", map[string]any{"source": "local"}).want(t, 200, "olivia is local again")
		third := s.addUser(omar, "pia", dept, "user")
		omar.do("PUT", "/api/users/"+third+"/system-role", map[string]any{"role": "owner"}).want(t, 200, "pia is an owner")
		omar.do("PUT", "/api/users/"+third+"/sign-in-source", link("sub-pia")).want(t, 200, "pia signs in at the provider")
		at.Subject, at.Username = "sub-pia", "pia"
		piaC := s.client("192.0.2.53")
		providerSignIn(t, piaC, p, id, at)
		if _, err := db.Exec(t.Context(), `UPDATE sessions SET step_up_at = created_at WHERE account_id = `+third); err != nil {
			t.Fatal(err)
		}
		if a := piaC.do("PUT", "/api/users/"+second+"/sign-in-source", link("sub-omar")); a.status != 409 || a.code() != "last_local_owner" {
			t.Errorf("the only owner who has a password here: %d %s", a.status, a.raw)
		}
	})
}

// An account is linked to the directory's entry of its username, found by
// itself or named by its DN; an entry of another name or of another
// account is refused.
func TestAnAdminLinksAnAccountToTheDirectoryByHand(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s, directory := ownershipDirectory(t, db, 1)
		directory.Put(person(ownershipDN(0), "u0000", dirPassword, "entryUUID", uuidOf(1)))
		dn := strings.Replace(ownershipDN(0), "u0000", "lea", 1)
		directory.Put(person(dn, "lea", dirPassword, "entryUUID", uuidOf(2)))
		owner := s.login("olivia", ownerPassword, "192.0.2.50")
		owner.stepUp(ownerPassword)
		lea, tom := s.addUser(owner, "lea", "", "user"), s.addUser(owner, "tom", "", "user")
		// Local, the directory's password does not sign lea in
		if got := signedInAs(t, s, "192.0.2.51", "lea", dirPassword); got != "" {
			t.Fatalf("before the link the directory signs in %q", got)
		}
		if a := owner.do("PUT", "/api/users/"+tom+"/sign-in-source", map[string]any{"source": "ldap"}); a.status != 409 || a.code() != "directory_entry_missing" {
			t.Errorf("no entry of the name: %d %s", a.status, a.raw)
		}
		if a := owner.do("PUT", "/api/users/"+tom+"/sign-in-source", map[string]any{"source": "ldap", "dn": dn}); a.status != 409 || a.code() != "directory_entry_other_name" {
			t.Errorf("another person's entry: %d %s", a.status, a.raw)
		}
		owner.do("PUT", "/api/users/"+lea+"/sign-in-source", map[string]any{"source": "ldap"}).want(t, 200, "link")
		if got := signedInAs(t, s, "192.0.2.52", "lea", dirPassword); got != "lea" {
			t.Errorf("the directory signs in %q", got)
		}
		if _, d := lastAudit(t, db, "account.identity_linked"); d["dn"] != dn || d["identity_source"] != "ldap" {
			t.Errorf("audit: %v", d)
		}
		checkDirectoryID(t, db, "lea", "entryuuid:"+uuidOf(2))
		// A directory that does not answer links nobody
		directory.Close()
		if a := owner.do("PUT", "/api/users/"+tom+"/sign-in-source", map[string]any{"source": "ldap"}); a.status != 503 || a.code() != "directory_unavailable" {
			t.Errorf("the directory is down: %d %s", a.status, a.raw)
		}
	})
}
