package ari

import (
	"bytes"
	"io"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/internal/clock"
)

// lockedBuffer is a log the client writes while the test reads it.
type lockedBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (l *lockedBuffer) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}

func (l *lockedBuffer) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.String()
}

// Asterisk that is away for a while is taken again within ConnectPauseMax
// of its return, with the default pauses: the pause no longer grows to 30
// seconds, in which Asterisk sends every call between devices to its
// failsafe (#2357). The log says it once, then once a minute.
func TestAnAsteriskThatIsBackIsTakenWithinTwoSeconds(t *testing.T) {
	s := newARIServer(t)
	s.rejectWS = 40
	clk := clock.NewManual(time.Date(2026, 12, 17, 9, 0, 0, 0, time.UTC))
	var log lockedBuffer
	c, err := New(Config{
		URL: s.srv.URL + "/ari", Username: "neopbx", Password: "example-secret",
		Logger: slog.New(slog.NewTextHandler(io.MultiWriter(&log), nil)), Clock: clk, PingInterval: time.Hour,
	})
	if err != nil {
		t.Fatal(err)
	}
	run(t, c)
	next(t, c) // ConnectionLost
	var pauses []time.Duration
	for range 40 {
		deadline := time.Now().Add(5 * time.Second)
		for clk.Waiting() == 0 {
			if time.Now().After(deadline) {
				t.Fatal("the client does not wait to dial again")
			}
			time.Sleep(time.Millisecond)
		}
		at, _ := clk.Next()
		pauses = append(pauses, at.Sub(clk.Now()))
		clk.Set(at)
	}
	for i, p := range pauses {
		if p > ConnectPauseMax {
			t.Fatalf("pause %d is %s: %v", i, p, pauses)
		}
	}
	if pauses[0] != 500*time.Millisecond || pauses[len(pauses)-1] != ConnectPauseMax {
		t.Errorf("pauses %v", pauses)
	}
	accept(t, s)
	if ev := next(t, c); ev.Kind() != "ConnectionRestored" {
		t.Fatalf("got %s", ev.Kind())
	}
	text := log.String()
	if n := strings.Count(text, "could not connect to Asterisk"); n != 1 {
		t.Errorf("%d first failures logged:\n%s", n, text)
	}
	// About 76 s of failures: one line a minute after the first
	if n := strings.Count(text, "still cannot connect to Asterisk"); n != 1 {
		t.Errorf("%d later failures logged:\n%s", n, text)
	}
}
