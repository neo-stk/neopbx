package console

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// The routes of mail to fax: the mailbox settings (sealed password,
// step-up, the checks of a save), the test of the mailbox, and a person's
// address with their secret.
func TestMailToFaxSettingsAndThePersonalAddress(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, map[string]string{"NEOPBX_MEDIA_DIR": t.TempDir(), "NEOPBX_ASTERISK_SPOOL_DIR": t.TempDir()})
		owner := s.setup()
		main := defaultDepartment(t, owner)
		ben := s.addUser(owner, "ben", main, "user")
		b := s.login("ben", "ben-password", "192.0.2.191")

		got := owner.do("GET", "/api/fax/mail-to-fax", nil).want(t, 200, "settings").data()
		if got["enabled"] != false || got["port"] != float64(993) || got["security"] != "tls" || got["password_set"] != false || got["last_poll_at"] != nil {
			t.Fatalf("defaults %v", got)
		}
		if a := b.do("GET", "/api/fax/mail-to-fax", nil); a.status != 403 {
			t.Errorf("a user reads the settings: %d", a.status)
		}
		// Off: a person sees nothing to write to.
		if me := b.do("GET", "/api/fax/mail-to-fax/me", nil).want(t, 200, "me while off").data(); me["enabled"] != false || me["personal_address"] != "" {
			t.Errorf("me while off %v", me)
		}
		if a := b.do("POST", "/api/fax/mail-to-fax/me/secret", map[string]any{}); a.status != 409 || a.code() != "fax_mail_off" {
			t.Errorf("a new secret while off: %d %s", a.status, a.raw)
		}
		if a := owner.do("POST", "/api/fax/mail-to-fax/check", map[string]any{}); a.status != 409 || a.code() != "fax_mail_off" {
			t.Errorf("check without settings: %d %s", a.status, a.raw)
		}
		// Its limit is the one of the mail tests, not of password changes (#3045)
		if a := owner.do("POST", "/api/fax/mail-to-fax/check", map[string]any{}); a.header.Get("RateLimit-Limit") != "10" {
			t.Errorf("the check's limit is %q", a.header.Get("RateLimit-Limit"))
		}

		on := map[string]any{"enabled": true, "host": "imap.example.com", "username": "fax@example.com", "password": "imap-route-test-pw",
			"address": "fax@example.com", "authserv_id": "mx.example.com"}
		if a := owner.do("PATCH", "/api/fax/mail-to-fax", on); a.status != 403 {
			t.Errorf("a save without a step-up: %d %s", a.status, a.raw)
		}
		owner.stepUp(ownerPassword)
		saved := owner.do("PATCH", "/api/fax/mail-to-fax", on).want(t, 200, "save").data()
		if saved["enabled"] != true || saved["password_set"] != true || saved["host"] != "imap.example.com" || saved["number_in"] != "address" {
			t.Fatalf("saved %v", saved)
		}
		if a := owner.do("GET", "/api/fax/mail-to-fax", nil); strings.Contains(string(a.raw), "imap-route-test-pw") {
			t.Fatal("the answer carries the password")
		}
		var raw string
		_ = db.QueryRow(t.Context(), `SELECT value FROM server_config WHERE key = 'fax.mail_to_fax'`).Scan(&raw)
		if raw == "" || strings.Contains(raw, "imap-route-test-pw") {
			t.Fatalf("stored %q", raw)
		}
		// The stored password goes only to the server it was typed for.
		if a := owner.do("PATCH", "/api/fax/mail-to-fax", map[string]any{"host": "imap.example.net"}); a.status != 422 || a.code() != "fax_mail_password_required" {
			t.Errorf("a new host without the password: %d %s", a.status, a.raw)
		}
		if a := owner.do("PATCH", "/api/fax/mail-to-fax", map[string]any{"authserv_id": "", "secrets": false}); a.status != 422 || a.code() != "fax_mail_proof_required" {
			t.Errorf("no proof: %d %s", a.status, a.raw)
		}
		if a := owner.do("PATCH", "/api/fax/mail-to-fax", map[string]any{"max_per_hour": 0}); a.status != 422 || a.code() != "fax_mail_settings_invalid" {
			t.Errorf("a limit of 0: %d %s", a.status, a.raw)
		}
		if got := owner.do("PATCH", "/api/fax/mail-to-fax", map[string]any{"max_per_hour": 9, "cover": false}).want(t, 200, "limit").data(); got["max_per_hour"] != float64(9) || got["cover"] != false {
			t.Errorf("after the change %v", got)
		}

		// One that the server's secret does not open any more is entered again
		stored := func(password string) {
			t.Helper()
			var v map[string]any
			_ = db.QueryRow(t.Context(), `SELECT value FROM server_config WHERE key = 'fax.mail_to_fax'`).Scan(&raw)
			if err := json.Unmarshal([]byte(raw), &v); err != nil {
				t.Fatal(err)
			}
			v["password"] = password
			b, _ := json.Marshal(v)
			if _, err := db.Exec(t.Context(), `UPDATE server_config SET value = ? WHERE key = 'fax.mail_to_fax'`, string(b)); err != nil {
				t.Fatal(err)
			}
		}
		stored("sealed by another server")
		if got := owner.do("GET", "/api/fax/mail-to-fax", nil).want(t, 200, "without the password").data(); got["password_set"] != false || got["enabled"] != true {
			t.Errorf("a password that does not open: %v", got)
		}
		for _, a := range []answer{owner.do("PATCH", "/api/fax/mail-to-fax", map[string]any{"cover": false}), owner.do("POST", "/api/fax/mail-to-fax/check", map[string]any{})} {
			if a.status != 422 || a.code() != "fax_mail_password_required" {
				t.Errorf("without the password: %d %s", a.status, a.raw)
			}
		}
		if got := owner.do("PATCH", "/api/fax/mail-to-fax", map[string]any{"password": "imap-route-test-pw"}).want(t, 200, "entered again").data(); got["password_set"] != true {
			t.Errorf("entered again: %v", got)
		}

		// Ben has neither a box nor an extension: he cannot send by mail.
		if me := b.do("GET", "/api/fax/mail-to-fax/me", nil).want(t, 200, "me without a box").data(); me["enabled"] != true || me["can_send"] != false || me["personal_address"] != "" {
			t.Errorf("me without a box %v", me)
		}
		if a := b.do("POST", "/api/fax/mail-to-fax/me/secret", map[string]any{}); a.status != 403 {
			t.Errorf("a new secret without a box: %d %s", a.status, a.raw)
		}
		benExt := owner.do("POST", "/api/extensions", map[string]any{"number": "201", "name": "Ben", "account_id": ben}).want(t, 201, "extension").data()["id"].(string)
		owner.do("POST", "/api/fax/boxes", map[string]any{"name": "Ben's fax", "kind": "user", "extension_id": benExt, "fax_number": "+493023125021"}).want(t, 201, "box")
		me := b.do("GET", "/api/fax/mail-to-fax/me", nil).want(t, 200, "me").data()
		addr, _ := me["personal_address"].(string)
		if me["can_send"] != true || me["box_name"] != "Ben's fax" || me["fax_number"] != "+493023125021" || !strings.HasPrefix(addr, "fax+<number>+") || !strings.HasSuffix(addr, "@example.com") {
			t.Fatalf("me %v", me)
		}
		if again := b.do("GET", "/api/fax/mail-to-fax/me", nil).want(t, 200, "me again").data(); again["personal_address"] != addr {
			t.Errorf("the secret changed by reading it: %v", again)
		}
		// One that the server's secret does not open any more is made anew
		if _, err := db.Exec(t.Context(), `UPDATE fax_mail_secrets SET secret = 'sealed by another server'`); err != nil {
			t.Fatal(err)
		}
		fresh := b.do("GET", "/api/fax/mail-to-fax/me", nil).want(t, 200, "me with a secret that does not open").data()["personal_address"].(string)
		if fresh == addr || !strings.HasPrefix(fresh, "fax+<number>+") {
			t.Errorf("a secret that does not open: %q", fresh)
		}
		if again := b.do("GET", "/api/fax/mail-to-fax/me", nil).want(t, 200, "me once more").data(); again["personal_address"] != fresh {
			t.Errorf("the new secret is not kept: %v", again)
		}
		addr = fresh
		// The secret works from any mail program, so an admin signed in as Ben
		// does not see it (#3159)
		owner.stepUp(ownerPassword)
		owner.do("POST", "/api/impersonation/start", map[string]any{"user_id": ben, "reason": "Ticket 42"}).want(t, 200, "signed in as Ben")
		if v := owner.do("GET", "/api/fax/mail-to-fax/me", nil).want(t, 200, "his address").data(); v["personal_address"] != "" {
			t.Errorf("signed in as Ben his address shows: %v", v)
		}
		owner.do("POST", "/api/impersonation/stop", nil).want(t, 200, "stop")
		renewed := b.do("POST", "/api/fax/mail-to-fax/me/secret", map[string]any{}).want(t, 200, "renew").data()
		if renewed["personal_address"] == addr {
			t.Error("the renewed secret is the old one")
		}

		var audits int
		_ = db.QueryRow(t.Context(), `SELECT COUNT(*) FROM audit_log WHERE action IN ('fax_settings.mail_updated', 'fax.mail_secret_renewed')`).Scan(&audits)
		if audits != 4 {
			t.Errorf("%d audit entries, want 4", audits)
		}
		var details string
		_ = db.QueryRow(t.Context(), `SELECT details FROM audit_log WHERE action = 'fax_settings.mail_updated' ORDER BY id LIMIT 1`).Scan(&details)
		if strings.Contains(details, "imap-route-test-pw") || !strings.Contains(details, "password") {
			t.Errorf("audit details %s", details)
		}
	})
}

// The secret in a person's address for faxes by mail goes to requests that
// may send from their own box. The others get the address without it, make
// none and renew none.
func TestTheSecretOfAFaxAddressGoesToWhoMaySendWithIt(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, map[string]string{"NEOPBX_MEDIA_DIR": t.TempDir(), "NEOPBX_ASTERISK_SPOOL_DIR": t.TempDir()})
		owner := s.setup()
		main := defaultDepartment(t, owner)
		owner.stepUp(ownerPassword)
		owner.do("PATCH", "/api/fax/mail-to-fax", map[string]any{"enabled": true, "host": "imap.example.com", "username": "fax", "password": "imap-route-test-pw",
			"address": "fax@example.com", "secrets": true}).want(t, 200, "mail to fax on")
		ben := s.addUser(owner, "ben", main, "manager")
		ext := owner.do("POST", "/api/extensions", map[string]any{"number": "201", "name": "Ben", "account_id": ben}).want(t, 201, "extension").data()["id"].(string)
		owner.do("POST", "/api/fax/boxes", map[string]any{"name": "Ben's fax", "kind": "user", "extension_id": ext, "fax_number": "+493023125021"}).want(t, 201, "box")
		session := s.login("ben", "ben-password", "192.0.2.201")
		token := func(body map[string]any) *client {
			c := s.client("192.0.2.202")
			c.bearer = session.do("POST", "/api/tokens", body).want(t, 201, "token").data()["token"].(string)
			return c
		}
		read := func(c *client) string {
			t.Helper()
			me := c.do("GET", "/api/fax/mail-to-fax/me", nil).want(t, 200, "me").data()
			if me["can_send"] != true {
				t.Errorf("me %v", me)
			}
			return me["personal_address"].(string)
		}
		secrets := func() (n int) {
			t.Helper()
			if err := db.QueryRow(t.Context(), `SELECT COUNT(*) FROM fax_mail_secrets`).Scan(&n); err != nil {
				t.Fatal(err)
			}
			return n
		}
		without := map[string]*client{
			"a full read-only token":           token(map[string]any{"name": "a", "full": true, "read_only": true}),
			"a read-only token with fax.send":  token(map[string]any{"name": "b", "permissions": []string{"fax.send"}, "read_only": true}),
			"a limited token without fax.send": token(map[string]any{"name": "c", "permissions": []string{"fax.view"}}),
		}
		for name, c := range without {
			if got := read(c); got != "fax+<number>@example.com" {
				t.Errorf("%s: %q", name, got)
			}
			if a := c.do("POST", "/api/fax/mail-to-fax/me/secret", map[string]any{}); a.status != 403 {
				t.Errorf("%s makes a new one: %d %s", name, a.status, a.raw)
			}
		}
		if n := secrets(); n != 0 {
			t.Fatalf("%d secrets were made", n)
		}
		want := read(session)
		if !strings.HasPrefix(want, "fax+<number>+") {
			t.Fatalf("the person's own session: %q", want)
		}
		for name, c := range map[string]*client{
			"a full token":                  token(map[string]any{"name": "d", "full": true}),
			"a limited token with fax.send": token(map[string]any{"name": "e", "permissions": []string{"fax.send"}}),
		} {
			if got := read(c); got != want {
				t.Errorf("%s: %q, want %q", name, got, want)
			}
			want = c.do("POST", "/api/fax/mail-to-fax/me/secret", map[string]any{}).want(t, 200, "renew").data()["personal_address"].(string)
		}
		for name, c := range without {
			if got := read(c); got != "fax+<number>@example.com" {
				t.Errorf("%s, once there is a secret: %q", name, got)
			}
		}
	})
}
