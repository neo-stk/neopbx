package target

import (
	"errors"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/cloudsoda/go-smb2/smbtest"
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

// The process gets nothing of the server's environment, where secrets may be.
func TestTheSMBClientKnowsNothingOfTheServersEnvironment(t *testing.T) {
	t.Setenv("NEOPBX_NOT_FOR_IT", "a secret")
	out := filepath.Join(t.TempDir(), "env")
	defer func(was string) { smbProgram = was }(smbProgram)
	smbProgram = filepath.Join(t.TempDir(), "client")
	if err := os.WriteFile(smbProgram, []byte("#!/bin/sh\n/usr/bin/env > "+out+"\npwd >> "+out+"\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	_, _ = Open(t.Context(), Settings{Kind: KindSMB, Host: "127.0.0.1", Port: ln.Addr().(*net.TCPAddr).Port, Share: "Backups", User: "backup", Password: "secret"}, Options{Timeout: 5 * time.Second, AllowLoopback: true})
	got, err := os.ReadFile(out)
	if err != nil || strings.Contains(string(got), "NEOPBX") || strings.Contains(string(got), "HOME=") || !strings.HasSuffix(string(got), "\n/\n") {
		t.Errorf("it knows %q, %v", got, err)
	}
}

// It gives up on a server that says nothing, but not while it waits for orders
// or for who takes a file.
func TestTheSMBClientsOwnLimit(t *testing.T) {
	now := time.Now()
	w := &smbWork{limit: time.Minute}
	if w.over(now.Add(time.Hour)) {
		t.Error("over without work")
	}
	w.begin()
	if w.over(now.Add(30*time.Second)) || !w.over(now.Add(2*time.Minute)) {
		t.Error("the limit is not a minute")
	}
	w.busy.Store(false)
	if w.over(now.Add(time.Hour)) {
		t.Error("over while it waits for orders")
	}
	if smbLimit <= maxSilence {
		t.Error("the process ends before the target gives up")
	}
}

// The process itself ends when the server says nothing for as long as its limit,
// whatever the target waits for.
func TestTheSMBClientGivesUpOnASilentServer(t *testing.T) {
	defer func(was time.Duration) { smbLimit = was }(smbLimit)
	smbLimit = 300 * time.Millisecond
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		if c, err := ln.Accept(); err == nil {
			smbtest.Serve(c, smbtest.Silent, "Anna", "a password")
		}
	}()
	start := time.Now()
	_, err = Open(t.Context(), Settings{Kind: KindSMB, Host: "127.0.0.1", Port: ln.Addr().(*net.TCPAddr).Port, Share: "Backups", User: "Anna", Password: "a password"}, Options{Timeout: 20 * time.Second, AllowLoopback: true})
	if err == nil || !strings.Contains(err.Error(), "no answer for 300ms") || time.Since(start) > 10*time.Second {
		t.Errorf("%v after %s", err, time.Since(start))
	}
}

// Without the server the process ends, also while a file server keeps it waiting.
func TestTheSMBClientEndsWithTheServer(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	started := make(chan net.Conn, 1)
	go func() {
		if c, err := ln.Accept(); err == nil {
			started <- c
		}
	}()
	// A server of its own, which is killed: this test again
	cmd := exec.Command(os.Args[0], "-test.run", "^TestHelperServer$")
	cmd.Env = append(os.Environ(), "NEOPBX_TEST_SMB_SERVER="+ln.Addr().String())
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	c := <-started
	defer c.Close()
	if _, err := c.Read(make([]byte, 16)); err != nil {
		t.Fatal(err)
	}
	if err := cmd.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	_ = cmd.Wait()
	// The connection ends with the last process that has it
	_ = c.SetReadDeadline(time.Now().Add(10 * time.Second))
	if _, err := io.Copy(io.Discard, c); err != nil {
		t.Errorf("the process lives on: %v", err)
	}
}

// TestHelperServer opens a share for the test above and waits.
func TestHelperServer(t *testing.T) {
	at := os.Getenv("NEOPBX_TEST_SMB_SERVER")
	if at == "" {
		t.Skip("only for TestTheSMBClientEndsWithTheServer")
	}
	addr, err := net.ResolveTCPAddr("tcp", at)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = Open(t.Context(), Settings{Kind: KindSMB, Host: addr.IP.String(), Port: addr.Port, Share: "Backups", User: "backup", Password: "secret"}, Options{Timeout: time.Minute, AllowLoopback: true})
}
