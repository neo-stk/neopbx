package failover

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// A hook whose program gets no answer ends with that program after its time,
// and one that worked does not hold the takeover up with what it left running.
func TestAHookEndsWithAllItStarted(t *testing.T) {
	was, rest := hookTime, hookRest
	hookTime, hookRest = 2*time.Second, 500*time.Millisecond
	t.Cleanup(func() { hookTime, hookRest = was, rest })
	for _, c := range []struct{ what, script, err string }{
		{"a program that does not end", "echo asking\nsleep 40\necho late", "did not end within 2s"},
		{"a program in the background", "echo moved\nsleep 40 &\nexit 0", ""},
		{"a refusal", "echo refused\nexit 3", "exit status 3"},
	} {
		path := filepath.Join(t.TempDir(), "hook.sh")
		if err := os.WriteFile(path, []byte("#!/bin/sh\n"+c.script+"\n"), 0o755); err != nil {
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
	}
}
