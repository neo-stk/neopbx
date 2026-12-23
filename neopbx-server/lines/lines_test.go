package lines

import (
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/live"
)

func TestDecideNamesTheStateAndWhy(t *testing.T) {
	since := httpx.TimeOf(time.Date(2026, 12, 8, 6, 2, 0, 0, time.UTC))
	yes, no := true, false
	cases := []struct {
		name    string
		enabled bool
		eng     Engine
		lt      live.Trunk
		known   bool
		state   string
		reason  string
		since   bool
	}{
		{"off wins over everything", false, EngineConnected, live.Trunk{State: live.TrunkUp, Registration: "Registered", Since: &since}, true, StateOff, "", false},
		{"engine off", true, EngineOff, live.Trunk{}, false, StateNoEngine, ReasonEngineOff, false},
		{"engine lost keeps no stale state", true, EngineLost, live.Trunk{State: live.TrunkUp, Since: &since}, true, StateNoEngine, ReasonEngineLost, false},
		{"nothing said yet", true, EngineConnected, live.Trunk{}, false, StateWaiting, "", false},
		{"unknown", true, EngineConnected, live.Trunk{State: live.TrunkUnknown}, true, StateWaiting, "", false},
		{"registered", true, EngineConnected, live.Trunk{State: live.TrunkUp, Registration: "Registered", Since: &since}, true, StateUp, ReasonRegistered, true},
		{"reached without sign-in", true, EngineConnected, live.Trunk{State: live.TrunkUp, Reachable: &yes, Since: &since}, true, StateUp, ReasonReached, true},
		{"rejected", true, EngineConnected, live.Trunk{State: live.TrunkDown, Registration: "Rejected", Reachable: &yes, Since: &since}, true, StateDown, ReasonRejected, true},
		{"rejected after no answer", true, EngineConnected, live.Trunk{State: live.TrunkDown, Registration: "Rejected", Reachable: &no, Since: &since}, true, StateDown, ReasonUnreachable, true},
		{"no answer to the sign-in", true, EngineConnected, live.Trunk{State: live.TrunkDown, Registration: "Unregistered", Since: &since}, true, StateDown, ReasonNotRegistered, true},
		{"not reached and not signed in", true, EngineConnected, live.Trunk{State: live.TrunkDown, Registration: "Unregistered", Reachable: &no, Since: &since}, true, StateDown, ReasonUnreachable, true},
		{"not reached", true, EngineConnected, live.Trunk{State: live.TrunkDown, Reachable: &no, Since: &since}, true, StateDown, ReasonUnreachable, true},
		{"under a connection test", true, EngineConnected, live.Trunk{State: live.TrunkUp, Registration: "Registered", Since: &since, Testing: true}, true, StateTesting, "", false},
		{"off while a test ends", false, EngineConnected, live.Trunk{State: live.TrunkUp, Testing: true}, true, StateOff, "", false},
	}
	for _, c := range cases {
		c.lt.CallsUp = 2
		got := Decide("5", c.enabled, c.eng, c.lt, c.known)
		if got.TrunkID != "5" || got.State != c.state || got.Reason != c.reason || (got.Since != nil) != c.since {
			t.Errorf("%s: got %+v, want %s %s since %v", c.name, got, c.state, c.reason, c.since)
		}
		if c.known && got.CallsUp != 2 {
			t.Errorf("%s: calls %d", c.name, got.CallsUp)
		}
	}
}

// An address line whose template turns OPTIONS off has no state anybody
// measures: it is on and not checked, not waiting for the phone engine (#2568).
func TestAnAddressLineWithoutChecksIsNotChecked(t *testing.T) {
	trunk := func(template, variant string, g calling.GenericSettings) calling.Trunk {
		return calling.Trunk{ID: 5, Enabled: true, TemplateID: template, Variant: variant, Transport: "tls", Settings: g, MainNumber: "+493023125000",
			Inputs: calling.TrunkInputs{Login: "551234567890", AuthLogin: "551234567890"}}
	}
	for name, c := range map[string]struct {
		line calling.Trunk
		want bool
	}{
		"address, checks off":  {trunk("telekom-deutschlandlan", "fixed-ip", calling.GenericSettings{}), true},
		"address, checked":     {trunk(calling.GenericTemplate, "", calling.GenericSettings{Mode: "address", Host: "sip.example.net"}), false},
		"signs in, checks off": {trunk("telekom-deutschlandlan", "registration", calling.GenericSettings{}), false},
	} {
		if _, _, err := calling.TrunkConfig(c.line, "test-only", nil); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if got := unchecked(c.line); got != c.want {
			t.Errorf("%s: %v, want %v", name, got, c.want)
		}
	}
	since := httpx.TimeOf(time.Now())
	for state, want := range map[string]string{StateWaiting: StateUp, StateUp: StateUp, StateDown: StateUp,
		StateOff: StateOff, StateNoEngine: StateNoEngine, StateTesting: StateTesting} {
		got := notChecked(State{State: state, Reason: ReasonUnreachable, Since: &since})
		if got.State != want || (want == StateUp) != (got.Reason == ReasonNotChecked && got.Since == nil) {
			t.Errorf("%s becomes %+v", state, got)
		}
	}
}

func TestRefusesIncomingMatchesALineThatIsOffOrOutgoingOnly(t *testing.T) {
	on := engine.Trunk{Enabled: true, Inbound: true}
	if RefusesIncoming(on, true) {
		t.Error("a line that is on and takes calls")
	}
	for name, tr := range map[string]engine.Trunk{
		"off":           {Enabled: false, Inbound: true},
		"outgoing only": {Enabled: true, Inbound: false},
	} {
		if !RefusesIncoming(tr, true) {
			t.Errorf("%s: takes calls", name)
		}
	}
	if !RefusesIncoming(on, false) {
		t.Error("a line that is gone")
	}
}

func TestEmergencyGapFollowsTheEnginesOrder(t *testing.T) {
	trunks := func(on ...bool) map[string]engine.Trunk {
		m := map[string]engine.Trunk{}
		for i, o := range on {
			id := string(rune('1' + i))
			m[id] = engine.Trunk{ID: id, Enabled: o}
		}
		return m
	}
	cases := []struct {
		name string
		r    engine.Routing
		want string
	}{
		{"no line at all", engine.Routing{Trunks: trunks()}, EmergencyNoLine},
		{"every line off", engine.Routing{Trunks: trunks(false, false), Emergency: engine.EmergencyRoute{TrunkID: "1"}}, EmergencyNoLine},
		{"a bridge is no way out", engine.Routing{Trunks: map[string]engine.Trunk{"1": {ID: "1", Enabled: true, Bridge: &engine.BridgeLink{}}}}, EmergencyNoLine},
		{"none chosen", engine.Routing{Trunks: trunks(true)}, EmergencyNotChosen},
		{"the chosen one is off", engine.Routing{Trunks: trunks(false, true), Emergency: engine.EmergencyRoute{TrunkID: "1"}}, EmergencyChosenOff},
		{"the chosen one is gone", engine.Routing{Trunks: trunks(true), Emergency: engine.EmergencyRoute{TrunkID: "9"}}, EmergencyChosenOff},
		{"ready", engine.Routing{Trunks: trunks(true, true), Emergency: engine.EmergencyRoute{TrunkID: "2"}}, ""},
	}
	for _, c := range cases {
		if got := EmergencyGap(&c.r); got != c.want {
			t.Errorf("%s: %q, want %q (order %v)", c.name, got, c.want, c.r.EmergencyOrder(""))
		}
	}
}

// Plan names only what the person may see: departments outside
// SeesDepartment have no route and no callers in the answer, and lines
// outside SeesLine keep their place without their id.
func TestPlanLeavesOutWhatThePersonMayNotSee(t *testing.T) {
	r := &engine.Routing{
		Trunks: map[string]engine.Trunk{
			"1": {ID: "1", Enabled: true, Outbound: true, MainNumber: "+493023125000"},
			"2": {ID: "2", Enabled: true, Outbound: true, MainNumber: "+493023125200"},
		},
		Emergency: engine.EmergencyRoute{TrunkID: "1"},
		DepartmentEmergency: map[string]engine.EmergencyRoute{
			"10": {TrunkID: "2", CallerID: "+493023125010"},
			"20": {CallerID: "+493023125020"},
		},
	}
	caller := func(id, dept string) CallerSource {
		return CallerSource{Extension: engine.Extension{ID: id, Number: id, DepartmentID: dept, EmergencyCallerID: "+4930231250" + id}}
	}
	got := Plan(PlanInput{
		Routing:        r,
		SeesLine:       func(id string) bool { return id == "2" },
		SeesDepartment: func(d string) bool { return d == "10" },
		Callers:        []CallerSource{caller("31", "10"), caller("32", "20")},
	})
	if len(got.Routes) != 2 || got.Routes[0].DepartmentID != "" || got.Routes[1].DepartmentID != "10" {
		t.Fatalf("routes %+v", got.Routes)
	}
	server := got.Routes[0]
	want := []EmergencyHop{{}, {TrunkID: "2", CallerID: "+493023125200"}}
	if server.HiddenLines != 1 || len(server.Lines) != 2 || server.Lines[0] != want[0] || server.Lines[1] != want[1] {
		t.Errorf("the server's route %+v", server)
	}
	if len(got.Callers) != 1 || got.Callers[0].ExtensionID != "31" {
		t.Errorf("callers %+v", got.Callers)
	}

	// Lines with outgoing calls off carry the mark, a hidden one too
	// (#1997)
	r.Trunks["3"] = engine.Trunk{ID: "3", Enabled: true, MainNumber: "+493023125300"}
	r.Trunks["4"] = engine.Trunk{ID: "4", Enabled: true, MainNumber: "+493023125400"}
	got = Plan(PlanInput{
		Routing:        r,
		SeesLine:       func(id string) bool { return id != "4" },
		SeesDepartment: func(d string) bool { return d == "10" },
	})
	server = got.Routes[0]
	want = []EmergencyHop{{TrunkID: "1", CallerID: "+493023125000"}, {TrunkID: "2", CallerID: "+493023125200"},
		{TrunkID: "3", CallerID: "+493023125300", OutgoingOff: true}, {OutgoingOff: true}}
	if server.HiddenLines != 1 || len(server.Lines) != 4 {
		t.Fatalf("the server's route with lines whose outgoing calls are off %+v", server)
	}
	for i := range want {
		if server.Lines[i] != want[i] {
			t.Errorf("line %d: %+v, want %+v", i, server.Lines[i], want[i])
		}
	}
}

// In multi-company mode the plan marks the lines of other companies as a
// last resort, also where the person may not see them, and gives a
// company with lines of its own a route of its own, but only to someone
// who sees that company (decision P71, #884).
func TestPlanMarksOtherCompaniesLinesAsALastResort(t *testing.T) {
	r := &engine.Routing{
		MultiCompany: true,
		Trunks: map[string]engine.Trunk{
			"1": {ID: "1", Enabled: true, Outbound: true, MainNumber: "+493023125100", Departments: map[string]int{"20": 0}},
			"2": {ID: "2", Enabled: true, Outbound: true, MainNumber: "+493023125200", Departments: map[string]int{"10": 0}},
			"3": {ID: "3", Enabled: true, Outbound: true, MainNumber: "+493023125300"},
		},
		DepartmentEmergency: map[string]engine.EmergencyRoute{},
	}
	plan := func(seesLine func(string) bool, seesDept func(string) bool) EmergencyPlanAnswer {
		return Plan(PlanInput{Routing: r, SeesLine: seesLine, SeesDepartment: seesDept})
	}
	all := func(string) bool { return true }
	got := plan(all, all)
	if len(got.Routes) != 3 || got.Routes[1].DepartmentID != "10" || got.Routes[2].DepartmentID != "20" {
		t.Fatalf("routes %+v", got.Routes)
	}
	lines := func(er EmergencyRoute) string {
		var out []string
		for _, h := range er.Lines {
			s := h.TrunkID
			if s == "" {
				s = "?"
			}
			if h.LastResort {
				s += "!"
			}
			out = append(out, s)
		}
		return strings.Join(out, ",")
	}
	for i, want := range []string{"3,1!,2!", "2,3,1!", "1,3,2!"} {
		if l := lines(got.Routes[i]); l != want {
			t.Errorf("route %q: %s, want %s", got.Routes[i].DepartmentID, l, want)
		}
	}
	// A person of company 10 sees its own line only: the other company's
	// line keeps its place and its mark, without its id or number, and
	// company 20's route is not there.
	got = plan(func(id string) bool { return id == "2" }, func(d string) bool { return d == "10" })
	if len(got.Routes) != 2 || got.Routes[1].DepartmentID != "10" {
		t.Fatalf("routes for company 10 %+v", got.Routes)
	}
	if l := lines(got.Routes[1]); l != "2,?,?!" || got.Routes[1].HiddenLines != 2 {
		t.Errorf("company 10's route %s, %d hidden", l, got.Routes[1].HiddenLines)
	}
	for _, h := range got.Routes[1].Lines[1:] {
		if h.TrunkID != "" || h.CallerID != "" {
			t.Errorf("a hidden line shows %+v", h)
		}
	}
	// In single-company mode nothing is a last resort and no company gets
	// a route for its lines.
	r.MultiCompany = false
	got = plan(all, all)
	if len(got.Routes) != 1 || lines(got.Routes[0]) != "1,2,3" {
		t.Errorf("single-company routes %+v", got.Routes)
	}
}

// The Emergency calls page marks a chosen line that cannot send the
// emergency caller ID, which stays first (P42a (3)), and no other line.
func TestTheEmergencyPlanMarksALineThatHidesTheCallerID(t *testing.T) {
	r := &engine.Routing{
		Trunks: map[string]engine.Trunk{
			"1": {ID: "1", Enabled: true, Outbound: true, HidesCallerID: true, MainNumber: "+493023125000"},
			"2": {ID: "2", Enabled: true, Outbound: true, MainNumber: "+493023125001"},
		},
		Emergency: engine.EmergencyRoute{TrunkID: "1", CallerID: "+493023125099"},
	}
	plan := Plan(PlanInput{Routing: r, SeesLine: func(string) bool { return true }, SeesDepartment: func(string) bool { return true }})
	if len(plan.Routes) == 0 || len(plan.Routes[0].Lines) != 2 {
		t.Fatalf("routes %+v", plan.Routes)
	}
	first, second := plan.Routes[0].Lines[0], plan.Routes[0].Lines[1]
	if first.TrunkID != "1" || !first.HidesCallerID || second.HidesCallerID {
		t.Errorf("lines %+v", plan.Routes[0].Lines)
	}
}

// The Emergency calls page says what a call does with a line's second
// server: right after the line, or first while the line runs on it; a
// line without one, or one the person may not see, says nothing (#2359).
func TestPlanSaysWhatTheCallDoesWithASecondServer(t *testing.T) {
	r := &engine.Routing{
		Trunks: map[string]engine.Trunk{
			"1": {ID: "1", Enabled: true, Outbound: true, MainNumber: "+493023125000", Second: true},
			"2": {ID: "2", Enabled: true, Outbound: true, MainNumber: "+493023125200", Second: true},
			"3": {ID: "3", Enabled: true, Outbound: true, MainNumber: "+493023125300"},
			"4": {ID: "4", Enabled: true, Outbound: true, MainNumber: "+493023125400", Second: true},
		},
		Emergency: engine.EmergencyRoute{TrunkID: "1"},
	}
	got := Plan(PlanInput{
		Routing:  r,
		SeesLine: func(id string) bool { return id != "4" },
		OnSecond: func(id string) bool { return id == "2" },
	})
	want := map[string]string{"1": SecondAfter, "2": SecondFirst, "3": ""}
	hidden := 0
	for _, h := range got.Routes[0].Lines {
		if h.TrunkID == "" {
			hidden++
			if h.SecondServer != "" {
				t.Errorf("a line the person may not see says %q", h.SecondServer)
			}
			continue
		}
		if h.SecondServer != want[h.TrunkID] {
			t.Errorf("line %s: %q, want %q", h.TrunkID, h.SecondServer, want[h.TrunkID])
		}
	}
	if hidden != 1 {
		t.Errorf("%d hidden lines, want 1", hidden)
	}
	if got := SecondServerOf(r, "1", nil); got != SecondAfter {
		t.Errorf("without the engine: %q", got)
	}
}
