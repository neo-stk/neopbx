package voicemail

import (
	"sync"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/engine"
)

// callerTries limits the wrong PINs of one caller over all boxes, besides
// the lockout of each box: a caller who goes from box to box runs out of
// tries before many boxes are locked. It counts in memory; the lockouts of
// the boxes are in the store and outlast a restart.
type callerTries struct {
	mu    sync.Mutex
	taken map[string][]time.Time
}

const (
	callerMaxFailures = 10
	callerWindow      = time.Hour
)

// take counts a try of a caller before its PIN is compared, and reports
// false when the caller has none left.
func (t *callerTries) take(caller string, now time.Time) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.taken == nil {
		t.taken = map[string][]time.Time{}
	}
	for k, times := range t.taken {
		for len(times) > 0 && now.Sub(times[0]) >= callerWindow {
			times = times[1:]
		}
		if len(times) == 0 {
			delete(t.taken, k)
		} else {
			t.taken[k] = times
		}
	}
	if len(t.taken[caller]) >= callerMaxFailures {
		return false
	}
	t.taken[caller] = append(t.taken[caller], now)
	return true
}

// giveBack returns the last try of a caller, whose PIN was right. The
// wrong ones before it stay counted, so a caller with a box of their own
// gets no new tries by opening it.
func (t *callerTries) giveBack(caller string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if n := len(t.taken[caller]); n > 0 {
		t.taken[caller] = t.taken[caller][:n-1]
	}
}

// triesOf names whose tries a call takes: the extension on the line, else
// the outside number, else, for callers who hide theirs, the line they came
// in on.
func triesOf(c *engine.Call) string {
	if ext := c.LineExtensionID(); ext != "" {
		return "extension " + ext
	}
	if n := c.Record().From.Number; n != "" {
		return "number " + n
	}
	if l := c.Caller(); l != nil {
		return "line " + l.Trunk
	}
	return ""
}
