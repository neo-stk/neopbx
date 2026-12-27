package queues

import (
	"context"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
)

// An agent whose app is not back from the server's restart missed no call: the
// offer never rang, so it does not log them out (#3247).
func TestAnOfferThatWaitedForAnAppIsNoMissedCall(t *testing.T) {
	h := newHarness(t)
	agent := h.agents(1, fake.Behaviour{})[0]
	k := h.callers(1)
	h.load(h.queue("q1", "801", Hunt, 1, func(q *Queue) { q.MissedLogout = 1 }))
	agent.SetOnline(false)
	dev := agent.Endpoint()[len("PJSIP/"):]
	h.ast.Tell(asterisk.ContactStatusChange{Endpoint: asterisk.Endpoint{Tech: "PJSIP", Resource: dev},
		Contact: asterisk.Contact{URI: "sip:" + dev + "@203.0.113.10:5060", Status: asterisk.ContactUnreachable}})
	h.settle()
	if err := h.eng.KeepDevices(context.Background(), map[string]time.Duration{dev[len("dev-"):]: 28 * time.Second}); err != nil {
		t.Fatal(err)
	}
	k[0].Dial("801")
	h.advance(16 * time.Second)
	if l := h.live("q1"); l.Counters.Missed != 0 || l.Members[0].State == AgentLoggedOut {
		t.Errorf("missed %d, the agent is %s", l.Counters.Missed, l.Members[0].State)
	}
	agent.SetOnline(true)
	h.advance(5 * time.Second)
	if len(h.ringing()) != 1 {
		t.Error("the agent's app does not ring once it is back")
	}
	h.advance(16 * time.Second)
	if l := h.live("q1"); l.Counters.Missed != 1 || l.Members[0].State != AgentLoggedOut {
		t.Errorf("an offer that rang: missed %d, the agent is %s", l.Counters.Missed, l.Members[0].State)
	}
	k[0].HangUp()
	h.advance(20 * time.Second)
	h.assertClean()
}
