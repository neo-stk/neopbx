package engine

import (
	"context"
	"strings"
	"testing"

	"github.com/neo-stk/neopbx/neopbx-server/asterisk"
)

// A trunk brings calls only for its own DIDs: a call on carrier B for a
// DID of carrier A is a number carrier B does not know (#242).
func TestATrunkCannotReachTheDIDOfAnotherTrunk(t *testing.T) {
	h := newRoutingHarness(t)
	h.carrierB.CallIn("inbound-calls", asterisk.Party{Number: "+494066969001"},
		map[string]string{"To": "<sip:+493023125001@pbx.example>"})
	h.settle()
	if h.a1.Ringing() || h.a2.Ringing() {
		t.Fatal("carrier B reached Alice through carrier A's DID")
	}
	rec := h.call("c1")
	if rec.Outcome != OutcomeUnknownNumber || rec.Cause != asterisk.CauseUnallocated || rec.DepartmentID != "" || rec.TrunkID != "2" {
		t.Fatalf("record %+v", rec)
	}
	h.assertClean()

	// With a default destination of its own, carrier B's unknown numbers
	// go there, not to the other trunk's DID.
	h2 := newRoutingHarness(t, func(r *Routing) {
		t := r.Trunks["2"]
		t.Default = Ref{Kind: DestinationExtension, ID: "bob"}
		r.Trunks["2"] = t
	})
	h2.carrierB.CallIn("inbound-calls", asterisk.Party{Number: "+494066969001"},
		map[string]string{"To": "<sip:+493023125001@pbx.example>"})
	h2.settle()
	if !h2.b1.Ringing() || h2.a1.Ringing() {
		t.Fatal("the call did not go to carrier B's default destination")
	}
	h2.carrierB.HangUp()
	h2.assertClean()
}

// A matching rule whose trunks are all unusable does not end the search:
// the next matching rule with a usable trunk takes the call (#243).
func TestARuleWithoutUsableTrunksPassesToTheNext(t *testing.T) {
	h := newRoutingHarness(t, func(r *Routing) {
		r.MultiCompany = true
		a := r.Trunks["1"]
		a.Departments = map[string]int{"d2": 0}
		r.Trunks["1"] = a
		b := r.Trunks["2"]
		b.Departments = map[string]int{"d1": 0}
		r.Trunks["2"] = b
		r.Outbound = []OutboundRule{
			{ID: "other-company", Prefix: "0", TrunkIDs: []string{"1"}},
			{ID: "own", Prefix: "0", DepartmentID: "d1", TrunkIDs: []string{"2"}},
		}
	})
	ctx := context.Background()
	d, err := h.eng.Route(ctx, "alice", "", "04066969123", false)
	if err != nil || d.Kind != DecideOutbound || d.RuleID != "own" || len(d.Trunks) != 1 || d.Trunks[0].TrunkID != "2" {
		t.Fatalf("decision %+v %v", d, err)
	}
	// Without any usable rule the answer names the first match and why.
	h.r.Outbound = h.r.Outbound[:1]
	d, err = h.eng.Route(ctx, "alice", "", "04066969123", false)
	if err != nil || d.Kind != DecideNoRoute || d.RuleID != "other-company" || d.Trunks[0].Skipped != SkipNotAssigned {
		t.Fatalf("decision without a usable rule %+v %v", d, err)
	}
	h.assertClean()
}

// An E.164 number, as the API gives it, takes the same rule as the number
// dialled the usual way, and goes out as given (#243).
func TestAnE164NumberMatchesRulesWrittenAsDialled(t *testing.T) {
	h := newRoutingHarness(t, func(r *Routing) {
		r.Outbound = []OutboundRule{
			{ID: "abroad", Prefix: "00", StripDigits: 0, TrunkIDs: []string{"2"}},
			{ID: "national", Prefix: "0", MinLength: 6, StripDigits: 1, Prepend: "0", TrunkIDs: []string{"1"}},
		}
	})
	ctx := context.Background()
	for _, c := range []struct{ dialled, rule, number string }{
		{"04066969123", "national", "+494066969123"},
		{"+494066969123", "national", "+494066969123"},
		{"+44 20 7946 0000", "abroad", "+442079460000"},
		{"0044 20 7946 0000", "abroad", "+442079460000"},
	} {
		d, err := h.eng.Route(ctx, "alice", "", c.dialled, false)
		if err != nil || d.Kind != DecideOutbound || d.RuleID != c.rule || d.Number != c.number {
			t.Errorf("%s: %s by %q to %s (%v), want %s to %s", c.dialled, d.Kind, d.RuleID, d.Number, err, c.rule, c.number)
		}
	}
	h.assertClean()
}

// Without an emergency trunk chosen, an emergency call tries the trunks
// that can carry the caller ID before those that cannot, whatever their
// ids; a chosen trunk still comes first (decision P42).
func TestEmergencyCallsTryTrunksThatHideTheCallerIDLast(t *testing.T) {
	r := &Routing{
		Plan: germany(t),
		Trunks: map[string]Trunk{
			"1": {ID: "1", Enabled: true, Outbound: true, MainNumber: "+493023125000", HidesCallerID: true},
			"2": {ID: "2", Enabled: true, Outbound: true, MainNumber: "+493023125000"},
			"3": {ID: "3", Enabled: true, Outbound: true, MainNumber: "+493023125000", HidesCallerID: true},
			"4": {ID: "4", Enabled: false, Outbound: true, MainNumber: "+493023125000"},
		},
	}
	u := Extension{ID: "alice", Number: "201", DepartmentID: "d1"}
	order := func() string {
		t.Helper()
		d, err := Decide(context.Background(), NewMemoryDirectory(), r, u, Device{}, "112", false)
		if err != nil || d.Kind != DecideEmergency {
			t.Fatalf("decide %+v %v", d, err)
		}
		var ids []string
		for _, c := range d.Trunks {
			ids = append(ids, c.TrunkID)
		}
		return strings.Join(ids, ",")
	}
	if got := order(); got != "2,1,3" {
		t.Errorf("order %q, want 2,1,3", got)
	}
	r.Emergency = EmergencyRoute{TrunkID: "3"}
	if got := order(); got != "3,2,1" {
		t.Errorf("order with trunk 3 chosen %q, want 3,2,1", got)
	}
}

// In multi-company mode an emergency call tries the department's emergency
// trunk, the server's, the trunks its company may use that are on, the
// trunks of no company, and last the trunks of other companies (decision
// P71, #884). Each group keeps the trunks that hide the caller ID at its
// end (P42), and every trunk that is on stays in the order, so no call has
// fewer ways out than in single-company mode.
func TestEmergencyCallsTryOtherCompaniesTrunksLast(t *testing.T) {
	const main = "+493023125000"
	trunk := func(id string, on, hides bool, depts ...string) Trunk {
		t := Trunk{ID: id, Enabled: on, Outbound: true, MainNumber: main, HidesCallerID: hides, Departments: map[string]int{}}
		for _, d := range depts {
			t.Departments[d] = 0
		}
		return t
	}
	routing := func() *Routing {
		return &Routing{
			Plan:         germany(t),
			MultiCompany: true,
			Trunks: map[string]Trunk{
				"1": trunk("1", true, false, "d2"),
				"2": trunk("2", true, true, "d1"),
				"3": trunk("3", true, false, "d1", "d2"),
				"4": trunk("4", true, false),
				"5": trunk("5", true, true, "d2"),
				"6": trunk("6", true, false, "d3"),
				"7": trunk("7", false, false, "d1"),
				"8": {ID: "8", Enabled: true, Outbound: true, Bridge: &BridgeLink{Prefix: "95"}},
			},
		}
	}
	order := func(r *Routing, dept string) (string, string) {
		t.Helper()
		u := Extension{ID: "x", Number: "201", DepartmentID: dept}
		d, err := Decide(context.Background(), NewMemoryDirectory(), r, u, Device{}, "112", false)
		if err != nil || d.Kind != DecideEmergency {
			t.Fatalf("decide %+v %v", d, err)
		}
		var ids, last []string
		for _, c := range d.Trunks {
			ids = append(ids, c.TrunkID)
			if c.LastResort {
				last = append(last, c.TrunkID)
			}
		}
		if got := strings.Join(r.EmergencyOrder(dept), ","); got != strings.Join(ids, ",") {
			t.Errorf("EmergencyOrder %q and Decide %q differ", got, strings.Join(ids, ","))
		}
		return strings.Join(ids, ","), strings.Join(last, ",")
	}
	for _, c := range []struct {
		name, dept     string
		change         func(r *Routing)
		want, wantLast string
	}{
		// d1 uses 2 (hides the caller ID) and 3; 4 is no company's;
		// 1, 5 and 6 belong to other companies.
		{name: "own lines on", dept: "d1", want: "3,2,4,1,6,5", wantLast: "1,6,5"},
		{name: "own lines off", dept: "d1", change: func(r *Routing) {
			for _, id := range []string{"2", "3"} {
				t := r.Trunks[id]
				t.Enabled = false
				r.Trunks[id] = t
			}
		}, want: "4,1,6,5", wantLast: "1,6,5"},
		{name: "department with its own line", dept: "d1", change: func(r *Routing) {
			r.DepartmentEmergency = map[string]EmergencyRoute{"d1": {TrunkID: "6"}}
		}, want: "6,3,2,4,1,5", wantLast: "1,5"},
		{name: "server line of another company", dept: "d1", change: func(r *Routing) {
			r.Emergency = EmergencyRoute{TrunkID: "1"}
		}, want: "1,3,2,4,6,5", wantLast: "6,5"},
		{name: "no company lines at all", dept: "d4", want: "4,1,3,6,2,5", wantLast: "1,3,6,2,5"},
		{name: "server route", dept: "", want: "4,1,3,6,2,5", wantLast: "1,3,6,2,5"},
	} {
		r := routing()
		if c.change != nil {
			c.change(r)
		}
		got, last := order(r, c.dept)
		if got != c.want || last != c.wantLast {
			t.Errorf("%s: order %q last resort %q, want %q and %q", c.name, got, last, c.want, c.wantLast)
		}
		// The same trunks as single-company mode, only in another order.
		r.MultiCompany = false
		single, singleLast := order(r, c.dept)
		if !sameSet(strings.Split(got, ","), strings.Split(single, ",")) || singleLast != "" {
			t.Errorf("%s: multi-company tries %q, single-company %q (last resort %q)", c.name, got, single, singleLast)
		}
	}
}

func sameSet(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	seen := map[string]int{}
	for _, x := range a {
		seen[x]++
	}
	for _, x := range b {
		seen[x]--
	}
	for _, n := range seen {
		if n != 0 {
			return false
		}
	}
	return true
}
