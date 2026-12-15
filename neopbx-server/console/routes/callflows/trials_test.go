package callflows

import (
	"sync"
	"sync/atomic"
	"testing"
)

// One trial per person at a time (P137): of many requests at the same
// moment one gets through; the next waits until the trial's call is gone
// (hung up, or never rang); a trial whose attempt failed frees the person
// at once; another person is not held up.
func TestOnePersonHasOneTrialAtATime(t *testing.T) {
	t.Run("requests at the same moment", func(t *testing.T) {
		var tr trials
		var won atomic.Int32
		var wg sync.WaitGroup
		start := make(chan struct{})
		for range 50 {
			wg.Add(1)
			go func() {
				defer wg.Done()
				<-start
				if tr.reserve(7, func(string) bool { return true }) {
					won.Add(1)
				}
			}()
		}
		close(start)
		wg.Wait()
		if won.Load() != 1 {
			t.Fatalf("%d trials got through at once, want 1", won.Load())
		}
	})

	t.Run("hanging up", func(t *testing.T) {
		var tr trials
		live := map[string]bool{}
		alive := func(id string) bool { return live[id] }
		if !tr.reserve(7, alive) {
			t.Fatal("the first trial was refused")
		}
		tr.placed(7, "c1")
		live["c1"] = true
		if tr.reserve(7, alive) {
			t.Fatal("a second trial got through while the first one rings or runs")
		}
		if !tr.reserve(8, alive) {
			t.Fatal("another person was held up")
		}
		// The person hangs up, or the phone never rang: the call is gone
		delete(live, "c1")
		if !tr.reserve(7, alive) {
			t.Fatal("the person is still held after the trial's call ended")
		}
	})

	t.Run("a first attempt that fails", func(t *testing.T) {
		var tr trials
		alive := func(string) bool { return true }
		if !tr.reserve(7, alive) {
			t.Fatal("the first trial was refused")
		}
		tr.failed(7)
		if !tr.reserve(7, alive) {
			t.Fatal("the person is held after a trial that never came up")
		}
	})

	t.Run("while the first is being placed", func(t *testing.T) {
		var tr trials
		alive := func(string) bool { return false }
		if !tr.reserve(7, alive) {
			t.Fatal("the first trial was refused")
		}
		if tr.reserve(7, alive) {
			t.Fatal("a second trial got through while the first was being placed")
		}
	})
}
