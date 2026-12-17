package queues

import (
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/forwarding"
	"github.com/neodeskapp/neopbx/neopbx-server/numbering"
)

const mobileA1 = "+493023125090"

// mobileHarness is a harness with a trunk, whose agent a1's status rings
// their mobile, and the queue's offers asking forwarding for it (#313).
func mobileHarness(t *testing.T) (*harness, *fake.Phone, *forwarding.MemorySource) {
	t.Helper()
	plan, err := numbering.Get("DE")
	if err != nil {
		t.Fatal(err)
	}
	routing := &engine.Routing{
		Plan: plan,
		Trunks: map[string]engine.Trunk{"1": {ID: "1", Name: "Carrier", Enabled: true, Inbound: true, Outbound: true,
			MainNumber: "+493023125000", Numbers: []string{"+493023125000"}, Domain: "carrier.example",
			NetworkHeader: "pai", CallerIDFormat: numbering.FormatE164, DialFormat: numbering.FormatE164,
			InboundFormat: numbering.FormatNational, InboundSource: "request_uri"}},
		Outbound:  []engine.OutboundRule{{ID: "r1", TrunkIDs: []string{"1"}}},
		Emergency: engine.EmergencyRoute{TrunkID: "1", CallerID: "+493023125000"},
	}
	h := newHarness(t, func(c *engine.Config) { c.Routing = engine.StaticRouting{R: routing} })
	carrier := h.ast.AddPhone("trk-1", asterisk.Party{}, fake.Behaviour{})
	src := forwarding.NewMemorySource()
	st := forwarding.DefaultState("a1")
	st.MobileNumber = mobileA1
	p := forwarding.DefaultProfile(forwarding.Available)
	p.RingMobile = true
	st.Profiles = map[forwarding.Status]forwarding.Profile{forwarding.Available: p}
	src.Set(st)
	h.m.SetMobile(forwarding.QueueMobile(src))
	return h, carrier, src
}

// The mobile rings with the agent's desk phone. A mailbox that answers
// and presses nothing takes nothing: the leg goes, the caller never hears
// it and is offered to the next agent. Pressing 1 takes the call: the desk
// phone stops, the agent counts as busy and the answer is counted.
func TestAQueueRingsTheAgentsMobileWhichTakesTheCallWithOne(t *testing.T) {
	t.Run("answered without the key", func(t *testing.T) {
		h, carrier, _ := mobileHarness(t)
		h.m.opts.Announcer = &heard{}
		h.agents(2, fake.Behaviour{})
		k := h.callers(1)
		h.load(h.queue("q1", "801", Hunt, 2, func(q *Queue) { q.RingMobiles, q.Ring = true, 20*time.Second }))
		carrier.SetNumber(mobileA1, fake.Behaviour{AnswerAfter: 2 * time.Second})
		k[0].Dial("801")
		h.advance(3 * time.Second)
		if !h.ast.Did("originate c1-2 PJSIP/" + mobileA1 + "@trk-1") {
			t.Fatalf("the mobile was not dialled: %v", h.ast.Actions())
		}
		if k[0].TalksTo(carrier) {
			t.Fatal("the caller was connected to the mobile without the key")
		}
		h.advance(10 * time.Second)
		if carrier.Calls() != 0 {
			t.Fatal("the mobile leg stayed after the confirmation time")
		}
		if got := h.ringing(); len(got) != 1 || got[0] != "a1" {
			t.Fatalf("rings %v while the offer to a1 lasts, want a1", got)
		}
		h.advance(10 * time.Second)
		if got := h.ringing(); len(got) != 1 || got[0] != "a2" {
			t.Fatalf("rings %v after the offer to a1, want a2", got)
		}
		if l := h.live("q1"); l.Waiting != 1 || l.Counters.Answered != 0 {
			t.Fatalf("live %+v", l.LiveSummary)
		}
		k[0].HangUp()
		h.settle()
		h.assertClean()
	})
	t.Run("answered with the key", func(t *testing.T) {
		h, carrier, _ := mobileHarness(t)
		h.m.opts.Announcer = &heard{}
		ag := h.agents(1, fake.Behaviour{})
		k := h.callers(1)
		h.load(h.queue("q1", "801", Hunt, 1, func(q *Queue) { q.RingMobiles, q.Ring, q.WrapUp = true, 20*time.Second, 5*time.Second }))
		carrier.SetNumber(mobileA1, fake.Behaviour{AnswerAfter: 2 * time.Second, DTMF: "1", DTMFAfter: time.Second})
		k[0].Dial("801")
		h.advance(4 * time.Second)
		if !k[0].TalksTo(carrier) {
			t.Fatal("pressing 1 did not connect the mobile")
		}
		if ag[0].Ringing() {
			t.Fatal("the desk phone still rings after the mobile took the call")
		}
		l := h.live("q1")
		if l.Counters.Answered != 1 || l.Members[0].State != AgentBusy {
			t.Fatalf("live %+v, agent %s", l.Counters, l.Members[0].State)
		}
		k[0].HangUp()
		h.settle()
		if s := h.live("q1").Members[0].State; s != AgentWrapUp {
			t.Fatalf("after the call the agent is %s, want wrap_up", s)
		}
		h.assertClean()
	})
	t.Run("the desk phone answers", func(t *testing.T) {
		h, carrier, _ := mobileHarness(t)
		h.m.opts.Announcer = &heard{}
		ag := h.agents(1, fake.Behaviour{})
		k := h.callers(1)
		h.load(h.queue("q1", "801", Hunt, 1, func(q *Queue) { q.RingMobiles = true }))
		k[0].Dial("801")
		h.advance(2 * time.Second)
		if carrier.Calls() != 1 {
			t.Fatalf("the mobile has %d calls, want it ringing", carrier.Calls())
		}
		ag[0].Answer()
		h.settle()
		if carrier.Calls() != 0 || !k[0].TalksTo(ag[0]) {
			t.Fatal("the mobile still rings after the desk phone answered")
		}
		k[0].HangUp()
		h.settle()
		h.assertClean()
	})
	t.Run("a queue that does not ring mobiles", func(t *testing.T) {
		h, carrier, _ := mobileHarness(t)
		h.agents(1, fake.Behaviour{})
		k := h.callers(1)
		h.load(h.queue("q1", "801", Hunt, 1))
		k[0].Dial("801")
		h.advance(2 * time.Second)
		if carrier.Calls() != 0 {
			t.Fatal("the mobile rang for a queue that rings none")
		}
		k[0].HangUp()
		h.settle()
		h.assertClean()
	})
}
