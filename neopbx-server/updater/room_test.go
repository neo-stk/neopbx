package updater_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/updater"
	"github.com/neodeskapp/neopbx/neopbx-server/updater/updatertest"
)

// bigDatabase is a database larger than the disk's free space, without the
// bytes: the file is sparse.
func bigDatabase(t *testing.T, dir string) string {
	t.Helper()
	path := filepath.Join(dir, "neopbx.db")
	if err := os.WriteFile(path, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	small, err := updater.DatabaseRoom(path, dir)
	if err != nil || small.Short() {
		t.Fatalf("no database yet: %+v %v", small, err)
	}
	if err := os.Truncate(path, 4<<40); err != nil {
		t.Skipf("no sparse file of this size here: %v", err)
	}
	room, err := updater.DatabaseRoom(path, dir)
	if err != nil {
		t.Fatal(err)
	}
	if !room.Short() {
		t.Skipf("this disk has room for it: %+v", room)
	}
	return path
}

// Without room for the copy of the database nothing is swapped and the
// server is not restarted.
func TestAnInstallWithoutRoomForTheCopyChangesNothing(t *testing.T) {
	skipWithoutShell(t)
	src := updatertest.New(t)
	src.Add("1.2.0", "", false, updatertest.Script("1.2.0", "", 0))
	exe, data := installBinary(t, "1.0.0"), t.TempDir()
	db := bigDatabase(t, data)
	before, _ := os.ReadFile(exe)
	a := updater.Apply{Source: src.Source(), DataDir: data, Database: db, Binary: exe, Version: "1.0.0", GOOS: runtime.GOOS, GOARCH: runtime.GOARCH, Wait: time.Second,
		Restart: func(context.Context) error { t.Error("restarted"); return nil }}
	res, err := a.Run(t.Context(), updater.ChannelStable, "")
	last := updater.LastResult(data)
	if !errors.Is(err, updater.ErrNoSpace) || res.Reason != updater.ReasonNoSpace || last == nil || last.NeedBytes <= last.FreeBytes {
		t.Errorf("Apply: %v, %+v, recorded %+v", err, res, last)
	}
	s := updater.New(updater.Options{Source: src.Source(), Kind: updater.KindNative, DataDir: data, Database: db, Version: "1.0.0"})
	if _, err := s.Install(t.Context(), "owner"); !errors.Is(err, updater.ErrNoSpace) {
		t.Errorf("Install: %v", err)
	}
	if _, err := updater.ReadRequest(data); err == nil {
		t.Error("the root unit was asked")
	}
	if after, _ := os.ReadFile(exe); string(after) != string(before) {
		t.Error("the binary changed")
	}
}
