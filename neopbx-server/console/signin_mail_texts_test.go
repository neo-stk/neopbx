package console

import (
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/mailtemplates"
)

// The texts of sign-in mails carry no link of their own, whoever saves
// them: the server puts in the one link such a mail has (decision P148a).
// Other mails may carry links. A text with a link saved before the rule is
// not used.
func TestSignInMailTextsCarryNoLinkOfTheirOwn(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		owner.stepUp(ownerPassword)
		refused := []struct{ name, key, text string }{
			{"password_reset", "server.mail.password_reset.lead", "Reset your password at https://fernhill-it.example/reset."},
			{"welcome", "server.mail.welcome.lead", "Choose a password on www.fernhill-it.example."},
			{"email_confirm", "server.mail.email_confirm.lead", "Questions? Write to help@fernhill-it.example."},
			{"new_sign_in", "server.mail.new_sign_in.lead", "Not you? Open fernhill-it.example/lock now."},
			{mailtemplates.Common, "server.mail.link_hint", "If the button does not work, open 203.0.113.7:"},
		}
		for _, c := range refused {
			a := owner.do("PUT", "/api/mail-templates/"+c.name, map[string]any{"lang": "en", "texts": map[string]string{c.key: c.text}})
			if a.status != 400 || a.code() != "mail_template_link" {
				t.Errorf("%s with a link: %d %s", c.name, a.status, a.raw)
			}
			if a := owner.do("POST", "/api/mail-templates/"+c.name+"/preview", map[string]any{"lang": "en", "texts": map[string]string{c.key: c.text}}); a.status != 400 {
				t.Errorf("preview of %s with a link: %d", c.name, a.status)
			}
		}
		owner.do("PUT", "/api/mail-templates/password_reset", map[string]any{"lang": "en",
			"texts": map[string]string{"server.mail.password_reset.lead": "Someone asked to reset the password of {username}."}}).want(t, 200, "plain text")
		owner.do("PUT", "/api/mail-templates/voicemail", map[string]any{"lang": "en",
			"texts": map[string]string{"server.mail.voicemail.lead": "Our hours are on https://fernhill-it.example/hours."}}).want(t, 200, "a link in a voicemail mail")

		// A link saved before the rule: the mail uses its default and the
		// template shows no change
		key := "server.mail.password_reset.action"
		if _, err := db.Exec(t.Context(), `UPDATE server_config SET value = ? WHERE key = 'mailtemplates.en'`,
			`{"server.mail.password_reset.action":"Reset at https://fernhill-it.example","server.mail.password_reset.lead":"Someone asked to reset the password of {username}."}`); err != nil {
			t.Fatal(err)
		}
		bundle := s.srv.Deps().I18n
		if err := mailtemplates.Load(t.Context(), db, bundle); err != nil {
			t.Fatal(err)
		}
		if got := bundle.T("en", key, nil); got != mailtemplates.Default(bundle, "en", key) {
			t.Errorf("the mail uses a saved text with a link: %q", got)
		}
		if got := bundle.T("en", "server.mail.password_reset.lead", nil); got != "Someone asked to reset the password of {username}." {
			t.Errorf("a plain saved text is lost: %q", got)
		}
		for _, raw := range owner.do("GET", "/api/mail-templates/password_reset?lang=en", nil).want(t, 200, "template").data()["texts"].([]any) {
			text := raw.(map[string]any)
			if text["key"] == key && text["text"] != "" {
				t.Errorf("the template shows the saved link: %v", text["text"])
			}
		}
	})
}

// A token changes the texts of sign-in mails only while the server lets
// tokens change sign-in settings, and each change is mailed to the owners
// (P148a). Other mails' texts it changes as before.
func TestSignInMailTextsFromATokenNeedTheServerSetting(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s, relay := mailServer(t, db)
		owner := s.setup()
		configureMail(t, owner, relay)
		if _, err := db.Exec(t.Context(), `UPDATE accounts SET email = 'olivia@fernhill-it.example', email_confirmed = 1, email_confirmed_by_holder = 1 WHERE username = 'olivia'`); err != nil {
			t.Fatal(err)
		}
		script := s.client("192.0.2.141")
		script.bearer = owner.do("POST", "/api/tokens", map[string]any{"name": "texts", "permissions": []string{"server.config"}}).
			want(t, 201, "token").data()["token"].(string)
		subject := map[string]any{"lang": "en", "texts": map[string]string{"server.mail.password_reset.subject": "Reset your Fernhill password"}}
		greeting := map[string]any{"lang": "en", "texts": map[string]string{"server.mail.greeting": "Hi {name},"}}
		for _, c := range []struct{ method, path string }{{"PUT", "/api/mail-templates/password_reset"}, {"PUT", "/api/mail-templates/common"},
			{"DELETE", "/api/mail-templates/password_reset?lang=en"}} {
			body := subject
			if strings.HasSuffix(c.path, "common") {
				body = greeting
			}
			if c.method == "DELETE" {
				body = nil
			}
			if a := script.do(c.method, c.path, body); a.status != 403 || a.code() != "token_sign_in_settings_off" {
				t.Errorf("%s %s by a token while the setting is off: %d %s", c.method, c.path, a.status, a.raw)
			}
		}
		script.do("PUT", "/api/mail-templates/voicemail", map[string]any{"lang": "en",
			"texts": map[string]string{"server.mail.voicemail.subject": "New voicemail for Fernhill"}}).want(t, 200, "voicemail texts by a token")
		owner.stepUp(ownerPassword)
		owner.do("PATCH", "/api/settings/accounts", map[string]any{"api_tokens_change_sign_in": true}).want(t, 200, "allow tokens")
		s.deliver()
		before := len(relay.Mails())
		script.do("PUT", "/api/mail-templates/password_reset", subject).want(t, 200, "password reset texts by a token")
		script.do("DELETE", "/api/mail-templates/password_reset?lang=en", nil).want(t, 200, "password reset texts back by a token")
		// A link stays refused with the setting on
		if a := script.do("PUT", "/api/mail-templates/password_reset", map[string]any{"lang": "en",
			"texts": map[string]string{"server.mail.password_reset.lead": "Go to https://fernhill-it.example"}}); a.code() != "mail_template_link" {
			t.Errorf("a link by a token with the setting on: %d %s", a.status, a.raw)
		}
		s.deliver()
		notices := 0
		deadline := time.Now().Add(5 * time.Second)
		for notices < 2 && time.Now().Before(deadline) {
			notices = 0
			for _, m := range relay.Mails()[before:] {
				mail := readMail(t, m)
				if mail.to == "olivia@fernhill-it.example" && mail.subject == "An API token changed where sign-ins go" &&
					strings.Contains(mail.text, "texts of sign-in mails") {
					notices++
				}
			}
			if notices < 2 {
				time.Sleep(50 * time.Millisecond)
				s.deliver()
			}
		}
		if notices != 2 {
			t.Errorf("the owner got %d notices for two changes of sign-in mail texts by a token", notices)
		}
	})
}

// A restore replaces every account and setting: a signed-in person with
// backup.restore starts it after a step-up, an API token never (P148a).
func TestARestoreIsNeverStartedByAToken(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		script := s.client("192.0.2.142")
		script.bearer = owner.do("POST", "/api/tokens", map[string]any{"name": "restore",
			"permissions": []string{"backup.view", "backup.run", "backup.restore"}}).want(t, 201, "token").data()["token"].(string)
		path := "/api/backups/neopbx-20261201-020000-manual-000000/restore"
		a := script.do("POST", path, map[string]any{"passphrase": "a long passphrase"})
		if a.status != 403 || a.code() != "restore_needs_console" || !strings.Contains(a.body["error"].(string), "neopbx-server restore") {
			t.Errorf("restore by a token: %d %s", a.status, a.raw)
		}
		if a := owner.do("POST", path, nil); a.status != 403 || a.code() != "step_up_required" {
			t.Errorf("restore without a step-up: %d %s", a.status, a.raw)
		}
		owner.stepUp(ownerPassword)
		if a := owner.do("POST", path, nil); a.status != 404 {
			t.Errorf("restore of an unknown backup after a step-up: %d %s", a.status, a.raw)
		}
	})
}

// A standby with automatic take-over restores the newest backup of its
// target by itself, and a take-over restores it at once: neither is open
// to an API token, even a full one (P151).
func TestAStandbyIsNeverSetUpByAToken(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		script := s.client("192.0.2.143")
		script.bearer = owner.do("POST", "/api/tokens", map[string]any{"name": "full", "full": true}).want(t, 201, "token").data()["token"].(string)
		target := script.do("POST", "/api/backup-targets", map[string]any{"name": "Elsewhere", "kind": "folder", "path": t.TempDir(), "own_disk": true}).
			want(t, 201, "backup target by a token").data()["id"].(string)
		standby := map[string]any{"role": "standby", "active_url": "https://pbx.elsewhere.example", "target_id": target,
			"sync_minutes": 5, "probe_seconds": 10, "failures_to_take_over": 2, "auto_take_over": true}
		for _, c := range []struct {
			what, method, path string
			body               map[string]any
		}{
			{"standby settings", "PUT", "/api/system/standby", standby},
			{"only the hook", "PUT", "/api/system/standby", map[string]any{"hook": "/usr/local/bin/move-address"}},
			{"take-over", "POST", "/api/system/standby/take-over", nil},
		} {
			a := script.do(c.method, c.path, c.body)
			if a.status != 403 || a.code() != "standby_needs_console" || !strings.Contains(a.body["error"].(string), "console") {
				t.Errorf("%s by a token: %d %s", c.what, a.status, a.raw)
			}
		}
		if got := owner.do("GET", "/api/system/standby", nil).data(); got["role"] == "standby" || got["auto_take_over"] == true {
			t.Errorf("a token's standby settings were saved: %v", got)
		}
		// The console still sets it up, after a step-up
		if a := owner.do("PUT", "/api/system/standby", standby); a.status != 403 || a.code() != "step_up_required" {
			t.Errorf("standby settings without a step-up: %d %s", a.status, a.raw)
		}
		owner.stepUp(ownerPassword)
		owner.do("PUT", "/api/system/standby", standby).want(t, 200, "standby settings in the console")
	})
}

// A person's name goes into sign-in mails ("Hello {name},"), so it may
// not hold what a mail program turns into a link, whoever saves it; a name
// saved before that rule is left out of the mail, which then greets the
// username (P151, P151b).
func TestANameMayNotHoldALink(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s, relay := mailServer(t, db)
		owner := s.setup()
		configureMail(t, owner, relay)
		owner.do("PATCH", "/api/settings/accounts", map[string]any{"public_url": "https://pbx.fernhill-it.example"}).want(t, 200, "console address")
		dept := defaultDepartment(t, owner)
		id := s.addUser(owner, "mia", dept, "user")
		if _, err := db.Exec(t.Context(), `UPDATE accounts SET email = 'mia@fernhill-it.example', email_confirmed = 1 WHERE username = 'mia'`); err != nil {
			t.Fatal(err)
		}
		script := s.client("192.0.2.144")
		script.bearer = owner.do("POST", "/api/tokens", map[string]any{"name": "hr", "permissions": []string{"account.edit", "account.view"}}).
			want(t, 201, "token").data()["token"].(string)
		// What a mail program turns into a link: a scheme, www., a host
		// followed by a path (P151b)
		for _, name := range []string{"Mia. Your new sign-in page is https://elsewhere.example/reset", "Mia elsewhere.example/reset", "www.elsewhere",
			"mailto:mia", "Mia 192.0.2.1/login"} {
			for who, c := range map[string]*client{"token": script, "console": owner} {
				if a := c.do("PATCH", "/api/users/"+id, map[string]any{"first_name": name}); a.status != 400 || a.code() != "name_has_link" {
					t.Errorf("%s saves the name %q: %d %s", who, name, a.status, a.raw)
				}
			}
			if a := owner.do("PATCH", "/api/users/"+id, map[string]any{"last_name": name}); a.status != 400 || a.code() != "name_has_link" {
				t.Errorf("the last name %q: %d %s", name, a.status, a.raw)
			}
			if a := owner.do("POST", "/api/users", map[string]any{"username": "max", "first_name": name, "department_id": dept, "role": "user"}); a.code() != "name_has_link" {
				t.Errorf("a new account named %q: %d %s", name, a.status, a.raw)
			}
		}
		// Plain dotted names stay
		for _, name := range []string{"Anne-Marie", "O'Brien", "Dr. Jörg", "J. R. R.", "J.Robert", "Mia"} {
			script.do("PATCH", "/api/users/"+id, map[string]any{"first_name": name, "last_name": "Weber"}).want(t, 200, "the name "+name)
		}
		// A username shows in sign-in mails as it is written: one a mail
		// program turns into a link is refused, a dotted one is not
		if a := owner.do("POST", "/api/users", map[string]any{"username": "www.elsewhere.example", "department_id": dept, "role": "user"}); a.status != 400 {
			t.Errorf("a username starting with www.: %d %s", a.status, a.raw)
		}
		owner.do("POST", "/api/users", map[string]any{"username": "new-sign-in.elsewhere.example", "department_id": dept, "role": "user"}).
			want(t, 201, "a dotted username")
		// A name from before the rule: the reset mail greets the username
		if _, err := db.Exec(t.Context(), `UPDATE accounts SET first_name = 'Mia. Your new sign-in page is https://elsewhere.example/reset', last_name = '' WHERE username = 'mia'`); err != nil {
			t.Fatal(err)
		}
		s.deliver()
		before := len(relay.Mails())
		s.client("198.51.100.10").do("POST", "/api/auth/password-reset", map[string]any{"login": "mia"}).want(t, 200, "reset")
		s.deliver()
		got := relay.Mails()[before:]
		if len(got) != 1 {
			t.Fatalf("%d reset mails", len(got))
		}
		m := readMail(t, got[0])
		if strings.Contains(m.text, "elsewhere") || strings.Contains(m.html, "elsewhere") || !strings.Contains(m.text, "Hello mia,") {
			t.Errorf("the reset mail carries the name with its link: %s", m.text)
		}
	})
}

// No text a token or an account writes that ends up in a sign-in or
// security mail may hold a link (decision P151a): the mail sender's name
// and a token's name are refused at save like a person's name, and an
// older value that holds one is left out of the mail.
func TestNoTextATokenOrAccountWritesCarriesALinkIntoAMail(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s, relay := mailServer(t, db)
		owner := s.setup()
		configureMail(t, owner, relay)
		owner.do("PATCH", "/api/settings/accounts", map[string]any{"public_url": "https://pbx.fernhill-it.example"}).want(t, 200, "console address")
		if _, err := db.Exec(t.Context(), `UPDATE accounts SET email = 'olivia@fernhill-it.example', email_confirmed = 1, email_confirmed_by_holder = 1 WHERE username = 'olivia'`); err != nil {
			t.Fatal(err)
		}
		script := s.client("192.0.2.146")
		script.bearer = owner.do("POST", "/api/tokens", map[string]any{"name": "provisioning", "permissions": []string{"server.config"}}).
			want(t, 201, "token").data()["token"].(string)
		linked := "NeoPBX - new sign-in page elsewhere.example/reset"
		for who, c := range map[string]*client{"token": script, "console": owner} {
			if a := c.do("PUT", "/api/settings/mail", map[string]any{"from_address": "pbx@fernhill-it.example", "from_name": linked}); a.status != 400 ||
				a.code() != "name_has_link" {
				t.Errorf("a sender's name with a link by the %s: %d %s", who, a.status, a.raw)
			}
		}
		if a := owner.do("POST", "/api/tokens", map[string]any{"name": "Review it at https://elsewhere.example/neopbx", "permissions": []string{"server.config"}}); a.status != 400 ||
			a.code() != "name_has_link" {
			t.Errorf("a token's name with a link: %d %s", a.status, a.raw)
		}

		// Values from before the rule: the sender's name and a token's name
		if _, err := db.Exec(t.Context(), `UPDATE server_config SET value = replace(value, '"from_name":"Fernhill IT"', ?) WHERE key = 'mail.smtp'`,
			`"from_name":"`+linked+`"`); err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec(t.Context(), `UPDATE api_tokens SET name = 'Review it at https://elsewhere.example/neopbx' WHERE name = 'provisioning'`); err != nil {
			t.Fatal(err)
		}
		owner.stepUp(ownerPassword)
		// A save that keeps the stored sender name goes through; a new one
		// with a link does not
		owner.do("PUT", "/api/settings/mail", map[string]any{"from_address": "pbx@fernhill-it.example", "from_name": linked}).
			want(t, 200, "a save keeping the stored sender name")
		if a := owner.do("PUT", "/api/settings/mail", map[string]any{"from_address": "pbx@fernhill-it.example", "from_name": linked + " now"}); a.code() != "name_has_link" {
			t.Errorf("a changed sender name with a link: %d %s", a.status, a.raw)
		}
		owner.do("PATCH", "/api/settings/accounts", map[string]any{"api_tokens_change_sign_in": true}).want(t, 200, "allow tokens")
		s.deliver()
		before := len(relay.Mails())
		// A guarded change by the token sends the owners' notice that names it
		script.do("PATCH", "/api/settings/apps", map[string]any{"return_urls": []string{"org.neopbx.app:/sign-in"}}).want(t, 200, "apps by the token")
		s.client("198.51.100.11").do("POST", "/api/auth/password-reset", map[string]any{"login": "olivia"}).want(t, 200, "reset")
		s.deliver()
		got := relay.Mails()[before:]
		if len(got) != 2 {
			t.Fatalf("%d mails, want the notice and the reset", len(got))
		}
		for _, m := range got {
			if strings.Contains(m.Data, "elsewhere") {
				t.Errorf("a mail carries a link from a stored name:\n%s", m.Data)
			}
		}
	})
}
