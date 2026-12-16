package engine

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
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

// The extension's setting is decided before the lines are chosen, so a line
// that cannot hide is skipped for it exactly as for #31# (P161a (3)): with
// no other line the call is refused as cannot_hide, in the decision and the
// call's record, and the line is never dialled; with another line, that
// line takes it.
func TestAHidingExtensionNeverUsesALineThatCannotHide(t *testing.T) {
	cannot := func(trunks ...string) func(r *Routing) {
		return func(r *Routing) {
			r.Outbound = []OutboundRule{{ID: "r1", TrunkIDs: trunks}}
			tr := r.Trunks["1"]
			tr.HideMode = HideNone
			r.Trunks["1"] = tr
		}
	}
	t.Run("no other line", func(t *testing.T) {
		h := newRoutingHarness(t, cannot("1"))
		alice := h.alice
		alice.HideNumber = true
		h.dir.AddExtension(alice)
		d, err := DecideOwn(context.Background(), h.dir, h.r, alice, Device{ID: "a1", ExtensionID: "alice"}, "04066969123", false)
		if err != nil || d.Kind != DecideCannotHide || !d.Anonymous || len(d.Trunks) != 1 || d.Trunks[0].Skipped != SkipCannotHide {
			t.Fatalf("decision %+v %v", d, err)
		}
		h.a1.Dial("04066969123")
		h.advance(time.Second)
		if dials := h.carrierA.Dials(); len(dials) != 0 {
			t.Fatalf("the line that cannot hide was dialled: %+v", dials)
		}
		h.settle()
		if rec := h.call("c1"); rec.Outcome != OutcomeCannotHide {
			t.Errorf("record %+v, want outcome %s", rec, OutcomeCannotHide)
		}
		h.assertClean()
	})
	t.Run("the next line", func(t *testing.T) {
		h := newRoutingHarness(t, cannot("1", "2"))
		alice := h.alice
		alice.HideNumber = true
		h.dir.AddExtension(alice)
		h.a1.Dial("04066969123")
		h.advance(time.Second)
		if a, b := h.carrierA.Dials(), h.carrierB.Dials(); len(a) != 0 || len(b) != 1 || b[0].Variables["CALLERID(pres)"] != "prohib" {
			t.Fatalf("carrier A %+v, carrier B %+v", a, b)
		}
		h.a1.HangUp()
		h.settle()
		h.assertClean()
	})
}

// A phone participant a meeting adds is called by the meeting, with the
// number shown, also for a person whose extension hides it (P161a (4)).
func TestAMeetingCallsOutWithTheNumberShown(t *testing.T) {
	h := newRoutingHarness(t)
	alice := h.alice
	alice.HideNumber = true
	h.dir.AddExtension(alice)
	h.ast.AddPhone("room-1", asterisk.Party{}, fake.Behaviour{AnswerAfter: time.Second})
	if _, err := h.eng.CallFromEndpoint(context.Background(), EndpointCall{ExtensionID: "alice", Number: "04066969123", Endpoint: "PJSIP/room-1", Name: "meeting"}); err != nil {
		t.Fatal(err)
	}
	h.advance(3 * time.Second)
	dials := append(h.carrierA.Dials(), h.carrierB.Dials()...)
	if len(dials) != 1 || dials[0].Variables["CALLERID(pres)"] != "allowed" || dials[0].CallerID.Number == "" {
		t.Fatalf("the meeting's call went out as %+v, want the number shown", dials)
	}
}

// The meeting's check of a dial-out decides as the call does: for a person
// whose extension hides the number, when no line can hide, the check lets
// the number through, as the meeting's call goes out shown (P161a (4)).
func TestAMeetingsDialOutCheckIgnoresTheHidingSetting(t *testing.T) {
	h := newRoutingHarness(t, func(r *Routing) {
		for id, tr := range r.Trunks {
			tr.HideMode = HideNone
			r.Trunks[id] = tr
		}
	})
	alice := h.alice
	alice.HideNumber = true
	h.dir.AddExtension(alice)
	d, err := h.eng.Route(context.Background(), "alice", "", "04066969123", false)
	if err != nil || d.Kind != DecideOutbound || d.Anonymous {
		t.Fatalf("decision %+v %v, want outbound and shown", d, err)
	}
}

// The lines a hidden call can never use, for an extension's and a
// department's sheet (P161a (5)): the trunks its rules use that cannot hide,
// once each and in rule order, leaving out other departments' rules and,
// for an extension, rules for other extension numbers.
func TestTheSheetsKnowTheLinesThatCannotHide(t *testing.T) {
	h := newRoutingHarness(t, func(r *Routing) {
		r.Outbound = []OutboundRule{
			{ID: "a", TrunkIDs: []string{"1", "2"}},
			{ID: "b", DepartmentID: "d2", TrunkIDs: []string{"3"}},
			{ID: "c", Extensions: "300-399", TrunkIDs: []string{"4"}},
			{ID: "d", TrunkIDs: []string{"2"}},
		}
		for _, id := range []string{"2", "3", "4"} {
			r.Trunks[id] = Trunk{ID: id, Name: "Line " + id, Enabled: true, Outbound: true, HideMode: HideNone}
		}
	})
	got := func(dept, number string) string { return strings.Join(h.r.LinesThatCannotHide(dept, number), ",") }
	if g := got("d1", "201"); g != "2" {
		t.Errorf("extension 201 of d1: %q, want 2", g)
	}
	if g := got("d1", ""); g != "2,4" {
		t.Errorf("department d1: %q, want 2,4", g)
	}
	if g := got("d2", "301"); g != "2,3,4" {
		t.Errorf("extension 301 of d2: %q, want 2,3,4", g)
	}
	h.r.Trunks["2"] = Trunk{ID: "2", Enabled: true, Outbound: true}
	if g := got("d1", "201"); g != "" {
		t.Errorf("with every line able to hide: %q, want none", g)
	}
	// Multi-company: a server-wide rule lists the lines of two companies
	// and one of none; a company's list holds only the lines it may use,
	// and none that is off or takes no outbound calls (#1934 recheck)
	h.r.MultiCompany = true
	h.r.Outbound = []OutboundRule{{ID: "all", TrunkIDs: []string{"a", "b", "c", "off", "in"}}}
	for _, tr := range []Trunk{
		{ID: "a", Departments: map[string]int{"d1": 0}},
		{ID: "b", Departments: map[string]int{"d2": 0}},
		{ID: "c"},
		{ID: "off", Departments: map[string]int{"d1": 0}},
		{ID: "in", Departments: map[string]int{"d1": 0}},
	} {
		tr.Enabled, tr.Outbound, tr.HideMode = tr.ID != "off", tr.ID != "in", HideNone
		h.r.Trunks[tr.ID] = tr
	}
	if g := got("d1", ""); g != "a" {
		t.Errorf("company d1: %q, want only its own line a", g)
	}
	if g := got("d2", "201"); g != "b" {
		t.Errorf("extension 201 of company d2: %q, want only its own line b", g)
	}
}

// handedOnThenCallBack is a voicemail menu that a caller reached by a
// transfer, a forward or a park and logged in to with the box's PIN: it
// answers and calls back an outside number as the box's extension
// (Call.DialAs).
type handedOnThenCallBack struct {
	from   Extension
	number string
}

func (a handedOnThenCallBack) Name() string                               { return "menu_logged_in" }
func (a handedOnThenCallBack) Event(c *Call, leg *Leg, ev asterisk.Event) {}
func (a handedOnThenCallBack) Timer(c *Call, name string)                 {}
func (a handedOnThenCallBack) Leave(c *Call)                              {}
func (a handedOnThenCallBack) Enter(c *Call) {
	c.handedOn = true
	if err := c.AnswerAsService(); err != nil {
		c.End(OutcomeFailed, EndedBySystem, asterisk.CauseFailure)
		return
	}
	c.DialAs(c.Caller().Device, a.from, a.number)
}

// A call back from the person's own voicemail menu is their own call, also
// when the call reached the menu by a transfer or a forward: it hides the
// number their extension hides (P161a (4), #1934 recheck).
func TestACallBackFromTheOwnVoicemailMenuHidesTheNumber(t *testing.T) {
	dests := NewDestinations(30 * time.Second)
	h := newRoutingHarness(t, func(r *Routing) { r.AreaCode = "30" })
	alice := h.alice
	alice.HideNumber = true
	dests.Register("menu", ResolverFunc(func(c *Call, ref Ref) (Application, error) {
		return handedOnThenCallBack{from: alice, number: "03023125030"}, nil
	}))
	h.stopEngine()
	h.cfg.Destinations, h.cfg.Route = dests, nil
	h.cfg.Directory = probeMenu{h.cfg.Directory}
	h.startEngine()
	h.carrierA.SetNumber("+493023125030", fake.Behaviour{})
	h.b1.Dial("500")
	h.settle()
	dials := h.carrierA.Dials()
	if len(dials) != 1 || dials[0].Variables["CALLERID(pres)"] != "prohib" {
		t.Fatalf("the call back went out as %+v, want the number hidden", dials)
	}
}
