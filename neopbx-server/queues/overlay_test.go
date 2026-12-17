package queues

import (
	"context"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
)

// The engine's own login changes wait in its overlay until the store has
// them (#362). An entry for an agent who left the queue meanwhile goes
// with the membership, and a change the person made after the engine's
// wins over it.
func TestTheEnginesLoginOverlayYieldsToTheStore(t *testing.T) {
	load := func(h *harness, qs ...Queue) {
		t.Helper()
		if err := h.m.Load(context.Background(), Snapshot{Queues: qs, Breaks: h.breaks}); err != nil {
			t.Fatal(err)
		}
		h.settle()
	}
	in := func(h *harness) bool {
		t.Helper()
		return h.live("q1").Members[0].State != AgentLoggedOut
	}
	t.Run("an agent removed and added again", func(t *testing.T) {
		h := newHarness(t)
		ag := h.agents(1, fake.Behaviour{})
		h.load(h.queue("q1", "801", RingAll, 1))
		ag[0].Dial("*63")
		h.advance(3 * time.Second)
		// The store never takes the logout: the agent goes, and comes back
		// logged in
		load(h, h.queue("q1", "801", RingAll, 0))
		load(h, h.queue("q1", "801", RingAll, 1))
		if !in(h) {
			t.Fatal("an old logout of the engine overrode the stored login of an agent added again")
		}
	})
	t.Run("the person logs in after the code", func(t *testing.T) {
		h := newHarness(t)
		ag := h.agents(1, fake.Behaviour{})
		h.load(h.queue("q1", "801", RingAll, 1))
		ag[0].Dial("*63")
		h.advance(3 * time.Second)
		// Before the store writes the code's logout, the person logs in on
		// the console: the store holds the later login
		q := h.queue("q1", "801", RingAll, 1)
		q.Agents[0].ChangedAt = h.clk.Now()
		load(h, q)
		if !in(h) {
			t.Fatal("the engine's earlier logout won over the person's later login")
		}
		// A stored state older than the engine's change keeps the overlay
		ag[0].Dial("*63")
		h.advance(3 * time.Second)
		q.Agents[0].ChangedAt = h.clk.Now().Add(-time.Minute)
		load(h, q)
		if in(h) {
			t.Fatal("an older stored login undid the engine's logout")
		}
		h.assertClean()
	})
}
