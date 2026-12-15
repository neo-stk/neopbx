package engine

import (
	"context"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
)

// The trunk's call limit counts legs (#1236, #1237). Carrier A is trunk
// 1 and the emergency trunk; the numbers are the test plan's.

func setCallLimit(h *routingHarness, limit int) {
	tr := h.r.Trunks["1"]
	tr.CallLimit = limit
	h.r.Trunks["1"] = tr
}

func dialsTo(h *routingHarness, n string) int {
	count := 0
	for _, d := range h.carrierA.Dials() {
		if d.Number == n {
			count++
		}
	}
	return count
}

// Alice holds a call from outside and rings a colleague's outside number
// on the same trunk, at exactly its limit of two: joining them ends the
// ringing call, whose leg frees the channel the first call's new leg
// takes, so the transfer goes through and the number is dialled again.
func TestARingingTransferAtExactlyTheLimitGoesThrough(t *testing.T) {
	h := newRoutingHarness(t, func(r *Routing) { r.Outbound[0].TrunkIDs = []string{"1"} })
	h.carrierA.CallIn("03023125001", asterisk.Party{Number: "04066969123"}, nil)
	h.settle()
	h.a1.Answer()
	h.settle()
	h.a1.Hold()
	h.carrierA.SetNumber("+493023125022", fake.Behaviour{})
	h.a1.Dial("03023125022")
	h.settle()
	setCallLimit(h, 2)
	if err := h.eng.JoinCalls(context.Background(), "c1", "c2", "alice"); err != nil {
		t.Fatalf("join at the limit: %v", err)
	}
	h.advance(2 * time.Second)
	if n := dialsTo(h, "+493023125022"); n != 2 {
		t.Fatalf("the number was dialled %d times, want again for the first call: %+v", n, h.carrierA.Dials())
	}
}

// The same with the ringing call to 112 at a full trunk (limit 1), the
// only trunk: an emergency number is never held back by a trunk's limit,
// so the join places 112 again for the first call.
func TestARingingTransferToAnEmergencyNumberGoesOutAtAFullTrunk(t *testing.T) {
	h := newRoutingHarness(t, func(r *Routing) {
		delete(r.Trunks, "2")
		r.Outbound[0].TrunkIDs = []string{"1"}
	})
	h.carrierA.CallIn("03023125001", asterisk.Party{Number: "04066969123"}, nil)
	h.settle()
	h.a1.Answer()
	h.settle()
	h.a1.Hold()
	h.carrierA.SetNumber("112", fake.Behaviour{})
	h.a1.Dial("112")
	h.settle()
	setCallLimit(h, 1)
	if err := h.eng.JoinCalls(context.Background(), "c1", "c2", "alice"); err != nil {
		t.Fatalf("join to 112 at a full trunk: %v", err)
	}
	h.advance(2 * time.Second)
	if n := dialsTo(h, "112"); n != 2 {
		t.Fatalf("112 was dialled %d times, want again for the first call: %+v", n, h.carrierA.Dials())
	}
}

// A department's share of a trunk counts that department's legs only:
// with a share of one for Alice's department d1, a call of department d2
// on the trunk leaves room for Alice's outside call.
func TestADepartmentsShareCountsItsOwnLegs(t *testing.T) {
	h := newRoutingHarness(t, func(r *Routing) {
		r.Outbound[0].TrunkIDs = []string{"1"}
		tr := r.Trunks["1"]
		tr.Departments = map[string]int{"d1": 1, "d2": 0}
		r.Trunks["1"] = tr
	})
	carol := Extension{ID: "carol", Number: "203", Name: "Carol", DepartmentID: "d2"}
	h.dir.AddExtension(carol)
	c1 := h.device(carol, "c1", fake.Behaviour{})
	h.carrierA.SetNumber("+493023125022", fake.Behaviour{AnswerAfter: time.Second})
	h.carrierA.SetNumber("+493023125023", fake.Behaviour{AnswerAfter: time.Second})
	c1.Dial("03023125022")
	h.advance(2 * time.Second)
	h.a1.Dial("03023125023")
	h.advance(2 * time.Second)
	if n := dialsTo(h, "+493023125023"); n != 1 {
		t.Fatalf("Alice's call did not go out beside d2's: %+v", h.carrierA.Dials())
	}
}
