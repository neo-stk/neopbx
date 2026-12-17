package updater

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"syscall"
	"testing"
	"time"
)

// within fails the test when f does not return within a few seconds: an
// open that blocks on a FIFO hangs there.
func within(t *testing.T, what string, f func()) {
	t.Helper()
	done := make(chan struct{})
	go func() { defer close(done); f() }()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatalf("%s blocks", what)
	}
}

// Root reads what the server's account could have written only as a regular
// file: not through a link, and not a FIFO, which would block it (#818,
// review 75).
func TestRootReadsNoLinkAndNoFIFOFromTheServersFolders(t *testing.T) {
	dir := t.TempDir()
	secret := filepath.Join(t.TempDir(), "shadow")
	if err := os.WriteFile(secret, []byte(`{"clock_synced":true,"journal_bytes":7}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(secret, filepath.Join(dir, osStatusFile)); err != nil {
		t.Fatal(err)
	}
	if s := ReadOSStatusIn(dir); s == nil || s.ClockSynced || s.JournalBytes == 7 || s.Error == "" {
		t.Errorf("the status through a link: %+v", s)
	}

	fifo := t.TempDir()
	if err := syscall.Mkfifo(filepath.Join(fifo, osStatusFile), 0o600); err != nil {
		t.Fatal(err)
	}
	within(t, "the status from a FIFO", func() {
		if s := ReadOSStatusIn(fifo); s == nil || s.Error == "" {
			t.Errorf("the status from a FIFO: %+v", s)
		}
	})

	upload := t.TempDir()
	if err := syscall.Mkfifo(filepath.Join(upload, "neopbx-9.9.9.tar.zst"), 0o600); err != nil {
		t.Fatal(err)
	}
	within(t, "the upload from a FIFO", func() {
		if err := copyUpload(filepath.Join(upload, "neopbx-9.9.9.tar.zst"), filepath.Join(t.TempDir(), "bundle")); !errors.Is(err, ErrBadBundle) {
			t.Errorf("the upload from a FIFO: %v", err)
		}
	})
	if err := os.Symlink(secret, filepath.Join(upload, "linked.tar.zst")); err != nil {
		t.Fatal(err)
	}
	to := filepath.Join(t.TempDir(), "bundle")
	if err := copyUpload(filepath.Join(upload, "linked.tar.zst"), to); !errors.Is(err, ErrBadBundle) {
		t.Errorf("the upload through a link: %v", err)
	}
	if _, err := os.Stat(to); err == nil {
		t.Error("the upload through a link was copied")
	}
}

// Root carries over since when an update waits from its own copy; the
// console's copy, which the server's account can rewrite, does not reach it.
func TestRootKeepsItsOwnCopyOfTheSystemsState(t *testing.T) {
	own, data := filepath.Join(t.TempDir(), "os"), t.TempDir()
	first := time.Date(2026, 12, 1, 3, 0, 0, 0, time.UTC)
	now := time.Date(2026, 12, 17, 3, 0, 0, 0, time.UTC)
	a := OSAccess{Run: (&osRun{apt: aptSimulation, ntp: "yes\n"}).run, Root: t.TempDir(), Now: func() time.Time { return now }}
	if err := WriteOSStatusIn(own, OSStatus{Waiting: []OSPackage{{Name: "libc6", Version: "2.41-12+deb13u6", Security: true, Since: first}}}); err != nil {
		t.Fatal(err)
	}
	// The server's account claims libc6 waits since long ago
	if err := WriteOSStatus(data, OSStatus{Waiting: []OSPackage{
		{Name: "libc6", Version: "2.41-12+deb13u6", Security: true, Since: time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC)},
		{Name: "base-files", Version: "13.8+deb13u8", Since: time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC)},
	}}); err != nil {
		t.Fatal(err)
	}
	st, err := a.Record(t.Context(), own, data)
	if err != nil {
		t.Fatal(err)
	}
	if st.SecuritySince == nil || !st.SecuritySince.Equal(first) {
		t.Errorf("the oldest security update waits since %v, want %v from root's copy", st.SecuritySince, first)
	}
	for _, p := range st.Waiting {
		if p.Name == "base-files" && !p.Since.Equal(now) {
			t.Errorf("base-files waits since %v from the console's copy", p.Since)
		}
	}
	for _, dir := range []string{own, UpdatesDir(data)} {
		s := ReadOSStatusIn(dir)
		if s == nil || s.SecuritySince == nil || !s.SecuritySince.Equal(first) || s.Updates != 3 {
			t.Errorf("the copy in %s: %+v", dir, s)
		}
	}
	if info, err := os.Stat(own); err != nil || info.Mode().Perm() != 0o700 {
		t.Errorf("root's folder: %v %v", info.Mode(), err)
	}
}

// The window's start shown is the one systemd's timer has in effect, the
// file only where it does not answer; the restart and the length are the
// restart unit's own file, which it reads itself.
func TestTheWindowIsReadFromSystemd(t *testing.T) {
	root := t.TempDir()
	a := OSAccess{Root: root}
	if err := writeRootFile(root+OSWindowFile, "[Timer]\nOnCalendar=\nOnCalendar=*-*-* 22:00\n", 0o644); err != nil {
		t.Fatal(err)
	}
	if err := writeRootFile(root+OSRestartFile, "restart=false\nhours=2\n", 0o644); err != nil {
		t.Fatal(err)
	}
	a.Run = (&osRun{timer: "{ OnCalendar=*-*-* 05:00:00 ; next_elapse=Fri 2026-12-18 05:00:00 UTC }\n"}).run
	if got := a.Settings(t.Context()); got != (OSSettings{WindowStart: 5, WindowHours: 2, Restart: false}) {
		t.Errorf("systemd's word: %+v", got)
	}
	// Two calendars: the window is not one hour, the files say what was set
	a.Run = (&osRun{timer: "{ OnCalendar=*-*-* 03:00:00 ; next_elapse=n/a } { OnCalendar=*-*-* 22:00:00 ; next_elapse=n/a }\n"}).run
	if got := a.Settings(t.Context()); got.WindowStart != 22 {
		t.Errorf("two calendars: %+v", got)
	}
}

// The root unit's drop-in sorts after the image's, so systemd takes its
// calendar: drop-ins are read in name order and the last one wins.
func TestTheWindowDropInSortsAfterTheImages(t *testing.T) {
	dir := filepath.Join("..", "..", "appliance", "rootfs", filepath.Dir(OSWindowFile))
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) == 0 {
		t.Fatalf("the image's drop-ins: %v", err)
	}
	names := []string{filepath.Base(OSWindowFile)}
	for _, e := range entries {
		names = append(names, e.Name())
	}
	sort.Strings(names)
	if last := names[len(names)-1]; last != filepath.Base(OSWindowFile) {
		t.Errorf("%s is read after the root unit's %s", last, filepath.Base(OSWindowFile))
	}
}

// An image left alone for long has hundreds of updates: the status counts
// them all and names the first MaxOSWaiting, the security ones first.
func TestTheSystemStatusIsBounded(t *testing.T) {
	var b strings.Builder
	for i := range 350 {
		archive := "Debian:13.8/stable"
		if i%35 == 0 {
			archive = "Debian-Security:13/stable-security"
		}
		fmt.Fprintf(&b, "Inst pkg%03d [1] (2 %s [amd64])\n", i, archive)
	}
	now := time.Date(2026, 12, 17, 3, 0, 0, 0, time.UTC)
	a := OSAccess{Run: (&osRun{apt: b.String(), ntp: "yes\n"}).run, Root: t.TempDir(), Now: func() time.Time { return now }}
	st := a.Status(t.Context(), nil)
	if st.Updates != 350 || st.SecurityUpdates != 10 || len(st.Waiting) != MaxOSWaiting {
		t.Fatalf("updates %d, security %d, named %d", st.Updates, st.SecurityUpdates, len(st.Waiting))
	}
	for i, p := range st.Waiting[:10] {
		if !p.Security {
			t.Errorf("waiting[%d] %s is no security update", i, p.Name)
		}
	}
	if st.SecuritySince == nil || !st.SecuritySince.Equal(now) {
		t.Errorf("security since %v", st.SecuritySince)
	}
}
