package clock

import (
	"testing"
	"time"
)

// A timer at a deadline fires when the clock reaches the deadline,
// however far the clock moved since its owner read the time; one at a
// past time fires at the next step (#2342).
func TestATimerAtADeadlineFiresThere(t *testing.T) {
	start := time.Date(2027, 3, 3, 10, 0, 0, 0, time.UTC)
	m := NewManual(start)
	at := start.Add(5 * time.Second)
	// The owner read the time, then the clock moved before the timer
	m.Advance(3 * time.Second)
	timer := NewTimerAt(m, at)
	m.Advance(time.Second)
	select {
	case <-timer.C():
		t.Fatal("fired a second early")
	default:
	}
	m.Advance(time.Second)
	select {
	case got := <-timer.C():
		if !got.Equal(at) {
			t.Errorf("fired at %s, want %s", got, at)
		}
	default:
		t.Fatal("did not fire at its deadline")
	}
	past := NewTimerAt(m, start)
	m.Advance(time.Millisecond)
	select {
	case <-past.C():
	default:
		t.Fatal("a timer at a past time did not fire at the next step")
	}
}

// AfterFuncAt keeps its deadline the same way when the clock moved between
// its owner's reading and the call, as the backup schedule and the queue
// statistics reset make theirs (#2360).
func TestAFunctionAtADeadlineRunsThere(t *testing.T) {
	start := time.Date(2027, 3, 3, 10, 0, 0, 0, time.UTC)
	m := NewManual(start)
	at := start.Add(5 * time.Second)
	m.Advance(3 * time.Second)
	var ran time.Time
	AfterFuncAt(m, at, func() { ran = m.Now() })
	m.Advance(time.Second)
	if !ran.IsZero() {
		t.Fatal("ran a second early")
	}
	m.Advance(time.Second)
	if !ran.Equal(at) {
		t.Fatalf("ran at %s, want %s", ran, at)
	}
}
