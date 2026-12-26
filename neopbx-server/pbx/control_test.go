//go:build unix

package pbx

import (
	"context"
	"io"
	"net"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"
)

// consoleOf is Asterisk's control socket: it keeps three connections waiting
// (listen with a backlog of 2) and takes them once open is closed.
func consoleOf(t *testing.T, open <-chan struct{}) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "ctl")
	fd, err := syscall.Socket(syscall.AF_UNIX, syscall.SOCK_STREAM, 0)
	if err != nil {
		t.Fatal(err)
	}
	if err := syscall.Bind(fd, &syscall.SockaddrUnix{Name: path}); err != nil {
		t.Fatal(err)
	}
	if err := syscall.Listen(fd, 2); err != nil {
		t.Fatal(err)
	}
	f := os.NewFile(uintptr(fd), path)
	l, err := net.FileListener(f)
	_ = f.Close()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = l.Close() })
	go func() {
		<-open
		for {
			conn, err := l.Accept()
			if err != nil {
				return
			}
			go func() {
				defer conn.Close()
				_, _ = io.WriteString(conn, "neopbx/1/24.0.0\n")
				buf := make([]byte, 256)
				if n, err := conn.Read(buf); err == nil && n > 0 {
					_, _ = io.WriteString(conn, "done\n")
				}
			}()
		}
	}()
	return path
}

// More commands than Asterisk keeps waiting: each waits for its turn, and one whose
// time runs out meanwhile says so instead of failing at once.
func TestCommandsWaitForAFullControlSocket(t *testing.T) {
	open := make(chan struct{})
	c := Control{Path: consoleOf(t, open)}
	const commands = 12
	var ran atomic.Int32
	var wg sync.WaitGroup
	for range commands {
		wg.Go(func() {
			if out, err := c.Command(t.Context(), "core show version"); err != nil || out != "done\n" {
				t.Errorf("%q, %v", out, err)
				return
			}
			ran.Add(1)
		})
	}
	time.Sleep(100 * time.Millisecond)
	ctx, cancel := context.WithTimeout(t.Context(), 200*time.Millisecond)
	defer cancel()
	began := time.Now()
	if _, err := c.Command(ctx, "core show version"); err == nil || time.Since(began) < 150*time.Millisecond {
		t.Errorf("a command to a full socket: %v after %s, want it to wait for its time", err, time.Since(began))
	}
	close(open)
	wg.Wait()
	if n := ran.Load(); n != commands {
		t.Errorf("%d of %d commands ran", n, commands)
	}
}
