package forwarding_test

import (
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/forwarding"
)

// While a line's first server is down, a person's mobile rings over its second
// one, and a call forward to an outside number goes out over it.
func TestTheMobileAndAForwardUseTheLinesSecondServer(t *testing.T) {
	for _, forward := range []bool{false, true} {
		h := newHarness(t, func(r *engine.Routing) {
			tr := r.Trunks["1"]
			tr.Second = true
			r.Trunks["1"] = tr
		})
		h.cfg.TrunkDown = func(id string) bool { return id == "1" }
		h.restart()
		second := h.ast.AddPhone("trk-1"+engine.SecondServerSuffix, asterisk.Party{}, fake.Behaviour{AnswerAfter: 2 * time.Second})
		h.state("alice", func(st *forwarding.State) {
			if forward {
				callForward(st, "all", to(forwarding.KindExternal, mobileAlice))
				return
			}
			st.MobileNumber = mobileAlice
			profile(st, forwarding.Available, func(p *forwarding.Profile) { p.RingMobile = true })
		})
		h.c1.Dial("201")
		h.advance(3 * time.Second)
		if len(h.carrier.Dials()) != 0 || !h.c1.TalksTo(second) {
			t.Errorf("forward %v: the first server has %d dials, the call over the second is up: %v", forward, len(h.carrier.Dials()), h.c1.TalksTo(second))
		}
		h.c1.HangUp()
		h.settle()
	}
}

// Somebody who talks on their mobile is busy for a second call when their
// status takes one call at a time.
func TestATalkOnTheMobileIsBusy(t *testing.T) {
	h := newHarness(t)
	h.state("alice", func(st *forwarding.State) {
		st.MobileNumber = mobileAlice
		profile(st, forwarding.Available, func(p *forwarding.Profile) {
			p.RingMobile, p.AcceptMultipleCalls = true, false
			p.Forward.Busy.Internal = to("extension", "dave")
		})
	})
	h.carrier.SetNumber(mobileAlice, fake.Behaviour{AnswerAfter: 2 * time.Second})
	h.c1.Dial("201")
	h.advance(time.Second)
	// The mobile only rings: no call of hers yet
	h.b1.Dial("201")
	h.settle()
	if h.d1.Ringing() {
		t.Fatal("busy while the mobile only rings")
	}
	h.b1.HangUp()
	h.advance(2 * time.Second)
	if !h.c1.TalksTo(h.carrier) {
		t.Fatal("the mobile did not take the call")
	}
	h.b1.Dial("201")
	h.settle()
	if !h.d1.Ringing() || h.a1.Ringing() {
		t.Fatalf("dave rings %v, alice's desk phone rings %v; want the rule for busy", h.d1.Ringing(), h.a1.Ringing())
	}
	h.b1.HangUp()
	h.c1.HangUp()
	h.settle()
}
