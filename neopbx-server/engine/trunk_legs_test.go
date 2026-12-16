package engine

import (
	"context"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
)

// An inbound call that alice sends on to an outside number holds two legs
// on carrier A, and each counts against the trunk's call limit: with a
// limit of two, the next inbound call is busy. Before, the call counted
// once (#1236).
func TestEveryTrunkLegCountsAgainstTheTrunksLimit(t *testing.T) {
	h := newRoutingHarness(t)
	h.carrierA.CallIn("03023125001", asterisk.Party{Number: "04066969123"}, nil)
	h.settle()
	h.a1.Answer()
	h.settle()
	h.carrierA.SetNumber("+493023125020", fake.Behaviour{AnswerAfter: time.Second})
	if err := h.eng.Transfer(context.Background(), "c1", "alice", "030 23125020"); err != nil {
		t.Fatal(err)
	}
	h.advance(2 * time.Second)
	if dials := h.carrierA.Dials(); len(dials) != 1 || dials[0].Number != "+493023125020" {
		t.Fatalf("dials %+v", dials)
	}
	if st, _ := h.eng.TrunkStates(context.Background()); st["1"].Calls != 2 {
		t.Fatalf("trunk 1 counts %d legs, want 2", st["1"].Calls)
	}
	tr := h.r.Trunks["1"]
	tr.CallLimit = 2
	h.r.Trunks["1"] = tr
	h.carrierA.CallIn("03023125002", asterisk.Party{Number: "04066969124"}, nil)
	h.settle()
	if rec := h.call("c2"); rec.Outcome != OutcomeBusy {
		t.Fatalf("a call past the limit of two legs: %+v", rec)
	}
	if h.b1.Ringing() {
		t.Fatal("bob rings for a call past the trunk's limit")
	}
	h.carrierA.HangUp()
	h.settle()
	h.assertClean()
}

// A call that came in on carrier A and went out on carrier B counts on
// both trunks (#1236).
func TestACallOnTwoTrunksCountsOnBoth(t *testing.T) {
	h := newRoutingHarness(t, func(r *Routing) { r.Outbound[0].TrunkIDs = []string{"2"} })
	h.carrierA.CallIn("03023125001", asterisk.Party{Number: "04066969123"}, nil)
	h.settle()
	h.a1.Answer()
	h.settle()
	h.carrierB.SetNumber("030 23125021", fake.Behaviour{AnswerAfter: time.Second})
	if err := h.eng.Transfer(context.Background(), "c1", "alice", "030 23125021"); err != nil {
		t.Fatal(err)
	}
	h.advance(2 * time.Second)
	if dials := h.carrierB.Dials(); len(dials) != 1 {
		t.Fatalf("carrier B dials %+v", dials)
	}
	st, _ := h.eng.TrunkStates(context.Background())
	if st["1"].Calls != 1 || st["2"].Calls != 1 {
		t.Fatalf("trunk states %+v, want one leg on each", st)
	}
	h.carrierB.HangUp()
	h.settle()
	// The record keeps the line the call came in on (#280).
	if rec, ok := h.journal.Get("c1"); !ok || rec.TrunkID != "1" {
		t.Errorf("the record's trunk is %q, want the first line", rec.TrunkID)
	}
	h.assertClean()
}

// A call from a DID of department d2 holds that department's one share of
// carrier A. Alice holds it and calls an outside number that rings; when
// she joins the two, the first call could not go out (its department has
// no share left), so the transfer is refused before the ringing call
// ends, and alice keeps both calls (#1237).
func TestATransferThatNoTrunkWouldTakeKeepsTheRingingCall(t *testing.T) {
	h := newRoutingHarness(t, func(r *Routing) {
		r.Outbound[0].TrunkIDs = []string{"1"}
		r.DIDs["+493023125003"] = DID{Number: "+493023125003", TrunkID: "1", DepartmentID: "d2", Destination: Ref{Kind: DestinationExtension, ID: "alice"}}
	})
	h.carrierA.CallIn("03023125003", asterisk.Party{Number: "04066969123"}, nil)
	h.settle()
	h.a1.Answer()
	h.settle()
	if !h.a1.TalksTo(h.carrierA) {
		t.Fatal("the inbound call is not up")
	}
	h.a1.Hold()
	h.carrierA.SetNumber("+493023125022", fake.Behaviour{})
	h.a1.Dial("03023125022")
	h.settle()
	if dials := h.carrierA.Dials(); len(dials) != 1 {
		t.Fatalf("dials %+v", dials)
	}
	tr := h.r.Trunks["1"]
	tr.Departments = map[string]int{"d1": 5, "d2": 1}
	h.r.Trunks["1"] = tr
	if err := h.eng.JoinCalls(context.Background(), "c1", "c2", "alice"); err == nil {
		t.Fatal("the transfer was taken")
	}
	if h.a1.Calls() != 2 {
		t.Errorf("alice has %d calls, want both", h.a1.Calls())
	}
	live := h.liveCalls()
	if len(live) != 2 || live[1].ID != "c2" || live[1].State != CallRinging {
		t.Fatalf("live calls %+v", live)
	}
	if dials := h.carrierA.Dials(); len(dials) != 1 {
		t.Errorf("dials %+v", dials)
	}
	h.a1.HangUp()
	h.settle()
	h.a1.HangUp()
	h.settle()
	h.assertClean()
}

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
