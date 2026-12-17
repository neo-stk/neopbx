package queues

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
)

// originates counts the calls the engine placed to a phone.
func (h *harness) originates(p *fake.Phone) int {
	n := 0
	for _, a := range h.ast.Actions() {
		if strings.HasPrefix(a, "originate ") && strings.HasSuffix(a, " "+p.Endpoint()) {
			n++
		}
	}
	return n
}

// snapshot is the adoption snapshot on a phone's channel.
func (h *harness) snapshot(p *fake.Phone) string {
	h.t.Helper()
	app, err := h.ast.Application(context.Background())
	if err != nil {
		h.t.Fatal(err)
	}
	for _, id := range app.Channels {
		if v, _ := h.ast.GlobalVariable(context.Background(), engine.SnapshotVar(id)); v != "" && strings.Contains(v, `"role":"caller"`) {
			return v
		}
	}
	return ""
}

// A caller who waits in a queue at a restart is taken over once the new
// server read the queues, which it does after its engine connected: the
// orphan clean-up leaves the caller alone until then (#2016).
func TestAWaitingCallerIsTakenOverOnceTheQueuesAreLoaded(t *testing.T) {
	h := newHarness(t)
	a := h.agents(1, fake.Behaviour{})
	k := h.callers(1)
	q := h.queue("q1", "801", RingAll, 1)
	h.load(q)
	k[0].Dial("801")
	h.advance(2 * time.Second)
	if !a[0].Ringing() {
		t.Fatalf("the agent does not ring: %v", h.ast.Leftovers())
	}

	h.restart(time.Second)
	// Well past the orphan grace, before the queues are read
	h.advance(10 * time.Second)
	if k[0].Calls() != 1 {
		t.Fatal("the caller was hung up before the server read the queues")
	}
	h.load(q)
	h.advance(2 * time.Second)
	if !a[0].Ringing() {
		t.Fatalf("the agent is not rung again: %v", h.ast.Leftovers())
	}
	a[0].Answer()
	h.advance(time.Second)
	if !k[0].TalksTo(a[0]) {
		t.Fatalf("the caller does not talk to the agent: %v", h.ast.Leftovers())
	}
	k[0].HangUp()
	h.assertClean()
}

// A caller the queue offered six times without an answer is still taken
// over (a takeover is no new queue entry), and a longest wait that ran out
// during the restart sends them on at once, measured from their arrival:
// no agent rings for them first (#2016).
func TestACallerWithManyOffersGoesOnAndTimesOutFromTheirArrival(t *testing.T) {
	h := newHarness(t)
	a := h.agents(1, fake.Behaviour{})
	k := h.callers(1)
	other := h.ext("t1", "250", fake.Behaviour{})
	q := h.queue("q1", "801", RingAll, 1, func(q *Queue) {
		q.Ring = 5 * time.Second
		q.MaxWait = 3 * time.Minute
		q.Timeout = engine.Ref{Kind: engine.DestinationExtension, ID: "t1"}
	})
	h.load(q)
	k[0].Dial("801")
	h.advance(time.Second)
	offers := func() int {
		n := 0
		for _, s := range h.rec("c1").Segments {
			if s.Kind == SegmentOffer {
				n++
			}
		}
		return n
	}
	for i := 0; offers() < 6; i++ {
		if i > 120 {
			t.Fatalf("%d offers after two minutes", offers())
		}
		h.advance(time.Second)
	}
	if queueEntries(h.rec("c1")) != 1 {
		t.Fatalf("%d queue entries counted for one queue", queueEntries(h.rec("c1")))
	}
	rang := h.originates(a[0])

	// The server is away past the caller's longest wait
	h.restart(3 * time.Minute)
	h.load(q)
	if k[0].Calls() != 1 {
		t.Fatalf("the caller was hung up: %v", h.ast.Leftovers())
	}
	if !other.Ringing() {
		t.Fatalf("the caller did not go to the timeout destination at once: %v", h.ast.Leftovers())
	}
	if n := h.originates(a[0]); n != rang {
		t.Errorf("the agent was rung %d more times after the restart", n-rang)
	}
	other.Answer()
	h.advance(time.Second)
	if !k[0].TalksTo(other) {
		t.Fatalf("the caller does not talk to the timeout destination: %v", h.ast.Leftovers())
	}
	k[0].HangUp()
	h.assertClean()
}

// An agent who answered while the server restarted talks to the caller:
// they are not hung up and rung again (#2016).
func TestAnAgentWhoAnsweredDuringTheRestartTalksToTheCaller(t *testing.T) {
	h := newHarness(t)
	a := h.agents(2, fake.Behaviour{})
	k := h.callers(1)
	q := h.queue("q1", "801", RingAll, 2)
	h.load(q)
	k[0].Dial("801")
	h.advance(2 * time.Second)
	if !a[0].Ringing() || !a[1].Ringing() {
		t.Fatalf("the agents do not ring: %v", h.ast.Leftovers())
	}
	rang := h.originates(a[0])

	h.restart(time.Second, func() { a[0].Answer() })
	h.load(q)
	h.advance(time.Second)
	if !k[0].TalksTo(a[0]) {
		t.Fatalf("the caller does not talk to the agent who answered: %v", h.ast.Leftovers())
	}
	if a[1].Ringing() {
		t.Error("the other agent still rings")
	}
	if n := h.originates(a[0]); n != rang {
		t.Errorf("the agent who answered was rung %d more times", n-rang)
	}
	if got := h.counters("q1").Answered; got != 1 {
		t.Errorf("%d answered calls counted, want 1", got)
	}
	k[0].HangUp()
	h.assertClean()
}

// The callback offer, a missed service level and the comfort prompts
// played reach the snapshot when they happen, so a restart neither offers
// the callback again nor counts the missed service level twice (#2016).
func TestTheSnapshotFollowsTheCallbackOfferTheServiceLevelAndTheComfortPrompts(t *testing.T) {
	h := newHarness(t)
	h.agents(1, fake.Behaviour{})
	k := h.callers(1)
	q := h.queue("q1", "801", RingAll, 1, func(q *Queue) {
		q.Callback, q.CallbackAfter, q.CallbackKey, q.CallbackPrefix = CallbackOffer, 10*time.Second, "2", "0"
		q.SLA = 20 * time.Second
		q.ComfortEvery = 30 * time.Second
		q.Comfort = []string{"comfort-1"}
		// One offer through the whole test: nothing else saves the call
		q.Ring = 2 * time.Minute
	})
	h.load(q)
	k[0].Dial("801")
	for _, step := range []struct {
		at   time.Duration
		want string
	}{{12 * time.Second, `"offered":true`}, {22 * time.Second, `"sla":true`}, {32 * time.Second, `"comfort":1`}} {
		h.advance(step.at - h.clk.Now().Sub(start))
		if s := h.snapshot(k[0]); !strings.Contains(s, step.want) {
			t.Errorf("after %s the snapshot has no %s: %s", step.at, step.want, s)
		}
	}
	k[0].HangUp()
	h.assertClean()
}
