package engine

import (
	"context"
	"testing"
	"time"

	"github.com/neo-stk/neopbx/neopbx-server/asterisk"
	"github.com/neo-stk/neopbx/neopbx-server/asterisk/fake"
)

// waitWork answers and starts background work that waits for release;
// done and settled write down that they ran, in the loop.
type waitWork struct {
	release chan struct{}
	settled chan struct{}
	steps   []string
}

func (w *waitWork) Name() string { return "wait_work" }

func (w *waitWork) Enter(c *Call) {
	if err := c.Answer(); err != nil {
		c.End(OutcomeFailed, EndedBySystem, asterisk.CauseFailure)
		return
	}
	c.BackgroundSettled(5*time.Second, func(ctx context.Context) error {
		<-w.release
		return nil
	}, func(c *Call, err error) {
		w.steps = append(w.steps, "done")
		c.End(OutcomeNoAnswer, EndedBySystem, asterisk.CauseNormal)
	}, func() {
		w.steps = append(w.steps, "settled")
		close(w.settled)
	})
}

func (w *waitWork) Event(c *Call, leg *Leg, ev asterisk.Event) {}
func (w *waitWork) Timer(c *Call, name string)                 {}
func (w *waitWork) Leave(c *Call)                              {}

func startWaitWork(t *testing.T) (*harness, *waitWork, *fake.Phone) {
	t.Helper()
	app := &waitWork{release: make(chan struct{}), settled: make(chan struct{})}
	h := newHarness(t, func(cfg *Config) {
		cfg.Next = func(c *Call, o Outcome) Application {
			if o == OutcomeNoAnswer {
				return app
			}
			return nil
		}
	})
	alice := h.user("alice", "201", "Alice")
	bob := h.user("bob", "202", "Bob")
	a1 := h.device(alice, "a1", fake.Behaviour{})
	h.device(bob, "b1", fake.Behaviour{})
	a1.Dial("202")
	h.advance(30 * time.Second)
	if a1.Calls() != 1 {
		t.Fatal("the call did not reach the application")
	}
	return h, app, a1
}

func waitSettled(t *testing.T, app *waitWork) {
	t.Helper()
	select {
	case <-app.settled:
	case <-time.After(5 * time.Second):
		t.Fatal("settled never ran")
	}
}

// TestBackgroundSettlesAfterDone: settled runs in the loop after done, so
// whoever counts background work sees the result handled once its count
// drops.
func TestBackgroundSettlesAfterDone(t *testing.T) {
	h, app, a1 := startWaitWork(t)
	close(app.release)
	waitSettled(t, app)
	h.settle()
	if len(app.steps) != 2 || app.steps[0] != "done" || app.steps[1] != "settled" {
		t.Fatalf("steps %v, want done then settled", app.steps)
	}
	if a1.Calls() != 0 {
		t.Fatal("done did not end the call")
	}
	h.assertClean()
}

// TestBackgroundSettlesWhenTheCallEnded: a caller who hangs up before the
// work is back gets no done, and settled still runs.
func TestBackgroundSettlesWhenTheCallEnded(t *testing.T) {
	h, app, a1 := startWaitWork(t)
	a1.HangUp()
	h.settle()
	close(app.release)
	waitSettled(t, app)
	h.settle()
	if len(app.steps) != 1 || app.steps[0] != "settled" {
		t.Fatalf("steps %v, want settled alone", app.steps)
	}
	h.assertClean()
}
