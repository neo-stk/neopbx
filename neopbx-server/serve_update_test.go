package main

import (
	"bytes"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/config"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/dbupdate"
	"github.com/neodeskapp/neopbx/neopbx-server/updater"
)

// lastRan makes the data folder of a server that ran an older version.
func lastRan(t *testing.T) dbupdate.Files {
	t.Helper()
	t.Setenv("NEOPBX_DATA_DIR", t.TempDir())
	startFromMigrated(t)
	cfg, err := config.Load(os.Getenv, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := updater.WriteRan(cfg.DataDir, "0.0.1"); err != nil {
		t.Fatal(err)
	}
	return dbupdate.FilesOf(sqliteFile(cfg), cfg.DataDir)
}

// beside puts a server of an older version beside this one, as an update
// leaves it, which has this one's migrations but for the last less of them.
func beside(t *testing.T, less int) {
	t.Helper()
	known, err := store.Migrations(store.SQLite)
	if err != nil {
		t.Fatal(err)
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	script := "#!/bin/sh\n[ \"$1\" != version ] || echo neopbx-server 0.0.1\n[ \"$1\" != migrate ] || cat <<EOF\n"
	for _, m := range known[:len(known)-less] {
		script += fmt.Sprintf("%04d_%s  pending\n", m.Version, m.Name)
	}
	if err := os.WriteFile(exe+".prev", []byte(script+"EOF\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Remove(exe + ".prev") })
}

// content is a database file without its header, where SQLite counts the
// changes of its journal mode.
func content(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b[100:])
}

func sameFile(t *testing.T, a, b string) bool {
	t.Helper()
	x, err := os.Stat(a)
	if err != nil {
		t.Fatal(err)
	}
	y, err := os.Stat(b)
	if err != nil {
		t.Fatal(err)
	}
	return os.SameFile(x, y)
}

func TestTheFirstStartOfANewVersionKeepsTheDatabaseBefore(t *testing.T) {
	f := lastRan(t)
	beside(t, 0)
	second := filepath.Join(t.TempDir(), "before")
	if err := os.Link(f.DB, second); err != nil {
		t.Fatal(err)
	}
	addr, _, stop, exit := startServer(t)
	res, err := http.Get("http://" + addr + "/api/health")
	if err != nil || res.StatusCode != http.StatusOK {
		t.Fatalf("health: %v %v", res, err)
	}
	res.Body.Close()
	i := f.Kept()
	if i == nil || i.From != "0.0.1" || i.To != version() || !sameFile(t, second, filepath.Join(updater.BeforeUpdateDir(f.DataDir), i.File)) {
		t.Fatalf("kept %+v", i)
	}
	if sameFile(t, second, f.DB) {
		t.Error("the new version runs on the file of the version before")
	}
	if v := updater.LastRan(f.DataDir); v != version() {
		t.Errorf("last ran %q", v)
	}
	close(stop)
	if code := <-exit; code != exitOK {
		t.Fatalf("exit %d", code)
	}
	// The next start is none of an update: it makes no copy
	_, _, stop, exit = startServer(t)
	if again := f.Kept(); again == nil || !again.At.Equal(i.At) {
		t.Errorf("the second start made a copy: %+v", again)
	}
	close(stop)
	<-exit
}

func TestAFailedFirstStartLeavesTheDatabase(t *testing.T) {
	f := lastRan(t)
	beside(t, 0)
	second := filepath.Join(t.TempDir(), "before")
	if err := os.Link(f.DB, second); err != nil {
		t.Fatal(err)
	}
	before := content(t, f.DB)
	// The secret cannot be read: the start fails after the migrations
	if err := os.MkdirAll(filepath.Join(f.DataDir, "secret"), 0o700); err != nil {
		t.Fatal(err)
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	began := time.Now()
	var errOut bytes.Buffer
	if code := serve([]string{"-port", fmt.Sprint(ln.Addr().(*net.TCPAddr).Port), "-host", "127.0.0.1"}, io.Discard, &errOut, serveHooks{listener: ln}); code != exitFailed {
		t.Fatalf("exit %d: %s", code, errOut.String())
	}
	// Five starts in ten seconds are all systemd allows
	if took := time.Since(began); took < failSlowly {
		t.Errorf("it failed after %s", took)
	}
	if content(t, f.DB) != before {
		t.Error("the start changed the database")
	}
	if !sameFile(t, second, f.DB) || f.Kept() != nil {
		t.Error("the database is not the one from before")
	}
	if left, _ := filepath.Glob(f.DB + ".update*"); len(left) != 0 {
		t.Errorf("left: %v", left)
	}
	if v := updater.LastRan(f.DataDir); v != "0.0.1" {
		t.Errorf("last ran %q", v)
	}
}

// The database has the migrations of this version already, and the older one
// beside it cannot open it: after a rollback of the binary alone, going forward
// again. What was kept for the older one stays (#3101).
func TestTheKeptDatabaseStaysWhenTheOneInPlaceIsNotOfTheVersionBefore(t *testing.T) {
	f := lastRan(t)
	beside(t, 1)
	kept := updater.BeforeUpdateDir(f.DataDir)
	if err := os.Mkdir(kept, 0o700); err != nil {
		t.Fatal(err)
	}
	for name, text := range map[string]string{filepath.Base(f.DB): "of 0.0.1", ".version.json": `{"from": "0.0.1", "to": "0.0.2", "at": "2026-12-24T12:00:00Z"}`} {
		if err := os.WriteFile(filepath.Join(kept, name), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	_, _, stop, exit := startServer(t)
	close(stop)
	if code := <-exit; code != exitOK {
		t.Fatalf("exit %d", code)
	}
	if b, _ := os.ReadFile(filepath.Join(kept, filepath.Base(f.DB))); string(b) != "of 0.0.1" {
		t.Errorf("the kept database holds %.20q", b)
	}
	if i := f.Kept(); i == nil || i.From != "0.0.1" || i.To != "0.0.2" || i.Settled == nil {
		t.Errorf("kept %+v", i)
	}
}
