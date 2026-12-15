package engine

import (
	"fmt"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
)

// What the dial plan reads as an emergency number is placed as one before
// any rule can refuse or rewrite it (P152, P153), after every outside line
// an outbound rule for the caller takes off: 0, 9, 8, a two-digit 99, two
// digits of any value, three after a 9, and a 9 that the rule would
// replace with an area code or a carrier code. With no such rule, or with
// another department's, only the plan's own forms. The emergency trunk
// gets the bare number, the record is an emergency call, also for an
// extension that may call internal numbers only. Fake Asterisk and the
// fake trunk, with the plan's emergency number 112.
func TestAnEmergencyNumberAfterAnOutsideLinePrefixIsAnEmergencyCall(t *testing.T) {
	rule := func(prefix string, strip int, prepend, dept string) OutboundRule {
		return OutboundRule{ID: "rx", Prefix: prefix, StripDigits: strip, Prepend: prepend, DepartmentID: dept, TrunkIDs: []string{"1"}}
	}
	for _, tc := range []struct {
		name     string
		rule     *OutboundRule
		dialled  []string
		ordinary []string
	}{
		{name: "0", rule: &OutboundRule{Prefix: "0", StripDigits: 1}, dialled: []string{"0112", "00112"}},
		{name: "9", rule: &OutboundRule{Prefix: "9", StripDigits: 1}, dialled: []string{"9112", "90112", "9+49112", "9112#", "9112,,5"}},
		{name: "8", rule: &OutboundRule{Prefix: "8", StripDigits: 1}, dialled: []string{"8112", "80049112"}},
		{name: "99", rule: &OutboundRule{Prefix: "99", StripDigits: 2}, dialled: []string{"99112", "990112"}},
		{name: "two digits", rule: &OutboundRule{StripDigits: 2}, dialled: []string{"12112", "#31#47112"}},
		{name: "three after 9", rule: &OutboundRule{Prefix: "9", StripDigits: 4}, dialled: []string{"9000112", "9123110"}},
		{name: "9 to an area code", rule: &OutboundRule{Prefix: "9", StripDigits: 1, Prepend: "030"}, dialled: []string{"9112"}},
		{name: "9 to a carrier code", rule: &OutboundRule{Prefix: "9", StripDigits: 1, Prepend: "01013"}, dialled: []string{"9110"}},
		{name: "own department", rule: &OutboundRule{StripDigits: 2, DepartmentID: "d1"}, dialled: []string{"12112"}},
		{name: "another department", rule: &OutboundRule{StripDigits: 2, DepartmentID: "d2"}, dialled: []string{"112"}, ordinary: []string{"12112"}},
		{name: "none", dialled: []string{"112", "0112"}, ordinary: []string{"9112", "8112"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			harness := func() *helpLineHarness {
				s := newHelpLineHarness(t, "DE", func(r *Routing) {
					r.AreaCode = "30"
					if tc.rule != nil {
						r.Outbound = append([]OutboundRule{rule(tc.rule.Prefix, tc.rule.StripDigits, tc.rule.Prepend, tc.rule.DepartmentID)}, r.Outbound...)
					}
				})
				u := s.alice
				u.OutboundCalls, u.DepartmentID = OutboundInternal, "d1"
				s.dir.AddExtension(u)
				return s
			}
			for _, dialled := range tc.dialled {
				s := harness()
				s.carrier.SetNumber("112", fake.Behaviour{AnswerAfter: time.Second})
				s.carrier.SetNumber("110", fake.Behaviour{AnswerAfter: time.Second})
				s.a1.Dial(dialled)
				s.advance(2 * time.Second)
				dials := s.carrier.Dials()
				s.a1.HangUp()
				s.settle()
				rec := s.call("c1")
				if len(dials) != 1 || (dials[0].Number != "112" && dials[0].Number != "110") || !rec.Emergency || rec.Direction != DirectionEmergency {
					t.Errorf("dialled %s: trunk %+v, emergency %v, direction %s", dialled, dials, rec.Emergency, rec.Direction)
				}
			}
			for _, dialled := range tc.ordinary {
				s := harness()
				s.a1.Dial(dialled)
				s.advance(2 * time.Second)
				s.a1.HangUp()
				s.settle()
				if rec := s.call("c1"); rec.Emergency {
					t.Errorf("dialled %s: an emergency call", dialled)
				}
			}
		})
	}
}

// A pick-up code that starts like an emergency form after an outside line
// never takes it: with a pick-up code #3 and an outside-line 9, #31#9112
// is an emergency call.
func TestAPickupCodeNeverTakesAnEmergencyNumberAfterAnOutsideLine(t *testing.T) {
	r := &Routing{
		Plan:      germany(t),
		Trunks:    map[string]Trunk{"1": {ID: "1", Name: "Carrier A", Enabled: true, Outbound: true, MainNumber: "+493023125000"}},
		Outbound:  []OutboundRule{{ID: "r9", Prefix: "9", StripDigits: 1, TrunkIDs: []string{"1"}}},
		Emergency: EmergencyRoute{TrunkID: "1", CallerID: "+493023125000"},
	}
	h := newHarness(t, func(c *Config) {
		c.Routing = StaticRouting{R: r}
		c.Pickup.Code = "#3"
	})
	a1 := h.device(h.user("alice", "201", "Alice"), "a1", fake.Behaviour{})
	carrier := h.ast.AddPhone("trk-1", asterisk.Party{}, fake.Behaviour{AnswerAfter: time.Second})
	a1.Dial("#31#9112")
	h.advance(2 * time.Second)
	if rec := h.call("c1"); !rec.Emergency || !a1.TalksTo(carrier) || len(carrier.Dials()) != 1 || carrier.Dials()[0].Number != "112" {
		t.Fatalf("record %+v, carrier %v", rec, carrier.Dials())
	}
	a1.HangUp()
	h.settle()
	h.assertClean()
}

// A dial code never takes an emergency number after an outside line: with
// a code *9 that takes digits and an outbound rule that takes an outside
// line *9 off, *9112 and *9112# are emergency calls, and *9202 still runs
// the code.
func TestADialCodeNeverTakesAnEmergencyNumberAfterAnOutsideLine(t *testing.T) {
	r := &Routing{
		Plan:      germany(t),
		Trunks:    map[string]Trunk{"1": {ID: "1", Name: "Carrier A", Enabled: true, Outbound: true, MainNumber: "+493023125000"}},
		Outbound:  []OutboundRule{{ID: "r9", Prefix: "*9", StripDigits: 2, TrunkIDs: []string{"1"}}},
		Emergency: EmergencyRoute{TrunkID: "1", CallerID: "+493023125000"},
	}
	ran := 0
	var got FeatureCall
	features := NewDialCodes(StaticDialCodes{{Code: "*9", Feature: "test.with_arg"}})
	features.Handle("test.with_arg", true, func(c *Call, fc FeatureCall) Application {
		got = fc
		return endNow{&ran}
	})
	h := newHarness(t, func(c *Config) {
		c.Routing = StaticRouting{R: r}
		c.DialCodes = features
	})
	a1 := h.device(h.user("alice", "201", "Alice"), "a1", fake.Behaviour{})
	carrier := h.ast.AddPhone("trk-1", asterisk.Party{}, fake.Behaviour{AnswerAfter: time.Second})
	for i, dialled := range []string{"*9112", "*9112#"} {
		a1.Dial(dialled)
		h.advance(2 * time.Second)
		if rec := h.call(fmt.Sprintf("c%d", i+1)); !rec.Emergency || ran != 0 || len(carrier.Dials()) != i+1 || carrier.Dials()[i].Number != "112" {
			t.Fatalf("%s: record %+v, the code ran %d times, carrier %v", dialled, rec, ran, carrier.Dials())
		}
		a1.HangUp()
		h.settle()
	}
	a1.Dial("*9202")
	h.settle()
	if ran != 1 || got.Arg != "202" {
		t.Fatalf("*9202: ran %d, got %+v", ran, got)
	}
	h.assertClean()
}
