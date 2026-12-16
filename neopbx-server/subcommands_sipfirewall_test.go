package main

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// The helper's socket answers its group alone: no one else may even
// connect, and the helper refuses an instance it cannot name a table for.
func TestTheFirewallHelpersSocketIsForItsGroupAlone(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sock")
	if err := os.WriteFile(path, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	ln, err := listenSocket(path)
	if err != nil {
		t.Fatalf("a stale file in the socket's place: %v", err)
	}
	defer ln.Close()
	fi, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if fi.Mode()&os.ModeSocket == 0 || fi.Mode().Perm() != 0o660 {
		t.Fatalf("socket mode %v, want a socket with rw-rw----", fi.Mode())
	}

	for _, instance := range []string{"", "Neo", "neo_pbx", "neopbx; flush ruleset", "a23456789012345678901234567890123"} {
		done := make(chan int, 1)
		socket := filepath.Join(t.TempDir(), "s")
		go func() {
			var out, errs bytes.Buffer
			done <- runSIPFirewall([]string{"--socket", socket, "--instance", instance}, &out, &errs)
		}()
		select {
		case code := <-done:
			if code != exitUsage {
				t.Errorf("instance %q: exit %d, want %d", instance, code, exitUsage)
			}
		case <-time.After(5 * time.Second):
			t.Fatalf("instance %q: the helper started and serves", instance)
		}
	}
}
