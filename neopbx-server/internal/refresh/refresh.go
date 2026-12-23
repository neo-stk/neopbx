// Package refresh keeps a reading of the store in memory for the call
// engine and reads it again in the background after each change, the way
// calling.Directory does (#285): the engine answers from the last good
// reading and never waits for the database inside its loop (#383).
//
//	c := refresh.New(func(ctx context.Context) (Snapshot, error) { ... })
//	store.OnChange(c.Invalidate)
//	registry.Add("menus", c.Run)
//	snap, err := c.Get(ctx)
package refresh

import (
	"context"
	"sync"
	"sync/atomic"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/logging"
)

// Timeout bounds one reading.
const Timeout = 30 * time.Second

// Cache holds the newest complete reading of T.
type Cache[T any] struct {
	name string
	load func(ctx context.Context) (T, error)

	val atomic.Pointer[T]

	mu sync.Mutex
	// want counts the changes; have is the count the current reading
	// includes. A reading started after change n includes it.
	want, have uint64
	running    bool
	lag        Lag
	kick       chan struct{}
	loaded     chan struct{}
	// reads counts the readings, for tests.
	reads atomic.Int64
}

// New makes a cache that reads with load; name goes into the log.
func New[T any](name string, load func(ctx context.Context) (T, error)) *Cache[T] {
	return &Cache[T]{name: name, load: load, want: 1, kick: make(chan struct{}, 1), loaded: make(chan struct{})}
}

// Invalidate says the store changed: the next reading includes the
// change.
func (c *Cache[T]) Invalidate() { c.Change() }

// Change is Invalidate that answers the change's number: a reading that Read
// answers with this number or a higher one includes it.
func (c *Cache[T]) Change() uint64 {
	c.mu.Lock()
	c.want++
	n := c.want
	c.lag.Changed()
	c.mu.Unlock()
	select {
	case c.kick <- struct{}{}:
	default:
	}
	return n
}

// Behind is since when calls run on a reading that lacks a change, and why
// (Lag.Behind): while Run could not read it again.
func (c *Cache[T]) Behind() (since time.Time, err error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.running || c.val.Load() == nil {
		return since, nil
	}
	return c.lag.Behind()
}

// Reads counts the readings so far.
func (c *Cache[T]) Reads() int64 { return c.reads.Load() }

// Run reads at once and after every change until ctx ends, and tries
// again with a growing pause (up to 30 seconds) while the store fails.
func (c *Cache[T]) Run(ctx context.Context) {
	c.mu.Lock()
	c.running = true
	c.mu.Unlock()
	defer func() {
		c.mu.Lock()
		c.running = false
		c.mu.Unlock()
	}()
	backoff := time.Duration(0)
	for {
		c.mu.Lock()
		behind := c.have < c.want
		c.mu.Unlock()
		if behind {
			if err := c.refresh(ctx); err != nil && ctx.Err() == nil {
				backoff = min(max(2*backoff, time.Second), 30*time.Second)
				logging.Logf(c.name, "WARN: could not be read again, calls use the last reading: %v", err)
			} else {
				backoff = 0
			}
		}
		var wait <-chan time.Time
		var timer *time.Timer
		if backoff > 0 {
			timer = time.NewTimer(backoff)
			wait = timer.C
		}
		select {
		case <-ctx.Done():
		case <-c.kick:
		case <-wait:
		}
		if timer != nil {
			timer.Stop()
		}
		if ctx.Err() != nil {
			return
		}
	}
}

func (c *Cache[T]) refresh(ctx context.Context) error {
	c.mu.Lock()
	gen := c.want
	c.mu.Unlock()
	began := time.Now()
	lctx, cancel := context.WithTimeout(ctx, Timeout)
	v, err := c.load(lctx)
	cancel()
	c.reads.Add(1)
	c.mu.Lock()
	defer c.mu.Unlock()
	if err == nil && gen > c.have {
		c.val.Store(&v)
		c.have = gen
	}
	c.lag.Read(began, err, c.have == c.want)
	close(c.loaded)
	c.loaded = make(chan struct{})
	return err
}

// Get returns the current reading. With Run going it never waits for the
// store: it answers the last good reading. Only the very first question,
// before any reading, reads itself. Without Run (tests, tools) it reads
// when the store changed, and keeps the last reading when that fails.
func (c *Cache[T]) Get(ctx context.Context) (T, error) {
	c.mu.Lock()
	running, behind := c.running, c.have < c.want
	c.mu.Unlock()
	if (!running && behind) || c.val.Load() == nil {
		if err := c.refresh(ctx); err != nil {
			if v := c.val.Load(); v != nil {
				logging.Logf(c.name, "WARN: could not be read again, the last reading answers: %v", err)
				return *v, nil
			}
			var zero T
			return zero, err
		}
	}
	return *c.val.Load(), nil
}

// Read is Get with the number of the last change the reading includes.
func (c *Cache[T]) Read(ctx context.Context) (T, uint64, error) {
	v, err := c.Get(ctx)
	if err != nil {
		return v, 0, err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return *c.val.Load(), c.have, nil
}

// FreshOrLast is Fresh that waits atMost and then answers the last reading:
// for what runs outside the engine's loop and wants the newest there is.
func (c *Cache[T]) FreshOrLast(ctx context.Context, atMost time.Duration) (T, error) {
	fctx, cancel := context.WithTimeout(ctx, atMost)
	defer cancel()
	v, err := c.Fresh(fctx)
	if last := c.val.Load(); err != nil && last != nil {
		logging.Logf(c.name, "WARN: could not be read again, the last reading answers: %v", err)
		return *last, nil
	}
	return v, err
}

// Fresh waits for a reading that includes every change before the call
// (with Run going), or reads (without Run).
func (c *Cache[T]) Fresh(ctx context.Context) (T, error) {
	c.mu.Lock()
	target, running := c.want, c.running
	c.mu.Unlock()
	var zero T
	if !running {
		c.mu.Lock()
		behind := c.have < target
		c.mu.Unlock()
		if !behind {
			return *c.val.Load(), nil
		}
		if err := c.refresh(ctx); err != nil {
			return zero, err
		}
		return *c.val.Load(), nil
	}
	select {
	case c.kick <- struct{}{}:
	default:
	}
	for {
		c.mu.Lock()
		done, ch := c.have >= target, c.loaded
		c.mu.Unlock()
		if done {
			return *c.val.Load(), nil
		}
		select {
		case <-ctx.Done():
			return zero, ctx.Err()
		case <-ch:
		}
	}
}
