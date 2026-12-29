package limits

import (
	"context"
	"net/http"
	"slices"
	"strconv"
	"sync"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
)

// Config describes one limiter.
type Config struct {
	// Name appears in the limiter table and in tests.
	Name string
	// WindowMs is the length of a window in milliseconds.
	WindowMs int64
	// Max is how many requests of one key a window allows. A request is
	// refused when its count is above Max.
	Max int64
	// Message is the JSON body of the 429 answer; nil is the answer
	// envelope with the code rate_limited.
	Message any
	// MessageFor makes the JSON body of the 429 answer for a request, in
	// its language; it wins over Message.
	MessageFor func(r *http.Request) any
	// Key names who a request counts against.
	Key func(r *http.Request) string
	// Skip is true for requests that are not counted.
	Skip func(r *http.Request) bool
	// Now is the clock. nil means time.Now.
	Now func() time.Time
	// KeyKind names what a key is in the log ("person", "address").
	KeyKind string
	// OnRefused is told of every refused request (the metric).
	OnRefused func(limit string)
}

type client struct {
	hits  int64
	reset int64
}

// Limiter counts requests per key in fixed windows:
//
//   - The first request of a key starts a window of WindowMs. A request
//     at or after the window's end starts a new one with a count of zero.
//   - Every counted request raises the count, refused ones too. A refused
//     request does not move the window's end.
//   - A request is refused when the count is above Max, so exactly Max
//     requests pass in a window.
//   - Every counted answer carries RateLimit-Policy, RateLimit-Limit,
//     RateLimit-Remaining and RateLimit-Reset (seconds until the window
//     ends, rounded up, left out when zero). A refused one also carries
//     Retry-After and has status 429 with Message as its JSON body.
//
// Keys that were not seen for one to two windows are dropped, so memory
// is bounded by the keys of the last two windows.
type Limiter struct {
	cfg Config

	mu       sync.Mutex
	current  map[string]*client
	previous map[string]*client
	// rotateAt is when current becomes previous
	rotateAt int64

	// counted is a test hook: it sees every counted request
	counted func(r *http.Request, name string, hits, limit int64, refused bool)

	// refusals is what each refused key asked since its last log line
	// (refusals.go), under mu
	refusals map[string]*refusalLog
	// refusalsSwept is when a full refusals was last cleared of old keys
	refusalsSwept int64
}

// New returns a limiter.
func New(cfg Config) *Limiter {
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	l := &Limiter{cfg: cfg, current: map[string]*client{}, previous: map[string]*client{}}
	l.rotateAt = l.nowMs() + cfg.WindowMs
	return l
}

// Name is the limiter's name.
func (l *Limiter) Name() string { return l.cfg.Name }

// Max is the number of requests a window allows.
func (l *Limiter) Max() int64 { return l.cfg.Max }

// Window is the length of a window.
func (l *Limiter) Window() time.Duration { return time.Duration(l.cfg.WindowMs) * time.Millisecond }

func (l *Limiter) nowMs() int64 { return l.cfg.Now().UnixMilli() }

// hit counts one request of key and returns the count and the window's
// end.
func (l *Limiter) hit(key string, now int64) (hits, reset int64) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.rotate(now)
	c, ok := l.current[key]
	if !ok {
		if c, ok = l.previous[key]; ok {
			delete(l.previous, key)
		} else {
			c = &client{reset: now + l.cfg.WindowMs}
		}
		l.current[key] = c
	}
	if c.reset <= now {
		c.hits = 0
		c.reset = now + l.cfg.WindowMs
	}
	c.hits++
	return c.hits, c.reset
}

// rotate ages the keys: once per window the current keys become the
// previous ones and the previous ones are dropped. A key that is seen
// moves back to the current ones, so only idle keys go.
func (l *Limiter) rotate(now int64) {
	if l.cfg.WindowMs <= 0 {
		// Such a window ends before it starts: nothing is worth keeping
		l.previous = map[string]*client{}
		l.current = map[string]*client{}
		return
	}
	if now < l.rotateAt {
		return
	}
	passed := (now-l.rotateAt)/l.cfg.WindowMs + 1
	l.previous = l.current
	l.current = map[string]*client{}
	if passed > 1 {
		l.previous = map[string]*client{}
	}
	l.rotateAt += passed * l.cfg.WindowMs
}

// ceilSeconds turns milliseconds into seconds, rounded up.
func ceilSeconds(ms int64) int64 {
	if ms > 0 {
		return (ms + 999) / 1000
	}
	return ms / 1000
}

// countedKey is the context key of the limiters that counted a request
// (countedBy), so that each counts it once, however many of its mounts
// and routes the request passes.
type countedKey struct{}

type countedBy struct{ limiters []*Limiter }

// countOnce returns r marked for counting each limiter once.
func countOnce(r *http.Request) *http.Request {
	if _, ok := r.Context().Value(countedKey{}).(*countedBy); ok {
		return r
	}
	return r.WithContext(context.WithValue(r.Context(), countedKey{}, &countedBy{}))
}

// peek returns the current count and window end for key without counting
// a new hit. ok is false when key has no active window.
func (l *Limiter) peek(key string, now int64) (hits, reset int64, ok bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.rotate(now)
	c, found := l.current[key]
	if !found {
		c, found = l.previous[key]
	}
	if !found || c.reset <= now {
		return 0, 0, false
	}
	return c.hits, c.reset, true
}

func (l *Limiter) writeHeaders(w http.ResponseWriter, now, hits, reset int64) int64 {
	limit := l.cfg.Max
	remaining := limit - hits
	if remaining < 0 {
		remaining = 0
	}
	resetSeconds := ceilSeconds(reset - now)
	if resetSeconds < 0 {
		resetSeconds = 0
	}
	h := w.Header()
	h.Set("RateLimit-Policy", strconv.FormatInt(limit, 10)+";w="+strconv.FormatInt(ceilSeconds(l.cfg.WindowMs), 10))
	h.Set("RateLimit-Limit", strconv.FormatInt(limit, 10))
	h.Set("RateLimit-Remaining", strconv.FormatInt(remaining, 10))
	if resetSeconds != 0 {
		h.Set("RateLimit-Reset", strconv.FormatInt(resetSeconds, 10))
	}
	return resetSeconds
}

func (l *Limiter) writeRefusal(w http.ResponseWriter, r *http.Request, resetSeconds int64) {
	w.Header().Set("Retry-After", strconv.FormatInt(resetSeconds, 10))
	message := l.cfg.Message
	if l.cfg.MessageFor != nil {
		message = l.cfg.MessageFor(r)
	}
	if message == nil {
		message = newRefusal(r, "rate_limited", "Too many requests. Wait a moment and try again.")
	}
	httpx.WriteJSON(w, r, http.StatusTooManyRequests, message)
}

// Allow counts one request against the limiter, sets the RateLimit headers,
// and writes 429 and returns false when the key is over its maximum.
func (l *Limiter) Allow(w http.ResponseWriter, r *http.Request) bool {
	return l.allow(w, r)
}

// Count records one request against the limiter without writing headers or
// a response. Use it after an error response was already written.
func (l *Limiter) Count(r *http.Request) {
	if l.cfg.Skip != nil && l.cfg.Skip(r) {
		return
	}
	if by, ok := r.Context().Value(countedKey{}).(*countedBy); ok {
		if slices.Contains(by.limiters, l) {
			return
		}
		by.limiters = append(by.limiters, l)
	}
	hits, _ := l.hit(l.cfg.Key(r), l.nowMs())
	if l.counted != nil {
		l.counted(r, l.cfg.Name, hits, l.cfg.Max, hits > l.cfg.Max)
	}
}

// Forgive takes back one request counted against the request's key in the
// active window, for a request that was let through but then did nothing
// worth counting (a job that was not queued).
func (l *Limiter) Forgive(r *http.Request) {
	if l.cfg.Skip != nil && l.cfg.Skip(r) {
		return
	}
	key, now := l.cfg.Key(r), l.nowMs()
	l.mu.Lock()
	defer l.mu.Unlock()
	c, found := l.current[key]
	if !found {
		c, found = l.previous[key]
	}
	if found && c.reset > now && c.hits > 0 {
		c.hits--
	}
}

// Over reports whether the key is over its maximum in the active window,
// without counting a hit or answering. Use it with Count for a check whose
// failures alone are counted.
func (l *Limiter) Over(r *http.Request) bool {
	hits, _, ok := l.peek(l.cfg.Key(r), l.nowMs())
	return ok && hits > l.cfg.Max
}

// Refused reports whether the key is already over its maximum in the active
// window without counting another hit. When true, it sets the RateLimit and
// Retry-After headers and writes the 429 answer.
func (l *Limiter) Refused(w http.ResponseWriter, r *http.Request) bool {
	if l.cfg.Skip != nil && l.cfg.Skip(r) {
		return false
	}
	now := l.nowMs()
	hits, reset, ok := l.peek(l.cfg.Key(r), now)
	if !ok || hits <= l.cfg.Max {
		return false
	}
	resetSeconds := l.writeHeaders(w, now, hits, reset)
	if l.counted != nil {
		l.counted(r, l.cfg.Name, hits, l.cfg.Max, true)
	}
	l.noteRefusal(r, l.cfg.Key(r), now)
	l.writeRefusal(w, r, resetSeconds)
	return true
}

// allow counts the request and sets the RateLimit headers. When the
// request is over the limit it writes the 429 answer and returns false. A
// request this limiter counted before passes uncounted.
func (l *Limiter) allow(w http.ResponseWriter, r *http.Request) bool {
	if l.cfg.Skip != nil && l.cfg.Skip(r) {
		return true
	}
	if by, ok := r.Context().Value(countedKey{}).(*countedBy); ok {
		if slices.Contains(by.limiters, l) {
			return true
		}
		by.limiters = append(by.limiters, l)
	}
	now := l.nowMs()
	key := l.cfg.Key(r)
	hits, reset := l.hit(key, now)

	limit := l.cfg.Max
	resetSeconds := l.writeHeaders(w, now, hits, reset)
	refused := hits > limit
	if l.counted != nil {
		l.counted(r, l.cfg.Name, hits, limit, refused)
	}
	if !refused {
		return true
	}
	l.noteRefusal(r, key, now)
	l.writeRefusal(w, r, resetSeconds)
	return false
}

// Middleware puts the limiter in front of a route.
func (l *Limiter) Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if l.allow(w, r) {
			next.ServeHTTP(w, r)
		}
	})
}
