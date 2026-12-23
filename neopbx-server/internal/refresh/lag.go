package refresh

import (
	"context"
	"sync"
	"time"
)

// slowReading is how long a change may wait for its reading before the reading
// counts as behind though no attempt has failed yet: the database may not answer.
const slowReading = 5 * time.Second

// Lag is since when a reading lacks a change, and why. The zero value lacks
// none.
type Lag struct {
	mu    sync.Mutex
	since time.Time
	err   error
}

// Changed notes a change the reading does not have yet.
func (l *Lag) Changed() {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.since.IsZero() {
		l.since = time.Now()
	}
}

// Read notes how an attempt that began at began ended. current says that no
// change came in since.
func (l *Lag) Read(began time.Time, err error, current bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.err = err
	switch {
	case err != nil:
	case current:
		l.since = time.Time{}
	default:
		l.since = began
	}
}

// Behind is since when the reading lacks a change it could not read, zero when it
// is current or about to be.
func (l *Lag) Behind() (since time.Time, err error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	switch {
	case l.since.IsZero(), l.err == nil && time.Since(l.since) < slowReading:
		return time.Time{}, nil
	case l.err == nil:
		return l.since, context.DeadlineExceeded
	}
	return l.since, l.err
}

// Failed is Behind for a reading somebody makes who may be busy with something
// else: only an attempt that failed counts.
func (l *Lag) Failed() (since time.Time, err error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.err == nil {
		return time.Time{}, nil
	}
	return l.since, l.err
}

// Readings are what the engine answers calls from, to say when calls run on
// older settings (#2943).
type Readings struct {
	// Changed runs when that began or ended.
	Changed func()

	mu    sync.Mutex
	parts []func() (time.Time, error)
}

// Add adds a reading by its Behind.
func (r *Readings) Add(behind ...func() (since time.Time, err error)) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.parts = append(r.parts, behind...)
}

// Behind is since when calls run on older settings, by the reading that is behind
// for the longest, and why it is. Zero when they are current.
func (r *Readings) Behind() (since time.Time, err error) {
	if r == nil {
		return since, nil
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, behind := range r.parts {
		if s, e := behind(); !s.IsZero() && (since.IsZero() || s.Before(since)) {
			since, err = s, e
		}
	}
	return since, err
}

// Run calls Changed until ctx ends.
func (r *Readings) Run(ctx context.Context) {
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	was := false
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
		if since, _ := r.Behind(); since.IsZero() == was {
			was = !was
			r.Changed()
		}
	}
}
