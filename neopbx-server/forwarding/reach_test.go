package forwarding_test

import (
	"testing"
	"time"

	"github.com/neo-stk/neopbx/neopbx-server/asterisk"
	"github.com/neo-stk/neopbx/neopbx-server/engine"
	"github.com/neo-stk/neopbx/neopbx-server/forwarding"
)

// A forward saved before multi-company mode was switched on, or to an
// extension that moved to another company since, ends like a refused
// forward at call time (#368). Dave is in d2; the rest in d1.
func TestAForwardNeverCrossesCompanies(t *testing.T) {
	for _, multi := range []bool{false, true} {
		h := newHarness(t, func(r *engine.Routing) {
			r.MultiCompany = multi
			r.Departments = map[engine.Ref]string{
				{Kind: engine.DestinationExtension, ID: "alice"}: "d1",
				{Kind: engine.DestinationExtension, ID: "bob"}:   "d1",
				{Kind: engine.DestinationExtension, ID: "carol"}: "d1",
				{Kind: engine.DestinationExtension, ID: "dave"}:  "d2",
			}
			r.DepartmentKinds = map[engine.DestinationKind]bool{engine.DestinationExtension: true}
		})
		h.state("alice", func(st *forwarding.State) {
			profile(st, forwarding.Available, func(p *forwarding.Profile) {
				p.NoAnswerSeconds = 5
				p.Forward.NoAnswer.Internal = to("extension", "dave")
				p.Forward.NoAnswer.External = to("extension", "dave")
			})
		})
		// From a colleague and from outside on Alice's DID.
		h.c1.Dial("201")
		h.carrier.CallIn("03023125001", asterisk.Party{Number: "04066969123"}, nil)
		h.advance(5 * time.Second)
		if h.d1.Ringing() == multi {
			t.Fatalf("multi-company %v: Dave of another company rings %v", multi, h.d1.Ringing())
		}
		if multi {
			for _, id := range []string{"c1", "c2"} {
				rec := h.call(id)
				if got := segments(rec); got != "ring:alice:no_answer forward:alice:"+engine.ForwardRefused {
					t.Errorf("%s: segments %s", id, got)
				}
				if rec.Outcome != engine.OutcomeNoAnswer {
					t.Errorf("%s: outcome %s", id, rec.Outcome)
				}
			}
		} else {
			h.c1.HangUp()
			h.carrier.HangUp()
		}
		h.assertClean()
	}
}
