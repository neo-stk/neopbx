package forwarding_test

import (
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/forwarding"
)

// A call that may be the emergency service calling back rings Alice's desk
// phone and wakes her app whatever her status or her exceptions say, and
// takes her no-answer rule after the ring time. The same call an hour
// later, and a colleague's call, follow the status as ever.
func TestAnEmergencyCallBackRingsEveryDeviceWhateverTheStatusSays(t *testing.T) {
	bob := to("extension", "bob")
	for name, set := range map[string]func(*forwarding.State){
		"do not disturb": func(st *forwarding.State) {
			st.Status = forwarding.DND
			profile(st, forwarding.DND, func(p *forwarding.Profile) { p.Forward.NoAnswer.External = bob })
		},
		"a status that rings no device": func(st *forwarding.State) {
			st.Status = forwarding.Custom1
			profile(st, forwarding.Custom1, func(p *forwarding.Profile) {
				p.RingDevices, p.Push = false, false
				p.Forward.NoAnswer.External = bob
			})
		},
		"an exception for every caller": func(st *forwarding.State) {
			st.Exceptions = []forwarding.Exception{{ID: 1, Destination: *bob}}
			profile(st, forwarding.Available, func(p *forwarding.Profile) { p.Forward.NoAnswer.External = bob })
		},
	} {
		t.Run(name, func(t *testing.T) {
			h := newHarness(t)
			app := h.device(h.alice, "a-app", fake.Behaviour{})
			app.SetOnline(false)
			h.wakeable["a-app"] = true
			h.state("alice", set)
			callIn := func() {
				h.carrier.CallIn("03023125001", asterisk.Party{Number: "04066969123"}, nil)
				h.settle()
			}
			woken := func() int {
				t.Helper()
				live, err := h.eng.Calls(t.Context())
				if err != nil || len(live) != 1 {
					t.Fatalf("live %+v %v", live, err)
				}
				return len(live[0].WakeDevices)
			}
			// Without an emergency call the status decides
			callIn()
			if h.a1.Ringing() || woken() != 0 || !h.b1.Ringing() {
				t.Fatalf("before any emergency call: alice rings %v, bob %v", h.a1.Ringing(), h.b1.Ringing())
			}
			h.b1.HangUp()
			h.settle()

			h.carrier.SetNumber("112", fake.Behaviour{AnswerAfter: time.Second})
			h.d1.Dial("112")
			h.advance(5 * time.Second)
			h.d1.HangUp()
			h.advance(10 * time.Minute)

			callIn()
			if !h.a1.Ringing() || woken() != 1 || h.b1.Ringing() {
				t.Fatalf("the call-back: alice rings %v, %d woken, bob rings %v", h.a1.Ringing(), woken(), h.b1.Ringing())
			}
			h.advance(29 * time.Second)
			if !h.a1.Ringing() {
				t.Error("alice's phone stopped before her ring time")
			}
			h.advance(2 * time.Second)
			if h.a1.Ringing() || !h.b1.Ringing() {
				t.Errorf("after the ring time: alice rings %v, bob %v, want the no-answer rule", h.a1.Ringing(), h.b1.Ringing())
			}
			h.b1.HangUp()
			h.settle()

			// None of her devices can ring: a status that rings none takes
			// its no-answer rule, any other the rule for that (none here)
			h.a1.SetOnline(false)
			h.wakeable["a-app"] = false
			callIn()
			if name != "an exception for every caller" && !h.b1.Ringing() {
				t.Error("with no device to ring the call-back did not take the no-answer rule")
			}
			h.b1.HangUp()
			h.carrier.HangUp()
			h.settle()
			h.a1.SetOnline(true)
			h.wakeable["a-app"] = true

			h.advance(51 * time.Minute)
			callIn()
			if h.a1.Ringing() || !h.b1.Ringing() {
				t.Errorf("61 minutes later: alice rings %v, bob %v", h.a1.Ringing(), h.b1.Ringing())
			}
			h.b1.HangUp()
			h.assertClean()
		})
	}
}

// Within the hour a colleague's call still follows do not disturb: only an
// outside call may be the emergency service.
func TestWithinTheHourAColleagueStillMeetsDoNotDisturb(t *testing.T) {
	h := newHarness(t)
	h.state("alice", func(st *forwarding.State) { st.Status = forwarding.DND })
	h.carrier.SetNumber("112", fake.Behaviour{AnswerAfter: time.Second})
	h.d1.Dial("112")
	h.advance(5 * time.Second)
	h.d1.HangUp()
	h.advance(time.Minute)
	h.c1.Dial("201")
	h.settle()
	if h.a1.Ringing() {
		t.Error("a colleague rings through do not disturb")
	}
	h.c1.HangUp()
	h.assertClean()
}

// Alice is on a call and her status takes no second one: the call-back
// rings her phone all the same.
func TestAnEmergencyCallBackIsCallWaitingWhateverTheStatusSays(t *testing.T) {
	h := newHarness(t)
	h.state("alice", func(st *forwarding.State) {
		profile(st, forwarding.Available, func(p *forwarding.Profile) { p.AcceptMultipleCalls = false })
	})
	h.device(h.alice, "a2", fake.Behaviour{})
	h.carrier.SetNumber("112", fake.Behaviour{AnswerAfter: time.Second})
	h.d1.Dial("112")
	h.advance(5 * time.Second)
	h.d1.HangUp()
	h.settle()
	h.a1.Dial("202")
	h.settle()
	h.b1.Answer()
	h.settle()
	h.carrier.CallIn("03023125001", asterisk.Party{Number: "04066969123"}, nil)
	h.settle()
	live, _ := h.eng.Calls(t.Context())
	rings := false
	for _, c := range live {
		rings = rings || c.Direction == engine.DirectionInbound && len(c.Ringing) > 0
	}
	if !rings {
		t.Errorf("the call-back does not ring Alice during a call: %+v", live)
	}
	h.carrier.HangUp()
	h.settle()
	h.b1.HangUp()
	h.settle()
	h.assertClean()
}
