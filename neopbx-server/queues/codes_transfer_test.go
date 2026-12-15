package queues

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
)

// The agents' codes act only for the extension whose own phone dialled
// them (P147a): Bob, no agent, calls agent a1 and transfers a1 blind to
// *63. Nobody's log-in changes, and the call ends.
func TestAnAgentCodeReachedByATransferChangesNothing(t *testing.T) {
	h := newHarness(t)
	said := &heard{}
	h.m.opts.Announcer = said
	ag := h.agents(1, fake.Behaviour{})
	bob := h.ext("bob", "290", fake.Behaviour{})
	q1 := h.queue("q1", "801", RingAll, 1)
	h.load(q1)
	if s := h.live("q1").Members[0].State; s != AgentAvailable {
		t.Fatalf("a1 is %s before", s)
	}
	bob.Dial("201")
	h.settle()
	if !ag[0].Answer() {
		t.Fatal("the agent's phone did not ring")
	}
	h.settle()
	calls, err := h.eng.Calls(context.Background())
	if err != nil || len(calls) != 1 {
		t.Fatalf("calls %v %v", calls, err)
	}
	if err := h.eng.Transfer(context.Background(), calls[0].ID, "bob", "*63"); err != nil {
		t.Fatalf("transfer: %v", err)
	}
	h.advance(3 * time.Second)
	if s := h.live("q1").Members[0].State; s != AgentAvailable {
		t.Errorf("a1 is %s after Bob transferred a1 to *63, want available", s)
	}
	if rec := h.rec(calls[0].ID); rec.EndedAt.IsZero() {
		t.Error("the transferred call goes on")
	}
	said.mu.Lock()
	defer said.mu.Unlock()
	if slices.Contains(said.list, PromptAgentLoggedOut) {
		t.Errorf("a1 heard %v", said.list)
	}
	if ag[0].Calls() != 0 {
		ag[0].HangUp()
	}
	h.settle()
}
