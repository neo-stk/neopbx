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
}

func (r *restartRun) run(_ context.Context, name string, args ...string) (string, error) {
	cmd := strings.Join(append([]string{name}, args...), " ")
	r.calls = append(r.calls, cmd)
	switch {
	case strings.HasPrefix(cmd, "systemctl is-active apt-daily"):
		return r.updates, nil
	case strings.HasPrefix(cmd, "systemctl is-active "+osAsteriskUnit):
		return r.asterisk, nil
	case strings.HasSuffix(cmd, "core show calls"):
		if r.showErr {
			return "Unable to connect to remote asterisk\n", errors.New("exit status 1")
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
			a := OSAccess{Run: r.run, Root: root, Now: func() time.Time { return now }, Loc: berlin}
			did, err := a.RestartIfDue(t.Context(), own)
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
	a := OSAccess{Run: r.run, Root: root, Now: func() time.Time { return now }, Loc: time.UTC}
	if _, err := a.RestartIfDue(t.Context(), own); err != nil {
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
	if _, err := a.RestartIfDue(t.Context(), own); err != nil {
		t.Fatal(err)
	}
	if st, _ := a.Record(t.Context(), own, data); st.RestartHold != nil || st.RestartSince != nil {
		t.Errorf("after the restart: %+v", st)
	}
}
