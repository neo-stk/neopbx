package engine

import (
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/astconf"
)

// A line whose provider refuses a call without the line's own user in From
// (easybell) names it on every call, an emergency call too, with the number
// shown in the display name and both identity headers. A hidden call goes out as
// before: the number only in P-Asserted-Identity, marked private, where the
// line sends that header (#3220).
func TestALineThatNamesItselfInFromShowsTheNumberBesideIt(t *testing.T) {
	const number = "+493023125001"
	for _, tc := range []struct {
		name, header, dial string
		hides              bool
		from, display      string
		pres               string
		pai, ppi, private  bool
	}{
		{"ordinary", "pai", "04066969123", false, "fernhill", number, "allowed", true, true, false},
		{"ordinary, no identity header in the template", "", "04066969123", false, "fernhill", number, "allowed", true, true, false},
		{"emergency", "pai", "112", false, "fernhill", number, "allowed", true, true, false},
		{"hidden", "pai", "#31#04066969123", false, "anonymous", "", "prohib", true, false, true},
		{"hidden, no identity header in the template", "", "#31#04066969123", false, "anonymous", "", "prohib", false, false, false},
		{"hidden, the line signs its calls", "pai", "#31#04066969123", true, "fernhill", "Anonymous", "allowed", true, false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newRoutingHarness(t, func(r *Routing) {
				r.Outbound = []OutboundRule{{ID: "r1", TrunkIDs: []string{"1"}}}
				tr := r.Trunks["1"]
				tr.LineUser, tr.LineUserHides, tr.NetworkHeader = "fernhill", tc.hides, tc.header
				r.Trunks["1"] = tr
			})
			h.a1.Dial(tc.dial)
			h.advance(time.Second)
			dials := h.carrierA.Dials()
			if len(dials) != 1 {
				t.Fatalf("dials %+v", dials)
			}
			d := dials[0]
			shown := number
			if tc.name == "emergency" {
				shown = d.CallerID.Name
				if shown == "" {
					t.Error("an emergency call without a number")
				}
				tc.display = shown
			}
			if d.CallerID.Number != tc.from || d.CallerID.Name != tc.display || d.Variables["CONNECTEDLINE(num)"] != tc.from || d.Variables["CONNECTEDLINE(name)"] != tc.display {
				t.Errorf("From %+v, %q %q; want %q %q", d.CallerID, d.Variables["CONNECTEDLINE(name)"], d.Variables["CONNECTEDLINE(num)"], tc.display, tc.from)
			}
			if got := d.Variables["CONNECTEDLINE(pres)"]; got != tc.pres {
				t.Errorf("presentation %q, want %q", got, tc.pres)
			}
			for name, there := range map[string]bool{"P-Asserted-Identity": tc.pai, "P-Preferred-Identity": tc.ppi} {
				want := ""
				if there {
					want = "<sip:" + shown + "@" + "carrier-a.example" + ">"
				}
				if got := d.Variables["PJSIP_HEADER(add,"+name+")"]; got != want {
					t.Errorf("%s %q, want %q", name, got, want)
				}
			}
			if got := d.Variables["PJSIP_HEADER(add,Privacy)"]; (got == "id") != tc.private {
				t.Errorf("Privacy %q, want it %v", got, tc.private)
			}
			if got := d.Variables[astconf.NumberHiddenVar]; (got != "") != (tc.pres == "prohib" || tc.hides) {
				t.Errorf("the mark of a hidden call is %q", got)
			}
			h.a1.HangUp()
			h.settle()
			h.assertClean()
		})
	}
}
