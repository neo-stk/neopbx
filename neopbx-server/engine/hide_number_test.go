package engine

import (
	"context"
	"testing"
	"time"
)

// An extension that hides its number (#1873) hides it on every outside
// call; *31# shows it for one call. Calls inside the phone system and
// emergency calls always carry it, whatever the setting and the codes say.
func TestAnExtensionThatHidesItsNumberDecidesForOutsideCallsOnly(t *testing.T) {
	h := newRoutingHarness(t)
	dev := Device{ID: "a1", ExtensionID: "alice"}
	for _, c := range []struct {
		hide      bool
		dialled   string
		anonymous bool // the API's or the app's switch for this call
		kind      DecisionKind
		want      bool
	}{
		{false, "04066969123", false, DecideOutbound, false},
		{false, "#31#04066969123", false, DecideOutbound, true},
		{true, "04066969123", false, DecideOutbound, true},
		{true, "+494066969123", false, DecideOutbound, true},
		{true, "*31#04066969123", false, DecideOutbound, false},
		{true, "#31#04066969123", false, DecideOutbound, true},
		// The switch for one call still hides it after *31#
		{true, "*31#04066969123", true, DecideOutbound, true},
		{true, "202", false, DecideInternal, false},
		{true, "112", false, DecideEmergency, false},
		{true, "0112", false, DecideEmergency, false},
		{true, "*31#112", false, DecideEmergency, false},
		{true, "#31#110", false, DecideEmergency, false},
		{true, "112", true, DecideEmergency, false},
	} {
		u := h.alice
		u.HideNumber = c.hide
		d, err := DecideOwn(context.Background(), h.dir, h.r, u, dev, c.dialled, c.anonymous)
		if err != nil {
			t.Fatalf("%q: %v", c.dialled, err)
		}
		if d.Kind != c.kind || d.Anonymous != c.want {
			t.Errorf("hide=%v %q switch=%v: %s anonymous=%v, want %s anonymous=%v", c.hide, c.dialled, c.anonymous, d.Kind, d.Anonymous, c.kind, c.want)
		}
	}
}

func TestAnExtensionThatHidesItsNumberCallsOutWithItRestricted(t *testing.T) {
	h := newRoutingHarness(t)
	alice := h.alice
	alice.HideNumber = true
	h.dir.AddExtension(alice)
	h.a1.Dial("04066969123")
	h.advance(time.Second)
	dials := h.carrierA.Dials()
	if len(dials) != 1 || dials[0].Number != "+494066969123" || dials[0].Variables["CALLERID(pres)"] != "prohib" {
		t.Fatalf("carrier A got %+v", dials)
	}
	h.a1.HangUp()
	h.settle()
	if rec := h.call("c1"); !rec.Anonymous || rec.CallerIDPresented != "anonymous" {
		t.Fatalf("record %+v", rec)
	}
	// *31# shows it on the next call
	h.a1.Dial("*31#04066969124")
	h.advance(time.Second)
	dials = h.carrierA.Dials()
	if len(dials) != 2 || dials[1].Number != "+494066969124" || dials[1].Variables["CALLERID(pres)"] != "allowed" ||
		dials[1].CallerID.Number != "+493023125001" {
		t.Fatalf("carrier A got %+v", dials)
	}
	h.a1.HangUp()
	h.settle()
	if rec := h.call("c2"); rec.Anonymous {
		t.Fatalf("record %+v", rec)
	}
	h.assertClean()
}
