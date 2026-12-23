package refresh

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"
)

// The database fails after a change: the readings say since when calls run on
// older settings and why, and no longer once it could be read. A change that is
// read at once is never one of them.
func TestReadingsSayWhenTheyLackAChange(t *testing.T) {
	var fail atomic.Bool
	refused := errors.New("refused")
	c := New("test", func(context.Context) (int, error) {
		if fail.Load() {
			return 0, refused
		}
		return 1, nil
	})
	told := make(chan struct{}, 10)
	r := &Readings{Changed: func() { told <- struct{}{} }}
	r.Add(c.Behind)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	go c.Run(ctx)
	go r.Run(ctx)
	until := func(behind bool) (time.Time, error) {
		t.Helper()
		for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(time.Millisecond) {
			since, err := r.Behind()
			if since.IsZero() != behind {
				return since, err
			}
			if time.Now().After(deadline) {
				t.Fatalf("behind since %v (%v), want behind %v", since, err, behind)
			}
		}
	}
	if _, err := c.Fresh(ctx); err != nil {
		t.Fatal(err)
	}
	c.Invalidate()
	if since, _ := r.Behind(); !since.IsZero() {
		t.Error("a change counts before it could be read")
	}
	if _, err := c.Fresh(ctx); err != nil {
		t.Fatal(err)
	}
	fail.Store(true)
	before := time.Now()
	c.Invalidate()
	after := time.Now()
	since, err := until(true)
	if !errors.Is(err, refused) || since.Before(before) || since.After(after) {
		t.Errorf("behind since %v (%v), changed at %v", since, err, before)
	}
	c.Invalidate()
	if again, _ := r.Behind(); !again.Equal(since) {
		t.Errorf("a second change moves it from %v to %v", since, again)
	}
	<-told
	fail.Store(false)
	until(false)
	<-told
}

// A database that does not answer at all counts after a moment.
func TestAReadingThatHangsIsBehind(t *testing.T) {
	l := Lag{since: time.Now().Add(-slowReading)}
	if since, err := l.Behind(); since.IsZero() || !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("since %v, %v", since, err)
	}
}
