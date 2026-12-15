package console

import (
	"strings"
	"testing"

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
		if _, err := db.Exec(t.Context(), `UPDATE accounts SET email = 'olivia@fernhill-it.example', email_confirmed = 1 WHERE username = 'olivia'`); err != nil {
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
