// Package clock gives code the current time and timers through an
// interface, so tests can move time by hand.
//
// Real returns the system clock. NewManual returns a clock that only moves
// when a test calls Advance or Set; its timers fire during that call, in
// deadline order, so a test that plays a two-minute call runs in
// milliseconds.
package clock

import "time"

// Clock is the source of time for code that needs timers.
type Clock interface {
	// Now returns the current time.
	Now() time.Time
	// NewTimer returns a timer that sends the time on its channel once d
	// has passed.
	NewTimer(d time.Duration) Timer
	// AfterFunc calls f once d has passed and returns a timer that can
	// stop it. The real clock calls f in its own goroutine; the manual
	// clock calls it inside Advance or Set.
	AfterFunc(d time.Duration, f func()) Timer
	// NewTicker returns a ticker that sends the time every d. d must be
	// greater than zero.
	NewTicker(d time.Duration) Ticker
}

// Timer is a single event in the future.
type Timer interface {
	// C is the channel the time is sent on. It is nil for a timer made by
	// AfterFunc.
	C() <-chan time.Time
	// Stop prevents the timer from firing. It returns false when the timer
	// already fired or was stopped.
	Stop() bool
	// Reset makes the timer fire d from now. It returns true when the
	// timer was still waiting.
	Reset(d time.Duration) bool
}

// Ticker sends the time at regular intervals.
type Ticker interface {
	C() <-chan time.Time
	Stop()
	Reset(d time.Duration)
}

// NewTimerAt returns a timer of c that fires at the time at. A clock that
// keeps deadlines itself (the manual clock) sets the timer at at exactly,
// so a clock that moves between the caller's reading of the time and the
// timer does not move the deadline; the real clock fires it after the
// time from now to at.
func NewTimerAt(c Clock, at time.Time) Timer {
	if a, ok := c.(interface{ NewTimerAt(time.Time) Timer }); ok {
		return a.NewTimerAt(at)
	}
	return c.NewTimer(at.Sub(c.Now()))
}

// AfterFuncAt calls f at the time at on c, as NewTimerAt does for a timer:
// the manual clock keeps the deadline itself, the real clock calls f after
// the time from now to at.
func AfterFuncAt(c Clock, at time.Time, f func()) Timer {
	if a, ok := c.(interface {
		AfterFuncAt(time.Time, func()) Timer
	}); ok {
		return a.AfterFuncAt(at, f)
	}
	return c.AfterFunc(at.Sub(c.Now()), f)
}

// Real returns the system clock.
func Real() Clock { return realClock{} }

type realClock struct{}

func (realClock) Now() time.Time { return time.Now() }

func (realClock) NewTimer(d time.Duration) Timer { return realTimer{time.NewTimer(d)} }

func (realClock) AfterFunc(d time.Duration, f func()) Timer {
	return realTimer{time.AfterFunc(d, f)}
}

func (realClock) NewTicker(d time.Duration) Ticker { return realTicker{time.NewTicker(d)} }

type realTimer struct{ t *time.Timer }

func (r realTimer) C() <-chan time.Time        { return r.t.C }
func (r realTimer) Stop() bool                 { return r.t.Stop() }
func (r realTimer) Reset(d time.Duration) bool { return r.t.Reset(d) }

type realTicker struct{ t *time.Ticker }

func (r realTicker) C() <-chan time.Time   { return r.t.C }
func (r realTicker) Stop()                 { r.t.Stop() }
func (r realTicker) Reset(d time.Duration) { r.t.Reset(d) }
