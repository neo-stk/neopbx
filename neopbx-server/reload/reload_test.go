//go:build unix

package reload

import (
	"bytes"
	"errors"
	"log"
	"os"
	"os/signal"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"
)

// hangUp sends this process a SIGHUP and returns once it has arrived.
func hangUp(t *testing.T) {
	t.Helper()
	arrived := make(chan os.Signal, 1)
	signal.Notify(arrived, syscall.SIGHUP)
	defer signal.Stop(arrived)
	if err := syscall.Kill(os.Getpid(), syscall.SIGHUP); err != nil {
		t.Fatal(err)
	}
	wait(t, arrived, "the signal")
}

func wait[T any](t *testing.T, c <-chan T, what string) T {
	t.Helper()
	select {
	case v := <-c:
		return v
	case <-time.After(10 * time.Second):
		t.Fatalf("%s did not come", what)
		panic("unreachable")
	}
}

func listen(t *testing.T, h *Handler) {
	t.Helper()
	// Keeps a signal from ending the test once the handler lets go of it
	guard := make(chan os.Signal, 1)
	signal.Notify(guard, syscall.SIGHUP)
	done := make(chan struct{})
	h.ListenSIGHUP(done)
	t.Cleanup(func() { close(done); signal.Stop(guard) })
}

func TestAFailingPartIsNamedAndTheOthersRunInOrder(t *testing.T) {
	var logged bytes.Buffer
	old := log.Writer()
	log.SetOutput(&logged)
	h := NewHandler()
	ran := make(chan string, 9)
	h.OnReload(func() error { ran <- "settings"; return nil })
	h.OnReload(func() error { ran <- "certificate"; return errors.New("no such file") })
	h.OnReload(func() error { ran <- "language"; return nil })
	h.round()
	log.SetOutput(old)
	close(ran)
	var order []string
	for part := range ran {
		order = append(order, part)
	}
	if got := strings.Join(order, " "); got != "settings certificate language" {
		t.Errorf("ran %s", got)
	}
	if !strings.Contains(logged.String(), "[reload] ERROR: step 2 of 3 failed: no such file\n") || strings.Contains(logged.String(), "Done") {
		t.Errorf("the log:\n%s", logged.String())
	}
}

// What changed on disk during a round is read by the next one, and two
// rounds never run at the same time.
func TestSignalsDuringARoundLeadToAnotherRound(t *testing.T) {
	h := NewHandler()
	var running atomic.Int32
	began, goOn := make(chan struct{}, 9), make(chan struct{})
	h.OnReload(func() error {
		if running.Add(1) != 1 {
			t.Error("two rounds at the same time")
		}
		began <- struct{}{}
		<-goOn
		running.Add(-1)
		return nil
	})
	listen(t, h)
	hangUp(t)
	wait(t, began, "the first round")
	hangUp(t)
	hangUp(t)
	if len(began) != 0 {
		t.Error("a round began before the first one ended")
	}
	goOn <- struct{}{}
	wait(t, began, "the round after the first")
	close(goOn)
}
