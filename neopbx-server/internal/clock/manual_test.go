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
