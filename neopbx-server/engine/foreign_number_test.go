package engine

import (
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
)

// In multi-company mode a line's default destination never takes a call for
// another company's line, however the call was matched to this one; every
// other call goes where it always did, so no real call is lost (#2666).
//
// Alice is of company d1 and Bob of d2. Line 1 is d1's, line 2 d2's and
// line 3 d1's second one. Lines 1 and 2 are accounts at one provider. A
// provider that drops the contact's line parameter has d2's call arrive on
// line 1, as line 1 is found by the address both share.
func TestACallForAnotherCompanysNumberIsRefused(t *testing.T) {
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
		r.DIDs["+493023125301"] = DID{Number: "+493023125301", TrunkID: "3", DepartmentID: "d1", Destination: bob}
	}
	line := func(id string, change func(*Trunk)) func(*Routing) {
		return func(r *Routing) {
			tr := r.Trunks[id]
			change(&tr)
			r.Trunks[id] = tr
		}
	}
	single := func(r *Routing) { r.MultiCompany = false }
	for _, c := range []struct {
		name   string
		on     string // the line the call arrives on
		called string // the Request-URI's user; "s" is the registered contact
		to     string // the user of To when called is "s"
		change func(*Routing)
		rings  string // "" for a refused call
	}{
		// The provider sends the line parameter: each call is on its line
		{name: "a number of this line", on: "1", called: "03023125001", rings: "alice"},
		{name: "the other company's number on its own line", on: "2", called: "04066969002", rings: "bob"},
		{name: "the other company's main number on its own line", on: "2", called: "04066969000", rings: "bob"},
		{name: "a call that names this line's account", on: "1", called: "s", to: "account1", rings: "alice"},

		// The provider drops it: the other company's calls are on line 1
		{name: "a number of another company", on: "1", called: "04066969002"},
		{name: "a number of another company in To", on: "1", called: "s", to: "+494066969002"},
		{name: "the main number of another company", on: "1", called: "04066969000"},
		{name: "a call that names another company's account", on: "1", called: "s", to: "account2"},
		{name: "a number of another company whose line is off", on: "1", called: "04066969002",
			change: line("2", func(tr *Trunk) { tr.Enabled = false })},
		{name: "a number of another company on a line of none", on: "1", called: "04066969002",
			change: line("1", func(tr *Trunk) { tr.Departments = nil })},
		{name: "a number of another company on a line without a default destination", on: "1", called: "04066969002",
			change: line("1", func(tr *Trunk) { tr.Default = Ref{} })},

		// This company's calls and those for nobody take the default
		{name: "a number of another line of the same company", on: "1", called: "03023125301", rings: "alice"},
		{name: "the main number of another line of the same company", on: "1", called: "03023125300", rings: "alice"},
		{name: "a call that names the account of the same company's other line", on: "1", called: "s", to: "account3", rings: "alice"},
		{name: "a number nobody has", on: "1", called: "03023125777", rings: "alice"},
		{name: "a call without a number", on: "1", called: "s", rings: "alice"},
		{name: "the direct-dial digits of a number", on: "1", called: "s", to: "77", rings: "alice"},
		{name: "a main number both companies' lines have", on: "1", called: "04066969000",
			change: line("1", func(tr *Trunk) { tr.MainNumber = "+494066969000" }), rings: "alice"},
		{name: "a main number of a line of no company", on: "1", called: "04066969000",
			change: line("2", func(tr *Trunk) { tr.Departments = nil }), rings: "alice"},
		{name: "an account of the same name at another provider", on: "1", called: "s", to: "account2",
			change: line("2", func(tr *Trunk) { tr.Domain = "carrier-b.example" }), rings: "alice"},

		// A line two companies share
		{name: "a shared line whose default is the number's company's", on: "1", called: "04066969002",
			change: line("1", func(tr *Trunk) { tr.Departments, tr.Default = map[string]int{"d1": 0, "d2": 0}, bob }), rings: "bob"},
		{name: "a shared line whose default is the other company's", on: "1", called: "04066969002",
			change: line("1", func(tr *Trunk) { tr.Departments = map[string]int{"d1": 0, "d2": 0} })},

		// One company: nothing changes
		{name: "single company, a number of another line", on: "1", called: "04066969002", change: single, rings: "alice"},
		{name: "single company, another line's main number", on: "1", called: "04066969000", change: single, rings: "alice"},
		{name: "single company, another line's account", on: "1", called: "s", to: "account2", change: single, rings: "alice"},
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
			if c.rings == "" {
				if rec := h.call("c1"); rec.Outcome != OutcomeUnknownNumber || rec.Cause != asterisk.CauseUnallocated || rec.DepartmentID != "" {
					t.Errorf("record %+v", rec)
				}
			} else {
				carrier.HangUp()
			}
			h.assertClean()
		})
	}
}
