package engine

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
)

// Click to call meets the same limits as a dialled call (#461).
func TestClickToCallMeetsTheCallLimits(t *testing.T) {
	g := &testGuard{maxCalls: 1}
	h := newRoutingHarness(t, func(r *Routing) { r.Guard = g })
	h.carrierA.SetNumber("+494066969100", fake.Behaviour{})
	h.a1.Dial("040 66969100")
	h.advance(time.Second)
	if _, err := h.eng.MakeCall(context.Background(), CallRequest{ExtensionID: "alice", DeviceID: "a2", Number: "040 66969101"}); err != nil {
		t.Fatal(err)
	}
	h.settle()
	h.a2.Answer()
	h.settle()
	if rec := h.call("c2"); rec.Outcome != OutcomeLimited {
		t.Fatalf("click to call over the limit: %+v", rec)
	}
	if d := h.carrierA.Dials(); len(d) != 1 {
		t.Fatalf("dials %+v", d)
	}
	if rec := h.call("c1"); rec.OutsideFor != "alice" || rec.OutsideNumber != "+494066969100" {
		t.Fatalf("the dialled call counts for %q %q", rec.OutsideFor, rec.OutsideNumber)
	}
	h.a1.HangUp()
	h.assertClean()
}

// A blind transfer to an outside number counts for the person who
// transfers: refused when their minutes are spent, else theirs.
func TestATransferOutsideMeetsTheCallLimitsOfWhoTransfers(t *testing.T) {
	g := &testGuard{spent: map[string]bool{"+494066969999": true}}
	h := newRoutingHarness(t, func(r *Routing) { r.Guard = g })
	h.b1.Dial("201")
	h.settle()
	h.a1.Answer()
	h.settle()
	if err := h.eng.Transfer(context.Background(), "c1", "alice", "040 66969999"); !errors.Is(err, ErrTransferRefused) {
		t.Fatalf("a transfer to a spent number: %v", err)
	}
	if !h.b1.TalksTo(h.a1) {
		t.Fatal("the refused transfer broke the call")
	}
	if err := h.eng.Transfer(context.Background(), "c1", "alice", "040 66969123"); err != nil {
		t.Fatal(err)
	}
	h.advance(2 * time.Second)
	if d := h.carrierA.Dials(); len(d) != 1 || d[0].Number != "+494066969123" {
		t.Fatalf("dials %+v", d)
	}
	h.carrierA.Answer()
	h.settle()
	if rec := h.call("c1"); !slices.Equal(legsFor(rec), []string{"alice"}) || rec.Legs[len(rec.Legs)-1].OutsideNumber != "+494066969123" {
		t.Fatalf("the transfer counts for %v, legs %+v", legsFor(rec), rec.Legs)
	}
	h.b1.HangUp()
	h.assertClean()
}

// Every path counts against the same limit: a forward out that rings
// for Alice (here an application that dials her mobile through DialTrunk)
// holds her one outside call, so her own dialled call is refused.
func TestEveryPathCountsAgainstTheSameLimit(t *testing.T) {
	g := &testGuard{maxCalls: 1}
	dests := NewDestinations(30 * time.Second)
	dests.Register("mobile", ResolverFunc(func(c *Call, ref Ref) (Application, error) {
		r, _ := c.Routing()
		d, err := Decide(context.Background(), c.Directory(), r, Extension{ID: "alice", DepartmentID: "d1"}, Device{}, "040 66969100", false)
		if err != nil {
			return nil, err
		}
		return newOutboundDial(d, false), nil
	}))
	h := newRoutingHarness(t, func(r *Routing) {
		r.Guard = g
		d := r.DIDs["+493023125002"]
		d.Destination = Ref{Kind: "mobile", ID: "alice"}
		r.DIDs[d.Number] = d
	})
	h.stopEngine()
	h.cfg.Destinations, h.cfg.Route = dests, nil
	h.startEngine()
	h.carrierA.SetNumber("+494066969100", fake.Behaviour{})
	h.carrierA.CallIn("03023125002", asterisk.Party{Number: "04066969201"}, nil)
	h.settle()
	if rec := h.call("c1"); rec.OutsideFor != "alice" {
		t.Fatalf("the forward counts for %q", rec.OutsideFor)
	}
	h.a1.Dial("040 66969101")
	h.settle()
	if rec := h.call("c2"); rec.Outcome != OutcomeLimited {
		t.Fatalf("Alice's own call while her forward is out: %+v", rec)
	}
	h.carrierA.HangUp()
	h.assertClean()
}

// A call over a bridge to another phone system dials an internal number
// there, no number of the phone network: the call limits leave it alone.
func TestABridgeCallIsNoOutsideCall(t *testing.T) {
	g := &testGuard{maxCalls: 1, spent: map[string]bool{"301": true, "302": true}}
	h := newRoutingHarness(t, withBridge(), func(r *Routing) { r.Guard = g })
	other := h.ast.AddPhone("trk-b7", asterisk.Party{}, fake.Behaviour{})
	h.a1.Dial("8301")
	h.settle()
	h.a2.Dial("8302")
	h.settle()
	if d := other.Dials(); len(d) != 2 {
		t.Fatalf("the other server got %+v", d)
	}
	if rec := h.call("c1"); rec.OutsideFor != "" {
		t.Fatalf("a bridge call counts for %q", rec.OutsideFor)
	}
	h.a1.HangUp()
	h.a2.HangUp()
	h.assertClean()
}

// An outside call that Alice hands to Bob's desk phone stays an outside
// call: the trunk leg is still up, so it keeps counting for her and ends
// at its longest duration.
func TestAnOutsideCallTransferredToADeskPhoneStaysAnOutsideCall(t *testing.T) {
	g := &testGuard{max: 90 * time.Second}
	h := newRoutingHarness(t, func(r *Routing) { r.Guard = g })
	h.a1.Dial("040 66969123")
	h.advance(2 * time.Second)
	if err := h.eng.Transfer(context.Background(), "c1", "alice", "202"); err != nil {
		t.Fatal(err)
	}
	h.settle()
	h.b1.Answer()
	h.settle()
	if rec := h.call("c1"); rec.OutsideFor != "alice" || rec.OutsideNumber != "+494066969123" {
		t.Fatalf("the transferred call counts for %q %q", rec.OutsideFor, rec.OutsideNumber)
	}
	h.advance(100 * time.Second)
	rec := h.call("c1")
	if rec.EndedAt.IsZero() || rec.Segments[len(rec.Segments)-1].Result != SegmentMaxDuration {
		t.Fatalf("the transferred outside call outlived its longest duration: %+v", rec.Segments)
	}
	h.assertClean()
}
