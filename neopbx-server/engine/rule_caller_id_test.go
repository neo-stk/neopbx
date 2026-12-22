package engine

import (
	"context"
	"testing"
	"time"
)

// An outbound rule says what its calls show (#346): the extension's number
// as before, the line's main number, or a number of the line. Alice's own
// number is ...001 on carrier A.
func TestAnOutboundRuleSetsTheNumberItsCallsShow(t *testing.T) {
	for _, c := range []struct {
		name, shown, callerID string
		trunks                []string
		want                  string
	}{
		{"the extension's own", ShownExtension, "", []string{"1"}, "+493023125001"},
		{"the line's main number", ShownMain, "", []string{"1"}, "+493023125000"},
		{"a number of the line", ShownNumber, "+493023125002", []string{"1"}, "+493023125002"},
		{"a number of another line", ShownNumber, "+494066969002", []string{"1"}, "+493023125000"},
		{"a number nobody here has", ShownNumber, "+493023125777", []string{"1"}, "+493023125000"},
	} {
		t.Run(c.name, func(t *testing.T) {
			h := newRoutingHarness(t, func(r *Routing) {
				r.Outbound = []OutboundRule{{ID: "r1", TrunkIDs: c.trunks, Shown: c.shown, CallerID: c.callerID}}
			})
			if got := placeShowing(t, h, "04066969123", ""); got != c.want {
				t.Errorf("the call shows %s, want %s", got, c.want)
			}
			// The rule goes before the number the person chose
			if c.shown != ShownExtension {
				if got := placeShowing(t, h, "04066969123", "+493023125002"); got != c.want {
					t.Errorf("with a chosen number the call shows %s, want %s", got, c.want)
				}
			}
			h.assertClean()
		})
	}
}

// A rule that names a number keeps its order of lines: the line with the
// extension's own number does not go first.
func TestARuleThatSetsTheNumberKeepsItsOrderOfLines(t *testing.T) {
	h := newRoutingHarness(t, func(r *Routing) {
		r.Outbound = []OutboundRule{{ID: "r1", TrunkIDs: []string{"2", "1"}, Shown: ShownNumber, CallerID: "+493023125001"}}
	})
	d := h.decide(t, h.alice, "04066969123")
	if len(d.Trunks) != 2 || d.Trunks[0].TrunkID != "2" || d.Trunks[0].CallerIDE164 != "+494066969000" ||
		d.Trunks[1].CallerIDE164 != "+493023125001" {
		t.Fatalf("trunks %+v", d.Trunks)
	}
}

// A rule's number never shows on an emergency call or a help line: they
// show what they show without the rule.
func TestARulesNumberNeverShowsOnAnEmergencyCallOrAHelpLine(t *testing.T) {
	plain := newRoutingHarness(t)
	h := newRoutingHarness(t, func(r *Routing) {
		r.AreaCode = "30"
		r.Outbound = []OutboundRule{
			{ID: "r9", Prefix: "9", StripDigits: 1, TrunkIDs: []string{"1"}, Shown: ShownNumber, CallerID: "+493023125002"},
			{ID: "r1", TrunkIDs: []string{"1"}, Shown: ShownNumber, CallerID: "+493023125002"},
		}
	})
	for _, n := range []string{"112", "110", "9112", "116117", "9116117", "08001110111"} {
		d := h.decide(t, h.alice, n)
		if d.Kind != DecideEmergency && !d.HelpLine {
			t.Fatalf("%s: %+v is neither an emergency call nor a help line", n, d)
		}
		want := "+493023125001"
		if d.Kind == DecideEmergency {
			want = plain.decide(t, plain.alice, "112").Trunks[0].CallerIDE164
		}
		if len(d.Trunks) == 0 || d.Trunks[0].Skipped != "" || d.Trunks[0].CallerIDE164 != want {
			t.Errorf("%s shows %+v, want %s", n, d.Trunks, want)
		}
	}
}

// A server's rule in multi-company mode, and a department's rule, never
// show a number that belongs to someone else than the caller.
func TestARuleShowsNoOtherCompanysNumber(t *testing.T) {
	theirs := DID{Number: "+493023125005", TrunkID: "1", DepartmentID: "d2", Destination: Ref{Kind: DestinationExtension, ID: "bob"}}
	for _, c := range []struct {
		name  string
		multi bool
		dept  string
		want  string
	}{
		{"one company, the server's rule", false, "", theirs.Number},
		{"one company, the department's rule", false, "d1", "+493023125000"},
		{"two companies, the server's rule", true, "", "+493023125000"},
	} {
		t.Run(c.name, func(t *testing.T) {
			h := newRoutingHarness(t, func(r *Routing) {
				r.MultiCompany = c.multi
				r.DIDs[theirs.Number] = theirs
				one := withNumber(r.Trunks["1"], theirs.Number)
				one.Departments = map[string]int{"d1": 0, "d2": 0}
				r.Trunks["1"] = one
				r.Outbound = []OutboundRule{{ID: "r1", DepartmentID: c.dept, TrunkIDs: []string{"1"}, Shown: ShownNumber, CallerID: theirs.Number}}
			})
			if got := h.decide(t, h.alice, "04066969123").Trunks[0].CallerIDE164; got != c.want {
				t.Errorf("shows %s, want %s", got, c.want)
			}
		})
	}
}

// A hidden call stays hidden with a rule's number.
func TestARulesNumberStaysHiddenOnAHiddenCall(t *testing.T) {
	h := newRoutingHarness(t, func(r *Routing) {
		r.Outbound = []OutboundRule{{ID: "r1", TrunkIDs: []string{"1"}, Shown: ShownNumber, CallerID: "+493023125002"}}
	})
	h.a1.Dial("#31#04066969123")
	h.advance(time.Second)
	if rec := h.call("c1"); !rec.Anonymous {
		t.Errorf("record %+v is not anonymous", rec)
	}
	h.a1.HangUp()
	h.settle()
	h.assertClean()
}

// decide is what DecideOwn says for a number u dials.
func (h *routingHarness) decide(t *testing.T, u Extension, number string) Decision {
	t.Helper()
	d, err := DecideOwn(context.Background(), h.dir, h.r, u, Device{ExtensionID: u.ID}, number, false)
	if err != nil {
		t.Fatal(err)
	}
	return d
}
