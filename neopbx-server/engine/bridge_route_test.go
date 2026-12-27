package engine

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
)

// newBridgeRouteHarness is a server whose rules name the bridge b7: r1
// tries carrier A, then the bridge; another server answers there.
func newBridgeRouteHarness(t *testing.T, routes []string, behaviour fake.Behaviour, change ...func(*Trunk)) (*routingHarness, *fake.Phone) {
	h := newRoutingHarness(t, withBridge(change...), func(r *Routing) {
		r.AreaCode = "30"
		r.Outbound = []OutboundRule{{ID: "r1", TrunkIDs: routes}}
	})
	return h, h.ast.AddPhone("trk-b7", asterisk.Party{}, behaviour)
}

// An outbound rule names a bridge (#443): when our line fails, the other
// server gets the number in E.164 and the extension's number, and its
// lines place the call.
func TestAnOutboundRuleSendsACallOverABridgeWhenOurLineFails(t *testing.T) {
	h, other := newBridgeRouteHarness(t, []string{"1", "b7"}, fake.Behaviour{AnswerAfter: time.Second})
	h.carrierA.SetBehaviour(fake.Behaviour{FailCause: asterisk.CauseCongestion})
	h.a1.Dial("04066969123")
	h.advance(3 * time.Second)
	dials := other.Dials()
	if len(dials) != 1 || dials[0].Number != "+494066969123" || dials[0].CallerID.Number != "201" ||
		dials[0].Variables["PJSIP_HEADER(add,"+BridgePathHeader+")"] != "srvhere" {
		t.Fatalf("the other server got %+v", dials)
	}
	if !h.a1.TalksTo(other) {
		t.Fatal("no audio across the bridge")
	}
	h.a1.HangUp()
	h.settle()
	if rec := h.call("c1"); rec.Direction != DirectionOutbound || rec.TrunkID != "b7" || rec.OutboundRuleID != "r1" ||
		rec.To.Number != "+494066969123" || rec.OutsideFor != "alice" || rec.Outcome != OutcomeAnswered {
		t.Fatalf("record %+v", rec)
	}
	h.assertClean()
}

// The other server that has no route or does not take the number is no
// answer about the number: our next line tries. A busy number is one. (Bob
// has no number of his own, so the rule's order stands.)
func TestARefusalOfTheOtherServerGoesOnToTheNextLine(t *testing.T) {
	for _, c := range []struct {
		cause asterisk.Cause
		next  bool
	}{{asterisk.CauseUnallocated, true}, {asterisk.CauseNoRoute, true}, {causeRoutingError, true}, {asterisk.CauseBusy, false}} {
		h, other := newBridgeRouteHarness(t, []string{"b7", "1"}, fake.Behaviour{FailCause: c.cause})
		h.b1.Dial("04066969123")
		h.advance(3 * time.Second)
		if len(other.Dials()) != 1 {
			t.Fatalf("cause %d: the bridge got %+v", c.cause, other.Dials())
		}
		if got := len(h.carrierA.Dials()) == 1; got != c.next {
			t.Errorf("cause %d: our line dialled %v, want %v", c.cause, got, c.next)
		}
		h.b1.HangUp()
		h.settle()
		h.assertClean()
	}
}

// No rule sends an emergency call or a help line over a bridge, whatever it
// strips or puts in front (#1827, #2524): not as the first route, nor when
// the bridge is the only one.
func TestNoRuleSendsAnEmergencyCallOrAHelpLineOverABridge(t *testing.T) {
	h := newRoutingHarness(t, withBridge(), func(r *Routing) {
		r.AreaCode = "30"
		r.DepartmentCountry = map[string]string{"d9": "FR"}
		r.Outbound = []OutboundRule{
			{ID: "r9", Prefix: "9", StripDigits: 1, TrunkIDs: []string{"b7", "1"}},
			{ID: "r5", Prefix: "5", StripDigits: 1, Prepend: "+", TrunkIDs: []string{"b7"}},
			{ID: "r6", Prefix: "61", MaxLength: 6, Prepend: "1", StripDigits: 1, TrunkIDs: []string{"b7"}},
			{ID: "r1", TrunkIDs: []string{"b7", "1"}},
		}
	})
	never := []string{"112", "110", "+112", "+49112", "+49110", "+33112", "+49116117", "+49116123", "+498001110111", "+333919"}
	for _, n := range []string{"112", "110", "0112", "+112", "9112", "9110", "116117", "+49116117", "9116117", "116123", "08001110111",
		"+498001110111", "549116117", "533112", "+333919", "00333919", "616117", "+49112", "+490112", "0049112", "00112", "00049112",
		"900112", "9+49112", "90049112", "#31#112", "*31#+49112", "112#", "112,5", "+49 (0) 112", "0116117", "0049116117", "+490116117",
		"90116117", "90049116117", "#31#116117", "116 117#", "+49 116 117", "+4908001110111", "908001110111"} {
		d := h.decide(t, h.alice, n)
		for _, c := range d.Trunks {
			if c.TrunkID == "b7" && c.Skipped == "" && (d.Kind == DecideEmergency || slices.Contains(never, c.Number)) {
				t.Errorf("%s would go over the bridge as %s", n, c.Number)
			}
		}
		if len(n) > 3 && strings.HasPrefix(n, "11611") && (d.Kind != DecideOutbound || !d.HelpLine) {
			t.Errorf("%s does not go out over our line: %+v", n, d)
		}
	}
	// What is neither goes over it
	if d := h.decide(t, h.bob, "04066969123"); d.Kind != DecideOutbound || d.Trunks[0].Skipped != "" || d.Trunks[0].TrunkID != "b7" {
		t.Errorf("an ordinary number: %+v", d)
	}
}

// Barring, block lists, refused ranges and who may use the bridge hold
// for a rule's bridge as for any line.
func TestARulesBridgeMeetsTheRulesOfAnyLine(t *testing.T) {
	h, _ := newBridgeRouteHarness(t, []string{"b7"}, fake.Behaviour{}, func(tr *Trunk) { tr.Departments = map[string]int{"d2": 0} })
	h.r.Refused = []string{"+4930231259"}
	h.r.Blocked = []Block{{Pattern: "+4940*", Direction: "outbound"}}
	ofD2 := h.alice
	ofD2.DepartmentID = "d2"
	barred := ofD2
	barred.OutboundCalls = OutboundInternal
	for _, c := range []struct {
		name, number string
		u            Extension
		want         DecisionKind
	}{
		{"a department that may not call across", "03023125701", h.alice, DecideNoRoute},
		{"one that may", "03023125701", ofD2, DecideOutbound},
		{"barred from outside calls", "03023125701", barred, DecideBarred},
		{"a blocked number", "04066969123", ofD2, DecideBlocked},
		{"a refused range", "03023125901", ofD2, DecideRefused},
	} {
		if d := h.decide(t, c.u, c.number); d.Kind != c.want {
			t.Errorf("%s: %+v, want %s", c.name, d, c.want)
		}
	}
}

// outsideOn lets the other side place outside calls.
func outsideOn(tr *Trunk) { tr.Bridge.Outside = true }

// The other side places outside calls here only when the bridge allows it
// (off by default), by this server's rules and with this server's number.
func TestTheOtherSidePlacesOutsideCallsOnlyWhenAllowed(t *testing.T) {
	h, other := newBridgeRouteHarness(t, []string{"1"}, fake.Behaviour{})
	other.CallIn("+494066969123", asterisk.Party{Number: "301", Name: "Carla"}, map[string]string{BridgePathHeader: "srvthere"})
	h.advance(2 * time.Second)
	if n := len(h.carrierA.Dials()); n != 0 {
		t.Fatalf("%d calls went out for a bridge that may not", n)
	}
	if rec := h.call("c1"); rec.Outcome != OutcomeUnknownNumber {
		t.Errorf("record %+v", rec)
	}
	h.assertClean()

	h, other = newBridgeRouteHarness(t, []string{"1"}, fake.Behaviour{}, outsideOn, func(tr *Trunk) { tr.Departments = map[string]int{"d1": 0} })
	other.CallIn("+494066969123", asterisk.Party{Number: "301", Name: "Carla"}, map[string]string{BridgePathHeader: "srvthere"})
	h.advance(2 * time.Second)
	dials := h.carrierA.Dials()
	if len(dials) != 1 || dials[0].Number != "+494066969123" || dials[0].CallerID.Number != "+493023125000" {
		t.Fatalf("our line got %+v", dials)
	}
	if !other.TalksTo(h.carrierA) {
		t.Fatal("no audio")
	}
	other.HangUp()
	h.settle()
	if rec := h.call("c1"); rec.Outcome != OutcomeAnswered || rec.OutsideFor != "bridge:b7" || rec.DepartmentID != "d1" ||
		rec.OutboundRuleID != "r1" || rec.To.Number != "+494066969123" {
		t.Errorf("record %+v", rec)
	}
	h.assertClean()
}

// This server never sends an emergency number or a help line out for the
// other side, and its own blocks, ranges, countries, limits, call limit
// and loop check decide about every other number.
func TestThisServerDecidesWhatTheOtherSidePlacesHere(t *testing.T) {
	for _, c := range []struct {
		name, number string
		path         string
		change       func(h *routingHarness)
		want         Outcome
	}{
		{name: "an emergency number", number: "+112", want: OutcomeBridgeRefused},
		{name: "one with the country code", number: "+49112", want: OutcomeBridgeRefused},
		{name: "a help line", number: "+49116117", want: OutcomeBridgeRefused},
		{name: "a free help line", number: "+498001110111", want: OutcomeBridgeRefused},
		{name: "a help line of a site's country", number: "+333919", want: OutcomeBridgeRefused,
			change: func(h *routingHarness) { h.r.DepartmentCountry = map[string]string{"d9": "FR"} }},
		{name: "a refused range", number: "+493023125901", want: OutcomeBlocked,
			change: func(h *routingHarness) { h.r.Refused = []string{"+4930231259"} }},
		{name: "a blocked number", number: "+494066969123", want: OutcomeBlocked,
			change: func(h *routingHarness) { h.r.Blocked = []Block{{Pattern: "+4940*", Direction: "outbound"}} }},
		{name: "a country the department may not call", number: "+33199006000", want: OutcomeBlocked,
			change: func(h *routingHarness) { h.r.Guard = bridgeGuard{noCountry: true} }},
		{name: "the minutes of the day used up", number: "+494066969123", want: OutcomeLimited,
			change: func(h *routingHarness) { h.r.Guard = bridgeGuard{} }},
		{name: "a call that went in a circle", number: "+494066969123", path: "srvthere,srvhere", want: OutcomeNoRoute},
		{name: "no rule", number: "+494066969123", want: OutcomeNoRoute,
			change: func(h *routingHarness) { h.r.Outbound = nil }},
		{name: "a rule of another department", number: "+494066969123", want: OutcomeNoRoute,
			change: func(h *routingHarness) { h.r.Outbound[0].DepartmentID = "d2" }},
	} {
		t.Run(c.name, func(t *testing.T) {
			h, other := newBridgeRouteHarness(t, []string{"1"}, fake.Behaviour{}, outsideOn,
				func(tr *Trunk) { tr.Departments = map[string]int{"d1": 0} })
			if c.change != nil {
				c.change(h)
			}
			path := c.path
			if path == "" {
				path = "srvthere"
			}
			other.CallIn(c.number, asterisk.Party{Number: "301"}, map[string]string{BridgePathHeader: path})
			h.advance(2 * time.Second)
			if n := len(h.carrierA.Dials()); n != 0 {
				t.Errorf("our line was dialled %d times", n)
			}
			rec := h.call("c1")
			if rec.Outcome != c.want {
				t.Errorf("outcome %s, want %s", rec.Outcome, c.want)
			}
			if c.want == OutcomeBridgeRefused && rec.To.Number != "" {
				t.Errorf("the record keeps the number %s", rec.To.Number)
			}
			h.assertClean()
		})
	}
}

// bridgeGuard refuses the bridge b7 of department d1: countries, or the
// minutes of the day.
type bridgeGuard struct{ noCountry bool }

func (g bridgeGuard) CountryAllowed(u Extension, _ string) bool {
	return !(g.noCountry && u.DepartmentID == "d1")
}

func (g bridgeGuard) Admit(u Extension, _ string, _ []LiveOutside) string {
	if u.ID == "bridge:b7" && u.DepartmentID == "d1" {
		return GuardDailyMinutes
	}
	return ""
}
func (bridgeGuard) OutsideEnded(string, string, LiveOutside)    {}
func (bridgeGuard) MaxDuration(Extension) time.Duration         { return 0 }
func (bridgeGuard) MaxInternalDuration(Extension) time.Duration { return 0 }

// A help line the other side asks for is refused before anything is
// published: no live event names it (P86).
func TestAHelpLineOverABridgeIsInNoLiveEvent(t *testing.T) {
	for _, number := range []string{"+49116117", "+490116117", "+498001110111", "+4908001110111", "+112", "+49112", "+490112"} {
		h, other := newBridgeRouteHarness(t, []string{"1"}, fake.Behaviour{}, outsideOn)
		other.CallIn(number, asterisk.Party{Number: "301"}, map[string]string{BridgePathHeader: "srvthere"})
		h.settle()
		if n := len(h.carrierA.Dials()); n != 0 {
			t.Errorf("%s went out %d times", number, n)
		}
		if rec := h.call("c1"); rec.Outcome != OutcomeBridgeRefused {
			t.Errorf("%s ended %s", number, rec.Outcome)
		}
		for _, ev := range h.sink.Events() {
			if ev.Call != nil && ev.Call.To.Number != "" {
				t.Errorf("%s: the event %s names %s", number, ev.Type, ev.Call.To.Number)
			}
		}
		h.assertClean()
	}
}

// Two servers that each let the other call out and name each other in a
// rule: a call from the other side never goes back over the bridge it came
// from, also when a system between them drops the path header.
func TestAnOutsideCallNeverGoesBackOverItsBridge(t *testing.T) {
	h, other := newBridgeRouteHarness(t, []string{"b7", "1"}, fake.Behaviour{AnswerAfter: time.Second}, outsideOn)
	other.CallIn("+494066969123", asterisk.Party{Number: "301"}, nil)
	h.advance(3 * time.Second)
	if n := len(other.Dials()); n != 0 {
		t.Errorf("the call went back %d times", n)
	}
	if n := len(h.carrierA.Dials()); n != 1 {
		t.Errorf("our line was dialled %d times", n)
	}
	other.HangUp()
	h.settle()
	h.assertClean()
}

// The other side's calls have the bridge's own limits at the guard (#2641).
func TestOutsideCallsFromTheOtherSideHaveTheBridgesLimits(t *testing.T) {
	want := CallerLimits{Calls: 2, DailyMinutes: 60}
	g := &limitsSeen{}
	h, other := newBridgeRouteHarness(t, []string{"1"}, fake.Behaviour{}, outsideOn, func(tr *Trunk) { tr.Bridge.OutsideLimits = want })
	h.r.Guard = g
	other.CallIn("+494066969123", asterisk.Party{Number: "301"}, nil)
	h.advance(2 * time.Second)
	if g.limits == nil || *g.limits != want || len(h.carrierA.Dials()) != 1 {
		t.Errorf("the guard was asked with %+v, want %+v", g.limits, want)
	}
	other.HangUp()
	h.settle()
}

// limitsSeen is a guard that allows every call and keeps the caller's limits.
type limitsSeen struct{ limits *CallerLimits }

func (*limitsSeen) CountryAllowed(Extension, string) bool { return true }
func (g *limitsSeen) Admit(u Extension, _ string, _ []LiveOutside) string {
	g.limits = u.Limits
	return ""
}
func (*limitsSeen) OutsideEnded(string, string, LiveOutside)    {}
func (*limitsSeen) MaxDuration(Extension) time.Duration         { return 0 }
func (*limitsSeen) MaxInternalDuration(Extension) time.Duration { return 0 }

// An outside call that came in over a bridge leaves over this server's lines
// and never over another bridge (#2641): neither by a rule nor when somebody
// here forwards it.
func TestAnOutsideCallOverABridgeNeverLeavesOverAnother(t *testing.T) {
	h, other := newBridgeRouteHarness(t, []string{"b8", "1"}, fake.Behaviour{AnswerAfter: time.Second}, outsideOn)
	second := h.r.Trunks["b7"]
	link := *second.Bridge
	link.Prefix, second.ID, second.Bridge = "7", "b8", &link
	h.r.Trunks["b8"] = second
	third := h.ast.AddPhone("trk-b8", asterisk.Party{}, fake.Behaviour{AnswerAfter: time.Second})
	other.CallIn("+494066969123", asterisk.Party{Number: "301"}, nil)
	h.advance(3 * time.Second)
	if a, b := len(third.Dials()), len(h.carrierA.Dials()); a != 0 || b != 1 {
		t.Errorf("the other bridge was dialled %d times and our line %d times, want 0 and 1", a, b)
	}
	other.HangUp()
	h.settle()

	c := &Call{caller: &Leg{Trunk: "b7"}}
	for _, x := range []struct {
		trunk, e164 string
		want        bool
	}{{"b8", "+494066969123", true}, {"1", "+494066969123", false}, {"b8", "", false}} {
		if got := c.chainsBridges(h.r, TrunkChoice{TrunkID: x.trunk, E164: x.e164}); got != x.want {
			t.Errorf("%+v: %v", x, got)
		}
	}
	// Somebody here may still send their own call over a bridge
	h.b1.Dial("04066969123")
	h.advance(3 * time.Second)
	if n := len(third.Dials()); n != 1 {
		t.Errorf("bob's own call reached the bridge %d times", n)
	}
	h.b1.HangUp()
	h.settle()
}
