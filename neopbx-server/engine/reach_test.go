package engine

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
)

// twoCompanies is the routing harness in multi-company mode with Carol
// (203) in a second company d2. Every extension is listed in
// Routing.Departments, as the store's directory lists them.
func twoCompanies(t *testing.T, multi bool, change ...func(*Routing)) (*routingHarness, *fake.Phone) {
	t.Helper()
	h := newRoutingHarness(t, append([]func(*Routing){func(r *Routing) {
		r.MultiCompany = multi
		r.Departments = map[Ref]string{
			{Kind: DestinationExtension, ID: "alice"}: "d1",
			{Kind: DestinationExtension, ID: "bob"}:   "d1",
			{Kind: DestinationExtension, ID: "carol"}: "d2",
		}
		r.DepartmentKinds = map[DestinationKind]bool{DestinationExtension: true}
	}}, change...)...)
	carol := Extension{ID: "carol", Number: "203", Name: "Carol", DepartmentID: "d2"}
	h.dir.AddExtension(carol)
	return h, h.device(carol, "c1", fake.Behaviour{})
}

func TestReachesKeepsCompaniesApart(t *testing.T) {
	r := &Routing{MultiCompany: true,
		Departments:     map[Ref]string{{Kind: "queue", ID: "1"}: "d1", {Kind: "queue", ID: "2"}: "d2"},
		DepartmentKinds: map[DestinationKind]bool{"queue": true}}
	cases := []struct {
		from string
		to   Ref
		want bool
	}{
		{"d1", Ref{Kind: "queue", ID: "1"}, true},
		{"d1", Ref{Kind: "queue", ID: "2"}, false},
		// A record of a known kind that the directory does not list.
		{"d1", Ref{Kind: "queue", ID: "9"}, false},
		// Outside numbers are no record of a company.
		{"d1", Ref{Kind: "external_number", ID: "+493023125999"}, true},
		// A call without a department (a trunk's default destination).
		{"", Ref{Kind: "queue", ID: "2"}, true},
	}
	for _, c := range cases {
		if got := r.Reaches(c.from, c.to); got != c.want {
			t.Errorf("Reaches(%q, %v) = %v, want %v", c.from, c.to, got, c.want)
		}
	}
	r.MultiCompany = false
	if !r.Reaches("d1", Ref{Kind: "queue", ID: "2"}) {
		t.Error("single-company mode keeps departments apart")
	}
	var none *Routing
	if !none.Reaches("d1", Ref{Kind: "queue", ID: "2"}) {
		t.Error("no routing data refuses internal calls")
	}
}

// In multi-company mode another company's extension is a number the
// caller does not know (#493); in single-company mode it rings.
func TestDiallingAnotherCompanysExtensionIsUnknown(t *testing.T) {
	h, carol := twoCompanies(t, true)
	h.a1.Dial("203")
	h.settle()
	if carol.Ringing() {
		t.Fatal("Carol of another company rings")
	}
	if rec := h.call("c1"); rec.Outcome != OutcomeUnknownNumber || rec.Cause != asterisk.CauseUnallocated {
		t.Fatalf("record %+v", rec)
	}
	d, err := h.eng.Route(context.Background(), "alice", "a1", "203", false)
	if err != nil || d.Kind != DecideUnknown {
		t.Fatalf("dry run %+v %v", d, err)
	}
	// Bob of the same company is still reached.
	h.a1.Dial("202")
	h.settle()
	if !h.b1.Ringing() {
		t.Fatal("Bob of the same company does not ring")
	}
	h.a1.HangUp()
	h.assertClean()

	h2, carol2 := twoCompanies(t, false)
	h2.a1.Dial("203")
	h2.settle()
	if !carol2.Ringing() {
		t.Fatal("single-company mode: Carol does not ring")
	}
	h2.a1.HangUp()
	h2.assertClean()
}

// A DID or inbound rule of one company that points at an extension that
// moved to another company does not reach it.
func TestADIDDoesNotReachAnExtensionThatMovedToAnotherCompany(t *testing.T) {
	h, carol := twoCompanies(t, true, func(r *Routing) {
		d := r.DIDs["+493023125001"]
		d.Destination = Ref{Kind: DestinationExtension, ID: "carol"}
		r.DIDs[d.Number] = d
		r.Inbound = []InboundRule{{ID: "i1", DID: "+493023125002", Pattern: "*", Destination: Ref{Kind: DestinationExtension, ID: "carol"}}}
	})
	h.carrierA.CallIn("03023125001", asterisk.Party{Number: "04066969123"}, nil)
	h.carrierA.CallIn("03023125002", asterisk.Party{Number: "04066969124"}, nil)
	h.settle()
	if carol.Ringing() {
		t.Fatal("Carol of another company rings for a DID of d1")
	}
	for _, id := range []string{"c1", "c2"} {
		if rec := h.call(id); rec.Outcome != OutcomeNoRoute {
			t.Fatalf("%s: %+v", id, rec)
		}
	}
	h.assertClean()
}

// Every path that sends a call on resolves through the registry, which
// refuses another company's destination; Forward refuses it too, with
// its own result for the journal.
func TestForwardAndTheRegistryRefuseAnotherCompany(t *testing.T) {
	var forward string
	var resolveErr error
	dests := NewDestinations(30 * time.Second)
	dests.Register("probe", ResolverFunc(func(c *Call, ref Ref) (Application, error) {
		forward = c.Forward(Ref{Kind: DestinationExtension, ID: "alice"}, Ref{Kind: DestinationExtension, ID: "carol"})
		_, resolveErr = c.Destinations().Application(c, Ref{Kind: DestinationExtension, ID: "carol"})
		return &announce{media: "sound:x"}, nil
	}))
	h, _ := twoCompanies(t, true, func(r *Routing) {
		r.Departments[Ref{Kind: "probe", ID: "p"}] = "d1"
		d := r.DIDs["+493023125001"]
		d.Destination = Ref{Kind: "probe", ID: "p"}
		r.DIDs[d.Number] = d
	})
	h.stopEngine()
	h.cfg.Destinations = dests
	h.cfg.Route = nil
	h.startEngine()
	h.carrierA.CallIn("03023125001", asterisk.Party{Number: "04066969123"}, nil)
	h.advance(10 * time.Second)
	if forward != ForwardRefused {
		t.Errorf("Forward = %q, want %q", forward, ForwardRefused)
	}
	if !errors.Is(resolveErr, ErrUnreachable) {
		t.Errorf("Application = %v, want ErrUnreachable", resolveErr)
	}
	h.assertClean()
}

// A forward stays in the company of the record that forwards, also for a
// call without a company of its own (#1783): Alice's forward to Carol of
// another company is refused on a call that came in on a number of no
// department.
func TestAForwardStaysInTheForwardingRecordsCompany(t *testing.T) {
	var forward string
	dests := NewDestinations(30 * time.Second)
	dests.Register("probe", ResolverFunc(func(c *Call, ref Ref) (Application, error) {
		forward = c.Forward(Ref{Kind: DestinationExtension, ID: "alice"}, Ref{Kind: DestinationExtension, ID: "carol"})
		return &announce{media: "sound:x"}, nil
	}))
	h, _ := twoCompanies(t, true, func(r *Routing) {
		d := r.DIDs["+493023125001"]
		d.Destination, d.DepartmentID = Ref{Kind: "probe", ID: "p"}, ""
		r.DIDs[d.Number] = d
	})
	h.stopEngine()
	h.cfg.Destinations = dests
	h.cfg.Route = nil
	h.startEngine()
	h.carrierA.CallIn("03023125001", asterisk.Party{Number: "04066969123"}, nil)
	h.advance(10 * time.Second)
	if rec := h.call("c1"); rec.DepartmentID != "" {
		t.Fatalf("the call has the department %q", rec.DepartmentID)
	}
	if forward != ForwardRefused {
		t.Errorf("Forward = %q, want %q", forward, ForwardRefused)
	}
	h.assertClean()
}
