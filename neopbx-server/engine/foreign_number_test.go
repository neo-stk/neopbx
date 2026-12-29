package engine

import (
	"cmp"
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
)

// In multi-company mode a call for another company's line at the same
// provider goes where that line sends it, whichever line it arrived on, and
// never to this one's default destination, so no real call is lost and none
// reaches the wrong company (#2666, #2708). From another provider it is
// refused. One that names no line's number and no account is refused where it
// may be another company's; on a line one company has at a provider of its
// own it takes the default destination.
//
// Alice is of company d1 and Bob of d2. Line 1 is d1's, line 2 d2's and
// line 3 d1's second one. Lines 1 and 2 are accounts at one provider. A
// provider that drops the contact's line parameter has d2's call arrive on
// line 1, as line 1 is found by the address both share.
func TestACallForAnotherCompanysNumberGoesToItsOwnLine(t *testing.T) {
	alice, bob := Ref{Kind: DestinationExtension, ID: "alice"}, Ref{Kind: DestinationExtension, ID: "bob"}
	companies := func(r *Routing) {
		r.MultiCompany = true
		r.Departments = map[Ref]string{alice: "d1", bob: "d2"}
		r.DepartmentKinds = map[DestinationKind]bool{DestinationExtension: true}
		one, two := r.Trunks["1"], r.Trunks["2"]
		one.Departments, one.Default, one.AccountUsers = map[string]int{"d1": 0}, alice, []string{"account1"}
		two.Departments, two.Default, two.AccountUsers = map[string]int{"d2": 0}, bob, []string{"account2"}
		two.Domain, two.InboundSource, two.InboundFormat = one.Domain, one.InboundSource, one.InboundFormat
		three := one
		three.ID, three.MainNumber, three.Numbers, three.AccountUsers = "3", "+493023125300", []string{"+493023125301"}, []string{"account3"}
		r.Trunks["1"], r.Trunks["2"], r.Trunks["3"] = one, two, three
		did := r.DIDs["+494066969002"]
		did.DepartmentID = "d2"
		r.DIDs[did.Number] = did
		r.DIDs["+493023125301"] = DID{Number: "+493023125301", TrunkID: "3", DepartmentID: "d1", Destination: alice}
	}
	line := func(id string, change func(*Trunk)) func(*Routing) {
		return func(r *Routing) {
			tr := r.Trunks[id]
			change(&tr)
			r.Trunks[id] = tr
		}
	}
	single := func(r *Routing) { r.MultiCompany = false }
	// Line 2 is at a provider of its own
	apart := line("2", func(tr *Trunk) { tr.Domain, tr.Servers = "carrier-b.example", []string{"sip.carrier-b.example"} })
	for _, c := range []struct {
		name   string
		on     string // the line the call arrives on
		called string // the Request-URI's user; "s" is the registered contact
		to     string // the user of To when called is "s"
		change func(*Routing)
		rings  string  // "" for a refused call
		line   string  // the line it counts for, when not the one it is on
		why    Outcome // of a refused call, unknown_number when empty
	}{
		// The provider sends the line parameter: each call is on its line
		{name: "a number of this line", on: "1", called: "03023125001", rings: "alice"},
		{name: "the other company's number on its own line", on: "2", called: "04066969002", rings: "bob"},
		{name: "the other company's main number on its own line", on: "2", called: "04066969000", rings: "bob"},
		{name: "a call that names this line's account", on: "1", called: "s", to: "account1", rings: "alice"},

		// The provider drops it: the other company's calls are on line 1
		{name: "a number of another company", on: "1", called: "04066969002", rings: "bob", line: "2"},
		{name: "a number of another company in To", on: "1", called: "s", to: "+494066969002", rings: "bob", line: "2"},
		{name: "the main number of another company", on: "1", called: "04066969000", rings: "bob", line: "2"},
		{name: "a call that names another company's account", on: "1", called: "s", to: "account2", rings: "bob", line: "2"},
		{name: "a number of another company whose line is off", on: "1", called: "04066969002",
			change: line("2", func(tr *Trunk) { tr.Enabled = false }), line: "2", why: OutcomeNoRoute},
		{name: "a number of another company on a line of none", on: "1", called: "04066969002",
			change: line("1", func(tr *Trunk) { tr.Departments = nil }), rings: "bob", line: "2"},
		{name: "a number of another company on a line without a default destination", on: "1", called: "04066969002",
			change: line("1", func(tr *Trunk) { tr.Default = Ref{} }), rings: "bob", line: "2"},

		// Nothing says whose call it is
		{name: "a number nobody has", on: "1", called: "03023125777"},
		{name: "a call without a number", on: "1", called: "s"},
		{name: "the direct-dial digits of a number", on: "1", called: "s", to: "77"},
		{name: "a shared line, a number nobody has", on: "1", called: "03023125777", change: func(r *Routing) {
			apart(r)
			line("1", func(tr *Trunk) { tr.Departments = map[string]int{"d1": 0, "d2": 0} })(r)
			delete(r.Trunks, "3")
		}},

		// The other company is at another provider: what names no line is
		// this company's, and its provider cannot call the other's numbers
		{name: "a number nobody has, on a line of one company", on: "1", called: "03023125777", change: apart, rings: "alice"},
		{name: "a call without a number, on a line of one company", on: "1", called: "s", change: apart, rings: "alice"},
		{name: "direct-dial digits, on a line of one company", on: "1", called: "s", to: "77", change: apart, rings: "alice"},
		{name: "an account of the same name at another provider", on: "1", called: "s", to: "account2", change: apart, rings: "alice"},
		{name: "a number another company has at another provider", on: "1", called: "04066969002", change: apart},
		{name: "a main number another company has at another provider", on: "1", called: "04066969000", change: apart},
		{name: "a number of another company behind the same proxy", on: "1", called: "04066969002", change: func(r *Routing) {
			apart(r)
			line("1", func(tr *Trunk) { tr.Servers = []string{"sip.carrier-a.example", "proxy.example"} })(r)
			line("2", func(tr *Trunk) { tr.Servers = append(tr.Servers, "PROXY.example") })(r)
		}, rings: "bob", line: "2"},

		// The other company's line names the same server otherwise (#2728)
		{name: "a number of another company, one provider under two names", on: "1", called: "04066969002", change: func(r *Routing) {
			apart(r)
			line("1", func(tr *Trunk) { tr.SameAs = []string{"2"} })(r)
		}, rings: "bob", line: "2"},
		{name: "a number nobody has, one provider under two names", on: "1", called: "03023125777", change: func(r *Routing) {
			apart(r)
			line("1", func(tr *Trunk) { tr.SameAs = []string{"2"} })(r)
		}},
		{name: "a number of another company, the names lead elsewhere now", on: "1", called: "04066969002", change: func(r *Routing) {
			apart(r)
			line("1", func(tr *Trunk) { tr.MayBeSame = []string{"2"} })(r)
		}},
		{name: "the account of another company, the names lead elsewhere now", on: "1", called: "s", to: "account2", change: func(r *Routing) {
			apart(r)
			line("1", func(tr *Trunk) { tr.MayBeSame = []string{"2"} })(r)
		}},
		{name: "a number nobody has, the names lead elsewhere now", on: "1", called: "03023125777", change: func(r *Routing) {
			apart(r)
			line("1", func(tr *Trunk) { tr.MayBeSame = []string{"2"} })(r)
		}},
		{name: "a number of this line, the names lead elsewhere now", on: "1", called: "03023125001", change: func(r *Routing) {
			apart(r)
			line("1", func(tr *Trunk) { tr.MayBeSame = []string{"2"} })(r)
		}, rings: "alice"},

		// This company's other line has its calls too (#3456)
		{name: "a number of another line of the same company", on: "1", called: "03023125301", rings: "alice", line: "3"},
		{name: "the main number of another line of the same company", on: "1", called: "03023125300", rings: "alice", line: "3"},
		{name: "a call that names the account of the same company's other line", on: "1", called: "s", to: "account3", rings: "alice", line: "3"},
		{name: "an account both this company's line and one of the others have", on: "1", called: "s", to: "account2",
			change: line("3", func(tr *Trunk) { tr.AccountUsers = []string{"account2"} }), rings: "alice", line: "3"},
		{name: "a main number both companies' lines have", on: "1", called: "04066969000",
			change: line("1", func(tr *Trunk) { tr.MainNumber = "+494066969000" }), rings: "alice"},
		{name: "a main number of a line of no company", on: "1", called: "04066969000",
			change: line("2", func(tr *Trunk) { tr.Departments = nil }), rings: "bob", line: "2"},

		// A line two companies share
		{name: "a shared line whose default is the number's company's", on: "1", called: "04066969002",
			change: line("1", func(tr *Trunk) { tr.Departments, tr.Default = map[string]int{"d1": 0, "d2": 0}, bob }), rings: "bob", line: "2"},
		{name: "a shared line whose default is the other company's", on: "1", called: "04066969002",
			change: line("1", func(tr *Trunk) { tr.Departments = map[string]int{"d1": 0, "d2": 0} }), rings: "bob", line: "2"},
		{name: "a shared line, the main number of the other company's line", on: "1", called: "04066969000",
			change: line("1", func(tr *Trunk) { tr.Departments = map[string]int{"d1": 0, "d2": 0} }), rings: "bob", line: "2"},
		{name: "a shared line, the account of the other company's line", on: "1", called: "s", to: "account2",
			change: line("1", func(tr *Trunk) { tr.Departments = map[string]int{"d1": 0, "d2": 0} }), rings: "bob", line: "2"},
		{name: "a shared line whose default is the main number's company's", on: "1", called: "04066969000",
			change: line("1", func(tr *Trunk) { tr.Departments, tr.Default = map[string]int{"d1": 0, "d2": 0}, bob }), rings: "bob", line: "2"},
		{name: "a line whose default is a third company's", on: "1", called: "03023125301",
			change: func(r *Routing) { r.Departments[alice] = "d3" }, line: "3", why: OutcomeNoRoute},

		// One company: another line at the provider has its calls too
		{name: "single company, a number of another line", on: "1", called: "04066969002", change: single, rings: "bob", line: "2"},
		{name: "single company, another line's main number", on: "1", called: "04066969000", change: single, rings: "bob", line: "2"},
		{name: "single company, another line's account", on: "1", called: "s", to: "account2", change: single, rings: "bob", line: "2"},
		{name: "single company, a number of another line, no default destination", on: "1", called: "04066969002", change: func(r *Routing) {
			single(r)
			line("1", func(tr *Trunk) { tr.Default = Ref{} })(r)
		}, rings: "bob", line: "2"},
		{name: "single company, a number of another line that is off", on: "1", called: "04066969002", change: func(r *Routing) {
			single(r)
			line("2", func(tr *Trunk) { tr.Enabled = false })(r)
		}, line: "2", why: OutcomeNoRoute},
		{name: "single company, a number of a line at another provider", on: "1", called: "04066969002",
			change: func(r *Routing) { single(r); apart(r) }, rings: "alice"},
		{name: "single company, a main number at another provider", on: "1", called: "04066969000",
			change: func(r *Routing) { single(r); apart(r) }, rings: "alice"},
		{name: "single company, an account at another provider", on: "1", called: "s", to: "account2",
			change: func(r *Routing) { single(r); apart(r) }, rings: "alice"},
		{name: "single company, a main number a bridge at the same address has too", on: "1", called: "04066969000", change: func(r *Routing) {
			single(r)
			apart(r)
			bridge := r.Trunks["1"]
			bridge.ID, bridge.MainNumber, bridge.Numbers, bridge.Bridge = "0", "+494066969000", nil, &BridgeLink{Prefix: "8", LocalID: "srvhere"}
			r.Trunks["0"] = bridge
		}, rings: "alice"},
		{name: "single company, a number of this line", on: "1", called: "03023125001", change: single, rings: "alice"},
		{name: "single company, a number nobody has", on: "1", called: "03023125777", change: single, rings: "alice"},
		{name: "single company, a call without a number", on: "1", called: "s", change: single, rings: "alice"},
	} {
		t.Run(c.name, func(t *testing.T) {
			changes := []func(*Routing){companies}
			if c.change != nil {
				changes = append(changes, c.change)
			}
			h := newRoutingHarness(t, changes...)
			carrier := h.carrierA
			if c.on == "2" {
				carrier = h.carrierB
			}
			var headers map[string]string
			if c.called == "s" && c.to != "" {
				headers = map[string]string{"To": "<sip:" + c.to + "@pbx.example>"}
			}
			carrier.CallIn(c.called, asterisk.Party{Number: "03023125999"}, headers)
			h.settle()
			if got := h.a1.Ringing(); got != (c.rings == "alice") {
				t.Errorf("Alice rings: %v", got)
			}
			if got := h.b1.Ringing(); got != (c.rings == "bob") {
				t.Errorf("Bob rings: %v", got)
			}
			rec := h.call("c1")
			if other := slices.ContainsFunc(rec.Trace, func(s TraceStep) bool {
				return s.Result == TraceOtherLine && s.Target == trunkRef("1")
			}); other != (c.line != "" && !strings.Contains(c.name, "other company") && !strings.Contains(c.name, "third company")) {
				t.Errorf("the trace says that line 1 brought it for another: %v, %+v", other, rec.Trace)
			}
			if want := cmp.Or(c.line, c.on); rec.TrunkID != want || rec.From.TrunkID != want || rec.Legs[0].TrunkID != want ||
				callsOn(t, h, want) != map[bool]int{true: 1}[c.rings != ""] {
				t.Errorf("the call is on line %s, want %s", rec.TrunkID, want)
			}
			if c.to == "account2" && c.line != "" && rec.DID != "" {
				t.Errorf("the account stands as the number: %q", rec.DID)
			}
			if c.rings == "" {
				if rec.Outcome != cmp.Or(c.why, OutcomeUnknownNumber) || c.why == "" && (rec.Cause != asterisk.CauseUnallocated || rec.DepartmentID != "") {
					t.Errorf("record %+v", rec)
				}
			} else {
				carrier.HangUp()
			}
			h.assertClean()
		})
	}
}

// The emergency service may call back for an hour after an emergency call
// (#2581). A call back that arrives on another company's line is never
// refused: it goes where the number's own line sends it, and never to the
// other company, also while that line takes no calls. Once the hour is over
// the line's own rules hold again.
//
// Alice of d1 calls 112. Line 2 is d1's and takes no incoming calls; line 1,
// where the calls arrive, is d2's and sends unknown numbers to Bob.
func TestAnEmergencyCallBackOnAnotherCompanysLineIsNotRefused(t *testing.T) {
	alice, bob := Ref{Kind: DestinationExtension, ID: "alice"}, Ref{Kind: DestinationExtension, ID: "bob"}
	for _, c := range []struct {
		name      string
		emergency EmergencyRoute
		called    string
		to        string
		after     time.Duration
		apart     bool // line 2 is at another provider
		mayBe     bool // it was at the same one, and its name leads elsewhere now
		single    bool // both lines are one company's
		rings     bool
	}{
		{name: "one company, the direct number shown", emergency: EmergencyRoute{TrunkID: "2", CallerID: "+494066969002"}, called: "04066969002", single: true, rings: true},
		{name: "one company, the line's main number shown", emergency: EmergencyRoute{TrunkID: "2", CallerID: "+494066969000"}, called: "04066969000", single: true, rings: true},
		{name: "one company, the account called", emergency: EmergencyRoute{TrunkID: "2", CallerID: "+494066969000"},
			called: "s", to: "account2", single: true, rings: true},
		{name: "one company, after the hour", emergency: EmergencyRoute{TrunkID: "2", CallerID: "+494066969002"}, called: "04066969002",
			after: 61 * time.Minute, single: true},
		{name: "the direct number shown", emergency: EmergencyRoute{TrunkID: "2", CallerID: "+494066969002"}, called: "04066969002", rings: true},
		{name: "the line's main number shown", emergency: EmergencyRoute{TrunkID: "2", CallerID: "+494066969000"}, called: "04066969000", rings: true},
		{name: "the server's number shown, the account called", emergency: EmergencyRoute{TrunkID: "2", CallerID: "+494066969000"},
			called: "s", to: "account2", rings: true},
		{name: "the number's line at another provider", emergency: EmergencyRoute{TrunkID: "2", CallerID: "+494066969002"}, called: "04066969002",
			apart: true, rings: true},
		{name: "the account called, the names of the two lines lead elsewhere now", emergency: EmergencyRoute{TrunkID: "2", CallerID: "+494066969000"},
			called: "s", to: "account2", apart: true, mayBe: true, rings: true},
		{name: "the number called, the names of the two lines lead elsewhere now", emergency: EmergencyRoute{TrunkID: "2", CallerID: "+494066969002"},
			called: "04066969002", apart: true, mayBe: true, rings: true},
		{name: "after the hour", emergency: EmergencyRoute{TrunkID: "2", CallerID: "+494066969002"}, called: "04066969002", after: 61 * time.Minute},
	} {
		t.Run(c.name, func(t *testing.T) {
			h := newRoutingHarness(t, func(r *Routing) {
				r.MultiCompany = true
				r.Departments = map[Ref]string{alice: "d1", bob: "d2"}
				r.DepartmentKinds = map[DestinationKind]bool{DestinationExtension: true}
				r.Emergency = EmergencyRoute{TrunkID: "1"}
				r.DepartmentEmergency = map[string]EmergencyRoute{"d1": c.emergency}
				one, two := r.Trunks["1"], r.Trunks["2"]
				one.Departments, one.Default = map[string]int{"d2": 0}, bob
				two.Departments, two.Default, two.AccountUsers = map[string]int{"d1": 0}, alice, []string{"account2"}
				two.Inbound = false
				if c.single {
					r.MultiCompany, r.DepartmentEmergency, r.Emergency = false, nil, c.emergency
				}
				if !c.apart {
					two.Domain = one.Domain
				}
				if c.mayBe {
					one.MayBeSame, two.MayBeSame = []string{"2"}, []string{"1"}
				}
				r.Trunks["1"], r.Trunks["2"] = one, two
				did := r.DIDs["+494066969002"]
				did.Destination = alice
				r.DIDs[did.Number] = did
			})
			h.a1.Dial("112")
			h.advance(time.Minute)
			h.a1.HangUp()
			h.settle()
			if got := h.call("c1").CallerIDPresented; got != c.emergency.CallerID {
				t.Fatalf("the emergency call showed %q", got)
			}
			h.advance(c.after)
			var headers map[string]string
			if c.to != "" {
				headers = map[string]string{"To": "<sip:" + c.to + "@pbx.example>"}
			}
			h.carrierA.CallIn(c.called, asterisk.Party{Number: "04066969123"}, headers)
			h.settle()
			if h.a1.Ringing() != c.rings || h.b1.Ringing() {
				t.Errorf("alice rings %v, want %v; bob of the other company rings %v", h.a1.Ringing(), c.rings, h.b1.Ringing())
			}
			if c.rings {
				h.carrierA.HangUp()
			} else if rec := h.call("c2"); rec.Outcome != OutcomeNoRoute {
				t.Errorf("outcome %q", rec.Outcome)
			}
			h.settle()
			h.assertClean()
		})
	}
}

// A call taken to its number's own line stays up when the server restarts,
// though its channel is on the line it arrived on (#2708).
func TestACallOnItsNumbersOwnLineSurvivesARestart(t *testing.T) {
	bob := Ref{Kind: DestinationExtension, ID: "bob"}
	h := newRoutingHarness(t, func(r *Routing) {
		r.MultiCompany = true
		r.Departments = map[Ref]string{bob: "d2"}
		r.DepartmentKinds = map[DestinationKind]bool{DestinationExtension: true}
		one, two := r.Trunks["1"], r.Trunks["2"]
		one.Departments, two.Departments, two.Default, two.Domain = map[string]int{"d1": 0}, map[string]int{"d2": 0}, bob, one.Domain
		r.Trunks["1"], r.Trunks["2"] = one, two
	})
	h.carrierA.CallIn("04066969000", asterisk.Party{Number: "03023125999"}, nil)
	h.settle()
	h.b1.Answer()
	h.advance(time.Second)
	h.stopEngine()
	h.startEngine()
	h.ast.Disconnect()
	h.ast.Reconnect()
	h.advance(10 * time.Second)
	if !h.b1.TalksTo(h.carrierA) || callsOn(t, h, "2") != 1 {
		t.Fatalf("the call did not survive: %v", h.ast.Leftovers())
	}
	h.b1.HangUp()
	h.settle()
	if rec := h.call("c1"); rec.Outcome != OutcomeAnswered || rec.TrunkID != "2" {
		t.Errorf("record %+v", rec)
	}
	h.assertClean()
}

// callsOn is how many calls count against a line now.
func callsOn(t *testing.T, h *routingHarness, line string) int {
	t.Helper()
	states, err := h.eng.TrunkStates(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return states[line].Calls
}
