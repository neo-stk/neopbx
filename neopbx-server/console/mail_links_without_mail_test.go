package console

import (
	"strings"
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// Without mail and without a console address an administrator still gets
// a link to copy, built from the address their own request came in on. It
// is answered to them only: nothing is queued. A link mail asked for
// outright, or any link mail once mail is set up, needs the console
// address, and the refusal tells whoever cannot set it to ask an
// administrator.
func TestALinkWithoutMailIsOnlyShownToTheAdministrator(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s, fake := mailServer(t, db)
		owner := s.setup()
		owner.stepUp(ownerPassword)
		owner.headers["Host"] = "desk.fernhill-it.example"
		mailReady := func(c *client) any {
			return c.do("GET", "/api/console/bootstrap", nil).want(t, 200, "bootstrap").data()["mail_ready"]
		}
		if mailReady(owner) != false {
			t.Fatal("the console offers mail on a server without mail")
		}
		const shown = "http://desk.fernhill-it.example/set-password#"
		created := owner.do("POST", "/api/users", map[string]any{"username": "lea", "email": "lea@fernhill-it.example"}).want(t, 201, "add lea").data()
		if link := created["password_link"].(map[string]any); !strings.HasPrefix(link["url"].(string), shown) || link["mail_queued"] != false {
			t.Errorf("new person's link %v", link)
		}
		id := created["user"].(map[string]any)["id"].(string)
		link := owner.do("POST", "/api/users/"+id+"/password-link", nil).want(t, 201, "link to copy").data()
		if !strings.HasPrefix(link["url"].(string), shown) || link["mail_queued"] != false {
			t.Errorf("password link %v", link)
		}
		asked := owner.do("POST", "/api/users/"+id+"/password-link", map[string]any{"send_mail": true})
		if asked.status != 409 || asked.code() != "public_url_required" || !strings.Contains(asked.body["error"].(string), "Settings > Server") {
			t.Errorf("a link mail asked for outright: %d %s", asked.status, asked.raw)
		}

		// Nothing was queued: mail that is set up now sends nothing
		configureMail(t, owner, fake)
		s.deliver()
		if n := len(fake.Mails()); n != 0 {
			t.Fatalf("%d mails went out that were only to be shown", n)
		}
		if mailReady(owner) != true {
			t.Fatal("the console does not offer mail once it is set up")
		}
		if a := owner.do("POST", "/api/users", map[string]any{"username": "mia", "email": "mia@fernhill-it.example"}); a.status != 409 ||
			a.code() != "public_url_required" {
			t.Errorf("welcome mail without a console address once mail is set up: %d %s", a.status, a.raw)
		}
		// The check of an import says so before the import is refused (#2637)
		const people = "username,email\nkim,kim@fernhill-it.example\n"
		check := owner.importCSV("/api/users/import?check=true", people).want(t, 200, "check").data()["warnings"].([]any)
		if len(check) != 1 || check[0].(map[string]any)["code"] != "public_url_required" {
			t.Errorf("warnings of the check %v", check)
		}
		if a := owner.importCSV("/api/users/import", people); a.status != 409 || a.code() != "public_url_required" {
			t.Errorf("import with mails and no console address: %d %s", a.status, a.raw)
		}
		if check := owner.importCSV("/api/users/import?check=true&send_mail=false", people).want(t, 200, "check without mails").data()["warnings"].([]any); len(check) != 0 {
			t.Errorf("warnings without mails %v", check)
		}

		// Someone who cannot set the console address is told to ask
		s.addUser(owner, "ben", "", "user")
		ben := s.login("ben", "ben-password", "192.0.2.90")
		ben.stepUp("ben-password")
		a := ben.do("PATCH", "/api/me", map[string]any{"email": "ben@fernhill-it.example"})
		if a.status != 409 || a.code() != "public_url_required" ||
			a.body["error"] != "To send links by mail, ask an administrator to set the console address." {
			t.Errorf("own address change without a console address: %d %s", a.status, a.raw)
		}
	})
}
