package engine

import (
	"context"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
)

// ringBothApp rings the devices of two extensions at once, as a ring
// group does.
type ringBothApp struct{ a, b Extension }

func (r *ringBothApp) Name() string { return "ring_both_test" }
func (r *ringBothApp) Enter(c *Call) {
	c.RingDevices(r.a, 30*time.Second)
	c.RingDevices(r.b, 30*time.Second)
	c.SetRinging(r.a.ID)
}
func (r *ringBothApp) Event(c *Call, leg *Leg, _ asterisk.Event) {
	if leg == c.Caller() && leg.Gone {
		c.End(OutcomeCancelled, EndedByCaller, asterisk.CauseNormal)
	}
}
func (r *ringBothApp) Timer(*Call, string) {}
func (r *ringBothApp) Leave(*Call)         {}

// A decline stops only the declining person's phones: the call keeps
// ringing for everyone else it rings for (decision P144).
func TestADeclineStopsOnlyTheDecliningPersonsPhones(t *testing.T) {
	bob := Extension{ID: "bob", Number: "202", Name: "Bob", DepartmentID: "d1"}
	kim := Extension{ID: "kim", Number: "203", Name: "Kim", DepartmentID: "d1"}
	dests := NewDestinations(30 * time.Second)
	dests.Register(DestinationExtension, ResolverFunc(func(c *Call, ref Ref) (Application, error) {
		return &ringBothApp{a: bob, b: kim}, nil
	}))
	h := newHarness(t, func(c *Config) { c.Destinations = dests })
	alice := Extension{ID: "alice", Number: "201", Name: "Alice", DepartmentID: "d1"}
	h.dir.AddExtension(alice)
	h.dir.AddExtension(bob)
	h.dir.AddExtension(kim)
	a1 := h.device(alice, "a1", fake.Behaviour{})
	b1 := h.device(bob, "b1", fake.Behaviour{})
	b2 := h.device(bob, "b2", fake.Behaviour{})
	k1 := h.device(kim, "k1", fake.Behaviour{})
	a1.Dial("202")
	h.settle()
	if !b1.Ringing() || !b2.Ringing() || !k1.Ringing() {
		t.Fatalf("before the decline: bob %v %v, kim %v", b1.Ringing(), b2.Ringing(), k1.Ringing())
	}
	if err := h.eng.HangUpRinging(context.Background(), "c1", "bob"); err != nil {
		t.Fatal(err)
	}
	h.settle()
	if b1.Ringing() || b2.Ringing() {
		t.Error("Bob's phones still ring after he declined")
	}
	if !k1.Ringing() {
		t.Error("Kim's phone stopped when Bob declined")
	}
	if a1.Calls() != 1 {
		t.Errorf("Alice has %d calls after Bob declined, want 1", a1.Calls())
	}
	a1.HangUp()
	h.settle()
}
