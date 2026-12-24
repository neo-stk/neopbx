package engine

import (
	"context"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/astconf"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
)

// A hidden call goes out as the line's provider takes it (P161 (2)). Carrier
// A reads P-Asserted-Identity (send_pai), carrier B P-Preferred-Identity.
// A P-Preferred-Identity line keeps the real number in that header only
// where its template says the provider hides on Privacy: id; one whose
// template says nothing sends an anonymous From and no such header, as
// before (P161a (1)).
func TestAHiddenCallGoesOutAsTheLinesProviderTakesIt(t *testing.T) {
	for _, tc := range []struct {
		name              string
		trunk             string
		mode              string
		onPrivacy         bool // the template says the provider hides on Privacy: id
		wantPres          string
		wantFrom          string // the caller number the line gets in From
		wantPPI           bool
		wantPrivacyHeader bool // the engine adds Privacy: id itself
	}{
		// Asterisk writes the anonymous From and, with send_pai, Privacy: id
		{"anonymous From, P-Asserted-Identity", "1", HideAnonymousFrom, false, "prohib", "+493023125001", false, false},
		{"anonymous From, P-Asserted-Identity, template says Privacy", "1", HideAnonymousFrom, true, "prohib", "+493023125001", false, false},
		// The template says nothing about hiding: no identity header at all
		{"anonymous From, P-Preferred-Identity, template silent", "2", HideAnonymousFrom, false, "prohib", "04066969000", false, false},
		// The template says Privacy: id: the engine keeps P-Preferred-Identity and adds Privacy: id
		{"anonymous From, P-Preferred-Identity, template says Privacy", "2", HideAnonymousFrom, true, "prohib", "04066969000", true, true},
		// The real number stays in From; the engine adds Privacy: id
		{"privacy only, P-Asserted-Identity", "1", HidePrivacy, true, "allowed", "+493023125001", false, true},
		{"privacy only, P-Preferred-Identity", "2", HidePrivacy, true, "allowed", "04066969000", true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newRoutingHarness(t, func(r *Routing) {
				r.Outbound = []OutboundRule{{ID: "r1", TrunkIDs: []string{tc.trunk}}}
				tr := r.Trunks[tc.trunk]
				tr.HideMode, tr.HidesOnPrivacy = tc.mode, tc.onPrivacy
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
			// The mark that keeps the rest of the call hidden (#2936)
			wantMark := "1"
			if tc.mode == HidePrivacy {
				wantMark = astconf.NumberHiddenPrivacy
			}
			if got := d.Variables[astconf.NumberHiddenVar]; got != wantMark {
				t.Errorf("mark %q, want %q", got, wantMark)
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

// A hidden call that a line's first server cannot take stays hidden on every
// further leg: the one to the line's second server and the one to the next
// line, each marked as its own provider hides a number (#2936).
func TestAHiddenCallIsMarkedOnEveryLineItTries(t *testing.T) {
	h, second := newSecondHarness(t, nil, func(r *Routing) {
		tr := r.Trunks["2"]
		tr.HideMode = HidePrivacy
		r.Trunks["2"] = tr
	})
	h.carrierA.SetNumber("+494066969503", fake.Behaviour{FailCause: asterisk.CauseCongestion})
	second.SetNumber("+494066969503", fake.Behaviour{FailCause: asterisk.CauseCongestion})
	h.a1.Dial("#31#04066969503")
	h.advance(2 * time.Second)
	for _, tc := range []struct {
		name  string
		dials []fake.Dialled
		want  string
	}{
		{"first server", h.carrierA.Dials(), "1"},
		{"second server", second.Dials(), "1"},
		{"next line", h.carrierB.Dials(), astconf.NumberHiddenPrivacy},
	} {
		if len(tc.dials) != 1 {
			t.Fatalf("%s: dials %+v", tc.name, tc.dials)
		}
		if got := tc.dials[0].Variables[astconf.NumberHiddenVar]; got != tc.want {
			t.Errorf("%s: mark %q, want %q", tc.name, got, tc.want)
		}
	}
	h.a1.HangUp()
	h.settle()
	h.assertClean()
}

// A shown call and an emergency call on a line that hides on Privacy: id
// carry no Privacy header and show the number; a P-Preferred-Identity line
// keeps that header (#1947 review, mutant A4c).
func TestAShownOrEmergencyCallOnAPrivacyLineCarriesNoPrivacyHeader(t *testing.T) {
	for _, mode := range []string{HidePrivacy, HideAnonymousFrom} {
		for _, dial := range []string{"04066969123", "112", "#31#112"} {
			t.Run(mode+" "+dial, func(t *testing.T) {
				h := newRoutingHarness(t, func(r *Routing) {
					for id, tr := range r.Trunks {
						tr.HideMode, tr.HidesOnPrivacy = mode, true
						r.Trunks[id] = tr
					}
				})
				h.a1.Dial(dial)
				h.advance(time.Second)
				dials := append(h.carrierA.Dials(), h.carrierB.Dials()...)
				if len(dials) == 0 {
					t.Fatal("nothing was dialled")
				}
				for _, d := range dials {
					if got, ok := d.Variables["PJSIP_HEADER(add,Privacy)"]; ok {
						t.Errorf("%s: Privacy header %q on a call that shows the number", d.Number, got)
					}
					if got := d.Variables["CALLERID(pres)"]; got != "allowed" {
						t.Errorf("%s: presentation %q, want allowed", d.Number, got)
					}
					if got, ok := d.Variables[astconf.NumberHiddenVar]; ok {
						t.Errorf("%s: a call that shows the number is marked %q", d.Number, got)
					}
				}
				h.a1.HangUp()
				h.settle()
				h.assertClean()
			})
		}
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

// A hidden call on a rule whose lines cannot hide goes on to a later rule
// that matches, and the decision names the rule it passed and why each of
// its lines was skipped (P161a (2)). A call that shows the number takes the
// first rule and passes none.
func TestAHiddenCallPassesARuleWhoseLinesCannotHide(t *testing.T) {
	h := newRoutingHarness(t, func(r *Routing) {
		r.Outbound = []OutboundRule{{ID: "cheap", TrunkIDs: []string{"1"}}, {ID: "backup", TrunkIDs: []string{"2"}}}
		tr := r.Trunks["1"]
		tr.HideMode = HideNone
		r.Trunks["1"] = tr
	})
	ctx := context.Background()
	d, err := Decide(ctx, h.dir, h.r, h.alice, Device{ID: "a1"}, "#31#04066969123", false)
	if err != nil || d.Kind != DecideOutbound || d.RuleID != "backup" || len(d.Trunks) != 1 || d.Trunks[0].TrunkID != "2" {
		t.Fatalf("hidden: %+v %v", d, err)
	}
	if len(d.PassedRules) != 1 || d.PassedRules[0].RuleID != "cheap" || len(d.PassedRules[0].Trunks) != 1 ||
		d.PassedRules[0].Trunks[0].TrunkID != "1" || d.PassedRules[0].Trunks[0].Skipped != SkipCannotHide {
		t.Errorf("passed rules %+v, want cheap with line 1 skipped as cannot_hide", d.PassedRules)
	}
	shown, err := Decide(ctx, h.dir, h.r, h.alice, Device{ID: "a1"}, "04066969123", false)
	if err != nil || shown.RuleID != "cheap" || len(shown.PassedRules) != 0 {
		t.Errorf("shown: %+v %v", shown, err)
	}
	// With no later line, the decision names the first rule and says why
	h2 := newRoutingHarness(t, func(r *Routing) {
		r.Outbound = []OutboundRule{{ID: "cheap", TrunkIDs: []string{"1"}}}
		tr := r.Trunks["1"]
		tr.HideMode = HideNone
		r.Trunks["1"] = tr
	})
	none, err := Decide(ctx, h2.dir, h2.r, h2.alice, Device{ID: "a1"}, "#31#04066969123", false)
	if err != nil || none.Kind != DecideCannotHide || none.RuleID != "cheap" || len(none.PassedRules) != 0 {
		t.Errorf("no line can hide: %+v %v", none, err)
	}
}
