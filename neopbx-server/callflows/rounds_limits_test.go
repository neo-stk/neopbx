package callflows

import (
	"testing"
	"time"
)

// A flow that texts the caller and puts the call through, and comes back
// to the text (after a short announcement) each time the other side hangs up first, sends no more texts
// on that call than its limit allows: the count goes on over the flow's
// entries, so the visit limit does not multiply it.
func TestAFlowThatComesBackSendsNoMoreTextsThanItsLimit(t *testing.T) {
	d := newFlow().node("start", TypeStart, StartConfig{}).
		node("sms", TypeSendSMS, SendSMSConfig{To: "{{caller.number}}", Text: "We call you back"}).
		node("sales", TypeTransfer, TransferConfig{Target: "destination", Destination: toBob()}).
		node("bye", TypeDisconnect, bye()).
		node("again", TypePlay, PlayConfig{Prompts: prompt("ivr.welcome")}).
		edge("start", "next", "sms").edge("sms", "sent", "sales").edge("sms", "failed", "bye").
		edge("sales", "after_call", "again").edge("again", "next", "sms").Document
	d.Limits.MaxMails = 2
	var h *harness
	m := &fakeMessages{}
	within(t, 20*time.Second, func() {
		h = newHarness(t, d)
		h.rt.Messages = m
		h.callIn()
		for rounds := 0; rounds < 3*MaxVisits && h.trunk.Calls() > 0; rounds++ {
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
	h.rt.Wait()
	m.mu.Lock()
	sent := len(m.texts)
	m.mu.Unlock()
	if sent != 2 {
		t.Errorf("%d texts on one call, the limit is 2", sent)
	}
	if h.trunk.Calls() != 0 {
		t.Error("the call goes on")
	}
	h.clean()
}
