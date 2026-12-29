package console

import (
	"context"
	"strings"
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// When a provider's person takes over an account, its extension's PINs
// (voicemail, shared phones) are reset and the person is told; the web
// caller's login ends with the sessions; phones that sign in with a
// password of their own keep working and are named to the admins in the
// audit entry and the event log, which mails them (#993).
func TestALinkResetsTheExtensionsPINsAndNamesThePhonesThatKeepWorking(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s, owner, p, id, mails := confirmingServer(t, db, nil)
		ctx := context.Background()
		dept := defaultDepartment(t, owner)
		miraID := s.addUser(owner, "mira", dept, "user")
		owner.do("PATCH", "/api/users/"+miraID, map[string]any{"email": mira.Email}).want(t, 200, "admin sets the address")
		ext := owner.do("POST", "/api/extensions", map[string]any{"number": "301", "name": "Mira", "account_id": miraID}).
			want(t, 201, "extension").data()["id"].(string)
		other := owner.do("POST", "/api/extensions", map[string]any{"number": "390", "name": "Shared"}).want(t, 201, "shared").data()["id"].(string)
		now := store.TimeValue(s.clock.Now())
		insert := func(query string, args ...any) int64 {
			t.Helper()
			id, err := db.Insert(ctx, query, args...)
			if err != nil {
				t.Fatal(err)
			}
			return id
		}
		exec := func(query string, args ...any) {
			t.Helper()
			if _, err := db.Exec(ctx, query, args...); err != nil {
				t.Fatal(err)
			}
		}
		exec(`INSERT INTO voicemail_boxes (kind, department_id, extension_id, pin_hash, created_at, updated_at) VALUES ('extension', ?, ?, 'pin$a$b', ?, ?)`,
			dept, ext, now, now)
		exec(`INSERT INTO hotdesk_users (extension_id, allowed, pin_hash, updated_at) VALUES (?, 1, 'pin$c$d', ?)`, ext, now)
		insert(`INSERT INTO devices (extension_id, name, kind, transport, sip_password, created_at, updated_at) VALUES (?, 'Desk phone', 'desk', 'udp', 'x', ?, ?)`,
			ext, now, now)
		insert(`INSERT INTO devices (extension_id, name, kind, transport, sip_password, created_at, updated_at) VALUES (?, 'Web caller', 'web', 'ws', 'x', ?, ?)`,
			ext, now, now)
		shared := insert(`INSERT INTO devices (extension_id, name, kind, transport, sip_password, created_at, updated_at) VALUES (?, 'Kitchen phone', 'desk', 'udp', 'x', ?, ?)`,
			other, now, now)
		exec(`INSERT INTO hotdesk_devices (device_id, extension_id, logged_in_at, created_at, updated_at) VALUES (?, ?, ?, ?, ?)`,
			shared, ext, now, now, now)
		old := s.login("mira", "mira-password", "192.0.2.220")
		mails()

		providerSignIn(t, s.client("192.0.2.221"), p, id, mira)
		if u := owner.do("GET", "/api/users/"+miraID, nil).data(); u["identity_source"] != "oidc" {
			t.Fatalf("not linked: %v", u)
		}
		var vm, hd string
		_ = db.QueryRow(ctx, `SELECT pin_hash FROM voicemail_boxes WHERE extension_id = ?`, ext).Scan(&vm)
		_ = db.QueryRow(ctx, `SELECT pin_hash FROM hotdesk_users WHERE extension_id = ?`, ext).Scan(&hd)
		if vm != "" || hd != "" {
			t.Errorf("PINs after the link: voicemail %q, shared phones %q", vm, hd)
		}
		// The web caller's login needs a session of the account
		if a := old.do("POST", "/api/webcaller/credentials", nil); a.status != 401 {
			t.Errorf("the former holder's web caller after the link: %d %s", a.status, a.raw)
		}
		entries := owner.do("GET", "/api/audit-log?action=account.identity_linked", nil).want(t, 200, "audit").items()
		if len(entries) != 1 {
			t.Fatalf("audit entries %v", entries)
		}
		d := entries[0].(map[string]any)["details"].(map[string]any)
		var kept []string
		for _, ph := range d["phones_kept"].([]any) {
			kept = append(kept, ph.(map[string]any)["name"].(string))
		}
		if d["voicemail_pin_reset"] != true || d["hotdesk_pin_reset"] != true || strings.Join(kept, ",") != "Desk phone,Kitchen phone" {
			t.Errorf("audit details %v", d)
		}
		var phones string
		_ = db.QueryRow(ctx, `SELECT details FROM event_log WHERE code = 'accounts.linked_phones_kept'`).Scan(&phones)
		if !strings.Contains(phones, "Desk phone, Kitchen phone") || strings.Contains(phones, "Web caller") {
			t.Errorf("the event for the admins: %q", phones)
		}
		var notice *parsed
		for _, m := range mails() {
			if strings.HasPrefix(m.subject, "Your account now signs in through") {
				notice = &m
			}
		}
		if notice == nil || !strings.Contains(notice.text, "PIN") {
			t.Errorf("the person is not told the PINs were reset: %+v", notice)
		}
	})
}

// An account with a system role reaches every department, but becomes the person
// of an extension only where it is a member, by its own hand, or by somebody who
// decides over it or over every department's extensions.
func TestLinkingAnAccountWithASystemRoleTakesARightOverIt(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		main := defaultDepartment(t, owner)
		support := s.department(owner, "Support")
		owner.stepUp(ownerPassword)
		miaID := s.addUser(owner, "mia", support, "manager")
		ada := s.addUser(owner, "ada", main, "user")
		owner.do("PUT", "/api/users/"+ada+"/system-role", map[string]any{"role": "system_admin"}).want(t, 200, "system admin")
		mia := s.login("mia", "mia-password", "192.0.2.191")
		body := func(number string) map[string]any {
			return map[string]any{"number": number, "name": "Desk " + number, "department_id": support, "account_id": ada}
		}
		refused := func(what string, a answer) {
			t.Helper()
			if a.status != 400 && a.status != 409 || a.code() != "account_not_in_department" {
				t.Errorf("%s: %d %s", what, a.status, a.raw)
			}
		}
		desk := mia.do("POST", "/api/extensions", map[string]any{"number": "301", "name": "Desk", "department_id": support}).want(t, 201, "desk").data()["id"].(string)
		refused("create", mia.do("POST", "/api/extensions", body("302")))
		refused("create several", mia.do("POST", "/api/extensions/bulk", map[string]any{"items": []any{body("303")}}))
		refused("change", mia.do("PATCH", "/api/extensions/"+desk, map[string]any{"account_id": ada}))
		check := mia.do("POST", "/api/extensions/bulk/check", map[string]any{"items": []any{body("304")}}).want(t, 200, "check")
		if got := check.data()["items"].([]any)[0].(map[string]any)["code"]; got != "account_not_in_department" {
			t.Errorf("the check before several are made: %v", got)
		}

		// An owner links Ada, and the manager goes on editing that extension
		owner.do("PATCH", "/api/extensions/"+desk, map[string]any{"account_id": ada}).want(t, 200, "the owner links")
		mia.do("PATCH", "/api/extensions/"+desk, map[string]any{"account_id": ada, "ring_seconds": 25}).want(t, 200, "the person stays")
		refused("a person who has an extension", mia.do("POST", "/api/extensions", body("305")))

		// An import of extensions holds to it, for a person the importer sees elsewhere
		owner.do("PATCH", "/api/extensions/"+desk, map[string]any{"account_id": ""}).want(t, 200, "unlink")
		owner.do("PUT", "/api/departments/"+main+"/members/"+miaID, map[string]any{"role": "manager"}).want(t, 200, "mia in both")
		if _, err := db.Exec(t.Context(), `UPDATE accounts SET email = 'ada@fernhill-it.example' WHERE username = 'ada'`); err != nil {
			t.Fatal(err)
		}
		mia.importCSV("/api/extensions/import", "Number,FirstName,Department,Email\n306,Ada,Support,ada@fernhill-it.example\n")
		var linked int
		if err := db.QueryRow(t.Context(), `SELECT COUNT(*) FROM extensions WHERE account_id = ?`, mustID(t, ada)).Scan(&linked); err != nil || linked != 0 {
			t.Errorf("an import linked %d extensions %v", linked, err)
		}

		// A member of the department is linked like anybody else there
		owner.do("PUT", "/api/departments/"+support+"/members/"+ada, map[string]any{"role": "user"}).want(t, 200, "member")
		mia.do("PATCH", "/api/extensions/"+desk, map[string]any{"account_id": ada}).want(t, 200, "a member")
	})
}
