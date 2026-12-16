package engine

import (
	"fmt"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
	"github.com/neodeskapp/neopbx/neopbx-server/numbering"
)

// A blocked caller stays blocked in whatever form its number arrives:
// with anything after the number, with separators, and against a block
// written in national or international form (#1944). A number that is not
// blocked still rings.
func TestABlockedCallerStaysBlockedInAnyForm(t *testing.T) {
	h := newRoutingHarness(t, func(r *Routing) {
		r.Blocked = []Block{
			{Pattern: "+493023125100", Direction: "inbound"},
			{Pattern: "03023125200", Direction: "both"},
			{Pattern: "0049302312530*", Direction: "inbound"},
		}
	})
	callers := []string{
		"03023125100", "03023125100x5", "03023125100;foo=bar", "03023125100#", "030 23125100",
		"03023125100\xe2\x80", "03023125100\xff", "+493023125100x", "0049 30 23125100,,1",
		"030\t23125100", "0302312\r5100", "03023\n125100", "030\v23125100", "030\f23125100",
		"03023125200", "+493023125200",
		"03023125301", "030 23125 309p",
		// a separator before the plus (#1976)
		"(+493023125100)x5", "-+493023125100;x=1",
	}
	for i, caller := range callers {
		h.carrierA.CallIn("03023125001", asterisk.Party{Number: caller}, nil)
		h.settle()
		id := fmt.Sprintf("c%d", i+1)
		if rec := h.call(id); rec.Outcome != OutcomeBlocked || rec.Cause != asterisk.CauseRejected {
			t.Errorf("%q: %+v", caller, rec)
		}
	}
	if h.a1.Calls() != 0 || h.a2.Calls() != 0 {
		t.Fatal("a blocked caller rang a device")
	}
	h.carrierA.CallIn("03023125001", asterisk.Party{Number: "03023125101x"}, nil)
	h.settle()
	if !h.a1.Ringing() {
		t.Fatal("a caller that is not blocked does not ring")
	}
	h.carrierA.HangUp()
	h.assertClean()
}

// A block written in national form stops an outside call to that number.
func TestABlockInNationalFormStopsTheCallToIt(t *testing.T) {
	h := newRoutingHarness(t, func(r *Routing) {
		r.Blocked = []Block{{Pattern: "03023125200", Direction: "outbound"}}
	})
	h.a1.Dial("030 23125200")
	h.advance(time.Second)
	if rec := h.call("c1"); rec.Outcome != OutcomeBlocked {
		t.Fatalf("%+v", rec)
	}
	if dials := h.carrierA.Dials(); len(dials) != 0 {
		t.Fatalf("the blocked number was dialled: %+v", dials)
	}
	h.assertClean()
}

// A line that sends caller numbers in E.164 without the plus: the number
// at the start is read in that format, so the block holds there too.
func TestABlockedCallerStaysBlockedOnALineWithoutThePlus(t *testing.T) {
	h := newRoutingHarness(t, func(r *Routing) {
		r.Blocked = []Block{{Pattern: "+493023125100", Direction: "inbound"}}
		tr := r.Trunks["1"]
		tr.InboundFormat = numbering.FormatE164NoPlus
		r.Trunks["1"] = tr
	})
	h.carrierA.CallIn("03023125001", asterisk.Party{Number: "493023125100x5"}, nil)
	h.settle()
	if rec := h.call("c1"); rec.Outcome != OutcomeBlocked {
		t.Errorf("record %+v, want blocked", rec)
	}
	if h.a1.Calls() != 0 {
		t.Fatal("the blocked caller rang a device")
	}
	h.assertClean()
}

// Over a bridge, an outside caller the other server passed on stays
// blocked with something after the number, and an internal number of the
// other server is not read as a national number: extension 115 there is
// no short number +49115 here (#1944 review).
func TestABridgeCallerIsReadAsANumberOnlyWhenItIsOne(t *testing.T) {
	h := newRoutingHarness(t, withBridge(), func(r *Routing) {
		r.Blocked = []Block{{Pattern: "+49115", Direction: "inbound"}, {Pattern: "+493023125150", Direction: "inbound"}}
	})
	other := h.ast.AddPhone("trk-b7", asterisk.Party{}, fake.Behaviour{AnswerAfter: time.Second})
	other.CallIn("202", asterisk.Party{Number: "115"}, nil)
	h.settle()
	if !h.b1.Ringing() {
		t.Fatalf("the other server's extension 115 did not ring Bob: %+v", h.call("c1"))
	}
	other.HangUp()
	h.settle()
	other.CallIn("202", asterisk.Party{Number: "+493023125150x5"}, nil)
	h.settle()
	if rec := h.call("c2"); rec.Outcome != OutcomeBlocked {
		t.Errorf("the blocked outside caller over the bridge: %+v", rec)
	}
	h.assertClean()
}
