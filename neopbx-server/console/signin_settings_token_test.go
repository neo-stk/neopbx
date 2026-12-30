package console

import (
	"net/http"
	"strings"
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/console/mail"
	"github.com/neodeskapp/neopbx/neopbx-server/console/mail/mailtest"
	"github.com/neodeskapp/neopbx/neopbx-server/console/signinsettings"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/internal/fakeldap"
)

// Single sign-on providers, the directory connection and the mail relay
// are changed by a signed-in administrator after a step-up. An API token
// with the permission changes them only while the server setting "API
// tokens may change sign-in and mail server settings" is on, which only
// the console switches; each such change by a token is mailed to the
// owners (decision P148).
func TestSignInSettingsFromATokenNeedTheServerSetting(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s, relay := mailServer(t, db)
		owner := s.setup()
		configureMail(t, owner, relay)
		owner.do("PATCH", "/api/settings/accounts", map[string]any{"public_url": "https://pbx.fernhill-it.example"}).want(t, 200, "console address")
		if _, err := db.Exec(t.Context(), `UPDATE accounts SET email = 'olivia@fernhill-it.example', email_confirmed = 1, email_confirmed_by_holder = 1 WHERE username = 'olivia'`); err != nil {
			t.Fatal(err)
		}
		directory, err := fakeldap.Start("127.0.0.1", fakeldap.Entry{DN: dirService, Password: dirPassword})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(directory.Close)
		provider := idp(t, s)
		script := s.client("192.0.2.140")
		script.bearer = owner.do("POST", "/api/tokens", map[string]any{"name": "provisioning",
			"permissions": []string{"server.config", "integration.edit", "integration.view"}}).want(t, 201, "token").data()["token"].(string)
		dept := defaultDepartment(t, owner)
		providerBody := map[string]any{"name": "Fernhill Login", "enabled": true, "issuer_url": provider.URL, "client_id": provider.ClientID,
			"client_secret": clientSecret, "allowed_networks": []string{"127.0.0.1"}, "default_department_id": dept, "default_role": "user"}
		relayBody := map[string]any{"host": relay.Host, "port": relay.Port, "security": "starttls", "username": "pbx",
			"password": "relay password", "from_address": "pbx@fernhill-it.example"}
		changes := []struct {
			what, method, path string
			body               map[string]any
		}{
			{"single sign-on", "POST", "/api/settings/oidc/providers", providerBody},
			{"directory", "PATCH", "/api/settings/ldap", directorySettings(t, owner, directory, nil)},
			{"mail server", "PUT", "/api/settings/mail", relayBody},
		}
		s.deliver()
		before := len(relay.Mails())
		for _, c := range changes {
			a := script.do(c.method, c.path, c.body)
			if a.status != 403 || a.code() != "token_sign_in_settings_off" || !strings.Contains(a.body["error"].(string), "Settings > Server > API tokens") {
				t.Errorf("%s by a token while the setting is off: %d %s", c.what, a.status, a.raw)
			}
		}
		// The sender is no sign-in setting: a token changes it as before
		script.do("PUT", "/api/settings/mail", map[string]any{"from_address": "it@fernhill-it.example", "from_name": "Fernhill IT"}).
			want(t, 200, "sender by a token")
		// Only the console switches the setting, never a token
		if a := script.do("PATCH", "/api/settings/accounts", map[string]any{"api_tokens_change_sign_in": true}); a.status < 400 {
			t.Fatalf("a token switched the setting: %d %s", a.status, a.raw)
		}
		if owner.do("GET", "/api/settings/accounts", nil).data()["api_tokens_change_sign_in"] != false {
			t.Fatal("the setting is on for a new server")
		}
		owner.stepUp(ownerPassword)
		owner.do("PATCH", "/api/settings/accounts", map[string]any{"api_tokens_change_sign_in": true}).want(t, 200, "allow tokens")
		// The owners hear of it also when the script does not wait for the
		// answer
		script.hangUp = true
		for _, c := range changes {
			if a := script.do(c.method, c.path, c.body); a.status >= 300 {
				t.Errorf("%s by a token while the setting is on: %d %s", c.what, a.status, a.raw)
			}
		}
		for _, action := range []string{"oidc_provider.created", "settings.ldap_changed", "settings.mail_changed"} {
			found := false
			for _, e := range auditActions(t, owner, action) {
				found = found || e["via"] == "token"
			}
			if !found {
				t.Errorf("no audit entry of the token for %s", action)
			}
		}
		s.deliver()
		notices := 0
		for _, m := range relay.Mails()[before:] {
			mail := readMail(t, m)
			if mail.to == "olivia@fernhill-it.example" && mail.subject == "An API token changed where sign-ins go" {
				notices++
				if !strings.Contains(mail.text, "provisioning") {
					t.Errorf("the notice does not name the token: %s", mail.text)
				}
			}
		}
		if notices != 3 {
			t.Errorf("the owner got %d notices for three changes by a token", notices)
		}
	})
}

// The owners are told of a change that is stored although the request then
// fails, and of none when nothing was stored.
func TestTheOwnersHearOfAStoredChangeWhoseAnswerFails(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s, relay := mailServer(t, db)
		owner := s.setup()
		configureMail(t, owner, relay)
		if _, err := db.Exec(t.Context(), `UPDATE accounts SET email = 'olivia@fernhill-it.example', email_confirmed = 1, email_confirmed_by_holder = 1 WHERE username = 'olivia'`); err != nil {
			t.Fatal(err)
		}
		owner.stepUp(ownerPassword)
		owner.do("PATCH", "/api/settings/accounts", map[string]any{"api_tokens_change_sign_in": true}).want(t, 200, "allow tokens")
		script := s.client("192.0.2.146")
		script.bearer = owner.do("POST", "/api/tokens", map[string]any{"name": "provisioning",
			"permissions": []string{"server.config"}}).want(t, 201, "token").data()["token"].(string)
		d := s.srv.deps
		for path, stores := range map[string]bool{"/api/settings/test-stored": true, "/api/settings/test-refused": false} {
			d.Router.Post(path, func(w http.ResponseWriter, r *http.Request) {
				if stores {
					if err := db.InTx(r.Context(), func(*store.Tx) error { return nil }); err != nil {
						t.Error(err)
					}
				}
				w.WriteHeader(http.StatusInternalServerError)
			}, d.RequirePermission("server.config"), signinsettings.Changes(d, s.srv.auth, signinsettings.AreaDirectory))
			s.deliver()
			before := len(relay.Mails())
			script.do("POST", path, map[string]any{}).want(t, 500, path)
			s.deliver()
			if told := len(relay.Mails()) > before; told != stores {
				t.Errorf("%s: the owner was told %v, want %v", path, told, stores)
			}
		}
	})
}

// A token's change of the mail relay is told to the owners through the
// relay as it was, before the change takes effect, also when the token
// turns mail off; when that notice cannot go out, the change is refused
// and the relay stays (P151).
func TestATokensRelayChangeIsToldThroughTheOldRelay(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s, admins := mailServer(t, db)
		tokens := mailtest.Start(t, mailtest.Options{NoStartTLS: true})
		owner := s.setup()
		configureMail(t, owner, admins)
		owner.do("PATCH", "/api/settings/accounts", map[string]any{"public_url": "https://pbx.fernhill-it.example"}).want(t, 200, "console address")
		if _, err := db.Exec(t.Context(), `UPDATE accounts SET email = 'olivia@fernhill-it.example', email_confirmed = 1, email_confirmed_by_holder = 1 WHERE username = 'olivia'`); err != nil {
			t.Fatal(err)
		}
		owner.stepUp(ownerPassword)
		owner.do("PATCH", "/api/settings/accounts", map[string]any{"api_tokens_change_sign_in": true}).want(t, 200, "allow tokens")
		script := s.client("192.0.2.141")
		script.bearer = owner.do("POST", "/api/tokens", map[string]any{"name": "provisioning",
			"permissions": []string{"server.config"}}).want(t, 201, "token").data()["token"].(string)
		toTokens := map[string]any{"host": tokens.Host, "port": tokens.Port, "security": "none", "username": "",
			"from_address": "pbx@fernhill-it.example"}
		s.deliver()
		notices := func(fake *mailtest.Server, from int) int {
			n := 0
			for _, m := range fake.Mails()[from:] {
				if got := readMail(t, m); got.to == "olivia@fernhill-it.example" && got.subject == "An API token changed where sign-ins go" {
					n++
				}
			}
			return n
		}
		host := func() string { return owner.do("GET", "/api/settings/mail", nil).data()["host"].(string) }

		// The administrator's relay refuses the notice: the change is refused
		admins.RejectRecipients("550 5.1.1 no such user")
		if a := script.do("PUT", "/api/settings/mail", toTokens); a.status != 409 || a.code() != "relay_notice_not_sent" ||
			!strings.Contains(a.errText(), "the current mail server refused the mail (") {
			t.Fatalf("relay change whose notice was refused: %d %s", a.status, a.raw)
		}
		if host() != admins.Host || len(tokens.Mails()) != 0 {
			t.Fatalf("the relay changed although the owners were not told: %s", host())
		}
		admins.RejectRecipients("")

		// The change itself: the notice is at the administrator's relay as
		// soon as the answer is, and never at the token's
		before := len(admins.Mails())
		script.do("PUT", "/api/settings/mail", toTokens).want(t, 200, "relay by a token")
		if got := notices(admins, before); got != 1 {
			t.Errorf("the administrator's relay got %d notices of the change", got)
		}
		s.deliver()
		if got := notices(tokens, 0); got != 0 {
			t.Errorf("the token's relay got %d notices of its own change", got)
		}

		// Mail off by a token is told through the relay it turns off
		owner.stepUp(ownerPassword)
		configureMail(t, owner, admins)
		before = len(admins.Mails())
		script.do("PUT", "/api/settings/mail", map[string]any{"host": "", "from_address": "pbx@fernhill-it.example"}).want(t, 200, "mail off by a token")
		if got := notices(admins, before); got != 1 {
			t.Errorf("mail off by a token: the owners got %d notices", got)
		}
		// Mail switched off is not a new server: no relay to tell the
		// owners through, so a token sets none (decision P151b)
		if a := script.do("PUT", "/api/settings/mail", toTokens); a.status != 409 || a.code() != "relay_notice_not_sent" ||
			!strings.Contains(a.errText(), ": mail is off on this server.") {
			t.Errorf("a token's relay after mail was switched off: %d %s", a.status, a.raw)
		}
		// The reason in the reader's language
		script.headers["Accept-Language"] = "de"
		if a := script.do("PUT", "/api/settings/mail", toTokens); !strings.Contains(a.errText(), ": Mail ist auf diesem Server aus.") {
			t.Errorf("the reason in German: %s", a.raw)
		}
		delete(script.headers, "Accept-Language")
		if host() != "" || len(tokens.Mails()) != 0 {
			t.Errorf("a token set a relay on a server whose mail was off: %q", host())
		}

		// With a relay but no owner with an address the owners cannot be
		// told, so a token does not change the relay
		owner.stepUp(ownerPassword)
		configureMail(t, owner, admins)
		if _, err := db.Exec(t.Context(), `UPDATE accounts SET email = '' WHERE username = 'olivia'`); err != nil {
			t.Fatal(err)
		}
		if a := script.do("PUT", "/api/settings/mail", toTokens); a.status != 409 || a.code() != "relay_notice_not_sent" ||
			!strings.Contains(a.errText(), ": no owner has an email address.") {
			t.Errorf("a relay change no owner can be told of: %d %s", a.status, a.raw)
		}
		if host() != admins.Host {
			t.Errorf("the relay changed although no owner could be told: %s", host())
		}
	})
}

// A server on which no relay was ever saved has none to tell the owners
// through: a token with the setting on sets the first relay, and the
// notice goes out through it. Switching mail off afterwards does not make
// it a new server again (decisions P151a and P151b).
func TestATokenSetsOnlyTheFirstRelayOfAServer(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s, _ := mailServer(t, db)
		tokens := mailtest.Start(t, mailtest.Options{NoStartTLS: true})
		owner := s.setup()
		owner.stepUp(ownerPassword)
		owner.do("PATCH", "/api/settings/accounts", map[string]any{"public_url": "https://pbx.fernhill-it.example"}).want(t, 200, "console address")
		if _, err := db.Exec(t.Context(), `UPDATE accounts SET email = 'olivia@fernhill-it.example', email_confirmed = 1, email_confirmed_by_holder = 1 WHERE username = 'olivia'`); err != nil {
			t.Fatal(err)
		}
		owner.do("PATCH", "/api/settings/accounts", map[string]any{"api_tokens_change_sign_in": true}).want(t, 200, "allow tokens")
		script := s.client("192.0.2.142")
		script.bearer = owner.do("POST", "/api/tokens", map[string]any{"name": "provisioning",
			"permissions": []string{"server.config"}}).want(t, 201, "token").data()["token"].(string)
		toTokens := map[string]any{"host": tokens.Host, "port": tokens.Port, "security": "none", "username": "",
			"from_address": "pbx@fernhill-it.example"}
		script.do("PUT", "/api/settings/mail", toTokens).want(t, 200, "the first relay by a token")
		s.deliver()
		told := 0
		for _, m := range tokens.Mails() {
			if got := readMail(t, m); got.to == "olivia@fernhill-it.example" && got.subject == "An API token changed where sign-ins go" {
				told++
			}
		}
		if told != 1 {
			t.Errorf("the first relay's notice through it: %d", told)
		}
		script.do("PUT", "/api/settings/mail", map[string]any{"host": "", "from_address": "pbx@fernhill-it.example"}).want(t, 200, "mail off by the token")
		if a := script.do("PUT", "/api/settings/mail", toTokens); a.status != 409 || a.code() != "relay_notice_not_sent" {
			t.Errorf("the token's relay again after mail was off: %d %s", a.status, a.raw)
		}
	})
}

// The console address follows the certificate's host name on a server
// with HTTPS and no console address of its own, and with it the link in
// every reset mail: a token changes the host name only while the server
// lets tokens change sign-in settings, and the owners hear of it (P151).
func TestATokenChangesTheCertificateHostOnlyWithTheSetting(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		relay := mailtest.Start(t, mailtest.Options{User: "pbx", Password: "relay password"})
		s := newServerWith(t, db, map[string]string{"NEOPBX_HTTPS": "on", "NEOPBX_PUBLIC_HOST": "pbx.fernhill-it.example"},
			func(o *Options) { o.MailTransport = &mail.SMTP{RootCAs: relay.Roots, HelloName: "pbx.test"} })
		owner := s.setup()
		configureMail(t, owner, relay)
		if _, err := db.Exec(t.Context(), `UPDATE accounts SET email = 'olivia@fernhill-it.example', email_confirmed = 1, email_confirmed_by_holder = 1 WHERE username = 'olivia'`); err != nil {
			t.Fatal(err)
		}
		script := s.client("192.0.2.142")
		script.bearer = owner.do("POST", "/api/tokens", map[string]any{"name": "certs", "permissions": []string{"server.config"}}).
			want(t, 201, "token").data()["token"].(string)
		address := func() any { return owner.do("GET", "/api/settings/accounts", nil).data()["public_url"] }
		if got := address(); !strings.HasPrefix(got.(string), "https://pbx.fernhill-it.example") {
			t.Fatalf("console address before: %v", got)
		}
		elsewhere := map[string]any{"public_host": "pbx.elsewhere.example"}
		if a := script.do("PATCH", "/api/certificates/settings", elsewhere); a.status != 403 || a.code() != "token_sign_in_settings_off" {
			t.Fatalf("host name by a token while the setting is off: %d %s", a.status, a.raw)
		}
		if got := address(); !strings.HasPrefix(got.(string), "https://pbx.fernhill-it.example") {
			t.Fatalf("the console address followed a refused change: %v", got)
		}
		// The same host name and the other certificate settings stay open
		script.do("PATCH", "/api/certificates/settings", map[string]any{"public_host": "pbx.fernhill-it.example", "warn_days": 20}).
			want(t, 200, "same host name and warn days by a token")
		s.deliver()
		before := len(relay.Mails())
		owner.stepUp(ownerPassword)
		owner.do("PATCH", "/api/settings/accounts", map[string]any{"api_tokens_change_sign_in": true}).want(t, 200, "allow tokens")
		script.do("PATCH", "/api/certificates/settings", elsewhere).want(t, 200, "host name by a token while the setting is on")
		if got := address(); !strings.HasPrefix(got.(string), "https://pbx.elsewhere.example") {
			t.Errorf("console address after the allowed change: %v", got)
		}
		s.deliver()
		notices := 0
		for _, m := range relay.Mails()[before:] {
			if got := readMail(t, m); got.to == "olivia@fernhill-it.example" && got.subject == "An API token changed where sign-ins go" {
				notices++
				if !strings.Contains(got.text, "host name") {
					t.Errorf("the notice does not name the host name: %s", got.text)
				}
			}
		}
		if notices != 1 {
			t.Errorf("the owner got %d notices of the host name change", notices)
		}
	})
}

// The apps' sign-in settings decide where an app's sign-in goes, and a
// standby with automatic take-over restores from its backup target: a
// token changes either only while the server lets tokens change sign-in
// settings, and the owners hear of it (decision P151a).
func TestATokenChangesAppSignInAndTheStandbysTargetOnlyWithTheSetting(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s, relay := mailServer(t, db)
		owner := s.setup()
		configureMail(t, owner, relay)
		owner.do("PATCH", "/api/settings/accounts", map[string]any{"public_url": "https://pbx.fernhill-it.example"}).want(t, 200, "console address")
		if _, err := db.Exec(t.Context(), `UPDATE accounts SET email = 'olivia@fernhill-it.example', email_confirmed = 1, email_confirmed_by_holder = 1 WHERE username = 'olivia'`); err != nil {
			t.Fatal(err)
		}
		script := s.client("192.0.2.145")
		script.bearer = owner.do("POST", "/api/tokens", map[string]any{"name": "provisioning",
			"permissions": []string{"server.config", "backup.view", "backup.run", "backup.restore"}}).want(t, 201, "token").data()["token"].(string)
		apps := map[string]any{"return_urls": []string{"org.neopbx.app:/sign-in", "https://elsewhere.example/app/return"}}
		standbyTarget := owner.do("POST", "/api/backup-targets", map[string]any{"name": "Standby", "kind": "folder", "path": t.TempDir(), "own_disk": true}).
			want(t, 201, "standby target").data()["id"].(string)
		other := owner.do("POST", "/api/backup-targets", map[string]any{"name": "Archive", "kind": "folder", "path": t.TempDir(), "own_disk": true}).
			want(t, 201, "other target").data()["id"].(string)
		owner.stepUp(ownerPassword)
		owner.do("PUT", "/api/system/standby", map[string]any{"role": "standby", "active_url": "https://pbx.elsewhere.example", "target_id": standbyTarget,
			"sync_minutes": 5, "probe_seconds": 10, "failures_to_take_over": 2, "auto_take_over": true}).want(t, 200, "standby in the console")
		repoint := map[string]any{"name": "Standby", "kind": "folder", "path": t.TempDir(), "own_disk": true}

		for what, a := range map[string]answer{
			"app sign-in settings": script.do("PATCH", "/api/settings/apps", apps),
			"the standby's target": script.do("PATCH", "/api/backup-targets/"+standbyTarget, repoint),
		} {
			if a.status != 403 || a.code() != "token_sign_in_settings_off" {
				t.Errorf("%s by a token while the setting is off: %d %s", what, a.status, a.raw)
			}
		}
		if got := owner.do("GET", "/api/settings/apps", nil).data()["return_urls"].([]any); len(got) != 1 {
			t.Errorf("the return addresses changed: %v", got)
		}
		// Another target and the standby's own sync stay open to the token
		script.do("PATCH", "/api/backup-targets/"+other, map[string]any{"name": "Archive 2", "kind": "folder", "path": t.TempDir(), "own_disk": true}).
			want(t, 200, "another target by a token")

		s.deliver()
		before := len(relay.Mails())
		owner.stepUp(ownerPassword)
		owner.do("PATCH", "/api/settings/accounts", map[string]any{"api_tokens_change_sign_in": true}).want(t, 200, "allow tokens")
		script.do("PATCH", "/api/settings/apps", apps).want(t, 200, "app sign-in settings by a token with the setting on")
		script.do("PATCH", "/api/backup-targets/"+standbyTarget, repoint).want(t, 200, "the standby's target by a token with the setting on")
		s.deliver()
		var namesApps, namesStandby bool
		for _, m := range relay.Mails()[before:] {
			if got := readMail(t, m); got.to == "olivia@fernhill-it.example" && got.subject == "An API token changed where sign-ins go" {
				namesApps = namesApps || strings.Contains(got.text, "apps")
				namesStandby = namesStandby || strings.Contains(got.text, "standby")
			}
		}
		if !namesApps || !namesStandby {
			t.Errorf("the owner's notices name the apps %v, the standby %v", namesApps, namesStandby)
		}
	})
}
