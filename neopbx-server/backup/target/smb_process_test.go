package target

import (
	"errors"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// However the SMB client's process ends, the target says why, and the next one
// starts a new process.
func TestTheEndOfTheSMBClientIsAnErrorOfItsTarget(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		for {
			if _, err := ln.Accept(); err != nil {
				return
			}
		}
	}()
	defer func(was string) { smbProgram = was }(smbProgram)
	s := Settings{Kind: KindSMB, Host: "127.0.0.1", Port: ln.Addr().(*net.TCPAddr).Port, Share: "Backups", User: "backup", Password: "not to be seen"}
	for script, want := range map[string]string{
		"read x; echo 'panic: runtime error: slice bounds out of range' >&2; echo more >&2; exit 2": "slice bounds out of range",
		"exit 0":             errBroken.Error(),
		"kill -9 $$":         errBroken.Error(),
		"echo nonsense; cat": errBroken.Error(),
	} {
		smbProgram = filepath.Join(t.TempDir(), "client")
		if err := os.WriteFile(smbProgram, []byte("#!/bin/sh\n"+script+"\n"), 0o700); err != nil {
			t.Fatal(err)
		}
		start := time.Now()
		_, err := Open(t.Context(), s, Options{Timeout: 5 * time.Second, AllowLoopback: true})
		if err == nil || !strings.Contains(err.Error(), want) || strings.Contains(err.Error(), "more") || time.Since(start) > 4*time.Second {
			t.Errorf("%s: %v after %s", script, err, time.Since(start))
		}
	}
	// One that says nothing is ended
	smbProgram = filepath.Join(t.TempDir(), "client")
	if err := os.WriteFile(smbProgram, []byte("#!/bin/sh\nexec sleep 60\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(t.Context(), s, Options{Timeout: 300 * time.Millisecond, AllowLoopback: true}); err == nil || !errors.Is(err, os.ErrDeadlineExceeded) && !strings.Contains(err.Error(), "deadline") {
		t.Errorf("a process that hangs: %v", err)
	}
}
