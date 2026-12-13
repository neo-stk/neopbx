package console

import (
	"bytes"
	"crypto/rand"
	"fmt"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/pbxcli"
)

func TestMailSettingsNeedServerConfigAndSessionStepUp(t *testing.T) {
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
				settings := map[string]any{"host": relay.Host, "port": relay.Port, "from_address": "it@fernhill.test"}
				script := func(by *client, scope map[string]any) *client {
					scope["name"] = "mail settings"
					caller := app.client("192.0.2.130")
					caller.bearer = by.do("POST", "/api/tokens", scope).want(t, 201, "make token").data()["token"].(string)
					return caller
				}
				if reply := owner.do("PUT", path, settings); reply.status != 403 || reply.code() != "step_up_required" {
					t.Error("browser save did not require a step-up")
				}
				denied := []*client{script(owner, map[string]any{"permissions": []string{"account.view"}})}
				for index, department := range departments {
					name := fmt.Sprintf("manager%d", index)
					app.addUser(owner, name, department, "manager")
					manager := app.login(name, name+"-password", fmt.Sprintf("192.0.2.%d", index+140))
					denied = append(denied, script(manager, map[string]any{"full": true}))
				}
				for _, caller := range denied {
					if reply := caller.do("PUT", path, settings); reply.status != 403 || reply.code() != "permission_denied" {
						t.Errorf("without server.config: HTTP %d, %s", reply.status, reply.code())
					}
				}
				if owner.do("GET", path, nil).want(t, 200, "unchanged").data()["configured"] != false {
					t.Error("a refused write changed the mail settings")
				}
				allowed := script(owner, map[string]any{"permissions": []string{"server.config"}})
				if reply := allowed.do("PUT", path, settings); reply.status != 200 || reply.data()["configured"] != true {
					t.Fatalf("with server.config: HTTP %d", reply.status)
				}
				if entries := auditActions(t, owner, "settings.mail_changed"); len(entries) != 1 || entries[0]["via"] != "token" {
					t.Error("the audit log must record only the allowed token write")
				}
			})
		})
	}
}

func TestMailSetCommandSavesSettingsWithoutPrintingThePassword(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		app, relay := mailServer(t, db)
		web := httptest.NewServer(app.srv)
		t.Cleanup(web.Close)
		owner := app.setup()
		made := owner.do("POST", "/api/tokens", map[string]any{"name": "mail", "permissions": []string{"server.config"}}).want(t, 201, "make token")
		env := map[string]string{pbxcli.EnvURL: web.URL, pbxcli.EnvToken: made.data()["token"].(string)}
		password := rand.Text()
		var output bytes.Buffer
		cli := &pbxcli.Env{Stdin: strings.NewReader(password + "\n"), Stdout: &output, Stderr: &output,
			Getenv: func(key string) string { return env[key] }, UserConfigDir: func() (string, error) { return t.TempDir(), nil },
			Terminal: func(any) bool { return false }, Version: "test"}
		args := []string{"settings", "mail-set", "--host", relay.Host, "--port", strconv.Itoa(relay.Port), "--security", "starttls",
			"--username", "test", "--from-address", "it@fernhill.test", "--from-name", "Fernhill IT", "--notices", `{"new_sign_in":false}`}
		if code := pbxcli.Main(append(args, "--password-stdin"), cli); code != 0 {
			t.Fatalf("settings mail-set returned %d", code)
		}
		if code := pbxcli.Main([]string{"settings", "mail-set", "--from-name", "Support"}, cli); code != 0 {
			t.Errorf("changing just the sender name returned %d", code)
		}
		if code := pbxcli.Main([]string{"settings", "mail-set", "--port", "465"}, cli); code == 0 {
			t.Error("using another port must require a password decision")
		}
		if strings.Contains(output.String(), password) || strings.Contains(output.String(), env[pbxcli.EnvToken]) {
			t.Error("the command printed a secret")
		}
		saved, err := app.srv.Deps().Mail.Settings(t.Context())
		if err != nil || saved.Host != relay.Host || saved.Port != relay.Port || saved.Security != "starttls" || saved.Username != "test" ||
			saved.Password != password || saved.FromAddress != "it@fernhill.test" || saved.FromName != "Support" || saved.NoticeOn("new_sign_in") {
			t.Error("the saved mail settings do not match the command")
		}
		if code := pbxcli.Main([]string{"settings", "mail-set", "--host", ""}, cli); code != 0 {
			t.Errorf("turning mail off returned %d", code)
		}
		if saved, err := app.srv.Deps().Mail.Settings(t.Context()); err != nil || saved.Configured() || saved.Password != "" {
			t.Error("turning mail off did not clear the server and password")
		}
	})
}
