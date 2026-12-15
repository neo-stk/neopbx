package queues

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
)

// The agents' codes act only for the extension whose own phone dialled
// them, on a call that came there directly (P147a). Whoever else put the
// call there changes nobody's log-in, and the caller hears that this is
// not possible from this call:
//   - Bob, no agent, calls agent a1 and transfers a1 to *63;
//   - agent a1 calls Bob, and Bob transfers a1, who dialled him, to *63;
//   - agent a1 calls Bob, and Bob diverts the ringing call to *63.
func TestAnAgentCodeReachedByAHandOverChangesNothing(t *testing.T) {
	for _, way := range []string{"transfer of the called agent", "transfer of the agent who dialled", "divert"} {
		t.Run(way, func(t *testing.T) {
			h := newHarness(t, func(c *engine.Config) {
				c.Announcements = engine.AnnouncementsFunc(func(c *engine.Call, prompt string) []string { return []string{"sound:" + prompt} })
			})
			said := &heard{}
			h.m.opts.Announcer = said
			ag := h.agents(1, fake.Behaviour{})
			bob := h.ext("bob", "290", fake.Behaviour{})
			h.load(h.queue("q1", "801", RingAll, 1))
			if s := h.live("q1").Members[0].State; s != AgentAvailable {
				t.Fatalf("a1 is %s before", s)
			}
			ctx := context.Background()
			switch way {
			case "transfer of the called agent":
				bob.Dial("201")
				h.settle()
				if !ag[0].Answer() {
					t.Fatal("the agent's phone did not ring")
				}
				h.settle()
				if err := h.eng.Transfer(ctx, "c1", "bob", "*63"); err != nil {
					t.Fatalf("transfer: %v", err)
				}
			case "transfer of the agent who dialled":
				ag[0].Dial("290")
				h.settle()
				if !bob.Answer() {
					t.Fatal("Bob's phone did not ring")
				}
				h.settle()
				if err := h.eng.Transfer(ctx, "c1", "bob", "*63"); err != nil {
					t.Fatalf("transfer: %v", err)
				}
			case "divert":
				ag[0].Dial("290")
				h.settle()
				if err := h.eng.Divert(ctx, "c1", "*63", "bob"); err != nil {
					t.Fatalf("divert: %v", err)
				}
			}
			h.advance(3 * time.Second)
			if s := h.live("q1").Members[0].State; s != AgentAvailable {
				t.Errorf("a1 is %s, want available", s)
			}
			said.mu.Lock()
			for _, p := range said.list {
				if p == PromptAgentLoggedOut || p == PromptAgentLoggedIn {
					t.Errorf("heard %v", said.list)
				}
			}
			said.mu.Unlock()
			if !strings.Contains(strings.Join(h.ast.Actions(), "\n"), "sound:"+engine.PromptNotFromThisCall) {
				t.Errorf("the caller did not hear that this is not possible from this call: %v", h.ast.Actions())
			}
			h.advance(10 * time.Second)
			if rec := h.rec("c1"); rec.EndedAt.IsZero() {
				t.Error("the call goes on")
			}
		})
	}
}
