package updater

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// apt-get -s dist-upgrade on a Debian 13 image of August 2025 (#818)
const aptSimulation = `Reading package lists...
Building dependency tree...
Calculating upgrade...
The following packages will be upgraded:
  base-files bash libc6
Inst libc6 [2.41-12] (2.41-12+deb13u6 Debian-Security:13/stable-security [amd64])
Inst base-files [13.8] (13.8+deb13u8 Debian:13.8/stable [amd64])
Inst bsdutils [1:2.41-5] (1:2.41.5-0+deb13u1 Debian:13.8/stable, Debian-Security:13/stable-security [amd64])
Conf libc6 (2.41-12+deb13u6 Debian-Security:13/stable-security [amd64])
`

type osRun struct {
	calls []string
	apt   string
	ntp   string
	timer string
	fail  string
}

func (r *osRun) run(_ context.Context, name string, args ...string) (string, error) {
	cmd := strings.Join(append([]string{name}, args...), " ")
	r.calls = append(r.calls, cmd)
	if r.fail != "" && strings.HasPrefix(cmd, r.fail) {
		return "", errors.New("failed")
	}
	switch {
	case strings.HasPrefix(cmd, "apt-get -s"):
		return r.apt, nil
	case strings.HasPrefix(cmd, "timedatectl"):
		return r.ntp, nil
	case strings.HasPrefix(cmd, "systemctl show"):
		return r.timer, nil
	}
	return "", nil
}

// The status says which updates wait, the security ones apart, since when
// each waits, the last run, a waiting restart, the clock and the journal.
func TestTheVMImagesSystemStatusReadsWhatTheSystemSays(t *testing.T) {
	root := t.TempDir()
	first := time.Date(2026, 12, 15, 3, 0, 0, 0, time.UTC)
	now := time.Date(2026, 12, 17, 3, 0, 0, 0, time.UTC)
	r := &osRun{apt: aptSimulation, ntp: "yes\n"}
	a := OSAccess{Run: r.run, Root: root, Now: func() time.Time { return now }}

	for path, content := range map[string]string{
		osUpgradeLog:               "2026-12-17 03:12:00 Starting unattended upgrades script\n",
		osRebootFlag:               "*** System restart required ***\n",
		osRebootFlag + ".pkgs":     "linux-image-amd64\nlibc6\nlibc6\n",
		osJournal + "/x/a.journal": strings.Repeat("j", 1000),
		osJournal + "/x/b.journal": strings.Repeat("j", 500),
	} {
		if err := os.MkdirAll(filepath.Dir(root+path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(root+path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	prev := &OSStatus{Waiting: []OSPackage{
		{Name: "libc6", Version: "2.41-12+deb13u6", Security: true, Since: first},
		{Name: "base-files", Version: "13.8+deb13u7", Since: first},
	}}
	st := a.Status(t.Context(), prev)
	if st.Error != "" || !st.At.Equal(now) {
		t.Fatalf("status: %+v", st)
	}
	if len(st.Waiting) != 3 {
		t.Fatalf("waiting: %+v", st.Waiting)
	}
	got := map[string]OSPackage{}
	for _, p := range st.Waiting {
		got[p.Name] = p
	}
	if p := got["libc6"]; !p.Security || p.Version != "2.41-12+deb13u6" || !p.Since.Equal(first) {
		t.Errorf("libc6, waiting since before: %+v", p)
	}
	if p := got["bsdutils"]; !p.Security || p.Version != "1:2.41.5-0+deb13u1" || !p.Since.Equal(now) {
		t.Errorf("bsdutils, from both archives: %+v", p)
	}
	if p := got["base-files"]; p.Security || !p.Since.Equal(now) {
		t.Errorf("base-files, another version than before and no security update: %+v", p)
	}
	if st.LastRun == nil || st.LastRun.IsZero() {
		t.Error("no last run although unattended-upgrades wrote its log")
	}
	if !st.RestartNeeded || strings.Join(st.RestartPackages, ",") != "linux-image-amd64,libc6" {
		t.Errorf("the restart: %v %q", st.RestartNeeded, st.RestartPackages)
	}
	if !st.ClockSynced || st.JournalBytes != 1500 {
		t.Errorf("clock %v, journal %d", st.ClockSynced, st.JournalBytes)
	}
	if st.Settings != DefaultOSSettings {
		t.Errorf("settings without the root unit's files: %+v", st.Settings)
	}

	r = &osRun{fail: "apt-get", ntp: "no\n"}
	a.Run = r.run
	st = a.Status(t.Context(), nil)
	if !strings.Contains(st.Error, "the waiting updates") || st.ClockSynced || len(st.Waiting) != 0 {
		t.Errorf("a failed simulation: %+v", st)
	}
}

// The window's settings go into the root unit's own files, which later
// statuses read back; systemd takes the new window at once.
func TestTheVMImagesUpdateWindowIsWrittenAndReadBack(t *testing.T) {
	root := t.TempDir()
	r := &osRun{}
	a := OSAccess{Run: r.run, Root: root}
	if err := a.Apply(t.Context(), OSSettings{WindowStart: 22, WindowHours: 4, Restart: false}); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(root + OSWindowFile); !strings.Contains(string(b), "OnCalendar=\nOnCalendar=*-*-* 22:00\n") {
		t.Errorf("the timer's drop-in: %s", b)
	}
	if b, _ := os.ReadFile(root + OSRestartFile); !strings.Contains(string(b), "\nrestart=false\nhours=4\n") {
		t.Errorf("apt's setting: %s", b)
	}
	if strings.Join(r.calls, "; ") != "systemctl daemon-reload; systemctl restart apt-daily-upgrade.timer" {
		t.Errorf("calls: %q", r.calls)
	}
	// systemd and apt say nothing here: the files are read back
	if got := a.Settings(t.Context()); got != (OSSettings{WindowStart: 22, WindowHours: 4, Restart: false}) {
		t.Errorf("read back: %+v", got)
	}
	for _, bad := range []OSSettings{{WindowStart: 24, WindowHours: 3}, {WindowStart: 2}, {WindowStart: 2, WindowHours: 9}} {
		if err := a.Apply(t.Context(), bad); !errors.Is(err, ErrOSSettings) {
			t.Errorf("%+v is taken: %v", bad, err)
		}
	}
	if err := a.Apply(t.Context(), OSSettings{WindowStart: 0, WindowHours: 1, Restart: true}); err != nil || a.Settings(t.Context()) != (OSSettings{WindowStart: 0, WindowHours: 1, Restart: true}) {
		t.Errorf("midnight: %v %+v", err, a.Settings(t.Context()))
	}
}

// The root unit takes a request once, never through a link, and checks it.
func TestTheSystemSettingsRequestIsTakenOnceAndChecked(t *testing.T) {
	dir := t.TempDir()
	if err := WriteOSRequest(dir, OSRequest{OSSettings: OSSettings{WindowStart: 25}}); !errors.Is(err, ErrOSSettings) {
		t.Errorf("the console wrote hour 25: %v", err)
	}
	if err := WriteOSRequest(dir, OSRequest{OSSettings: OSSettings{WindowStart: 1, WindowHours: 3, Restart: true}, By: "olivia"}); err != nil {
		t.Fatal(err)
	}
	if !OSRequestWaits(dir) {
		t.Fatal("the request does not wait")
	}
	r, err := TakeOSRequest(dir)
	if err != nil || r.WindowStart != 1 || !r.Restart || r.By != "olivia" {
		t.Fatalf("the request: %+v %v", r, err)
	}
	if _, err := TakeOSRequest(dir); !errors.Is(err, fs.ErrNotExist) || OSRequestWaits(dir) {
		t.Errorf("taken twice: %v", err)
	}
	if err := os.WriteFile(filepath.Join(UpdatesDir(dir), osRequestFile), []byte(`{"window_start":99}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := TakeOSRequest(dir); !errors.Is(err, ErrOSSettings) {
		t.Errorf("a request the server's account wrote with hour 99 is taken: %v", err)
	}
	target := filepath.Join(dir, "elsewhere.json")
	if err := os.WriteFile(target, []byte(`{"window_start":2}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, filepath.Join(UpdatesDir(dir), osRequestFile)); err != nil {
		t.Fatal(err)
	}
	if _, err := TakeOSRequest(dir); err == nil {
		t.Error("a request through a link is taken")
	}
	if ReadOSStatus(dir) != nil {
		t.Error("a status before the root timer ran")
	}
	if err := WriteOSStatus(dir, OSStatus{ClockSynced: true}); err != nil {
		t.Fatal(err)
	}
	if s := ReadOSStatus(dir); s == nil || !s.ClockSynced {
		t.Errorf("the status read back: %+v", s)
	}
}
