package updater

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// restartRun answers the restart unit's commands as the VM would.
type restartRun struct {
	calls    []string
	updates  string // systemctl is-active of the apt units
	asterisk string // systemctl is-active of Asterisk
	show     string // core show calls
	showErr  bool
	// then answers core show calls from the second time on, when set
	then   string
	update string // systemctl is-active of NeoPBX's update
	shows  int
}

func (r *restartRun) run(_ context.Context, name string, args ...string) (string, error) {
	cmd := strings.Join(append([]string{name}, args...), " ")
	r.calls = append(r.calls, cmd)
	switch {
	case strings.HasPrefix(cmd, "systemctl is-active apt-daily"):
		return r.updates, nil
	case strings.HasPrefix(cmd, "systemctl is-active "+osAsteriskUnit):
		return r.asterisk, nil
	case strings.HasPrefix(cmd, "systemctl is-active "+osUpdateUnit):
		if r.update == "" {
			return "inactive\n", errors.New("exit status 3")
		}
		return r.update, nil
	case strings.HasSuffix(cmd, "core show calls"):
		r.shows++
		if r.showErr {
			return "Unable to connect to remote asterisk\n", errors.New("exit status 1")
		}
		if r.then != "" && r.shows > 1 {
			return r.then, nil
		}
		return r.show, nil
	}
	return "", nil
}

func (r *restartRun) restarted() bool {
	for _, c := range r.calls {
		if c == "systemctl reboot" {
			return true
		}
	}
	return false
}

func (r *restartRun) asked() bool {
	for _, c := range r.calls {
		if strings.HasSuffix(c, "core show calls") {
			return true
		}
	}
	return false
}

// A restart an update needs happens in the window and only once no call is
// up; while calls are up, the updates run or Asterisk does not answer, it
// waits and says why (#2184).
func TestARestartWaitsUntilNoCallIsUp(t *testing.T) {
	inactive, active := "inactive\ninactive\n", "active\n"
	for _, c := range []struct {
		name      string
		settings  string // the restart unit's file
		flag      bool   // /run/reboot-required
		at        int    // the hour, in the VM's time zone
		run       restartRun
		restarts  bool
		hold      string
		holdCalls int
	}{
		{name: "no restart needed", settings: "restart=true\nhours=3\n", at: 4, run: restartRun{updates: inactive, asterisk: active, show: "0 active calls\n"}},
		{name: "restart not allowed", settings: "restart=false\nhours=3\n", flag: true, at: 4, run: restartRun{updates: inactive, asterisk: active, show: "0 active calls\n"}},
		{name: "outside the window", settings: "restart=true\nhours=3\n", flag: true, at: 6, run: restartRun{updates: inactive, asterisk: active, show: "0 active calls\n"}},
		{name: "two calls up", settings: "restart=true\nhours=3\n", flag: true, at: 5, run: restartRun{updates: inactive, asterisk: active, show: "2 active calls\n7 calls processed\n"}, hold: RestartHeldByCalls, holdCalls: 2},
		{name: "one call up", settings: "", flag: true, at: 3, run: restartRun{updates: inactive, asterisk: active, show: "1 active call\n"}, hold: RestartHeldByCalls, holdCalls: 1},
		{name: "Asterisk does not answer", settings: "", flag: true, at: 3, run: restartRun{updates: inactive, asterisk: active, showErr: true}, hold: RestartHeldCallsUnknown},
		{name: "Asterisk answers something else", settings: "", flag: true, at: 3, run: restartRun{updates: inactive, asterisk: active, show: "No such command\n"}, hold: RestartHeldCallsUnknown},
		{name: "the updates still run", settings: "", flag: true, at: 3, run: restartRun{updates: "activating\ninactive\n", asterisk: active, show: "0 active calls\n"}, hold: RestartHeldByUpdates},
		{name: "no call up", settings: "", flag: true, at: 3, run: restartRun{updates: inactive, asterisk: active, show: "0 active calls\n3 calls processed\n"}, restarts: true},
		{name: "Asterisk does not run", settings: "", flag: true, at: 3, run: restartRun{updates: inactive, asterisk: "failed\n"}, restarts: true},
		{name: "a window past midnight, in it", settings: "restart=true\nhours=3\n", flag: true, at: 1, run: restartRun{updates: inactive, asterisk: active, show: "0 active calls\n"}, restarts: true},
		{name: "a window past midnight, after it", settings: "restart=true\nhours=3\n", flag: true, at: 2, run: restartRun{updates: inactive, asterisk: active, show: "0 active calls\n"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			root, own := t.TempDir(), filepath.Join(t.TempDir(), "os")
			start := "03"
			if strings.Contains(c.name, "midnight") {
				start = "23"
			}
			if err := writeRootFile(root+OSWindowFile, "[Timer]\nOnCalendar=\nOnCalendar=*-*-* "+start+":00\n", 0o644); err != nil {
				t.Fatal(err)
			}
			if c.settings != "" {
				if err := writeRootFile(root+OSRestartFile, c.settings, 0o644); err != nil {
					t.Fatal(err)
				}
			}
			if c.flag {
				if err := writeRootFile(root+osRebootFlag, "*** System restart required ***\n", 0o644); err != nil {
					t.Fatal(err)
				}
			}
			berlin, err := time.LoadLocation("Europe/Berlin")
			if err != nil {
				t.Skip("no time zone data")
			}
			now := time.Date(2026, 12, 18, c.at, 30, 0, 0, berlin)
			r := c.run
			a := OSAccess{Run: r.run, Root: root, Now: func() time.Time { return now }, Loc: berlin, Wait: func(time.Duration) {}}
			did, err := a.RestartIfDue(t.Context(), own, t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			if r.restarted() != c.restarts {
				t.Errorf("restarted %v (%s), calls %q", r.restarted(), did, r.calls)
			}
			if !c.flag || strings.Contains(c.settings, "restart=false") || strings.Contains(c.name, "outside") || strings.Contains(c.name, "after it") {
				if r.asked() {
					t.Errorf("asked Asterisk although no restart was due: %q", r.calls)
				}
			}
			h := readOSRestartHold(own)
			switch {
			case c.hold == "" && h != nil:
				t.Errorf("a hold without a reason: %+v", h)
			case c.hold != "" && (h == nil || h.Reason != c.hold || h.Calls != c.holdCalls || !h.At.Equal(now)):
				t.Errorf("the hold: %+v, want %s with %d call(s)", h, c.hold, c.holdCalls)
			}
		})
	}
}

// The hold reaches the console with the status, and goes once no restart
// waits.
func TestTheRestartsHoldReachesTheConsole(t *testing.T) {
	root, own, data := t.TempDir(), filepath.Join(t.TempDir(), "os"), t.TempDir()
	if err := writeRootFile(root+osRebootFlag, "*** System restart required ***\n", 0o644); err != nil {
		t.Fatal(err)
	}
	needed := time.Date(2026, 12, 17, 3, 40, 0, 0, time.UTC)
	if err := os.Chtimes(root+osRebootFlag, needed, needed); err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 18, 3, 30, 0, 0, time.UTC)
	r := &restartRun{updates: "inactive\n", asterisk: "active\n", show: "4 active calls\n"}
	a := OSAccess{Run: r.run, Root: root, Now: func() time.Time { return now }, Loc: time.UTC, Wait: func(time.Duration) {}}
	if _, err := a.RestartIfDue(t.Context(), own, data); err != nil {
		t.Fatal(err)
	}
	st, err := a.Record(t.Context(), own, data)
	if err != nil {
		t.Fatal(err)
	}
	if c := ReadOSStatus(data); c == nil || c.RestartSince == nil || !c.RestartSince.Equal(needed) ||
		c.RestartHold == nil || c.RestartHold.Calls != 4 || c.RestartHold.Reason != RestartHeldByCalls {
		t.Errorf("the console's copy: %+v (recorded %+v)", c, st)
	}
	if err := os.Remove(root + osRebootFlag); err != nil {
		t.Fatal(err)
	}
	if _, err := a.RestartIfDue(t.Context(), own, data); err != nil {
		t.Fatal(err)
	}
	if st, _ := a.Record(t.Context(), own, data); st.RestartHold != nil || st.RestartSince != nil {
		t.Errorf("after the restart: %+v", st)
	}
}

// The restart unit asks twice, a few seconds apart, and restarts only when
// both checks find no call up; a call that starts between them holds it.
// An update of NeoPBX that runs or was asked for holds it too; files such
// an update left behind long ago do not.
func TestARestartChecksTwiceAndWaitsForNeoPBXsOwnUpdate(t *testing.T) {
	setup := func(t *testing.T) (OSAccess, *restartRun, string, string, *[]time.Duration) {
		root, own, data := t.TempDir(), filepath.Join(t.TempDir(), "os"), t.TempDir()
		for path, content := range map[string]string{
			OSWindowFile:           "[Timer]\nOnCalendar=\nOnCalendar=*-*-* 03:00\n",
			osRebootFlag:           "*** System restart required ***\n",
			osRebootFlag + ".pkgs": "linux-image-amd64\nlibc6\nlinux-image-amd64\n",
		} {
			if err := writeRootFile(root+path, content, 0o644); err != nil {
				t.Fatal(err)
			}
		}
		if err := os.MkdirAll(UpdatesDir(data), 0o750); err != nil {
			t.Fatal(err)
		}
		r := &restartRun{updates: "inactive\ninactive\n", asterisk: "active\n", show: "0 active calls\n"}
		waits := &[]time.Duration{}
		now := time.Date(2026, 12, 18, 4, 0, 0, 0, time.UTC)
		a := OSAccess{Run: r.run, Root: root, Now: func() time.Time { return now }, Loc: time.UTC,
			Wait: func(d time.Duration) { *waits = append(*waits, d) }}
		return a, r, own, data, waits
	}

	t.Run("a call starts between the checks", func(t *testing.T) {
		a, r, own, data, waits := setup(t)
		r.then = "1 active call\n"
		if _, err := a.RestartIfDue(t.Context(), own, data); err != nil {
			t.Fatal(err)
		}
		if r.restarted() || r.shows != 2 || len(*waits) != 1 || (*waits)[0] != OSRestartRecheck {
			t.Errorf("restarted %v after %d checks and waits %v", r.restarted(), r.shows, *waits)
		}
		if h := readOSRestartHold(own); h == nil || h.Reason != RestartHeldByCalls || h.Calls != 1 {
			t.Errorf("the hold: %+v", h)
		}
	})

	t.Run("no call in either check", func(t *testing.T) {
		a, r, own, data, _ := setup(t)
		held := time.Date(2026, 12, 17, 3, 5, 0, 0, time.UTC)
		if err := os.MkdirAll(own, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := writeJSON(filepath.Join(own, osRestartHoldFile), OSRestartHold{At: held.Add(time.Hour), Reason: RestartHeldByCalls, Calls: 3, Since: held}); err != nil {
			t.Fatal(err)
		}
		if _, err := a.RestartIfDue(t.Context(), own, data); err != nil {
			t.Fatal(err)
		}
		if !r.restarted() || r.shows != 2 {
			t.Fatalf("restarted %v after %d checks", r.restarted(), r.shows)
		}
		last := readOSRestartLast(own)
		if last == nil || strings.Join(last.Packages, ",") != "linux-image-amd64,libc6" || last.NeededSince == nil ||
			last.HeldSince == nil || !last.HeldSince.Equal(held) || !last.At.Equal(a.Now()) {
			t.Errorf("the last restart: %+v", last)
		}
		if readOSRestartHold(own) != nil {
			t.Error("the hold stays after the restart")
		}
	})

	t.Run("a hold keeps since when it waits", func(t *testing.T) {
		a, r, own, data, _ := setup(t)
		r.show = "2 active calls\n"
		first := a.Now()
		if _, err := a.RestartIfDue(t.Context(), own, data); err != nil {
			t.Fatal(err)
		}
		later := first.Add(5 * time.Minute)
		a.Now = func() time.Time { return later }
		if _, err := a.RestartIfDue(t.Context(), own, data); err != nil {
			t.Fatal(err)
		}
		if h := readOSRestartHold(own); h == nil || !h.Since.Equal(first) || !h.At.Equal(later) {
			t.Errorf("the hold: %+v", h)
		}
	})

	for _, c := range []struct {
		name  string
		file  string
		age   time.Duration
		unit  string
		holds bool
	}{
		{name: "the update unit runs", unit: "activating\n", holds: true},
		{name: "an update was asked for", file: requestFile, age: time.Minute, holds: true},
		{name: "an update shows its progress", file: "progress.json", age: 10 * time.Minute, holds: true},
		{name: "a request left behind long ago", file: requestFile, age: 3 * time.Hour},
		{name: "progress left behind long ago", file: "progress.json", age: 3 * time.Hour},
	} {
		t.Run(c.name, func(t *testing.T) {
			a, r, own, data, _ := setup(t)
			r.update = c.unit
			if c.file != "" {
				p := filepath.Join(UpdatesDir(data), c.file)
				if err := os.WriteFile(p, []byte("{}"), 0o640); err != nil {
					t.Fatal(err)
				}
				old := a.Now().Add(-c.age)
				if err := os.Chtimes(p, old, old); err != nil {
					t.Fatal(err)
				}
			}
			if _, err := a.RestartIfDue(t.Context(), own, data); err != nil {
				t.Fatal(err)
			}
			if r.restarted() == c.holds {
				t.Errorf("restarted %v, calls %q", r.restarted(), r.calls)
			}
			if h := readOSRestartHold(own); c.holds && (h == nil || h.Reason != RestartHeldByServerUpdate) {
				t.Errorf("the hold: %+v", h)
			}
		})
	}
}
