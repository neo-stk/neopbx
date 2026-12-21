package clock

import (
	"sort"
	"sync"
	"time"
)

// Manual is a clock that moves only when Advance or Set is called. It is
// safe for use from several goroutines.
//
// Timers fire inside Advance and Set, one at a time in deadline order
// (timers with the same deadline fire in the order they were made). The
// clock reads the deadline of the next timer before it fires it, so a
// timer that a callback makes or resets is honoured in the same call when
// its deadline is still inside the step. Channel timers and tickers send
// without blocking, like the real ones: a send to a full channel is
// dropped.
type Manual struct {
	mu     sync.Mutex
	now    time.Time
	seq    uint64
	timers map[*manualTimer]struct{}
	// moving is true while Advance or Set runs; a nested call from a
	// callback only moves the time forward and leaves firing to the
	// outer call.
	moving bool
}

// NewManual returns a manual clock that starts at start.
func NewManual(start time.Time) *Manual {
	return &Manual{now: start, timers: map[*manualTimer]struct{}{}}
}

// Now returns the clock's current time.
func (m *Manual) Now() time.Time {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.now
}

// NewTimer returns a timer on the manual clock.
func (m *Manual) NewTimer(d time.Duration) Timer {
	t := &manualTimer{clock: m, ch: make(chan time.Time, 1)}
	m.schedule(t, d)
	return t
}

// NewTimerAt returns a timer on the manual clock that fires at at, or at
// the next Advance or Set when at has passed (clock.NewTimerAt).
func (m *Manual) NewTimerAt(at time.Time) Timer {
	return m.at(&manualTimer{clock: m, ch: make(chan time.Time, 1)}, at)
}

// AfterFuncAt calls f inside Advance or Set at at, or at the next step
// when at has passed (clock.AfterFuncAt).
func (m *Manual) AfterFuncAt(at time.Time, f func()) Timer {
	return m.at(&manualTimer{clock: m, fn: f}, at)
}

func (m *Manual) at(t *manualTimer, at time.Time) Timer {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.seq++
	t.seq = m.seq
	t.when = at
	if at.Before(m.now) {
		t.when = m.now
	}
	m.timers[t] = struct{}{}
	return t
}

// AfterFunc calls f inside Advance or Set once d has passed.
func (m *Manual) AfterFunc(d time.Duration, f func()) Timer {
	t := &manualTimer{clock: m, fn: f}
	m.schedule(t, d)
	return t
}

// NewTicker returns a ticker on the manual clock.
func (m *Manual) NewTicker(d time.Duration) Ticker {
	if d <= 0 {
		panic("clock: non-positive interval for NewTicker")
	}
	t := &manualTimer{clock: m, ch: make(chan time.Time, 1), period: d}
	m.schedule(t, d)
	return &manualTicker{t}
}

// Advance moves the clock forward by d and fires every timer that comes
// due on the way.
func (m *Manual) Advance(d time.Duration) {
	m.mu.Lock()
	target := m.now.Add(d)
	m.mu.Unlock()
	m.Set(target)
}

// Set moves the clock to t and fires every timer that comes due on the
// way. A time before the current one leaves the clock where it is.
func (m *Manual) Set(t time.Time) {
	m.mu.Lock()
	if m.moving {
		if t.After(m.now) {
			m.now = t
		}
		m.mu.Unlock()
		return
	}
	m.moving = true
	for {
		next := m.nextLocked()
		if next == nil || next.when.After(t) {
			break
		}
		if next.when.After(m.now) {
			m.now = next.when
		}
		m.fireLocked(next)
	}
	if t.After(m.now) {
		m.now = t
	}
	m.moving = false
	m.mu.Unlock()
}

// Next returns the deadline of the next timer and true, or false when no
// timer waits.
func (m *Manual) Next() (time.Time, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	n := m.nextLocked()
	if n == nil {
		return time.Time{}, false
	}
	return n.when, true
}

// Waiting returns the number of timers and tickers that wait to fire.
func (m *Manual) Waiting() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.timers)
}

func (m *Manual) schedule(t *manualTimer, d time.Duration) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.scheduleLocked(t, d)
}

func (m *Manual) scheduleLocked(t *manualTimer, d time.Duration) {
	if d < 0 {
		d = 0
	}
	m.seq++
	t.seq = m.seq
	t.when = m.now.Add(d)
	m.timers[t] = struct{}{}
}

func (m *Manual) nextLocked() *manualTimer {
	var list []*manualTimer
	for t := range m.timers {
		list = append(list, t)
	}
	if len(list) == 0 {
		return nil
	}
	sort.Slice(list, func(i, j int) bool {
		if !list[i].when.Equal(list[j].when) {
			return list[i].when.Before(list[j].when)
		}
		return list[i].seq < list[j].seq
	})
	return list[0]
}

// fireLocked fires t. It drops the lock while a callback runs, so the
// callback may use the clock.
func (m *Manual) fireLocked(t *manualTimer) {
	delete(m.timers, t)
	now := m.now
	if t.period > 0 {
		m.scheduleLocked(t, t.period)
	}
	if t.fn != nil {
		m.mu.Unlock()
		t.fn()
		m.mu.Lock()
		return
	}
	select {
	case t.ch <- now:
	default:
	}
}

type manualTimer struct {
	clock  *Manual
	ch     chan time.Time
	fn     func()
	period time.Duration
	when   time.Time
	seq    uint64
}

func (t *manualTimer) C() <-chan time.Time { return t.ch }

func (t *manualTimer) Stop() bool {
	t.clock.mu.Lock()
	defer t.clock.mu.Unlock()
	_, waiting := t.clock.timers[t]
	delete(t.clock.timers, t)
	return waiting
}

func (t *manualTimer) Reset(d time.Duration) bool {
	t.clock.mu.Lock()
	defer t.clock.mu.Unlock()
	_, waiting := t.clock.timers[t]
	t.clock.scheduleLocked(t, d)
	return waiting
}

type manualTicker struct{ t *manualTimer }

func (k *manualTicker) C() <-chan time.Time { return k.t.ch }
func (k *manualTicker) Stop()               { k.t.Stop() }

func (k *manualTicker) Reset(d time.Duration) {
	if d <= 0 {
		panic("clock: non-positive interval for Ticker.Reset")
	}
	k.t.clock.mu.Lock()
	defer k.t.clock.mu.Unlock()
	k.t.period = d
	k.t.clock.scheduleLocked(k.t, d)
}
