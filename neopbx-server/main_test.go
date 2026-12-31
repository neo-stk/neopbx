package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/neodeskapp/neopbx/neopbx-server/auth"
	"github.com/neodeskapp/neopbx/neopbx-server/backup"
	"github.com/neodeskapp/neopbx/neopbx-server/console/config"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
	"github.com/neodeskapp/neopbx/neopbx-server/internal/productversion"
	"github.com/neodeskapp/neopbx/neopbx-server/internal/testports"
	"github.com/neodeskapp/neopbx/neopbx-server/updater/updatertest"
)

func init() {
	auth.UseTestCost()
	backup.UseTestCost()
}

func TestVersionPrintsTheProductVersion(t *testing.T) {
	for _, args := range [][]string{{"version"}, {"--version"}} {
		var out, errOut bytes.Buffer
		if code := run(args, &out, &errOut); code != 0 {
			t.Fatalf("%v: exit code %d, stderr %q", args, code, errOut.String())
		}
		want := "neopbx-server " + productversion.Product() + "\n"
		if out.String() != want {
			t.Errorf("%v printed %q, want %q", args, out.String(), want)
		}
	}
}

func TestVersionNamesCommitAndBuildDate(t *testing.T) {
	Commit, BuildDate = "abc1234", "2026-12-05T10:00:00.000Z"
	t.Cleanup(func() { Commit, BuildDate = "", "" })
	if got := versionLine(); !strings.HasSuffix(got, " (abc1234, 2026-12-05T10:00:00.000Z)") {
		t.Errorf("version line %q does not end in the commit and build date", got)
	}
}

func TestUnknownCommandsAreAUsageError(t *testing.T) {
	var out, errOut bytes.Buffer
	if code := run([]string{"frobnicate"}, &out, &errOut); code != exitUsage {
		t.Errorf("exit code %d, want %d", code, exitUsage)
	}
	if out.Len() != 0 || !strings.Contains(errOut.String(), "usage:") || !strings.Contains(errOut.String(), "neopbx-server migrate") {
		t.Errorf("stdout %q, stderr %q", out.String(), errOut.String())
	}
}

// isolate gives a test its own data folder and no settings from the
// machine it runs on.
func isolate(t *testing.T) string {
	t.Helper()
	for _, s := range config.Settings {
		t.Setenv(s.Env, "")
	}
	dir := t.TempDir()
	t.Setenv("NEOPBX_DATA_DIR", dir)
	// No NTP queries from tests
	t.Setenv("NEOPBX_TIMESYNC", "off")
	// No link to an Asterisk of the machine; withAsterisk turns it on
	// against folders of the test.
	t.Setenv("NEOPBX_ASTERISK", "off")
	onlyLanguages(t, "en", "de")
	return dir
}

func TestMigrateAndItsStatus(t *testing.T) {
	dir := isolate(t)
	var out, errOut bytes.Buffer
	if code := run([]string{"migrate", "--status"}, &out, &errOut); code != 0 || !strings.Contains(out.String(), "0001_start  pending") {
		t.Fatalf("status before: %d %q %q", code, out.String(), errOut.String())
	}
	out.Reset()
	// Every migration the store has, the last one by its number
	files, _ := filepath.Glob(filepath.Join("console", "store", "migrations", "sqlite", "*.sql"))
	want := fmt.Sprintf("at migration %04d (%d applied now, sqlite)", len(files), len(files))
	if code := run([]string{"migrate"}, &out, &errOut); code != 0 || len(files) == 0 || !strings.Contains(out.String(), want) {
		t.Fatalf("migrate: %d %q %q", code, out.String(), errOut.String())
	}
	// Every migration of the folder is applied; the last one's number is their count
	m := regexp.MustCompile(`at migration (\d{4}) \((\d+) applied now, sqlite\)`).FindStringSubmatch(out.String())
	if n, _ := strconv.Atoi(m2(m, 2)); m == nil || n < 3 || fmt.Sprintf("%04d", n) != m[1] {
		t.Fatalf("migrate: %q", out.String())
	}
	out.Reset()
	if code := run([]string{"migrate", "--status"}, &out, &errOut); code != 0 || !strings.Contains(out.String(), "0001_start  applied 20") {
		t.Errorf("status after: %d %q", code, out.String())
	}
	if _, err := os.Stat(filepath.Join(dir, "neopbx.db")); err != nil {
		t.Errorf("the database is not in the data folder: %v", err)
	}
}

// m2 is match i, "" when there is none.
func m2(m []string, i int) string {
	if len(m) <= i {
		return ""
	}
	return m[i]
}

func TestConfigCheckNamesWrongValuesAndPortClashes(t *testing.T) {
	isolate(t)
	var out, errOut bytes.Buffer
	if code := run([]string{"config", "check"}, &out, &errOut); code != 0 || !strings.Contains(out.String(), "127.0.0.1:3376") {
		t.Errorf("defaults: %d %q %q", code, out.String(), errOut.String())
	}
	t.Setenv("NEOPBX_LOG_LEVEL", "loud")
	errOut.Reset()
	if code := run([]string{"config", "check"}, &out, &errOut); code != exitFailed || !strings.Contains(errOut.String(), "NEOPBX_LOG_LEVEL") {
		t.Errorf("wrong level: %d %q", code, errOut.String())
	}
	t.Setenv("NEOPBX_LOG_LEVEL", "")
	t.Setenv("NEOPBX_ASTERISK", "on")
	t.Setenv("NEOPBX_PORT", "8088")
	errOut.Reset()
	if code := run([]string{"config", "check"}, &out, &errOut); code != exitFailed || !strings.Contains(errOut.String(), "ARI") {
		t.Errorf("port of Asterisk: %d %q", code, errOut.String())
	}
}

func TestEnvFileIsReadFirstAndGetsNewSettings(t *testing.T) {
	isolate(t)
	path := filepath.Join(t.TempDir(), "neopbx.env")
	if err := os.WriteFile(path, []byte("NEOPBX_PORT=4455\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("NEOPBX_ENV_FILE", path)
	t.Setenv("NEOPBX_PORT", "")
	var out, errOut bytes.Buffer
	if code := run([]string{"config", "check"}, &out, &errOut); code != 0 || !strings.Contains(out.String(), ":4455") {
		t.Errorf("the env file was not read: %d %q %q", code, out.String(), errOut.String())
	}
	out.Reset()
	if code := run([]string{"env", "add-missing", path}, &out, &errOut); code != 0 {
		t.Fatalf("add-missing: %d %q", code, errOut.String())
	}
	text, _ := os.ReadFile(path)
	if !strings.HasPrefix(string(text), "NEOPBX_PORT=4455\n") || !strings.Contains(string(text), "# NEOPBX_LOG_LEVEL=info") {
		t.Errorf("file %q", text)
	}
	out.Reset()
	if code := run([]string{"env", "template"}, &out, &errOut); code != 0 || !strings.Contains(out.String(), "# NEOPBX_PORT=3376") {
		t.Errorf("template: %d %q", code, out.String())
	}
}

// An env file that is named but cannot be read stops the start and every
// command: the server must not run on defaults in place of what the file
// sets.
func TestAnEnvFileThatCannotBeReadStopsEveryCommand(t *testing.T) {
	isolate(t)
	missing := filepath.Join(t.TempDir(), "missing.env")
	unreadable := filepath.Join(t.TempDir(), "unreadable.env")
	if err := os.WriteFile(unreadable, []byte("NEOPBX_PORT=4455\n"), 0o000); err != nil {
		t.Fatal(err)
	}
	cases := map[string]string{missing: "no such file"}
	if os.Geteuid() != 0 {
		cases[unreadable] = "permission denied"
	}
	for path, why := range cases {
		t.Setenv("NEOPBX_ENV_FILE", path)
		for _, args := range [][]string{nil, {"config", "check"}, {"migrate"}, {"version"}} {
			// A start that goes on would serve until stopped, so the call
			// gets a time limit instead of hanging the package
			var out, errOut bytes.Buffer
			done := make(chan int, 1)
			go func() { done <- run(args, &out, &errOut) }()
			select {
			case code := <-done:
				if code != exitFailed {
					t.Errorf("%s, %v: exit code %d, want %d", path, args, code, exitFailed)
				}
				if !strings.Contains(errOut.String(), path) || !strings.Contains(errOut.String(), why) {
					t.Errorf("%s, %v: stderr %q does not name the file and why", path, args, errOut.String())
				}
			case <-time.After(10 * time.Second):
				t.Fatalf("%s, %v: still running after 10 s", path, args)
			}
		}
	}
}

func TestPortsClash(t *testing.T) {
	err := checkPorts([]listener{{3376, "A"}, {0, "off"}, {0, "off too"}, {3376, "B"}})
	if err == nil || !strings.Contains(err.Error(), "A and B") {
		t.Errorf("error %v", err)
	}
	if err := checkPorts([]listener{{1, "A"}, {2, "B"}}); err != nil {
		t.Error(err)
	}
}

// startFromMigrated puts a migrated SQLite database into the data folder
// isolate made, so the next start skips the migrations
// (TestMigrateAndItsStatus and
// TestTheStartMakesTheDataFolderWhateverTheDatabase migrate an empty one). Without
// NEOPBX_DATA_DIR, with another database or with one there already, it
// does nothing.
func startFromMigrated(t *testing.T) {
	t.Helper()
	dir := os.Getenv("NEOPBX_DATA_DIR")
	if dir == "" || os.Getenv("NEOPBX_DATABASE_URL") != "" {
		return
	}
	if _, err := os.Stat(filepath.Join(dir, "neopbx.db")); err == nil {
		return
	}
	storetest.CopyMigrated(t, filepath.Join(dir, "neopbx.db"))
}

// onlyLanguages gives the server and its commands the console's own files
// with these languages only: reading all 26 takes seconds under -race, most
// of what a start takes.
func onlyLanguages(t *testing.T, codes ...string) {
	t.Helper()
	files, err := filepath.Abs(filepath.Join("console", "static", "files"))
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "lang"), 0o755); err != nil {
		t.Fatal(err)
	}
	names := []string{"config", "themes"}
	for _, code := range codes {
		names = append(names, "lang/"+code+".json")
	}
	for _, name := range names {
		if err := os.Symlink(filepath.Join(files, name), filepath.Join(dir, name)); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("NEOPBX_STATIC_DIR", dir)
}

// databaseClosed waits until SQLite has put its files away. A connection that database/sql is just
// opening as the server closes its database is closed a moment after the server has ended, and the
// last one that closes removes the files beside the database: a folder removed meanwhile is not
// empty.
func databaseClosed(t *testing.T) {
	t.Helper()
	cfg, err := config.Load(os.Getenv, nil)
	if err != nil {
		return // the test's own settings, which no server started with
	}
	file := sqliteFile(cfg)
	if file == "" {
		return
	}
	stacks := make([]byte, 4<<20)
	for end := time.Now().Add(10 * time.Second); ; time.Sleep(time.Millisecond) {
		opening := bytes.Contains(stacks[:runtime.Stack(stacks, true)], []byte("database/sql.(*DB).openNewConnection("))
		if _, err := os.Stat(file + "-wal"); err != nil && !opening {
			return
		}
		if time.Now().After(end) {
			t.Error("the database is still open ten seconds after its server ended")
			return
		}
	}
}

// startServer runs serve in the background on a free port and returns its
// address, its restart function, a stop channel and its exit code.
func startServer(t *testing.T, args ...string) (addr string, restart func(), stop chan struct{}, exit chan int) {
	t.Helper()
	startFromMigrated(t)
	if os.Getenv("NEOPBX_UPDATE_SOURCE") == "" {
		t.Setenv("NEOPBX_UPDATE_SOURCE", updatertest.New(t).Source().Base)
	}
	// The test listens before the server starts: a port only checked free
	// was taken by another process on the runner while the server still
	// migrated (#1945).
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	args = append([]string{"-port", fmt.Sprint(ln.Addr().(*net.TCPAddr).Port), "-host", "127.0.0.1"}, args...)
	ready := make(chan struct{})
	stop = make(chan struct{})
	exit = make(chan int, 1)
	var errOut bytes.Buffer
	// A test that ends with its server still running, such as one whose
	// wait for the exit ran out, stops it and waits for it before its
	// folders are removed: a safety backup went on writing into them (#2481).
	quit, done := make(chan struct{}), make(chan struct{})
	var once sync.Once
	end := func() { once.Do(func() { close(quit) }) }
	go func() {
		select {
		case <-stop:
			end()
		case <-done:
		}
	}()
	t.Cleanup(func() {
		end()
		select {
		case <-done:
		case <-time.After(3 * time.Minute):
			t.Error("the server still ran three minutes after its test ended")
		}
		databaseClosed(t)
	})
	go func() {
		exit <- serve(args, io.Discard, &errOut, serveHooks{
			ready:    func(a string, r func()) { addr, restart = a, r; close(ready) },
			stop:     quit,
			listener: ln,
		})
		close(done)
	}()
	select {
	case <-ready:
	case code := <-exit:
		t.Fatalf("the server ended at its start with %d: %s", code, errOut.String())
	case <-time.After(2 * time.Minute):
		// A fresh server migrates the whole database before it listens:
		// on CI under -race, beside the other packages, that took 24 s and
		// more, past the 30 s this waited before
		t.Fatalf("the server did not start in two minutes: %s", errOut.String())
	}
	return addr, restart, stop, exit
}

func waitExit(t *testing.T, exit chan int) int {
	t.Helper()
	return waitExitIn(t, exit, 30*time.Second)
}

func waitExitIn(t *testing.T, exit chan int, limit time.Duration) int {
	t.Helper()
	select {
	case code := <-exit:
		return code
	case <-time.After(limit):
		t.Fatal("the server did not stop")
		return -1
	}
}

func TestServeAnswersAndStops(t *testing.T) {
	dir := isolate(t)
	addr, _, stop, exit := startServer(t, "-metrics=off")
	res, err := http.Get("http://" + addr + "/api/health")
	if err != nil {
		t.Fatal(err)
	}
	var body struct {
		Success bool `json:"success"`
		Data    struct {
			Version string `json:"version"`
		} `json:"data"`
	}
	_ = json.NewDecoder(res.Body).Decode(&body)
	res.Body.Close()
	if res.StatusCode != 200 || !body.Success || body.Data.Version != productversion.Product() {
		t.Errorf("health %d %+v", res.StatusCode, body)
	}
	// -metrics=off wins over the variable's default
	if res, err := http.Get("http://" + addr + "/metrics"); err != nil || res.StatusCode != 404 {
		t.Errorf("metrics with -metrics=off: %v %v", res, err)
	}
	// The page is the placeholder of a binary without the web app (it names
	// the product) or the built app's index.html (its root element; the
	// title is set at runtime).
	page, err := http.Get("http://" + addr + "/")
	if err != nil {
		t.Errorf("/: %v", err)
	} else {
		b, _ := io.ReadAll(page.Body)
		page.Body.Close()
		if page.StatusCode != 200 || !(strings.Contains(string(b), "NeoPBX") || strings.Contains(string(b), `id="app-root"`)) {
			t.Errorf("/: %d %q", page.StatusCode, b)
		}
	}
	close(stop)
	if code := waitExit(t, exit); code != exitOK {
		t.Errorf("exit %d after a stop, want 0", code)
	}
	if _, err := os.Stat(filepath.Join(dir, config.SecretFile)); err != nil {
		t.Errorf("no secret file: %v", err)
	}
}

// A server its test leaves running stops before the test's folders go.
func TestAServerItsTestLeftRunningStopsAtTheEnd(t *testing.T) {
	var exit chan int
	t.Run("left running", func(t *testing.T) {
		isolate(t)
		_, _, _, exit = startServer(t)
	})
	select {
	case code := <-exit:
		if code != exitOK {
			t.Errorf("exit %d, want 0", code)
		}
	default:
		t.Error("the server still runs after its test ended")
	}
}

func TestARestartEndsWithStatusThree(t *testing.T) {
	isolate(t)
	_, restart, _, exit := startServer(t)
	restart()
	if code := waitExit(t, exit); code != exitRestart {
		t.Errorf("exit %d after a restart, want %d", code, exitRestart)
	}
}

func TestServeRefusesWrongSettingsAndFlags(t *testing.T) {
	isolate(t)
	var errOut bytes.Buffer
	if code := serve([]string{"-metrics=maybe"}, io.Discard, &errOut, serveHooks{}); code != exitUsage {
		t.Errorf("a wrong flag: %d", code)
	}
	t.Setenv("NEOPBX_TIMEZONE", "Nowhere/Town")
	if code := serve(nil, io.Discard, &errOut, serveHooks{}); code != exitFailed {
		t.Errorf("a wrong time zone: %d", code)
	}
}

// SIGHUP reads the language files again: a language added while the
// server runs is listed after it.
func TestSIGHUPReloadsTheLanguages(t *testing.T) {
	isolate(t)
	files := t.TempDir()
	lang := filepath.Join(files, "lang")
	if err := os.MkdirAll(lang, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(lang, "en.json"), []byte(`{"a":"A"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("NEOPBX_STATIC_DIR", files)
	addr, _, stop, exit := startServer(t)
	defer func() {
		close(stop)
		waitExit(t, exit)
	}()
	count := func() int {
		res, err := http.Get("http://" + addr + "/api/i18n/languages")
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		var body struct {
			Data struct {
				Languages []any `json:"languages"`
			} `json:"data"`
		}
		_ = json.NewDecoder(res.Body).Decode(&body)
		return len(body.Data.Languages)
	}
	if n := count(); n != 1 {
		t.Fatalf("%d languages at the start", n)
	}
	if err := os.WriteFile(filepath.Join(lang, "de.json"), []byte(`{"a":"B"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := syscall.Kill(os.Getpid(), syscall.SIGHUP); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for count() != 2 {
		if time.Now().After(deadline) {
			t.Fatal("the new language is not listed after SIGHUP")
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// SIGHUP applies a new default language: a request that names none gets
// it without a restart (#23).
func TestSIGHUPAppliesTheDefaultLanguage(t *testing.T) {
	isolate(t)
	files := t.TempDir()
	lang := filepath.Join(files, "lang")
	if err := os.MkdirAll(lang, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, code := range []string{"en", "de"} {
		if err := os.WriteFile(filepath.Join(lang, code+".json"), []byte(`{"a":"A"}`), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("NEOPBX_STATIC_DIR", files)
	t.Setenv("NEOPBX_DEFAULT_LANGUAGE", "en")
	addr, _, stop, exit := startServer(t)
	defer func() {
		close(stop)
		waitExit(t, exit)
	}()
	def := func() string {
		res, err := http.Get("http://" + addr + "/api/i18n/languages")
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		var body struct {
			Data struct {
				Default string `json:"default"`
			} `json:"data"`
		}
		_ = json.NewDecoder(res.Body).Decode(&body)
		return body.Data.Default
	}
	if got := def(); got != "en" {
		t.Fatalf("default %q at the start", got)
	}
	t.Setenv("NEOPBX_DEFAULT_LANGUAGE", "de")
	if err := syscall.Kill(os.Getpid(), syscall.SIGHUP); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for def() != "de" {
		if time.Now().After(deadline) {
			t.Fatal("the default language is still the old one after SIGHUP")
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// The data folder holds the secret whatever the database is, so the start
// makes it also when the database is not a SQLite file in it.
func TestTheStartMakesTheDataFolderWhateverTheDatabase(t *testing.T) {
	t.Run("a SQLite file in another folder", func(t *testing.T) {
		isolate(t)
		root := t.TempDir()
		data := filepath.Join(root, "data")
		t.Setenv("NEOPBX_DATA_DIR", data)
		t.Setenv("NEOPBX_DATABASE_URL", filepath.Join(root, "db", "neopbx.db"))
		_, _, stop, exit := startServer(t)
		close(stop)
		waitExit(t, exit)
		checkDataFolder(t, data, true)
		if _, err := os.Stat(filepath.Join(root, "db", "neopbx.db")); err != nil {
			t.Errorf("no database in its own folder: %v", err)
		}
	})
	t.Run("a PostgreSQL server that does not answer", func(t *testing.T) {
		isolate(t)
		data := filepath.Join(t.TempDir(), "data")
		t.Setenv("NEOPBX_DATA_DIR", data)
		port := testports.Block(t, []int{0}, nil)
		t.Setenv("NEOPBX_DATABASE_URL", fmt.Sprintf("postgres://neopbx:x@127.0.0.1:%d/neopbx?sslmode=disable&connect_timeout=2", port))
		var out, errOut bytes.Buffer
		if code := run([]string{"migrate"}, &out, &errOut); code != exitFailed {
			t.Fatalf("migrate without a database: %d %q", code, errOut.String())
		}
		checkDataFolder(t, data, false)
	})
	t.Run("PostgreSQL", func(t *testing.T) {
		isolate(t)
		data := filepath.Join(t.TempDir(), "data")
		t.Setenv("NEOPBX_DATA_DIR", data)
		t.Setenv("NEOPBX_DATABASE_URL", postgresSchema(t))
		_, _, stop, exit := startServer(t)
		close(stop)
		waitExit(t, exit)
		checkDataFolder(t, data, true)
	})
}

// checkDataFolder checks that the folder exists, closed to other accounts,
// and, with secret, holds the secret.
func checkDataFolder(t *testing.T, dir string, secret bool) {
	t.Helper()
	info, err := os.Stat(dir)
	if err != nil {
		t.Fatalf("no data folder: %v", err)
	}
	if mode := info.Mode().Perm(); mode&0o007 != 0 || !info.IsDir() {
		t.Errorf("the data folder has mode %04o, want no access for others", mode)
	}
	if !secret {
		return
	}
	if _, err := os.Stat(filepath.Join(dir, config.SecretFile)); err != nil {
		t.Errorf("no secret in the data folder: %v", err)
	}
}

// postgresSchema is the address of a fresh schema on the server
// NEOPBX_TEST_POSTGRES_DSN names; the test skips without one.
func postgresSchema(t *testing.T) string {
	t.Helper()
	dsn := os.Getenv(storetest.PostgresEnv)
	if dsn == "" {
		t.Skipf("%s is not set", storetest.PostgresEnv)
	}
	ctx := context.Background()
	admin, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	schema := fmt.Sprintf("t_main_%d", time.Now().UnixNano())
	if _, err := admin.Exec(ctx, "CREATE SCHEMA "+schema); err != nil {
		admin.Close()
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = admin.Exec(context.Background(), "DROP SCHEMA "+schema+" CASCADE")
		admin.Close()
	})
	return withSchema(t, dsn, schema)
}

// migratedPostgres is postgresSchema with every migration applied.
func migratedPostgres(t *testing.T) string {
	t.Helper()
	dsn, schema := storetest.PostgresMigratedSchema(t)
	return withSchema(t, dsn, schema)
}

func withSchema(t *testing.T, dsn, schema string) string {
	t.Helper()
	u, err := url.Parse(dsn)
	if err != nil {
		t.Fatal(err)
	}
	q := u.Query()
	q.Set("search_path", schema)
	u.RawQuery = q.Encode()
	return u.String()
}

// The start warns when other accounts can open the data folder or the
// SQLite file, and says nothing when they cannot.
func TestTheStartWarnsWhenOthersCanReadTheData(t *testing.T) {
	isolate(t)
	dir := t.TempDir()
	cfg, err := config.Load(func(k string) string {
		if k == "NEOPBX_DATA_DIR" {
			return dir
		}
		return ""
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(cfg.DatabasePath, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	chmod := func(p string, mode os.FileMode) {
		if err := os.Chmod(p, mode); err != nil {
			t.Fatal(err)
		}
	}
	chmod(dir, 0o755)
	chmod(cfg.DatabasePath, 0o644)
	got := openToOthers(cfg)
	if len(got) != 2 || !strings.Contains(got[0], dir) || !strings.Contains(got[0], "0755") || !strings.Contains(got[1], cfg.DatabasePath) || !strings.Contains(got[1], "0644") {
		t.Errorf("warnings %q", got)
	}
	chmod(dir, 0o750)
	chmod(cfg.DatabasePath, 0o640)
	if got := openToOthers(cfg); len(got) != 0 {
		t.Errorf("warnings for a closed folder and file: %q", got)
	}
}

// withAsterisk turns the link to Asterisk on, against folders of the test
// and an ARI port where nothing listens. It returns the configuration
// folder.
func withAsterisk(t *testing.T) string {
	t.Helper()
	etc := t.TempDir()
	ari := testports.Block(t, []int{0}, nil)
	t.Setenv("NEOPBX_ASTERISK", "on")
	t.Setenv("NEOPBX_ASTERISK_CONFIG_DIR", etc)
	t.Setenv("NEOPBX_ASTERISK_CONTROL", filepath.Join(t.TempDir(), "asterisk.ctl"))
	t.Setenv("NEOPBX_ASTERISK_ARI_URL", fmt.Sprintf("http://127.0.0.1:%d", ari))
	return etc
}

// ownerGet runs the first-run setup on the server at addr and returns a
// GET that sends the owner's session.
func ownerGet(t *testing.T, addr string) func(path string, v any) int {
	t.Helper()
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	c := &http.Client{Jar: jar}
	base := "http://" + addr
	res, err := c.Get(base + "/api/auth/state")
	if err != nil {
		t.Fatal(err)
	}
	var state struct {
		Data struct {
			CSRFToken string `json:"csrf_token"`
		} `json:"data"`
	}
	_ = json.NewDecoder(res.Body).Decode(&state)
	res.Body.Close()
	req, _ := http.NewRequest("POST", base+"/api/setup", strings.NewReader(`{"username":"olivia","password":"owner-password-1"}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-CSRF-Token", state.Data.CSRFToken)
	if res, err = c.Do(req); err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != 201 {
		t.Fatalf("setup: %d", res.StatusCode)
	}
	return func(path string, v any) int {
		t.Helper()
		res, err := c.Get(base + path)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		_ = json.NewDecoder(res.Body).Decode(v)
		return res.StatusCode
	}
}

// With Asterisk unreachable the server writes Asterisk's configuration,
// serves the console and says the link is down; the ARI password is made
// with mode 0600 and appears only in ari.conf.
func TestServeWithoutAsteriskReachable(t *testing.T) {
	dir := isolate(t)
	etc := withAsterisk(t)
	addr, _, stop, exit := startServer(t, "-metrics=off")
	defer func() {
		close(stop)
		if code := waitExit(t, exit); code != exitOK {
			t.Errorf("exit %d", code)
		}
	}()
	get := ownerGet(t, addr)
	var health struct {
		Data struct {
			Asterisk string `json:"asterisk"`
		} `json:"data"`
	}
	if code := get("/api/health", &health); code != 200 || health.Data.Asterisk != "disconnected" {
		t.Errorf("health %d %+v", code, health)
	}
	var status struct {
		Data struct {
			Enabled bool `json:"enabled"`
			Link    struct {
				Connected bool    `json:"connected"`
				Error     *string `json:"error"`
			} `json:"link"`
			Config struct {
				Revision    *string `json:"revision"`
				MatchesDisk *bool   `json:"matches_disk"`
			} `json:"config"`
		} `json:"data"`
	}
	deadline := time.Now().Add(10 * time.Second)
	for {
		code := get("/api/pbx/status", &status)
		if code == 200 && status.Data.Config.Revision != nil && status.Data.Link.Error != nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("status %d %+v", code, status)
		}
		time.Sleep(50 * time.Millisecond)
	}
	if !status.Data.Enabled || status.Data.Link.Connected || status.Data.Config.MatchesDisk == nil || !*status.Data.Config.MatchesDisk {
		t.Errorf("status %+v", status.Data)
	}
	fi, err := os.Stat(filepath.Join(dir, "ari-password"))
	if err != nil || fi.Mode().Perm() != 0o600 {
		t.Fatalf("password file: %v %v", fi, err)
	}
	password, _ := os.ReadFile(filepath.Join(dir, "ari-password"))
	ariConf, err := os.ReadFile(filepath.Join(etc, "ari.conf"))
	if err != nil || !strings.Contains(string(ariConf), strings.TrimSpace(string(password))) {
		t.Errorf("ari.conf does not carry the password: %v", err)
	}
	var raw map[string]any
	get("/api/pbx/status", &raw)
	if b, _ := json.Marshal(raw); strings.Contains(string(b), strings.TrimSpace(string(password))) {
		t.Error("the status shows the ARI password")
	}
}

// With NEOPBX_ASTERISK off nothing is written and the status says so.
func TestServeWithAsteriskOff(t *testing.T) {
	isolate(t)
	etc := t.TempDir()
	t.Setenv("NEOPBX_ASTERISK_CONFIG_DIR", etc)
	addr, _, stop, exit := startServer(t, "-metrics=off")
	defer func() {
		close(stop)
		waitExit(t, exit)
	}()
	var body struct {
		Data map[string]any `json:"data"`
	}
	if code := ownerGet(t, addr)("/api/pbx/status", &body); code != 200 || body.Data["enabled"] != false || body.Data["link"] != nil {
		t.Errorf("status %d %v", code, body.Data)
	}
	if entries, _ := os.ReadDir(etc); len(entries) != 0 {
		t.Errorf("wrote %d files with Asterisk off", len(entries))
	}
}

// The port check takes Asterisk's ports from the settings, and none with
// Asterisk off.
func TestThePortCheckFollowsTheSettings(t *testing.T) {
	load := func(env map[string]string) *config.Config {
		cfg, err := config.Load(func(k string) string { return env[k] }, nil)
		if err != nil {
			t.Fatal(err)
		}
		return cfg
	}
	cfg := load(map[string]string{"NEOPBX_PORT": "5070", "NEOPBX_SIP_PORT": "5070"})
	if err := checkPorts(startListeners(cfg)); err == nil || !strings.Contains(err.Error(), "NEOPBX_SIP_PORT") {
		t.Errorf("SIP port: %v", err)
	}
	cfg = load(map[string]string{"NEOPBX_PORT": "5060", "NEOPBX_SIP_PORT": "5070"})
	if err := checkPorts(startListeners(cfg)); err != nil {
		t.Errorf("5060 is free when SIP moved: %v", err)
	}
	cfg = load(map[string]string{"NEOPBX_PORT": "9000", "NEOPBX_ASTERISK_ARI_URL": "http://127.0.0.1:9000"})
	if err := checkPorts(startListeners(cfg)); err == nil || !strings.Contains(err.Error(), "NEOPBX_ASTERISK_ARI_URL") {
		t.Errorf("ARI port: %v", err)
	}
	cfg = load(map[string]string{"NEOPBX_PORT": "5061", "NEOPBX_ASTERISK": "off"})
	if err := checkPorts(startListeners(cfg)); err != nil {
		t.Errorf("Asterisk off: %v", err)
	}
}
