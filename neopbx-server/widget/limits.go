package widget

import (
	"sync"
	"time"
)

// The limits of a visitor's files (#616), the same for every widget. The
// chat's own file size and types (chat settings) count on top.
const (
	// MaxFilesPerSession is how many files one visitor session may upload
	// in all, sent or not; the files of the session in the database count.
	MaxFilesPerSession = 10
	// FilesPerMinute is how many files one session may upload a minute.
	FilesPerMinute = 5
	// FilesPerHourPerAddress is how many files one client address may
	// upload an hour, across its sessions and the server's widgets.
	FilesPerHourPerAddress = 30
	// MaxFilesPerMessage is how many files one visitor message may carry.
	MaxFilesPerMessage = 5
	// UploadsAtOnce is how many visitor uploads the server reads at once,
	// for all widgets. Each is held in memory up to the chat's largest
	// file, so 16 hold at most 400 MB with the default 25 MB. A sender
	// that falls behind the slowest line the server allows for is cut off
	// as it falls behind, so a few addresses cannot keep the slots.
	UploadsAtOnce = 16
	// UploadsPerAddressAtOnce is how many of those one client address may
	// hold, so a few slow senders cannot take every slot (with the read
	// time the route allows for the announced length).
	UploadsPerAddressAtOnce = 1
)

// counters are the widget's limits: fixed windows per key ("session|<widget>|<address>")
// and holds of things that are open at once (polls of an address). They
// live in memory, per process.
type counters struct {
	now func() time.Time

	mu      sync.Mutex
	windows map[string]*window
	held    map[string]int
	swept   time.Time
}

type window struct {
	start time.Time
	size  time.Duration
	n     int
	// full is when n reached the max of the take that filled it.
	full time.Time
}

func newCounters(now func() time.Time) *counters {
	return &counters{now: now, windows: map[string]*window{}, held: map[string]int{}}
}

// take counts one under key and reports whether it is within max per
// window.
func (c *counters) take(key string, max int, size time.Duration) bool {
	now := c.now()
	c.mu.Lock()
	defer c.mu.Unlock()
	c.sweep(now)
	w := c.windows[key]
	if w == nil || now.Sub(w.start) >= w.size {
		w = &window{start: now, size: size}
		c.windows[key] = w
	}
	if w.n >= max {
		return false
	}
	w.n++
	if w.n >= max {
		w.full = now
	}
	return true
}

// room reports whether one more under key would be within max per
// window, without counting it.
func (c *counters) room(key string, max int) bool {
	now := c.now()
	c.mu.Lock()
	defer c.mu.Unlock()
	w := c.windows[key]
	return w == nil || now.Sub(w.start) >= w.size || w.n < max
}

// fullSince is when the window under key had max in it, while it does;
// ok is false while it has room. A window that is over a lowered max
// counts as full from the first time it is asked.
func (c *counters) fullSince(key string, max int) (since time.Time, ok bool) {
	now := c.now()
	c.mu.Lock()
	defer c.mu.Unlock()
	w := c.windows[key]
	if w == nil || now.Sub(w.start) >= w.size || w.n < max {
		return time.Time{}, false
	}
	if w.full.IsZero() {
		w.full = now
	}
	return w.full, true
}

// sweep drops windows that ended, at most once a minute.
func (c *counters) sweep(now time.Time) {
	if now.Sub(c.swept) < time.Minute {
		return
	}
	c.swept = now
	for k, w := range c.windows {
		if now.Sub(w.start) >= w.size {
			delete(c.windows, k)
		}
	}
}

// hold counts one more open thing under key, unless max are open.
func (c *counters) hold(key string, max int) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.held[key] >= max {
		return false
	}
	c.held[key]++
	return true
}

// release ends one hold of key.
func (c *counters) release(key string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.held[key] <= 1 {
		delete(c.held, key)
		return
	}
	c.held[key]--
}
