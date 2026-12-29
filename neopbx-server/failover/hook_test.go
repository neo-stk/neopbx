package failover

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// A hook whose program gets no answer ends with that program after its time,
// and one that worked does not hold the takeover up with what it left running,
// which goes on.
func TestAHookEndsWithAllItStarted(t *testing.T) {
	was, rest := hookTime, hookRest
	hookTime, hookRest = 2*time.Second, 500*time.Millisecond
	t.Cleanup(func() { hookTime, hookRest = was, rest })
	for _, c := range []struct {
		what, script, err string
		goesOn            bool
	}{
		{"a program that does not end", "echo asking\nsh -c 'echo $$ > PID; exec sleep 40'\necho late", "did not end within 2s", false},
		{"a program in the background", "echo moved\nsleep 40 &\necho $! > PID\nexit 0", "", true},
		{"a refusal", "echo refused\nexit 3", "exit status 3", false},
	} {
		dir := t.TempDir()
		path, pidFile := filepath.Join(dir, "hook.sh"), filepath.Join(dir, "pid")
		if err := os.WriteFile(path, []byte("#!/bin/sh\n"+strings.ReplaceAll(c.script, "PID", pidFile)+"\n"), 0o755); err != nil {
			t.Fatal(err)
		}
		began := time.Now()
		out, err := runHook(t.Context(), path, "id")
		if took := time.Since(began); took > 20*time.Second {
			t.Errorf("%s: the hook held the takeover up for %s", c.what, took)
		}
		if (err == nil) != (c.err == "") || err != nil && !strings.Contains(err.Error(), c.err) {
			t.Errorf("%s: %v, want %q", c.what, err, c.err)
		}
		if first, _, _ := strings.Cut(string(out), "\n"); first != strings.Fields(c.script)[1] {
			t.Errorf("%s: printed %q", c.what, out)
		}
		if !strings.Contains(c.script, "PID") {
			continue
		}
		raw, err := os.ReadFile(pidFile)
		if err != nil {
			t.Fatal(err)
		}
		pid, err := strconv.Atoi(strings.TrimSpace(string(raw)))
		if err != nil {
			t.Fatal(err)
		}
		// The kill needs a moment to show
		on := running(pid)
		for end := time.Now().Add(5 * time.Second); on != c.goesOn && time.Now().Before(end); on = running(pid) {
			time.Sleep(20 * time.Millisecond)
		}
		if on != c.goesOn {
			t.Errorf("%s: it runs on: %v, want %v", c.what, on, c.goesOn)
		}
		if on {
			_ = syscall.Kill(pid, syscall.SIGKILL)
		}
	}
}

// running reports whether the process is there and not just waiting for its
// parent to take note of its end.
func running(pid int) bool {
	raw, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/stat")
	if err != nil {
		return false
	}
	_, after, _ := strings.Cut(string(raw), ") ")
	return !strings.HasPrefix(after, "Z") && !strings.HasPrefix(after, "X")
}
