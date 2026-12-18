package main

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"net/http"
	"net/http/cookiejar"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/backup"
	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/config"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

func restoreFiles(t *testing.T, dir string) map[string][32]byte {
	t.Helper()
	files := make(map[string][32]byte)
	err := filepath.WalkDir(dir, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			files[path] = [32]byte{}
			return nil
		}
		data, err := os.ReadFile(path)
		if err == nil {
			files[path] = sha256.Sum256(data)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return files
}

func TestPostgresRestoreRefusesExtensionsBeforePreparing(t *testing.T) {
	ctx := t.Context()
	isolate(t)
	t.Setenv("NEOPBX_DATABASE_URL", postgresSchema(t))
	t.Setenv("NEOPBX_POSTGRES_BIN_DIR", os.Getenv("NEOPBX_TEST_POSTGRES_BIN_DIR"))
	source, db, ok := backupStore(ctx, io.Discard)
	if !ok {
		t.Fatal("open the backup source")
	}
	defer db.Close()
	pass := rand.Text()
	info, err := backup.Create(ctx, backup.Env{Config: source, Store: db, Version: version()}, backup.CreateOptions{
		Passphrase: pass, EnvFile: []byte("NEOPBX_TIMESYNC=off\n"),
	})
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	t.Setenv("NEOPBX_DATA_DIR", dir)
	t.Setenv("NEOPBX_DATABASE_URL", postgresSchema(t))
	cfg, err := config.Load(os.Getenv, nil)
	if err != nil {
		t.Fatal(err)
	}
	target, err := store.OpenPostgres(ctx, cfg.Database.DSN)
	if err != nil {
		t.Fatal(err)
	}
	defer target.Close()
	var available bool
	if err := target.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM pg_available_extensions WHERE name = 'citext' AND installed_version IS NULL)`).Scan(&available); err != nil {
		t.Fatal(err)
	}
	if !available {
		t.Skip("the test needs citext available and not already installed")
	}
	if _, err := target.Exec(ctx, `CREATE EXTENSION citext`); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, backup.RestoredEnvFile), []byte("previous settings"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := cfg.LoadSecret(); err != nil {
		t.Fatal(err)
	}
	objects := func() string {
		var names string
		if err := target.QueryRow(ctx, `SELECT COALESCE(string_agg(relname, ',' ORDER BY relname), '') FROM pg_class WHERE relnamespace = current_schema()::regnamespace`).Scan(&names); err != nil {
			t.Fatal(err)
		}
		return names
	}
	before, files := objects(), restoreFiles(t, dir)
	var stderr bytes.Buffer
	if code := runRestore([]string{info.Path, "--passphrase-file", "-"}, strings.NewReader(pass), io.Discard, &stderr); code != exitFailed || !strings.Contains(stderr.String(), "citext") {
		t.Error("the local command must refuse and name the extension")
	}
	if objects() != before || !maps.Equal(files, restoreFiles(t, dir)) {
		t.Error("the refused command migrated the schema or changed the data folder")
	}
	if _, err := target.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	cfg.BackupDir = source.BackupDir
	service := backup.NewService(backup.Options{Env: backup.Env{Config: cfg, Store: target, Version: version()}})
	before, files = objects(), restoreFiles(t, dir)
	settings, err := target.AllConfig(ctx)
	if err != nil {
		t.Fatal(err)
	}
	op, err := service.StartRestore(ctx, backup.RestoreRequest{ID: info.Manifest.ID, Passphrase: pass}, auditlog.Actor{})
	service.Stop()
	if op != nil || err == nil || !strings.Contains(err.Error(), "citext") {
		t.Error("the console must refuse before starting a restore operation")
	}
	after, err := target.AllConfig(ctx)
	if err != nil || !maps.Equal(settings, after) || objects() != before || !maps.Equal(files, restoreFiles(t, dir)) {
		t.Error("the refused console restore changed the database or the data folder")
	}
}

func TestPostgresRestoreKeepsLegacyPlansAndBothFileSets(t *testing.T) {
	ctx := t.Context()
	cfg := &config.Config{DataDir: t.TempDir()}
	cfg.Database.DSN = postgresSchema(t)
	db, err := store.OpenPostgres(ctx, cfg.Database.DSN)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var schema string
	if err := db.QueryRow(ctx, `SELECT current_schema()`).Scan(&schema); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `COMMENT ON SCHEMA `+schema+` IS 'neopbx restore repeated'`); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"repeated", ""} {
		dir := t.TempDir()
		cfg.DataDir = dir
		target := filepath.Join(dir, "custom")
		if err := os.Mkdir(filepath.Join(dir, "restore"), 0o700); err != nil {
			t.Fatal(err)
		}
		plan := fmt.Sprintf(`{"id":%q,"backup":{"id":"repeated"},"state":"swapping","postgres":{},"parts":[{"target":%q,"had_target":true,"swapped":true}]}`, id, target)
		for path, value := range map[string]string{target: "backup", target + ".neopbx-before-restore": "newer", filepath.Join(dir, "restore", "plan.json"): plan} {
			if err := os.WriteFile(path, []byte(value), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		before := restoreFiles(t, dir)
		lock, err := startWithRestore(ctx, cfg)
		lock.Release()
		after := restoreFiles(t, dir)
		delete(after, filepath.Join(dir, backup.LockFile))
		// The start says how the restore ended (#1645) and changes nothing else
		delete(after, filepath.Join(dir, "restore", "attempt.json"))
		if err == nil || !strings.Contains(err.Error(), "attempt") || !maps.Equal(before, after) {
			t.Error("startup must stop and keep both file sets and the plan without an attempt ID")
		}
		if a := backup.LastAttempt(dir); a == nil || a.Outcome != "stopped" || a.Code != "restore_stopped" {
			t.Errorf("the stopped restore's attempt: %+v", a)
		}
	}
}

func TestPostgresRestoreBlocksStartupUntilCommitIsKnown(t *testing.T) {
	cfg := &config.Config{DataDir: t.TempDir()}
	cfg.Database.DSN = "host=" + t.TempDir()
	dir := filepath.Join(cfg.DataDir, "restore")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "plan.json"), []byte(`{"attempt_id":"attempt","state":"swapping","postgres":{}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	lock, err := startWithRestore(t.Context(), cfg)
	if lock != nil {
		lock.Release()
	}
	if err == nil || !strings.Contains(err.Error(), "PostgreSQL") || !strings.Contains(err.Error(), "restart") {
		t.Fatal("startup must stop and explain how to retry the pending restore")
	}
	lock, err = backup.LockDataDir(cfg.DataDir, true)
	if err != nil {
		t.Fatal("failed startup kept the data lock")
	}
	lock.Release()
}

// browser is a person's browser on a test server: its cookies and CSRF
// token.
type browser struct {
	t    *testing.T
	base string
	c    *http.Client
	csrf string
}

func newBrowser(t *testing.T, addr string) *browser {
	t.Helper()
	jar, _ := cookiejar.New(nil)
	b := &browser{t: t, base: "http://" + addr, c: &http.Client{Jar: jar}}
	b.refreshCSRF()
	return b
}

func (b *browser) refreshCSRF() {
	var state struct {
		Data struct {
			CSRFToken string `json:"csrf_token"`
		} `json:"data"`
	}
	b.do("GET", "/api/auth/state", nil, &state)
	b.csrf = state.Data.CSRFToken
}

// do sends a request; body is JSON, or raw bytes for an upload. It
// returns the status and decodes the answer into v when given.
func (b *browser) do(method, path string, body any, v any) int {
	b.t.Helper()
	var r io.Reader
	ctype := "application/json"
	switch x := body.(type) {
	case nil:
	case []byte:
		r, ctype = bytes.NewReader(x), "application/x-tar"
	default:
		raw, _ := json.Marshal(x)
		r = bytes.NewReader(raw)
	}
	req, _ := http.NewRequest(method, b.base+path, r)
	if r != nil {
		req.Header.Set("Content-Type", ctype)
	}
	if b.csrf != "" {
		req.Header.Set("X-CSRF-Token", b.csrf)
	}
	res, err := b.c.Do(req)
	if err != nil {
		b.t.Fatal(err)
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(res.Body)
	if v != nil {
		if p, ok := v.(*[]byte); ok {
			*p = raw
		} else {
			_ = json.Unmarshal(raw, v)
		}
	}
	return res.StatusCode
}

// rangeGet asks for a range of path and returns the status.
func (b *browser) rangeGet(path, rng string) int {
	b.t.Helper()
	req, _ := http.NewRequest("GET", b.base+path, nil)
	req.Header.Set("Range", rng)
	res, err := b.c.Do(req)
	if err != nil {
		b.t.Fatal(err)
	}
	_, _ = io.Copy(io.Discard, res.Body)
	res.Body.Close()
	return res.StatusCode
}

func (b *browser) must(method, path string, body any, want int) map[string]any {
	b.t.Helper()
	var out map[string]any
	if got := b.do(method, path, body, &out); got != want {
		b.t.Fatalf("%s %s: %d, want %d: %v", method, path, got, want, out)
	}
	return out
}

func (b *browser) setup(user, password string) {
	b.t.Helper()
	b.must("POST", "/api/setup", map[string]string{"username": user, "password": password}, 201)
	b.refreshCSRF()
}

func (b *browser) login(user, password string) int {
	b.t.Helper()
	b.refreshCSRF()
	status := b.do("POST", "/api/auth/login", map[string]string{"username": user, "password": password}, nil)
	b.refreshCSRF()
	return status
}

func (b *browser) stepUp(password string) {
	b.t.Helper()
	b.must("POST", "/api/auth/step-up", map[string]string{"password": password}, 200)
}

// waitOperation polls the status until no operation runs and returns the
// last one.
func (b *browser) waitOperation() map[string]any {
	b.t.Helper()
	for range 300 {
		st := b.must("GET", "/api/backups/status", nil, 200)["data"].(map[string]any)
		if st["running"] == nil {
			last, _ := st["last"].(map[string]any)
			return last
		}
		time.Sleep(50 * time.Millisecond)
	}
	b.t.Fatal("the operation did not end")
	return nil
}

func (b *browser) timeZone() string {
	b.t.Helper()
	return b.must("GET", "/api/settings/general", nil, 200)["data"].(map[string]any)["time_zone"].(string)
}

// A backup made in the console of one server restores on a fresh one: the
// old owner signs in with the old password, the settings are the old
// ones, and every session of the fresh server has ended.
func TestABackupMadeInTheConsoleRestoresOnAnotherServer(t *testing.T) {
	for _, dialect := range []string{"sqlite", "postgres"} {
		t.Run(dialect, func(t *testing.T) {
			roundTripThroughTheConsole(t, dialect)
		})
	}
}

func roundTripThroughTheConsole(t *testing.T, dialect string) {
	isolate(t)
	t.Setenv("NEOPBX_POSTGRES_BIN_DIR", os.Getenv("NEOPBX_TEST_POSTGRES_BIN_DIR"))
	if dialect == "postgres" {
		t.Setenv("NEOPBX_DATABASE_URL", postgresSchema(t))
	}
	etcA := withAsterisk(t)
	if err := os.MkdirAll(filepath.Join(etcA, "custom"), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(etcA, "custom", "extra.conf"), []byte("; Fernhill's own\n"), 0o640); err != nil {
		t.Fatal(err)
	}
	startFromMigrated(t)
	addr, _, stop, exit := startServer(t, "-metrics=off")
	a := newBrowser(t, addr)
	a.setup("olivia", "owner-password-1")
	if dialect == "postgres" {
		db, err := store.OpenPostgres(t.Context(), os.Getenv("NEOPBX_DATABASE_URL"))
		if err != nil {
			t.Fatal(err)
		}
		_, err = db.Exec(t.Context(), `SELECT setval('departments_id_seq', 1, false)`)
		db.Close()
		if err != nil {
			t.Fatal(err)
		}
	}
	a.stepUp("owner-password-1")
	a.must("PATCH", "/api/settings/general", map[string]string{"time_zone": "Europe/Berlin"}, 200)

	// Too short a passphrase is refused before anything runs
	out := a.must("POST", "/api/backups", map[string]any{"passphrase": "short"}, 422)
	if out["code"] != "backup_passphrase_short" {
		t.Errorf("short passphrase: %v", out)
	}
	// A second session of the owner that is in the backup
	keep := newBrowser(t, addr)
	if keep.login("olivia", "owner-password-1") != 200 {
		t.Fatal("second session")
	}
	op := a.must("POST", "/api/backups", map[string]any{"name": "Before the move", "passphrase": "fernhill passphrase"}, 202)["data"].(map[string]any)
	if op["state"] != "running" || op["kind"] != "backup" {
		t.Errorf("operation %v", op)
	}
	last := a.waitOperation()
	if last["state"] != "succeeded" {
		t.Fatalf("the backup: %v", last)
	}
	id := last["backup_id"].(string)
	list := a.must("GET", "/api/backups", nil, 200)["data"].(map[string]any)
	if list["total"].(float64) != 1 {
		t.Fatalf("list %v", list)
	}
	item := list["items"].([]any)[0].(map[string]any)
	if item["id"] != id || item["name"] != "Before the move" || item["encrypted"] != true || item["secret_matches"] != true {
		t.Errorf("listed %v", item)
	}

	// The download needs a fresh step-up for a session
	a.must("POST", "/api/auth/logout", nil, 200)
	if a.login("olivia", "owner-password-1") != 200 {
		t.Fatal("sign in again")
	}
	if got := a.do("GET", "/api/backups/"+id+"/download", nil, nil); got != 403 {
		t.Fatalf("download without step-up: %d", got)
	}
	a.stepUp("owner-password-1")
	var file []byte
	if got := a.do("GET", "/api/backups/"+id+"/download", nil, &file); got != 200 {
		t.Fatalf("download: %d", got)
	}
	// The console's step-up check writes no entry; the download and a
	// range that asks for the whole file do
	if got := a.rangeGet("/api/backups/"+id+"/download", "bytes=0-0"); got != http.StatusPartialContent {
		t.Fatalf("the step-up check: %d", got)
	}
	if got := a.rangeGet("/api/backups/"+id+"/download", "bytes=0-"); got != http.StatusPartialContent {
		t.Fatalf("a range download: %d", got)
	}
	var entries map[string]any
	a.do("GET", "/api/audit-log?limit=100", nil, &entries)
	if n := strings.Count(fmt.Sprint(entries), "backup.downloaded"); n != 2 {
		t.Errorf("%d backup.downloaded entries, want 2 (the download and the range)", n)
	}
	close(stop)
	waitExit(t, exit)

	// A fresh server with its own owner
	isolate(t)
	t.Setenv("NEOPBX_POSTGRES_BIN_DIR", os.Getenv("NEOPBX_TEST_POSTGRES_BIN_DIR"))
	if dialect == "postgres" {
		t.Setenv("NEOPBX_DATABASE_URL", postgresSchema(t))
	}
	etcB := withAsterisk(t)
	startFromMigrated(t)
	addr, restart, stop, exit := startServer(t, "-metrics=off")
	_ = restart
	b := newBrowser(t, addr)
	b.setup("bruno", "fresh-password-2")
	if got := b.do("POST", "/api/backups/upload", file, nil); got != 403 {
		t.Fatalf("upload without step-up: %d", got)
	}
	b.stepUp("fresh-password-2")
	up := b.must("POST", "/api/backups/upload", file, 201)["data"].(map[string]any)
	if up["id"] != id || up["secret_matches"] != false {
		t.Errorf("uploaded %v", up)
	}
	if dialect == "postgres" {
		db, err := store.OpenPostgres(t.Context(), os.Getenv("NEOPBX_DATABASE_URL"))
		if err != nil {
			t.Fatal(err)
		}
		defer db.Close()
		var available bool
		if err := db.QueryRow(t.Context(), `SELECT EXISTS (SELECT 1 FROM pg_available_extensions WHERE name = 'citext' AND installed_version IS NULL)`).Scan(&available); err != nil {
			t.Fatal(err)
		}
		if available {
			if _, err := db.Exec(t.Context(), `CREATE EXTENSION citext`); err != nil {
				t.Fatal(err)
			}
			var refusal struct{ Code, Error string }
			status := b.do("POST", "/api/backups/"+id+"/restore", nil, &refusal)
			if status != 409 || refusal.Code != "backup_postgres_extension" || !strings.Contains(refusal.Error, "citext") || !strings.Contains(refusal.Error, "another schema") || !strings.Contains(refusal.Error, "a schema of its own") {
				t.Fatal("the restore dialog needs the extension name and both remedies")
			}
			if _, err := db.Exec(t.Context(), `DROP EXTENSION citext`); err != nil {
				t.Fatal(err)
			}
		}
	}
	out = b.must("POST", "/api/backups/"+id+"/restore", map[string]any{"passphrase": "wrong passphrase"}, 202)
	if last := b.waitOperation(); last["state"] != "failed" || last["error_code"] != "backup_passphrase_wrong" {
		t.Fatalf("restore with a wrong passphrase: %v", last)
	}
	b.must("POST", "/api/backups/"+id+"/restore", map[string]any{"passphrase": "fernhill passphrase"}, 202)
	// The restore is prepared and the server restarts (status 3). Before that it makes a safety
	// backup of the whole database: on CI under -race that took more than 30 s
	if code := waitExitIn(t, exit, 3*time.Minute); code != exitRestart {
		t.Fatalf("the server ended with %d, want %d", code, exitRestart)
	}
	close(stop)
	list2, _ := backup.List(filepath.Join(os.Getenv("NEOPBX_DATA_DIR"), "backups"))
	safety := 0
	for _, in := range list2 {
		if in.Manifest.Kind == backup.KindSafety {
			safety++
		}
	}
	if safety != 1 {
		t.Errorf("%d safety backups, want 1", safety)
	}

	addr, _, stop, exit = startServer(t, "-metrics=off")
	defer func() {
		close(stop)
		waitExit(t, exit)
	}()
	// The fresh server's session ended
	b.base = "http://" + addr
	if got := b.do("GET", "/api/auth/verify", nil, nil); got != 401 {
		t.Errorf("the session from before the restore: %d", got)
	}
	// So did the sessions the backup holds
	keep.base = "http://" + addr
	if got := keep.do("GET", "/api/auth/verify", nil, nil); got != 401 {
		t.Errorf("a session from the backup: %d", got)
	}
	c := newBrowser(t, addr)
	if c.login("bruno", "fresh-password-2") == 200 {
		t.Errorf("the fresh server's owner can still sign in")
	}
	if got := c.login("olivia", "owner-password-1"); got != 200 {
		t.Fatalf("the restored owner signs in: %d", got)
	}
	if tz := c.timeZone(); tz != "Europe/Berlin" {
		t.Errorf("time zone after the restore %q", tz)
	}
	if raw, err := os.ReadFile(filepath.Join(etcB, "custom", "extra.conf")); err != nil || string(raw) != "; Fernhill's own\n" {
		t.Errorf("custom/extra.conf: %q %v", raw, err)
	}
	st := c.must("GET", "/api/backups/status", nil, 200)["data"].(map[string]any)
	lr, _ := st["last_restore"].(map[string]any)
	if lr == nil || lr["backup_id"] != id || lr["restart_pending"] != false {
		t.Errorf("last restore %v", st["last_restore"])
	}
	var audit map[string]any
	c.do("GET", "/api/audit-log?limit=100", nil, &audit)
	if !strings.Contains(fmt.Sprint(audit), "backup.restored") {
		t.Errorf("the audit log does not name the restore")
	}
	if strings.Contains(fmt.Sprint(audit), "skipped_postgres_lines") != (dialect == "postgres") {
		t.Error("the audit log must report skipped dump lines only for PostgreSQL")
	}
	if strings.Contains(fmt.Sprint(audit), "departments_id_seq") != (dialect == "postgres") {
		t.Error("the audit log must name the sequence adjusted before the next insert")
	}
}

// The local commands: a backup on one install, restored with "restore"
// on another while its server is stopped; and refused while it runs.
func TestTheLocalCommandsBackUpAndRestore(t *testing.T) {
	dirA := isolate(t)
	addr, _, stop, exit := startServer(t, "-metrics=off")
	a := newBrowser(t, addr)
	a.setup("olivia", "owner-password-1")
	a.stepUp("owner-password-1")
	a.must("PATCH", "/api/settings/general", map[string]string{"time_zone": "Europe/Berlin"}, 200)
	close(stop)
	waitExit(t, exit)

	pass := filepath.Join(t.TempDir(), "pass")
	if err := os.WriteFile(pass, []byte("fernhill passphrase\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	var out, errOut bytes.Buffer
	if code := runBackup([]string{"--passphrase-file", pass, "--name", "nightly"}, nil, &out, &errOut); code != exitOK {
		t.Fatalf("backup: %d %s", code, errOut.String())
	}
	list, _ := backup.List(filepath.Join(dirA, "backups"))
	if len(list) != 1 || list[0].Manifest.Name != "nightly" {
		t.Fatalf("backups %v", list)
	}
	file := list[0].Path

	isolate(t)
	addr, _, stop, exit = startServer(t, "-metrics=off")
	b := newBrowser(t, addr)
	b.setup("bruno", "fresh-password-2")
	out.Reset()
	errOut.Reset()
	if code := runRestore([]string{file, "--passphrase-file", pass, "--yes"}, nil, &out, &errOut); code != exitFailed ||
		!strings.Contains(errOut.String(), "the server is running") {
		t.Fatalf("restore while the server runs: %d %s", code, errOut.String())
	}
	close(stop)
	waitExit(t, exit)
	errOut.Reset()
	if code := runRestore([]string{file, "--passphrase-file", pass}, nil, &out, &errOut); code != exitUsage {
		t.Fatalf("restore over accounts without --yes: %d %s", code, errOut.String())
	}
	if code := runRestore([]string{file, "--passphrase-file", pass, "--yes"}, nil, &out, &errOut); code != exitOK {
		t.Fatalf("restore: %d %s", code, errOut.String())
	}
	addr, _, stop, exit = startServer(t, "-metrics=off")
	defer func() {
		close(stop)
		waitExit(t, exit)
	}()
	c := newBrowser(t, addr)
	if got := c.login("olivia", "owner-password-1"); got != 200 {
		t.Fatalf("the restored owner signs in: %d", got)
	}
	if tz := c.timeZone(); tz != "Europe/Berlin" {
		t.Errorf("time zone %q", tz)
	}
}
