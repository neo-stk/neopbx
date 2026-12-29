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
func mobileHarness(t *testing.T, change ...func(*engine.Routing, *engine.Config)) (*harness, *fake.Phone, *forwarding.MemorySource) {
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
	h := newHarness(t, func(c *engine.Config) {
		for _, fn := range change {
			fn(routing, c)
		}
		c.Routing = engine.StaticRouting{R: routing}
	})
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

// An agent whose status has push off and rings their mobile, and whose only
// device is a sleeping phone app: the mobile rings alone, once per offer
// and for the offer's whole ring time, never again after each short pause
// (it is an outside call that costs money).
func TestTheMobileRingsAloneForAnAgentWhoseAppIsKeptAsleep(t *testing.T) {
	sleeps := func(id string) bool { return id == "da1" }
	setup := func(t *testing.T, b fake.Behaviour, agents int, change ...func(*engine.Routing, *engine.Config)) (*harness, *fake.Phone, []*fake.Phone, *fake.Phone) {
		h, carrier, _ := mobileHarness(t, append([]func(*engine.Routing, *engine.Config){func(_ *engine.Routing, c *engine.Config) {
			c.Wakeable = sleeps
			c.PushOff = func(id string) bool { return id == "a1" }
		}}, change...)...)
		h.m.opts.Announcer = &heard{}
		ag := h.agents(agents, fake.Behaviour{})
		ag[0].SetOnline(false)
		carrier.SetNumber(mobileA1, b)
		k := h.callers(1)
		h.load(h.queue("q1", "801", Hunt, agents, func(q *Queue) { q.RingMobiles, q.Ring = true, 20*time.Second }))
		k[0].Dial("801")
		h.settle()
		return h, carrier, ag, k[0]
	}
	end := func(h *harness, caller *fake.Phone) {
		caller.HangUp()
		h.advance(time.Minute)
		h.assertClean()
	}
	t.Run("rings its whole time, then again with the next offer", func(t *testing.T) {
		h, carrier, _, caller := setup(t, fake.Behaviour{}, 1)
		for s := 0; s < 19; s++ {
			h.advance(time.Second)
			if carrier.Calls() != 1 || len(carrier.Dials()) != 1 {
				t.Fatalf("after %d s: %d calls up, %d dialled, want one", s+1, carrier.Calls(), len(carrier.Dials()))
			}
		}
		if s := h.live("q1").Members[0].State; s != AgentRinging {
			t.Errorf("the agent is %s, want ringing", s)
		}
		h.advance(2 * time.Second)
		if carrier.Calls() != 0 {
			t.Error("the mobile rings on after the offer")
		}
		if c := h.counters("q1"); c.Missed != 1 {
			t.Errorf("%d missed offers, want 1", c.Missed)
		}
		h.advance(15 * time.Second)
		if n := len(carrier.Dials()); n != 2 {
			t.Errorf("%d outside calls for two offers", n)
		}
		end(h, caller)
	})
	t.Run("a second caller waits, and the mobile stops with the first", func(t *testing.T) {
		h, carrier, _, caller := setup(t, fake.Behaviour{}, 1)
		second := h.ext("k2", "3002", fake.Behaviour{})
		second.Dial("801")
		h.advance(5 * time.Second)
		if n := len(carrier.Dials()); n != 1 {
			t.Errorf("%d outside calls while the mobile rings, want 1", n)
		}
		second.HangUp()
		h.settle()
		if carrier.Calls() != 1 {
			t.Error("the mobile stopped with a caller it did not ring for")
		}
		caller.HangUp()
		h.settle()
		if carrier.Calls() != 0 {
			t.Error("the mobile rings on after the caller hung up")
		}
		end(h, caller)
	})
	t.Run("takes the call with the key", func(t *testing.T) {
		h, carrier, _, caller := setup(t, fake.Behaviour{AnswerAfter: 2 * time.Second, DTMF: "1", DTMFAfter: time.Second}, 1)
		h.advance(4 * time.Second)
		if !caller.TalksTo(carrier) || h.counters("q1").Answered != 1 {
			t.Error("pressing 1 did not connect the mobile")
		}
		end(h, caller)
	})
	for name, b := range map[string]fake.Behaviour{
		"declines":                  {FailCause: 21},
		"a mailbox answers, no key": {AnswerAfter: time.Second},
		"busy":                      {Busy: true},
	} {
		t.Run(name+": the next agent rings at once and the mobile not again", func(t *testing.T) {
			h, carrier, ag, caller := setup(t, b, 2)
			h.advance(12 * time.Second)
			if !ag[1].Ringing() {
				t.Error("the caller waits for a mobile that is out of it")
			}
			h.advance(6 * time.Second)
			if n := len(carrier.Dials()); n != 1 {
				t.Errorf("%d outside calls within one offer's ring time", n)
			}
			end(h, caller)
		})
		t.Run(name+": the only agent", func(t *testing.T) {
			h, carrier, _, caller := setup(t, b, 1)
			h.advance(19 * time.Second)
			if n := len(carrier.Dials()); n != 1 {
				t.Errorf("%d outside calls within one offer's ring time", n)
			}
			h.advance(5 * time.Second)
			if n := len(carrier.Dials()); n != 2 {
				t.Errorf("%d outside calls after the next offer, want 2", n)
			}
			end(h, caller)
		})
	}
	t.Run("an agent whose desk phone is unplugged gets no outside call", func(t *testing.T) {
		h, carrier, _, caller := setup(t, fake.Behaviour{}, 1, func(_ *engine.Routing, c *engine.Config) {
			c.Wakeable = func(string) bool { return false }
		})
		h.advance(5 * time.Second)
		if n := len(carrier.Dials()); n != 0 {
			t.Errorf("%d outside calls", n)
		}
		end(h, caller)
	})
	t.Run("the call limits hold, and are asked once per offer", func(t *testing.T) {
		g := &countingGuard{}
		h, carrier, _, caller := setup(t, fake.Behaviour{}, 1, func(r *engine.Routing, _ *engine.Config) { r.Guard = g })
		h.advance(19 * time.Second)
		if n := len(carrier.Dials()); n != 0 || g.asked != 1 {
			t.Errorf("%d outside calls, the limit asked %d times, want none and once", n, g.asked)
		}
		end(h, caller)
	})
}

// countingGuard refuses every outside call and counts how often it is asked.
type countingGuard struct{ asked int }

func (g *countingGuard) CountryAllowed(engine.Extension, string) bool { return true }
func (g *countingGuard) Admit(engine.Extension, string, []engine.LiveOutside) string {
	g.asked++
	return engine.GuardTooManyCalls
}
func (g *countingGuard) OutsideEnded(string, string, engine.LiveOutside)    {}
func (g *countingGuard) MaxDuration(engine.Extension) time.Duration         { return 0 }
func (g *countingGuard) MaxInternalDuration(engine.Extension) time.Duration { return 0 }

// The mobile a queue rings shows the queue's caller where the line allows it
// (#3188), and rings with our number when the provider refuses that.
func TestTheMobileOfAQueueShowsTheCaller(t *testing.T) {
	for _, refused := range []bool{false, true} {
		h, carrier, _ := mobileHarness(t, func(r *engine.Routing, _ *engine.Config) {
			tr := r.Trunks["1"]
			tr.ForeignNumbers = true
			r.Trunks["1"], r.ForwardedCaller = tr, true
			r.DIDs = map[string]engine.DID{"+493023125000": {Number: "+493023125000", TrunkID: "1", Destination: engine.Ref{Kind: Kind, ID: "q1"}}}
		})
		h.m.opts.Announcer = &heard{}
		fwd := h.ast.AddPhone("fwd-1", asterisk.Party{}, fake.Behaviour{})
		if refused {
			fwd.SetNumber(mobileA1, fake.Behaviour{FailCause: asterisk.CauseRejected, FailSIP: 403})
		}
		h.agents(1, fake.Behaviour{})
		h.load(h.queue("q1", "801", Hunt, 1, func(q *Queue) { q.RingMobiles = true }))
		carrier.CallIn("03023125000", asterisk.Party{Number: "04066969123"}, nil)
		h.advance(2 * time.Second)
		shown, own := fwd.Dials(), carrier.Dials()
		if len(shown) != 1 || shown[0].Variables["CONNECTEDLINE(num)"] != "+494066969123" ||
			shown[0].Variables["PJSIP_HEADER(add,P-Asserted-Identity)"] != "<sip:+493023125000@carrier.example>" {
			t.Fatalf("refused %v: calls that show the caller %+v", refused, shown)
		}
		if refused != (len(own) == 1) || refused && own[0].Variables["CONNECTEDLINE(num)"] != "+493023125000" {
			t.Errorf("refused %v: calls with our number %+v", refused, own)
		}
	}
}

// The provider's server of the first line sends nothing back: the agent's mobile rings over
// the next line after seconds, within the same offer (#3390).
func TestTheMobileOfAQueueGoesOnFromAServerThatSaysNothing(t *testing.T) {
	for name, refused := range map[string]bool{"at once": false, "once it refused the caller's number": true} {
		t.Run(name, func(t *testing.T) { mobileGoesOn(t, refused) })
	}
}

func mobileGoesOn(t *testing.T, refused bool) {
	h, carrier, _ := mobileHarness(t, func(r *engine.Routing, _ *engine.Config) {
		first := r.Trunks["1"]
		first.ForeignNumbers = refused
		r.Trunks["1"], r.ForwardedCaller = first, refused
		r.DIDs = map[string]engine.DID{"+493023125000": {Number: "+493023125000", TrunkID: "1", Destination: engine.Ref{Kind: Kind, ID: "q1"}}}
		second := r.Trunks["1"]
		second.ID, second.Name = "2", "Second"
		third := second
		third.ID, third.Name = "3", "Third"
		r.Trunks["2"], r.Trunks["3"] = second, third
		r.Outbound[0].TrunkIDs = []string{"1", "2", "3"}
	})
	second := h.ast.AddPhone("trk-2", asterisk.Party{}, fake.Behaviour{})
	third := h.ast.AddPhone("trk-3", asterisk.Party{}, fake.Behaviour{})
	carrier.SetNumber(mobileA1, fake.Behaviour{Unreachable: true})
	h.m.opts.Announcer = &heard{}
	h.agents(1, fake.Behaviour{})
	h.load(h.queue("q1", "801", Hunt, 1, func(q *Queue) { q.RingMobiles, q.Ring = true, 20*time.Second }))
	h.ast.AddPhone("fwd-1", asterisk.Party{}, fake.Behaviour{FailCause: asterisk.CauseRejected, FailSIP: 403})
	carrier.CallIn("03023125000", asterisk.Party{Number: "04066969123"}, nil)
	h.advance(5 * time.Second)
	if own, b := len(carrier.Dials()), len(second.Dials()); own != 1 || b != 1 || !second.Ringing() {
		t.Errorf("line 1 was dialled %d times with its own number, line 2 %d times and rings: %v", own, b, second.Ringing())
	}
	if n := len(third.Dials()); n != 0 {
		t.Errorf("line 3 was dialled %d times while line 2 rings", n)
	}
}

// The mobile rings over the line's second server while the first is down, and
// the call log has the agent as who answered, with the line and the number.
func TestAnAgentsMobileRingsOverTheSecondServerAndTheCallIsTheirs(t *testing.T) {
	h, carrier, _ := mobileHarness(t, func(r *engine.Routing, c *engine.Config) {
		tr := r.Trunks["1"]
		tr.Second = true
		r.Trunks["1"] = tr
		c.TrunkDown = func(id string) bool { return id == "1" }
	})
	second := h.ast.AddPhone("trk-1"+engine.SecondServerSuffix, asterisk.Party{}, fake.Behaviour{AnswerAfter: 2 * time.Second, DTMF: "1", DTMFAfter: time.Second})
	h.m.opts.Announcer = &heard{}
	h.agents(1, fake.Behaviour{})
	k := h.callers(1)
	h.load(h.queue("q1", "801", Hunt, 1, func(q *Queue) { q.RingMobiles, q.Ring = true, 20*time.Second }))
	k[0].Dial("801")
	h.advance(2500 * time.Millisecond)
	if by := h.rec("c1").AnsweredBy; by != nil {
		t.Errorf("answered by %+v before the agent took the call", by)
	}
	h.advance(2 * time.Second)
	if len(carrier.Dials()) != 0 || !k[0].TalksTo(second) {
		t.Fatalf("the first server has %d dials, the call over the second is up: %v", len(carrier.Dials()), k[0].TalksTo(second))
	}
	k[0].HangUp()
	h.settle()
	if by := h.rec("c1").AnsweredBy; by == nil || by.ExtensionID != "a1" || by.TrunkID != "1" || by.Number != mobileA1 {
		t.Errorf("answered by %+v, want a1 over line 1", by)
	}
	h.assertClean()
}
