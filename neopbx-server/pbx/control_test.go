//go:build unix

package pbx

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"
)

// consoleOf is Asterisk's control socket: it keeps three connections waiting
// (listen with a backlog of 2) and takes them once open is closed. answer is what a
// command prints, after as long as it takes; "done" without it.
func consoleOf(t *testing.T, open <-chan struct{}, answer func(command string) string) string {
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
				line, err := bufio.NewReader(conn).ReadString(0)
				if err != nil {
					return
				}
				out := "done\n"
				if answer != nil {
					out = answer(strings.TrimSuffix(strings.TrimPrefix(line, "cli quit after "), "\x00"))
				}
				_, _ = io.WriteString(conn, out)
			}()
		}
	}()
	return path
}

// More commands than Asterisk keeps waiting: each waits for its turn, and one whose
// time runs out meanwhile says so instead of failing at once.
func TestCommandsWaitForAFullControlSocket(t *testing.T) {
	open := make(chan struct{})
	c := Control{Path: consoleOf(t, open, nil)}
	const commands = 12
	var ran atomic.Int32
	var wg sync.WaitGroup
	for range commands {
		wg.Go(func() {
			if out, err := c.Command(t.Context(), "core show uptime"); err != nil || out != "done\n" {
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
	if _, err := c.Command(ctx, "core show uptime"); err == nil || time.Since(began) < 150*time.Millisecond {
		t.Errorf("a command to a full socket: %v after %s, want it to wait for its time", err, time.Since(began))
	}
	close(open)
	wg.Wait()
	if n := ran.Load(); n != commands {
		t.Errorf("%d of %d commands ran", n, commands)
	}
}

// A command Asterisk took and did not answer may have run; one that got no greeting,
// or no place, did not go out.
func TestControlTellsAnUnansweredCommandFromOneThatDidNotGoOut(t *testing.T) {
	open, end := make(chan struct{}), make(chan struct{})
	defer close(end)
	c := NewControl(consoleOf(t, open, func(string) string { <-end; return "" }))
	for _, went := range []bool{false, true} {
		if went {
			close(open)
		}
		var wg sync.WaitGroup
		for range 6 {
			wg.Go(func() {
				ctx, cancel := context.WithTimeout(t.Context(), 300*time.Millisecond)
				defer cancel()
				if _, err := c.Command(ctx, "pjsip send register trk-1"); err == nil || errors.Is(err, errUnanswered) != went {
					t.Errorf("Asterisk takes commands: %v, the error is %v", went, err)
				}
			})
		}
		wg.Wait()
	}
}

// noneLeft fails the test when a command kept its place.
func noneLeft(t *testing.T, c Control) {
	t.Helper()
	if o, k := len(c.places.open), len(c.places.kept); o != 0 || k != 0 {
		t.Errorf("%d and %d places are still taken", o, k)
	}
}

// Asterisk greets no connection for a while, and the whole server wants something of
// it. An emergency call that comes last is among the three Asterisk hears first.
func TestAnEmergencyCallsCommandStandsBehindNoOther(t *testing.T) {
	const others = 40
	path := filepath.Join(t.TempDir(), "ctl")
	l, err := net.Listen("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	came, greet := make(chan net.Conn, others+1), make(chan struct{})
	go func() {
		for {
			conn, err := l.Accept()
			if err != nil {
				return
			}
			came <- conn
		}
	}()
	c := NewControl(path)
	var wg sync.WaitGroup
	run := func(ctx context.Context, command string) {
		wg.Go(func() {
			if out, err := c.Command(ctx, command); err != nil || out != "done\n" {
				t.Errorf("%s: %q, %v", command, out, err)
			}
		})
	}
	// next takes a connection and returns what gives the command on it, once
	// Asterisk greets
	next := func(what string) <-chan string {
		t.Helper()
		var conn net.Conn
		select {
		case conn = <-came:
		case <-time.After(30 * time.Second):
			t.Fatalf("%s does not reach Asterisk", what)
		}
		command := make(chan string, 1)
		go func() {
			defer conn.Close()
			<-greet
			_, _ = io.WriteString(conn, "neopbx/1/24.0.0\n")
			line, _ := bufio.NewReader(conn).ReadString(0)
			_, _ = io.WriteString(conn, "done\n")
			command <- strings.TrimSuffix(strings.TrimPrefix(line, "cli quit after "), "\x00")
		}()
		return command
	}
	for range others {
		run(t.Context(), "core show uptime")
	}
	// No other gets further than these two before Asterisk greets
	first := []<-chan string{next("the first command"), next("the second command")}
	run(forEmergency(t.Context()), "pjsip qualify trk-1")
	third := next("the emergency call's command")
	close(greet)
	for range others - 2 {
		first = append(first, next("a command"))
	}
	if got := <-third; got != "pjsip qualify trk-1" {
		t.Errorf("the third command Asterisk got is %q", got)
	}
	for _, f := range first {
		if got := <-f; got != "core show uptime" {
			t.Errorf("another command is %q", got)
		}
	}
	wg.Wait()
	noneLeft(t, c)
}

// Commands that take long on purpose, such as the wait for the end of Asterisk's
// start or a restart that waits for the last call, hold up no other.
func TestALongCommandHoldsUpNoOther(t *testing.T) {
	open, end := make(chan struct{}), make(chan struct{})
	close(open)
	c := NewControl(consoleOf(t, open, func(command string) string {
		if command != "core show uptime" {
			<-end
		}
		return "done\n"
	}))
	var long, quick sync.WaitGroup
	for range 6 {
		long.Go(func() {
			if _, err := c.Command(t.Context(), "core waitfullybooted"); err != nil {
				t.Error(err)
			}
		})
	}
	long.Go(func() {
		if err := c.Send(t.Context(), "core restart when convenient"); err != nil {
			t.Error(err)
		}
	})
	time.Sleep(50 * time.Millisecond)
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	for range 20 {
		quick.Go(func() {
			if _, err := c.Command(ctx, "core show uptime"); err != nil {
				t.Error(err)
			}
		})
	}
	quick.Wait()
	close(end)
	long.Wait()
	noneLeft(t, c)
}

// A command whose time runs out before Asterisk takes a connection leaves its
// place to the next one.
func TestACommandThatGivesUpLeavesItsPlace(t *testing.T) {
	open := make(chan struct{})
	c := NewControl(consoleOf(t, open, nil))
	var wg sync.WaitGroup
	for i := range 12 {
		wg.Go(func() {
			ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
			defer cancel()
			if i%3 == 0 {
				ctx = forEmergency(ctx)
			}
			began := time.Now()
			if _, err := c.Command(ctx, "core show uptime"); err == nil || time.Since(began) > 2*time.Second {
				t.Errorf("%v after %s", err, time.Since(began))
			}
		})
	}
	wg.Wait()
	noneLeft(t, c)
	close(open)
	if _, err := c.Command(t.Context(), "core show uptime"); err != nil {
		t.Error(err)
	}
}

// Six emergency calls check the same two lines over a socket that is busy, or that
// takes no connection for longer than a check may take: nobody hears of a line that
// it is down, and each call gets its line once Asterisk goes on.
func TestLineAnswersOverABusySocket(t *testing.T) {
	for name, stands := range map[string]time.Duration{"busy": 0, "it stands still": 1500 * time.Millisecond} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			open := make(chan struct{})
			var mu sync.Mutex
			checks := map[string]int{}
			c := NewControl(consoleOf(t, open, func(command string) string {
				mu.Lock()
				defer mu.Unlock()
				if line, ok := strings.CutPrefix(command, "pjsip qualify "); ok {
					checks[line]++
				}
				if line, ok := strings.CutPrefix(command, "pjsip show aor "); ok {
					state := "Unavail"
					if checks[line] > 0 {
						state = "Avail"
					}
					return fmt.Sprintf("  Aor:  %s  0\n Contact:  %s/sip:192.0.2.10:5060  8f7e2a91c0 %s  nan\n", line, line, state)
				}
				return "done\n"
			}))
			ctx, stop := context.WithCancel(t.Context())
			var others, calls sync.WaitGroup
			for range 30 {
				others.Go(func() {
					for ctx.Err() == nil {
						_, _ = c.Command(ctx, "core show uptime")
					}
				})
			}
			answers := LineAnswers(c)
			for i := range 12 {
				calls.Go(func() {
					one, cancel := context.WithTimeout(t.Context(), 4*time.Second)
					defer cancel()
					if up, err := answers(one, fmt.Sprintf("trk-%d", i%2), false); !up || err != nil {
						t.Errorf("answers %v, %v", up, err)
					}
				})
			}
			if stands > 0 {
				// Those who have less time than Asterisk takes know nothing
				short, cancel := context.WithTimeout(t.Context(), 500*time.Millisecond)
				if up, err := answers(short, "trk-0", false); up || !errors.Is(err, errStoodStill) {
					t.Errorf("answers %v, %v while Asterisk stands still", up, err)
				}
				cancel()
				if up, err := answers(short, "trk-0", false); up || !errors.Is(err, errStoodStill) {
					t.Errorf("answers %v, %v without a moment to ask", up, err)
				}
			}
			time.AfterFunc(max(0, stands-500*time.Millisecond), func() { close(open) })
			calls.Wait()
			mu.Lock()
			if checks["trk-0"] != 1 || checks["trk-1"] != 1 {
				t.Errorf("checks sent: %v, want one for each line", checks)
			}
			mu.Unlock()
			stop()
			others.Wait()
		})
	}
}

type answers string

func (a answers) Command(_ context.Context, command string) (string, error) {
	if command != "database get neopbx-failsafe emergency" {
		return "", errors.New("another command: " + command)
	}
	return string(a), nil
}
func (answers) Send(context.Context, string) error { return nil }

func TestTheFailsafesLastEmergencyCallIsReadFromAsterisksDatabase(t *testing.T) {
	for out, want := range map[string]int64{"Value: 1798540000\n": 1798540000, "Database entry not found.\n": 0, "": -1, "Value: x\n": -1} {
		at, err := FailsafeEmergencyAt(answers(out))(t.Context())
		if want < 0 && err == nil || want == 0 && (err != nil || !at.IsZero()) || want > 0 && (err != nil || at.Unix() != want) {
			t.Errorf("%q: %v, %v", out, at, err)
		}
	}
}
