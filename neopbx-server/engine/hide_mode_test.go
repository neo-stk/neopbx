package engine

import (
	"context"
	"testing"
	"time"
)

// A hidden call goes out as the line's provider takes it (P161 (2)). Carrier
// A reads P-Asserted-Identity (send_pai), carrier B P-Preferred-Identity.
func TestAHiddenCallGoesOutAsTheLinesProviderTakesIt(t *testing.T) {
	for _, tc := range []struct {
		name              string
		trunk             string
		mode              string
		wantPres          string
		wantFrom          string // the caller number the line gets in From
		wantPPI           bool
		wantPrivacyHeader bool // the engine adds Privacy: id itself
	}{
		// Asterisk writes the anonymous From and, with send_pai, Privacy: id
		{"anonymous From, P-Asserted-Identity", "1", HideAnonymousFrom, "prohib", "+493023125001", false, false},
		// The engine keeps P-Preferred-Identity with the real number and adds Privacy: id
		{"anonymous From, P-Preferred-Identity", "2", HideAnonymousFrom, "prohib", "04066969000", true, true},
		// The real number stays in From; the engine adds Privacy: id
		{"privacy only, P-Asserted-Identity", "1", HidePrivacy, "allowed", "+493023125001", false, true},
		{"privacy only, P-Preferred-Identity", "2", HidePrivacy, "allowed", "04066969000", true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newRoutingHarness(t, func(r *Routing) {
				r.Outbound = []OutboundRule{{ID: "r1", TrunkIDs: []string{tc.trunk}}}
				tr := r.Trunks[tc.trunk]
				tr.HideMode = tc.mode
				r.Trunks[tc.trunk] = tr
			})
			h.a1.Dial("#31#04066969123")
			h.advance(time.Second)
			dials := append(h.carrierA.Dials(), h.carrierB.Dials()...)
			if len(dials) != 1 {
				t.Fatalf("dials %+v", dials)
			}
			d := dials[0]
			if got := d.Variables["CALLERID(pres)"]; got != tc.wantPres {
				t.Errorf("presentation %q, want %q", got, tc.wantPres)
			}
			if tc.wantPres == "allowed" && d.CallerID.Number != tc.wantFrom {
				t.Errorf("From number %q, want the real %q", d.CallerID.Number, tc.wantFrom)
			}
			ppi, hasPPI := d.Variables["PJSIP_HEADER(add,P-Preferred-Identity)"]
			if hasPPI != tc.wantPPI || hasPPI && ppi == "" {
				t.Errorf("P-Preferred-Identity %q (present %v), want present %v", ppi, hasPPI, tc.wantPPI)
			}
			if got, ok := d.Variables["PJSIP_HEADER(add,Privacy)"]; ok != tc.wantPrivacyHeader || ok && got != "id" {
				t.Errorf("Privacy header %q (present %v), want present %v", got, ok, tc.wantPrivacyHeader)
			}
			h.a1.HangUp()
			h.settle()
			if rec := h.call("c1"); !rec.Anonymous || rec.CallerIDPresented != "anonymous" {
				t.Errorf("record %+v", rec)
			}
			h.assertClean()
		})
	}
}

// A line whose provider has no way to hide a number is not used for a
// hidden call: the next line of the rule takes it, or, when none can, the
// call is refused and its record says why. A call that shows the number
// still uses the line, and an emergency call always goes out.
func TestALineThatCannotHideIsNotUsedForAHiddenCall(t *testing.T) {
	cannot := func(r *Routing) {
		tr := r.Trunks["1"]
		tr.HideMode = HideNone
		r.Trunks["1"] = tr
	}
	t.Run("the next line takes it", func(t *testing.T) {
		h := newRoutingHarness(t, cannot)
		h.a1.Dial("#31#04066969123")
		h.advance(time.Second)
		if len(h.carrierA.Dials()) != 0 || len(h.carrierB.Dials()) != 1 {
			t.Fatalf("carrier A %+v, carrier B %+v", h.carrierA.Dials(), h.carrierB.Dials())
		}
		h.a1.HangUp()
		h.settle()
		h.assertClean()
	})
	t.Run("no line can: refused with the reason", func(t *testing.T) {
		h := newRoutingHarness(t, cannot, func(r *Routing) {
			r.Outbound = []OutboundRule{{ID: "r1", TrunkIDs: []string{"1"}}}
		})
		d, err := Decide(context.Background(), h.dir, h.r, h.alice, Device{ID: "a1", ExtensionID: "alice"}, "#31#04066969123", false)
		if err != nil || d.Kind != DecideCannotHide || len(d.Trunks) != 1 || d.Trunks[0].Skipped != SkipCannotHide {
			t.Fatalf("decision %+v %v", d, err)
		}
		h.a1.Dial("#31#04066969123")
		h.advance(time.Second)
		if len(h.carrierA.Dials()) != 0 {
			t.Fatalf("the line that cannot hide was dialled: %+v", h.carrierA.Dials())
		}
		h.settle()
		if rec := h.call("c1"); rec.Outcome != OutcomeCannotHide {
			t.Errorf("record outcome %q, want %q", rec.Outcome, OutcomeCannotHide)
		}
		// Showing the number, the same line works.
		h.a1.Dial("04066969123")
		h.advance(time.Second)
		if len(h.carrierA.Dials()) != 1 {
			t.Fatalf("a shown call did not use the line: %+v", h.carrierA.Dials())
		}
		h.a1.HangUp()
		h.settle()
		h.assertClean()
	})
	t.Run("an emergency call goes out", func(t *testing.T) {
		h := newRoutingHarness(t, cannot, func(r *Routing) {
			r.Outbound = []OutboundRule{{ID: "r1", TrunkIDs: []string{"1"}}}
		})
		h.a1.Dial("#31#112")
		h.advance(time.Second)
		dials := h.carrierA.Dials()
		if len(dials) != 1 || dials[0].Number != "112" || dials[0].Variables["CALLERID(pres)"] != "allowed" {
			t.Fatalf("emergency call: %+v", dials)
		}
		h.a1.HangUp()
		h.settle()
		h.assertClean()
	})
}
