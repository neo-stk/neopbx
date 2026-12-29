package main

import (
	"bytes"
	"context"
	"encoding/json"
	"github.com/neodeskapp/neopbx/neopbx-server/console/signinproof"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"io"
	"os"
	"os/user"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/auth"
	"github.com/neodeskapp/neopbx/neopbx-server/console/admintoken"
	"github.com/neodeskapp/neopbx/neopbx-server/console/authn"
	"github.com/neodeskapp/neopbx/neopbx-server/console/config"
	pbxmail "github.com/neodeskapp/neopbx/neopbx-server/console/mail"
	"github.com/neodeskapp/neopbx/neopbx-server/console/securitymail"
	"github.com/neodeskapp/neopbx/neopbx-server/mailtemplates"
)

func TestAPITokenCreateQueuesTheAccountNotice(t *testing.T) {
	for _, dialect := range []string{"sqlite", "postgres"} {
		t.Run(dialect, func(t *testing.T) {
			isolate(t)
			if dialect == "postgres" {
				t.Setenv("NEOPBX_DATABASE_URL", migratedPostgres(t))
			}
			// A console served under a base path (#2536)
			ui := t.TempDir()
			if err := os.WriteFile(filepath.Join(ui, "index.html"), []byte(`<script>__sveltekit = { base: "/pbx" };</script>`), 0o600); err != nil {
				t.Fatal(err)
			}
			t.Setenv("NEOPBX_WEB_UI_DIR", ui)
			ctx := t.Context()
			db := account(t)
			cfg, err := config.Load(os.Getenv, nil)
			if err != nil {
				t.Fatal(err)
			}
			secret, err := cfg.LoadSecret()
			if err != nil {
				t.Fatal(err)
			}
			sealer, err := auth.NewSealer(secret)
			if err != nil {
				t.Fatal(err)
			}
			const address = "https://pbx.fernhill-it.example"
			if err := store.PutConfigProved(ctx, db, signinproof.ForTest(), authn.KeyPublicURL, address, time.Now()); err != nil {
				t.Fatal(err)
			}
			const recipient = "owner@fernhill-it.example"
			const subject = "Neuer Zugang für Fernhill"
			if _, err := mailtemplates.Save(ctx, db, signinproof.ForTest(), map[string]string{"server.mail.token_created.subject": subject}, "de", time.Now()); err != nil {
				t.Fatal(err)
			}
			if _, err := db.Exec(ctx, `UPDATE accounts SET email = ?, language = 'de'`, recipient); err != nil {
				t.Fatal(err)
			}
			dir := t.TempDir()
			worker := pbxmail.New(pbxmail.Options{Store: db, Sealer: sealer, Transport: &pbxmail.Sink{Dir: dir}})
			settings := pbxmail.Settings{Host: "smtp.fernhill-it.example", Port: 587, Security: pbxmail.SecurityStartTLS, FromAddress: "pbx@fernhill-it.example"}
			if err := worker.Save(ctx, db, signinproof.ForTest(), settings); err != nil {
				t.Fatal(err)
			}
			create := func(permission string, want int) string {
				t.Helper()
				var stderr bytes.Buffer
				code := run([]string{"api-token", "create", "olivia", "--name", "Wallboard", "--permission", permission,
					"--expires-in", "1h", "--out", filepath.Join(t.TempDir(), "output")}, io.Discard, &stderr)
				if code != want {
					t.Fatalf("local command exit %d, want %d", code, want)
				}
				return stderr.String()
			}
			create("unknown.permission", exitFailed)
			if create("trunk.view", exitOK) != "" {
				t.Fatal("unexpected warning for a queued notice")
			}
			if count, err := worker.RunOnce(ctx); err != nil || count != 1 {
				t.Fatalf("the server found %d notices for one successful creation, want one", count)
			}
			files, err := filepath.Glob(filepath.Join(dir, "*.json"))
			if err != nil || len(files) != 1 {
				t.Fatal("the server could not deliver the queued notice")
			}
			raw, err := os.ReadFile(files[0])
			var notice pbxmail.SinkMail
			if err != nil || json.Unmarshal(raw, &notice) != nil || notice.Kind != securitymail.KindTokenCreated ||
				notice.To != recipient || notice.Language != "de" || !strings.Contains(notice.Text, "Wallboard") ||
				!strings.Contains(notice.Text, address+"/pbx") || bytes.Contains(raw, []byte("npt_")) {
				t.Fatal("expected the account's localized notice with the name and console address only")
			}
			if notice.Subject != subject {
				t.Error("the local command ignored the changed template")
			}
			settings.Off = []string{pbxmail.NoticeTokenCreated}
			if err := worker.Save(ctx, db, signinproof.ForTest(), settings); err != nil {
				t.Fatal(err)
			}
			if create("trunk.view", exitOK) != "" {
				t.Fatal("a switched-off notice is not an error")
			}
			if count, err := worker.RunOnce(ctx); err != nil || count != 0 {
				t.Fatal("a switched-off notice reached the queue")
			}
			if err := store.PutConfigProved(ctx, db, signinproof.ForTest(), pbxmail.SettingsKey, "invalid", time.Now()); err != nil {
				t.Fatal(err)
			}
			if warning := create("trunk.view", exitOK); !strings.Contains(warning, "notify the account owner") || strings.Contains(warning, "npt_") {
				t.Error("a queue failure must give the operator a safe next step")
			}
		})
	}
}

var tokenShape = regexp.MustCompile(`^npt_[a-km-z2-9]{12}_[A-Za-z0-9]{40}$`)

func TestAPITokenCreateWritesAScopedTokenIntoAPrivateFile(t *testing.T) {
	isolate(t)
	db := account(t)
	ctx := context.Background()
	out := filepath.Join(t.TempDir(), "token")
	var stdout, stderr bytes.Buffer
	code := run([]string{"api-token", "create", "olivia", "--name", "realnet", "--permission", "trunk.view,extension.edit",
		"--permission", "call.view", "--expires-in", "30d", "--out", out}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("%d %s", code, stderr.String())
	}
	st, err := os.Stat(out)
	if err != nil {
		t.Fatal(err)
	}
	if st.Mode().Perm() != 0o600 {
		t.Errorf("mode %v", st.Mode().Perm())
	}
	raw, _ := os.ReadFile(out)
	token := strings.TrimSpace(string(raw))
	if !tokenShape.MatchString(token) {
		t.Fatalf("the file holds %q", token)
	}
	secret := token[len("npt_")+13:]
	if strings.Contains(stdout.String()+stderr.String(), secret) {
		t.Errorf("the output shows the token: %s", stdout.String())
	}
	tok, err := admintoken.NewStore(db, nil).Verify(ctx, token, "127.0.0.1")
	if err != nil {
		t.Fatal(err)
	}
	if tok.Full || !slices.Equal(tok.Permissions, []string{"call.view", "extension.edit", "trunk.view"}) || tok.ExpiresAt == nil {
		t.Errorf("token %+v", tok)
	}
	if left := time.Until(tok.ExpiresAt.Time); left < 29*24*time.Hour || left > 31*24*time.Hour {
		t.Errorf("ends in %v", left)
	}
	var action, via, details string
	if err := db.QueryRow(ctx, `SELECT action, via, details FROM audit_log WHERE target_id = ?`, tok.ID).Scan(&action, &via, &details); err != nil {
		t.Fatal(err)
	}
	if action != "token.created_locally" || via != "local" || strings.Contains(details, secret) || !strings.Contains(details, "trunk.view") {
		t.Errorf("audit %s %s %s", action, via, details)
	}

	// A second run into the same file needs --replace
	stdout.Reset()
	if code := run([]string{"api-token", "create", "olivia", "--name", "again", "--permission", "trunk.view", "--expires-in", "1h", "--out", out}, &stdout, &stderr); code != 1 {
		t.Errorf("an existing file: %d", code)
	}
	if got, _ := os.ReadFile(out); string(got) != string(raw) {
		t.Error("the existing file was changed")
	}
	if code := run([]string{"api-token", "create", "olivia", "--name", "again", "--permission", "trunk.view", "--expires-in", "1h", "--out", out, "--replace"}, &stdout, &stderr); code != 0 {
		t.Fatalf("--replace: %d %s", code, stderr.String())
	}
	if got, _ := os.ReadFile(out); string(got) == string(raw) {
		t.Error("--replace kept the old token")
	}
	if st, _ := os.Stat(out); st.Mode().Perm() != 0o600 {
		t.Errorf("mode after --replace %v", st.Mode().Perm())
	}

	// Revoke it by its id
	stdout.Reset()
	if code := run([]string{"api-token", "revoke", tok.ID}, &stdout, &stderr); code != 0 {
		t.Fatalf("revoke: %d %s", code, stderr.String())
	}
	if _, err := admintoken.NewStore(db, nil).Verify(ctx, token, "127.0.0.1"); err == nil {
		t.Error("the revoked token still works")
	}
	var n int
	_ = db.QueryRow(ctx, `SELECT COUNT(*) FROM audit_log WHERE action = 'token.revoked_locally' AND via = 'local' AND target_id = ?`, tok.ID).Scan(&n)
	if n != 1 {
		t.Errorf("revoke audit entries: %d", n)
	}
}

// docker exec -u sets no $USER: the audit log names the user the command
// runs as, not just "local".
func TestAPITokenCreateNamesTheLocalUserWithoutUSER(t *testing.T) {
	isolate(t)
	db := account(t)
	t.Setenv("USER", "")
	me, err := user.Current()
	if err != nil || me.Username == "" {
		t.Skipf("no user name for this process: %v", err)
	}
	var stdout, stderr bytes.Buffer
	if code := run([]string{"api-token", "create", "olivia", "--name", "x", "--permission", "trunk.view", "--expires-in", "1h",
		"--out", filepath.Join(t.TempDir(), "token")}, &stdout, &stderr); code != 0 {
		t.Fatalf("%d %s", code, stderr.String())
	}
	var actor string
	if err := db.QueryRow(context.Background(), `SELECT actor_name FROM audit_log WHERE action = 'token.created_locally'`).Scan(&actor); err != nil {
		t.Fatal(err)
	}
	if actor != me.Username {
		t.Errorf("actor %q, want %q", actor, me.Username)
	}
}

func TestAPITokenCreateRefusesWhatItMayNotMake(t *testing.T) {
	isolate(t)
	db := account(t)
	ctx := context.Background()
	dir := t.TempDir()
	cases := []struct {
		name string
		args []string
		code int
	}{
		{"no permission", []string{"olivia", "--name", "x", "--expires-in", "1h", "--out", filepath.Join(dir, "a")}, 2},
		{"no end", []string{"olivia", "--name", "x", "--permission", "trunk.view", "--out", filepath.Join(dir, "b")}, 2},
		{"no file", []string{"olivia", "--name", "x", "--permission", "trunk.view", "--expires-in", "1h"}, 2},
		{"no name", []string{"olivia", "--permission", "trunk.view", "--expires-in", "1h", "--out", filepath.Join(dir, "c")}, 2},
		{"too long", []string{"olivia", "--name", "x", "--permission", "trunk.view", "--expires-in", "400d", "--out", filepath.Join(dir, "d")}, 1},
		{"so long that it wraps to minutes", []string{"olivia", "--name", "x", "--permission", "trunk.view", "--expires-in", "213504d", "--out", filepath.Join(dir, "f")}, 1},
		{"no permission of that name", []string{"olivia", "--name", "x", "--permission", "everything", "--expires-in", "1h", "--out", filepath.Join(dir, "e")}, 1},
		{"unknown account", []string{"nobody", "--name", "x", "--permission", "trunk.view", "--expires-in", "1h", "--out", filepath.Join(dir, "f")}, 1},
		{"no folder", []string{"olivia", "--name", "x", "--permission", "trunk.view", "--expires-in", "1h", "--out", filepath.Join(dir, "missing", "g")}, 1},
	}
	for _, c := range cases {
		var stdout, stderr bytes.Buffer
		if code := run(append([]string{"api-token", "create"}, c.args...), &stdout, &stderr); code != c.code {
			t.Errorf("%s: %d, want %d: %s", c.name, code, c.code, stderr.String())
		}
	}
	// A disabled account gets none
	if _, err := db.Exec(ctx, `UPDATE accounts SET status = 'disabled'`); err != nil {
		t.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	if code := run([]string{"api-token", "create", "olivia", "--name", "x", "--permission", "trunk.view", "--expires-in", "1h", "--out", filepath.Join(dir, "h")}, &stdout, &stderr); code != 1 {
		t.Errorf("a disabled account: %d", code)
	}
	var n int
	_ = db.QueryRow(ctx, `SELECT COUNT(*) FROM api_tokens`).Scan(&n)
	entries, _ := os.ReadDir(dir)
	if n != 0 || len(entries) != 0 {
		t.Errorf("tokens %d, files %d after refusals", n, len(entries))
	}
}
