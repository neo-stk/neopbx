package queues

import (
	"slices"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
)

// With LeavePrompts a queue tells a caller why it sends them on before it
// does (#310): queue.full at a full queue, queue.no_agents without agents
// and after the longest wait. The next destination rings only once the
// prompt has played (DefaultTones play a second each).
func TestTheQueueSaysWhyBeforeItSendsACallerOn(t *testing.T) {
	cases := []struct {
		name   string
		setup  func(q *Queue)
		calls  int
		wait   time.Duration
		prompt string
	}{
		{"full", func(q *Queue) { q.MaxCallers = 1; q.Full = engine.Ref{Kind: engine.DestinationExtension, ID: "op"} }, 2, 0, PromptFull},
		{"no agents", func(q *Queue) {
			q.Agents[0].LoggedIn = false
			q.NoAgents = engine.Ref{Kind: engine.DestinationExtension, ID: "op"}
		}, 1, 0, PromptNoAgents},
		{"timeout", func(q *Queue) {
			q.MaxWait = 20 * time.Second
			q.Timeout = engine.Ref{Kind: engine.DestinationExtension, ID: "op"}
		}, 1, 20 * time.Second, PromptNoAgents},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			h := newHarness(t)
			rec := &heard{}
			h.m.opts.Announcer = boundedHeard{rec}
			h.agents(1, fake.Behaviour{})
			op := h.ext("op", "290", fake.Behaviour{})
			k := h.callers(tc.calls)
			h.load(h.queue("q1", "801", RingAll, 1, func(q *Queue) {
				q.LeavePrompts = true
				tc.setup(q)
			}))
			for _, p := range k {
				p.Dial("801")
			}
			h.settle()
			h.advance(tc.wait)
			if got := rec.take(); !slices.Contains(got, tc.prompt) {
				t.Fatalf("the caller heard %v, want %s", got, tc.prompt)
			}
			if op.Ringing() {
				t.Fatal("the next destination rings before the prompt ended")
			}
			if tc.name == "timeout" && len(h.ringing()) != 0 {
				t.Fatalf("agents still ring during the prompt: %v", h.ringing())
			}
			h.advance(time.Second)
			if !op.Ringing() {
				t.Fatal("the next destination does not ring after the prompt")
			}
			for _, p := range k {
				p.HangUp()
			}
			h.settle()
			// Only the callers who waited in the queue and hung up there
			// abandoned it, never the one sent on
			if c := h.counters("q1"); c.Abandoned != tc.calls-1 {
				t.Fatalf("counters %+v", c)
			}
			h.assertClean()
		})
	}
}

// boundedHeard notes the prompts and ends each tone after its length, as
// the queue does with DefaultTones.
type boundedHeard struct{ *heard }

func (b boundedHeard) Length(prompts ...Prompt) time.Duration { return DefaultTones.Length(prompts...) }

// A caller who hangs up while the queue tells them why it sends them on
// counts as sent on, not as an abandoned call.
func TestHangingUpDuringTheLeavePromptIsNoAbandonedCall(t *testing.T) {
	h := newHarness(t)
	h.agents(1, fake.Behaviour{})
	h.ext("op", "290", fake.Behaviour{})
	k := h.callers(1)
	h.load(h.queue("q1", "801", RingAll, 1, func(q *Queue) {
		q.LeavePrompts = true
		q.Agents[0].LoggedIn = false
		q.NoAgents = engine.Ref{Kind: engine.DestinationExtension, ID: "op"}
	}))
	k[0].Dial("801")
	h.settle()
	k[0].HangUp()
	h.settle()
	if c := h.counters("q1"); c.NoAgents != 1 || c.Abandoned != 0 {
		t.Fatalf("counters %+v", c)
	}
	h.assertClean()
}
