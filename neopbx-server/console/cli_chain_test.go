package console

import (
	"bytes"
	"image/color"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/pbxcli"
)

// The command line against the real server: an account and a token made
// through the API, then neopbx login, whoami, a list, a destructive write
// with --yes and logout --revoke, each over HTTP to the real handler.
func TestTheCommandLineWorksAgainstTheServer(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		web := httptest.NewServer(s.srv)
		t.Cleanup(web.Close)

		owner := s.setup()
		dept := s.department(owner, "Sales")
		s.addUser(owner, "mia", dept, "manager")
		ulf := s.addUser(owner, "ulf", dept, "user")
		mia := s.login("mia", "mia-password", "192.0.2.120")
		token := mia.do("POST", "/api/tokens", map[string]any{"name": "laptop", "full": true}).want(t, 201, "token").data()["token"].(string)

		config := filepath.Join(t.TempDir(), "neopbx", "config.json")
		cli := func(stdin string, args ...string) (int, string, string) {
			t.Helper()
			var out, errOut bytes.Buffer
			env := &pbxcli.Env{
				Stdin: strings.NewReader(stdin), Stdout: &out, Stderr: &errOut,
				Getenv:        func(k string) string { return map[string]string{pbxcli.EnvConfig: config}[k] },
				UserConfigDir: func() (string, error) { return t.TempDir(), nil },
				Terminal:      func(any) bool { return false },
				Version:       "test",
			}
			code := pbxcli.Main(args, env)
			return code, out.String(), errOut.String()
		}

		code, out, errOut := cli(token+"\n", "login", "--url", web.URL)
		if code != 0 || !strings.Contains(out, "Signed in to "+web.URL+" as mia (Manager in Sales) with the token \"laptop\"") {
			t.Fatalf("login: %d %s %s", code, out, errOut)
		}
		if strings.Contains(out+errOut, token) {
			t.Error("login printed the token")
		}

		code, out, errOut = cli("", "whoami")
		if code != 0 || !strings.Contains(out, "Account:     mia (Manager in Sales)") ||
			!strings.Contains(out, "Access:      read and write, follows the account") || !strings.Contains(out, "account.edit") {
			t.Errorf("whoami: %d %s %s", code, out, errOut)
		}

		code, out, errOut = cli("", "users", "list", "--all", "--value", "username")
		if got := strings.Fields(out); code != 0 || strings.Join(got, ",") != "mia,ulf" {
			t.Errorf("users list: %d %q %s", code, out, errOut)
		}

		if code, out, errOut := cli("", "api-tokens", "list", "--value", "name"); code != 0 || strings.TrimSpace(out) != "laptop" {
			t.Errorf("api-tokens list: %d %q %s", code, out, errOut)
		}
		if code, _, errOut := cli("", "api-tokens", "list", "--everyone"); code != pbxcli.ExitForbidden {
			t.Errorf("api-tokens list --everyone without token.manage: %d %s", code, errOut)
		}

		// A destructive write refuses without --yes off a terminal, and
		// runs with it
		if code, _, errOut := cli("", "users", "disable", ulf); code != pbxcli.ExitUsage {
			t.Errorf("users disable without --yes: %d %s", code, errOut)
		}
		if a := owner.do("GET", "/api/users/"+ulf, nil).want(t, 200, "ulf"); a.data()["status"] != "active" {
			t.Fatalf("ulf was disabled without --yes: %v", a.data()["status"])
		}
		if code, out, errOut := cli("", "users", "disable", ulf, "--yes"); code != 0 {
			t.Errorf("users disable --yes: %d %s %s", code, out, errOut)
		}
		if a := owner.do("GET", "/api/users/"+ulf, nil); a.data()["status"] != "disabled" {
			t.Errorf("ulf after users disable: %v", a.data()["status"])
		}
		entries := owner.do("GET", "/api/audit-log?action=account.disabled", nil).want(t, 200, "audit").items()
		if len(entries) != 1 || entries[0].(map[string]any)["actor_name"] != "mia" || entries[0].(map[string]any)["via"] != "token" {
			t.Errorf("audit entries: %v", entries)
		}
		// A picture from a file, read back and removed
		pic := filepath.Join(t.TempDir(), "ulf.png")
		if err := os.WriteFile(pic, colourField(t, color.NRGBA{R: 30, G: 150, B: 90, A: 255}, 48), 0o600); err != nil {
			t.Fatal(err)
		}
		if code, out, errOut := cli("", "users", "set-avatar", ulf, "--file", pic); code != 0 || !strings.Contains(out, "avatar_source: admin") {
			t.Errorf("users set-avatar: %d %s %s", code, out, errOut)
		}
		got := filepath.Join(t.TempDir(), "got.jpg")
		if code, _, errOut := cli("", "users", "avatar", ulf, "--size", "small", "--output", got); code != 0 {
			t.Errorf("users avatar: %d %s", code, errOut)
		} else if b, _ := os.ReadFile(got); len(b) < 3 || b[0] != 0xff || b[1] != 0xd8 {
			t.Errorf("the downloaded picture is no JPEG: % x", b[:min(len(b), 8)])
		}
		if code, _, errOut := cli("", "users", "remove-avatar", ulf, "--yes"); code != 0 {
			t.Errorf("users remove-avatar: %d %s", code, errOut)
		}
		if a := owner.do("GET", "/api/users/"+ulf+"/avatar", nil); a.status != 404 {
			t.Errorf("after remove-avatar: %d", a.status)
		}

		// A refusal comes back with the server's sentence and its status
		if code, _, errOut := cli("", "departments", "delete", dept, "--yes"); code != pbxcli.ExitForbidden || !strings.Contains(errOut, "(HTTP 403, permission_denied)") {
			t.Errorf("departments delete as a manager: %d %s", code, errOut)
		}

		code, out, errOut = cli("", "logout", "--revoke")
		if code != 0 || !strings.Contains(out, "Revoked the token \"laptop\"") {
			t.Fatalf("logout --revoke: %d %s %s", code, out, errOut)
		}
		probe := s.client("192.0.2.121")
		probe.bearer = token
		if a := probe.do("GET", "/api/me", nil); a.status != 401 || a.code() != "token_invalid" {
			t.Errorf("the token after logout --revoke: %d %s", a.status, a.raw)
		}
		if code, _, errOut := cli("", "whoami"); code != pbxcli.ExitAuth {
			t.Errorf("whoami after logout: %d %s", code, errOut)
		}
	})
}
