package console

import (
	"strings"
	"testing"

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
