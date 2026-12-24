package main

import (
	"bytes"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/console/config"
	"github.com/neodeskapp/neopbx/neopbx-server/dbupdate"
	"github.com/neodeskapp/neopbx/neopbx-server/updater"
)

// lastRan makes the data folder of a server that ran an older version.
func lastRan(t *testing.T) dbupdate.Files {
	t.Helper()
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
	second := filepath.Join(t.TempDir(), "before")
	if err := os.Link(f.DB, second); err != nil {
		t.Skipf("no hard links here: %v", err)
	}
	addr, _, stop, exit := startServer(t)
	res, err := http.Get("http://" + addr + "/api/health")
	if err != nil || res.StatusCode != http.StatusOK {
		t.Fatalf("health: %v %v", res, err)
	}
	res.Body.Close()
	i := f.Kept()
	if i == nil || i.From != "0.0.1" || i.To != version() || !f.Current(i) || !sameFile(t, second, filepath.Join(updater.BeforeUpdateDir(f.DataDir), i.File)) {
		t.Fatalf("kept %+v", i)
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
	second := filepath.Join(t.TempDir(), "before")
	if err := os.Link(f.DB, second); err != nil {
		t.Skipf("no hard links here: %v", err)
	}
	// The media folder cannot be made: the start fails after the migrations
	file := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("NEOPBX_MEDIA_DIR", filepath.Join(file, "media"))
	var errOut bytes.Buffer
	if code := serve([]string{"-port", "0", "-host", "127.0.0.1"}, io.Discard, &errOut, serveHooks{}); code != exitFailed {
		t.Fatalf("exit %d: %s", code, errOut.String())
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
