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
