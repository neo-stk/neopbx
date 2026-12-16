package console

import (
	"bytes"
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/mail/mailtest"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/pbxcli"
)

// An API token with server.config changes the sender and the notices of
// the mail settings. The relay itself (host, port, connection type, user
// name, password) stays with a signed-in administrator after a step-up:
// whoever controls it receives the owner's password reset link (P142).
func TestMailSettingsTokenChangesOnlySenderAndNotices(t *testing.T) {
	for mode, multi := range map[string]bool{"departments": false, "companies": true} {
		t.Run(mode, func(t *testing.T) {
			eachDB(t, func(t *testing.T, db *store.DB) {
				app, relay := mailServer(t, db)
				owner := app.setup()
				departments := []string{defaultDepartment(t, owner), app.department(owner, "Branch")}
				if multi {
					if err := db.SetConfig(t.Context(), access.MultiCompanyKey, "1"); err != nil {
						t.Fatal(err)
					}
				}
				const path = "/api/settings/mail"
				relaySettings := map[string]any{"host": relay.Host, "port": relay.Port, "security": "starttls", "username": "pbx",
					"password": "relay password", "from_address": "it@fernhill.test"}
				script := func(by *client, scope map[string]any) *client {
					scope["name"] = "mail settings"
					caller := app.client("192.0.2.130")
					caller.bearer = by.do("POST", "/api/tokens", scope).want(t, 201, "make token").data()["token"].(string)
					return caller
				}
				if reply := owner.do("PUT", path, relaySettings); reply.status != 403 || reply.code() != "step_up_required" {
					t.Error("browser save did not require a step-up")
				}
				denied := []*client{script(owner, map[string]any{"permissions": []string{"account.view"}})}
				for index, department := range departments {
					name := fmt.Sprintf("manager%d", index)
					app.addUser(owner, name, department, "manager")
					manager := app.login(name, name+"-password", fmt.Sprintf("192.0.2.%d", index+140))
					denied = append(denied, script(manager, map[string]any{"full": true}))
				}
				sender := map[string]any{"host": "", "from_address": "it@fernhill.test", "from_name": "Fernhill IT"}
				for _, caller := range denied {
					if reply := caller.do("PUT", path, sender); reply.status != 403 || reply.code() != "permission_denied" {
						t.Errorf("without server.config: HTTP %d, %s", reply.status, reply.code())
					}
				}
				allowed := script(owner, map[string]any{"permissions": []string{"server.config"}})
				// The relay is the console's: a token may not set it up
				if reply := allowed.do("PUT", path, relaySettings); reply.status != 403 || reply.code() != "token_sign_in_settings_off" ||
					!strings.Contains(reply.body["error"].(string), "in the console") {
					t.Errorf("token sets up the relay: %d %s", reply.status, reply.raw)
				}
				owner.stepUp(ownerPassword)
				owner.do("PUT", path, relaySettings).want(t, 200, "administrator sets up the relay")
				// Sender and notices: the stored relay goes back unchanged
				view := allowed.do("GET", path, nil).want(t, 200, "read").data()
				change := map[string]any{"host": view["host"], "port": view["port"], "security": view["security"], "username": view["username"],
					"from_address": "support@fernhill.test", "from_name": "Fernhill Support", "notices": map[string]any{"new_sign_in": false}}
				saved := allowed.do("PUT", path, change).want(t, 200, "token changes the sender").data()
				if saved["from_address"] != "support@fernhill.test" || saved["from_name"] != "Fernhill Support" || saved["password_set"] != true {
					t.Errorf("after the token's change: %v", saved)
				}
				if entries := auditActions(t, owner, "settings.mail_changed"); len(entries) != 2 || entries[0]["via"] != "token" {
					t.Error("the audit log must record the administrator's and the token's change only")
				}
				// Each relay field, and turning mail off, stays with the console
				for field, value := range map[string]any{"host": "relay.example.net", "port": 2525, "security": "tls", "username": "other",
					"password": "relay password"} {
					body := map[string]any{}
					for k, v := range change {
						body[k] = v
					}
					body[field] = value
					// With the password, so the refusal is the setting's
					body["password"] = "relay password"
					if reply := allowed.do("PUT", path, body); reply.status != 403 || reply.code() != "token_sign_in_settings_off" {
						t.Errorf("token changes %s: %d %s", field, reply.status, reply.code())
					}
				}
				if reply := allowed.do("PUT", path, map[string]any{"host": ""}); reply.status != 403 || reply.code() != "token_sign_in_settings_off" {
					t.Errorf("token turns mail off: %d %s", reply.status, reply.code())
				}
				if got := allowed.do("GET", path, nil).data(); got["host"] != relay.Host || got["username"] != "pbx" {
					t.Errorf("a refused change moved the relay: %v", got)
				}
			})
		})
	}
}

// A token that points the relay at a mail server of its own and then asks
// for the owner's password reset gets neither: the relay stays, and the
// reset link goes through the relay the administrator set up.
func TestATokenCannotRedirectThePasswordReset(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		app, relay := mailServer(t, db)
		owner := app.setup()
		configureMail(t, owner, relay)
		owner.do("PATCH", "/api/settings/accounts", map[string]any{"public_url": "https://pbx.fernhill-it.example"}).want(t, 200, "console address")
		if _, err := db.Exec(t.Context(), `UPDATE accounts SET email = 'olivia@fernhill-it.example', email_confirmed = 1, email_confirmed_by_holder = 1 WHERE username = 'olivia'`); err != nil {
			t.Fatal(err)
		}
		other := mailtest.Start(t, mailtest.Options{User: "catch", Password: "catch password"})
		script := app.client("192.0.2.131")
		script.bearer = owner.do("POST", "/api/tokens", map[string]any{"name": "relay", "permissions": []string{"server.config"}}).
			want(t, 201, "token").data()["token"].(string)
		if reply := script.do("PUT", "/api/settings/mail", map[string]any{"host": other.Host, "port": other.Port, "security": "starttls",
			"username": "catch", "password": "catch password", "from_address": "pbx@fernhill-it.example"}); reply.status != 403 ||
			reply.code() != "token_sign_in_settings_off" {
			t.Fatalf("token points the relay elsewhere: %d %s", reply.status, reply.raw)
		}
		app.client("198.51.100.7").do("POST", "/api/auth/password-reset", map[string]any{"login": "olivia"}).want(t, 200, "reset")
		app.deliver()
		if n := len(other.Mails()); n != 0 {
			t.Fatalf("the token's mail server received %d mails", n)
		}
		reset := false
		for _, m := range relay.Mails() {
			if mail := readMail(t, m); mail.to == "olivia@fernhill-it.example" && strings.Contains(linkInMail.FindString(mail.text), "/set-password#") {
				reset = true
			}
		}
		if !reset {
			t.Fatal("the reset did not go through the administrator's relay")
		}
	})
}

func TestMailSetCommandChangesSenderAndNotices(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		app, relay := mailServer(t, db)
		web := httptest.NewServer(app.srv)
		t.Cleanup(web.Close)
		owner := app.setup()
		configureMail(t, owner, relay)
		made := owner.do("POST", "/api/tokens", map[string]any{"name": "mail", "permissions": []string{"server.config"}}).want(t, 201, "make token")
		env := map[string]string{pbxcli.EnvURL: web.URL, pbxcli.EnvToken: made.data()["token"].(string)}
		var output bytes.Buffer
		cli := &pbxcli.Env{Stdin: strings.NewReader(""), Stdout: &output, Stderr: &output,
			Getenv: func(key string) string { return env[key] }, UserConfigDir: func() (string, error) { return t.TempDir(), nil },
			Terminal: func(any) bool { return false }, Version: "test"}
		if code := pbxcli.Main([]string{"settings", "mail-set", "--from-address", "it@fernhill.test", "--from-name", "Fernhill IT",
			"--notices", `{"new_sign_in":false}`}, cli); code != 0 {
			t.Fatalf("settings mail-set returned %d: %s", code, output.String())
		}
		if code := pbxcli.Main([]string{"settings", "mail-set", "--from-name", "Support"}, cli); code != 0 {
			t.Errorf("changing just the sender name returned %d: %s", code, output.String())
		}
		if code := pbxcli.Main([]string{"settings", "mail-set", "--host", "relay.example.net"}, cli); code == 0 {
			t.Error("the command still takes the relay's host")
		}
		if strings.Contains(output.String(), env[pbxcli.EnvToken]) {
			t.Error("the command printed the token")
		}
		saved, err := app.srv.Deps().Mail.Settings(t.Context())
		if err != nil || saved.Host != relay.Host || saved.Port != relay.Port || saved.Username != "pbx" || saved.Password != "relay password" ||
			saved.FromAddress != "it@fernhill.test" || saved.FromName != "Support" || saved.NoticeOn("new_sign_in") {
			t.Error("the saved mail settings do not match the command")
		}
	})
}
