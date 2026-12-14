package callflows

import (
	"slices"
	"testing"
	"time"
)

// A transfer whose way after the call leads back to it (after a short
// announcement) puts the caller through again each time the other side
// hangs up first. Each way back is an entry, so at the visit limit the
// caller hears "not available" and the call ends, also when the other
// side keeps answering.
func TestATransferThatComesBackToItselfAfterTheCallEnds(t *testing.T) {
	d := newFlow().node("start", TypeStart, StartConfig{}).
		node("sales", TypeTransfer, TransferConfig{Target: "destination", Destination: toBob()}).
		node("again", TypePlay, PlayConfig{Prompts: prompt("ivr.welcome")}).
		edge("start", "next", "sales").edge("sales", "after_call", "again").edge("again", "next", "sales").Document
	var h *harness
	rounds := 0
	within(t, 20*time.Second, func() {
		h = newHarness(t, d)
		h.callIn()
		for rounds = 0; rounds < 3*MaxVisits && h.trunk.Calls() > 0; rounds++ {
			if !h.bob.Ringing() {
				h.advance(5 * time.Second)
				continue
			}
			h.bob.Answer()
			h.advance(time.Second)
			h.bob.HangUp()
			h.settle()
		}
		h.advance(10 * time.Second)
	})
	if h.trunk.Calls() != 0 {
		t.Fatalf("the call goes on after %d rounds", rounds)
	}
	if !slices.Contains(h.plays(), "1400") {
		t.Errorf("the caller did not hear that the service is not available: %v", h.plays())
	}
	if n, last := flowSegments(h); n != MaxVisits+1 || last.Result != ResultLoopLimit {
		t.Errorf("%d flow segments, the last %+v", n, last)
	}
	h.clean()
}
