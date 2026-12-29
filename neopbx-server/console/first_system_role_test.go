package console

import (
	"fmt"
	"strings"
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/console/admintoken"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// When an account gets its first system role, what others set up to sign
// in as it ends in the same transaction (decision P151e): its open
// password links and app invitations end, and an address its holder did
// not confirm through the mailed link counts as unconfirmed and gets no
// password reset mail. A token may set these up on an ordinary account;
// none of it carries over to the system role.
func TestAFirstSystemRoleEndsTheWaysInOthersSetUp(t *testing.T) {
	for _, way := range []string{"password link", "address", "app invitation"} {
		t.Run(way, func(t *testing.T) {
			eachDB(t, func(t *testing.T, db *store.DB) {
				s, relay := mailServer(t, db)
				owner := s.setup()
				configureMail(t, owner, relay)
				owner.do("PATCH", "/api/settings/accounts", map[string]any{"public_url": "https://pbx.fernhill-it.example"}).want(t, 200, "console address")
				dept := defaultDepartment(t, owner)
				carl := owner.do("POST", "/api/users", map[string]any{"username": "carl", "email": "carl@fernhill-it.example",
					"department_id": dept, "role": "user"}).want(t, 201, "carl").data()["user"].(map[string]any)["id"].(string)
				script := s.client("192.0.2.210")
				script.bearer = owner.do("POST", "/api/tokens", map[string]any{"name": "setup script", "full": true}).want(t, 201, "token").data()["token"].(string)
				link := ""
				switch way {
				case "password link":
					a := script.do("POST", "/api/users/"+carl+"/password-link", nil).want(t, 201, "a token's link for an ordinary account")
					_, link, _ = strings.Cut(a.data()["url"].(string), "#")
				case "address":
					script.do("PATCH", "/api/users/"+carl, map[string]any{"email": "it-help@elsewhere.example", "email_confirmed": true}).
						want(t, 200, "a token's address for an ordinary account")
				case "app invitation":
					script.do("POST", "/api/users/"+carl+"/app-invitations", map[string]any{"hours": 168}).want(t, 201, "a token's app invitation")
				}
				owner.stepUp(ownerPassword)
				owner.do("PUT", "/api/users/"+carl+"/system-role", map[string]any{"role": "system_admin"}).want(t, 200, "carl system admin")

				var links, invitations int
				var confirmed bool
				if err := db.QueryRow(t.Context(), `SELECT COUNT(*) FROM password_links WHERE account_id = ? AND used_at IS NULL`, carl).Scan(&links); err != nil {
					t.Fatal(err)
				}
				if err := db.QueryRow(t.Context(), `SELECT COUNT(*) FROM app_invitations WHERE account_id = ? AND state = 'open'`, carl).Scan(&invitations); err != nil {
					t.Fatal(err)
				}
				if err := db.QueryRow(t.Context(), `SELECT email_confirmed FROM accounts WHERE id = ?`, carl).Scan(&confirmed); err != nil {
					t.Fatal(err)
				}
				if links != 0 || invitations != 0 || confirmed {
					t.Errorf("after the promotion: %d open password links, %d open app invitations, address confirmed %v", links, invitations, confirmed)
				}
				switch way {
				case "password link":
					if a := s.client("192.0.2.212").do("POST", "/api/auth/password-links/"+link, map[string]any{"password": "chosen-elsewhere-1"}); a.status == 200 {
						t.Errorf("the link made before the promotion set the system admin's password")
					}
				case "address":
					s.deliver()
					before := len(relay.Mails())
					s.client("192.0.2.211").do("POST", "/api/auth/password-reset", map[string]any{"login": "it-help@elsewhere.example"})
					s.deliver()
					for _, m := range relay.Mails()[before:] {
						if p := readMail(t, m); p.to == "it-help@elsewhere.example" {
							t.Errorf("a password reset went to the address set before the promotion: %q", p.subject)
						}
					}
				}
			})
		})
	}
}

// A token acts with the rights its account has at each use, so the account's
// tokens end with its first system role. The browser extension's token holds no
// rights and stays.
func TestAFirstSystemRoleEndsTheAccountsAPITokens(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		dept := defaultDepartment(t, owner)
		gina := s.addUser(owner, "gina", dept, "group_admin")
		c := s.login("gina", "gina-password", "192.0.2.161")
		c.stepUp("gina-password")
		script := s.client("192.0.2.162")
		script.bearer = c.do("POST", "/api/tokens", map[string]any{"name": "script", "full": true}).want(t, 201, "token").data()["token"].(string)
		script.do("GET", "/api/tokens/current", nil).want(t, 200, "the token before the role")
		browser, _, err := admintoken.NewStore(db, nil).Create(t.Context(), admintoken.New{Name: "browser", AccountID: mustID(t, gina),
			Purpose: admintoken.PurposeClickToCall})
		if err != nil {
			t.Fatal(err)
		}

		owner.stepUp(ownerPassword)
		role := func(role string) {
			t.Helper()
			owner.do("PUT", "/api/users/"+gina+"/system-role", map[string]any{"role": role}).want(t, 200, "role "+role)
		}
		role("system_admin")
		if a := script.do("GET", "/api/tokens/current", nil); a.status != 401 || a.code() != "token_invalid" {
			t.Errorf("the token from before the role: %d %s", a.status, a.raw)
		}
		ext := s.client("192.0.2.163")
		ext.bearer = browser
		ext.do("GET", "/api/tokens/current", nil).want(t, 200, "the browser extension's token")

		// A token made with the role lasts until she becomes an owner
		c = s.login("gina", "gina-password", "192.0.2.164")
		c.stepUp("gina-password")
		script.bearer = c.do("POST", "/api/tokens", map[string]any{"name": "new script", "full": true}).want(t, 201, "new token").data()["token"].(string)
		script.do("GET", "/api/tokens/current", nil).want(t, 200, "the token made with the role")
		role("owner")
		if a := script.do("GET", "/api/tokens/current", nil); a.status != 401 || a.code() != "token_invalid" {
			t.Errorf("the token from before she became an owner: %d %s", a.status, a.raw)
		}
		ext.do("GET", "/api/tokens/current", nil).want(t, 200, "the browser extension's token of an owner")
	})
}

// Before an account gets its first system role, whoever gives it sees the
// account's address and what others changed about how one signs in as it
// during the last 30 days, and the other owners' notice names the same
// (decision P151e). Only whoever may give a system role reads them.
func TestWhoGivesAFirstSystemRoleSeesWhatOthersChanged(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s, relay := mailServer(t, db)
		owner := s.setup()
		configureMail(t, owner, relay)
		owner.do("PATCH", "/api/settings/accounts", map[string]any{"public_url": "https://pbx.fernhill-it.example"}).want(t, 200, "console address")
		dept := defaultDepartment(t, owner)
		owner.stepUp(ownerPassword)
		ids := map[string]string{}
		for _, u := range []struct{ name, role string }{{"clara", "owner"}, {"bea", "system_admin"}, {"carl", ""}} {
			ids[u.name] = owner.do("POST", "/api/users", map[string]any{"username": u.name, "email": u.name + "@fernhill-it.example",
				"password": u.name + "-password-1", "department_id": dept, "role": "user"}).want(t, 201, u.name).data()["user"].(map[string]any)["id"].(string)
			if u.role != "" {
				owner.do("PUT", "/api/users/"+ids[u.name]+"/system-role", map[string]any{"role": u.role}).want(t, 200, u.name+" "+u.role)
			}
		}
		script := s.client("192.0.2.210")
		script.bearer = owner.do("POST", "/api/tokens", map[string]any{"name": "setup script", "full": true}).want(t, 201, "token").data()["token"].(string)
		script.do("POST", "/api/users/"+ids["carl"]+"/password-link", nil).want(t, 201, "a token's link")
		script.do("PATCH", "/api/users/"+ids["carl"], map[string]any{"email": "it-help@elsewhere.example"}).want(t, 200, "a token's address")

		got := owner.do("GET", "/api/users/"+ids["carl"]+"/sign-in-changes", nil).want(t, 200, "changes").data()
		if got["email"] != "it-help@elsewhere.example" {
			t.Errorf("address %v", got["email"])
		}
		var whats []string
		for _, c := range got["changes"].([]any) {
			ch := c.(map[string]any)
			who := fmt.Sprint(ch["by"], " ", ch["via"])
			if (ch["what"] == "account_created" && who != "olivia session") || (ch["what"] != "account_created" && who != "olivia token") {
				t.Errorf("change %v", ch)
			}
			whats = append(whats, ch["what"].(string))
		}
		// Olivia made carl with a password, then her token made a link and
		// changed the address
		if strings.Join(whats, ",") != "email,password_link,account_created" {
			t.Errorf("changes %v, want the address, the link and the account made with a password, newest first", whats)
		}
		bea := s.login("bea", "bea-password-1", "192.0.2.214")
		if a := bea.do("GET", "/api/users/"+ids["carl"]+"/sign-in-changes", nil); a.status != 403 {
			t.Errorf("a system admin read them: %d", a.status)
		}

		s.deliver()
		before := len(relay.Mails())
		owner.do("PUT", "/api/users/"+ids["carl"]+"/system-role", map[string]any{"role": "system_admin"}).want(t, 200, "carl system admin")
		s.deliver()
		told := false
		for _, m := range relay.Mails()[before:] {
			p := readMail(t, m)
			if p.to != "clara@fernhill-it.example" {
				continue
			}
			told = true
			for _, want := range []string{"carl", "it-help@elsewhere.example", "olivia made a password link", "changed the address"} {
				if !strings.Contains(p.text, want) {
					t.Errorf("the owners' notice lacks %q:\n%s", want, p.text)
				}
			}
		}
		if !told {
			t.Error("the other owner was not told")
		}
	})
}
