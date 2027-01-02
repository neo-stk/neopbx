package engine

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/neo-stk/neopbx/neopbx-server/asterisk"
	"github.com/neo-stk/neopbx/neopbx-server/asterisk/fake"
)

// guests is a GuestSource with grants by endpoint; each is claimed once.
type guests struct {
	mu      sync.Mutex
	grants  map[string]Guest
	claimed map[string]bool
	ended   []string
}

func (g *guests) ClaimGuest(_ context.Context, resource string) (Guest, bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	x, ok := g.grants[resource]
	if !ok || g.claimed[resource] {
		return Guest{}, false
	}
	g.claimed[resource] = true
	return x, true
}

func (g *guests) GuestEnded(id string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.ended = append(g.ended, id)
}

func (g *guests) endedIDs() []string {
	g.mu.Lock()
	defer g.mu.Unlock()
	return append([]string(nil), g.ended...)
}

func newGuests() *guests {
	return &guests{grants: map[string]Guest{}, claimed: map[string]bool{}}
}

// A visitor's call reaches the one destination of its grant, whatever it
// dials, and only once per grant.
func TestGuestCallReachesOnlyItsDestination(t *testing.T) {
	src := newGuests()
	h := newHarness(t, func(c *Config) { c.Guests = src })
	desk := h.user("desk", "301", "Support desk")
	other := h.user("boss", "200", "Clara")
	d1 := h.device(desk, "d1", fake.Behaviour{})
	o1 := h.device(other, "o1", fake.Behaviour{})
	src.grants["gst-w1-1"] = Guest{ID: "gst-w1-1", Name: "Pia (website)", DepartmentID: "4",
		Destination: Ref{Kind: DestinationExtension, ID: desk.ID}, MaxDuration: time.Minute}
	visitor := h.ast.AddPhone("gst-w1-1", asterisk.Party{Name: "Website"}, fake.Behaviour{})

	visitor.DialFrom("neopbx-guests", GuestTarget, "guest")
	h.settle()
	if !d1.Ringing() || o1.Ringing() {
		t.Fatalf("desk rings %v, other rings %v", d1.Ringing(), o1.Ringing())
	}
	d1.Answer()
	h.settle()
	if !visitor.TalksTo(d1) {
		t.Fatal("the visitor does not talk to the desk")
	}
	rec := h.call("c1")
	if rec.Direction != DirectionInbound || rec.DepartmentID != "4" || rec.From.Name != "Pia (website)" || rec.To.ExtensionID != desk.ID {
		t.Errorf("record %+v", rec)
	}
	// The call ends at the grant's longest time.
	h.advance(time.Minute + time.Second)
	if visitor.Calls() != 0 || d1.Calls() != 0 {
		t.Fatal("the call outlived its grant")
	}
	if got := src.endedIDs(); len(got) != 1 || got[0] != "gst-w1-1" {
		t.Errorf("ended %v", got)
	}
	// The same grant makes no second call.
	visitor.DialFrom("neopbx-guests", GuestTarget, "guest")
	h.settle()
	if d1.Ringing() || visitor.Calls() != 0 {
		t.Error("a used grant called again")
	}
	if h.call("c2").Outcome != OutcomeFailed {
		t.Errorf("outcome %s", h.call("c2").Outcome)
	}
	h.assertClean()
}

// What else a guest endpoint might send is refused before any routing.
func TestGuestCallsWithoutAGrantAreRefused(t *testing.T) {
	src := newGuests()
	h := newHarness(t, func(c *Config) { c.Guests = src })
	desk := h.user("desk", "301", "Support desk")
	d1 := h.device(desk, "d1", fake.Behaviour{})
	src.grants["gst-w1-1"] = Guest{ID: "gst-w1-1", Destination: Ref{Kind: DestinationExtension, ID: desk.ID}}
	granted := h.ast.AddPhone("gst-w1-1", asterisk.Party{}, fake.Behaviour{})
	stranger := h.ast.AddPhone("gst-w1-2", asterisk.Party{}, fake.Behaviour{})
	device := h.ast.AddPhone("dev-x9", asterisk.Party{}, fake.Behaviour{})

	// Another number than the target.
	granted.DialFrom("neopbx-guests", "301", "guest")
	// A slot without a grant.
	stranger.DialFrom("neopbx-guests", GuestTarget, "guest")
	// A device's endpoint that claims to be a guest.
	device.DialFrom("neopbx-guests", GuestTarget, "guest")
	h.settle()
	if d1.Ringing() {
		t.Fatal("a refused guest call rang the desk")
	}
	for _, id := range []string{"c1", "c2", "c3"} {
		if rec := h.call(id); rec.Outcome != OutcomeFailed {
			t.Errorf("%s: %s", id, rec.Outcome)
		}
	}
	// The grant was not used up by the call to another number.
	granted.DialFrom("neopbx-guests", GuestTarget, "guest")
	h.settle()
	if !d1.Ringing() {
		t.Error("the grant's own call does not ring")
	}
	granted.HangUp()
	h.settle()
	h.assertClean()
}

// Without a GuestSource every guest call is refused.
func TestGuestCallsNeedAGuestSource(t *testing.T) {
	h := newHarness(t)
	desk := h.user("desk", "301", "Support desk")
	d1 := h.device(desk, "d1", fake.Behaviour{})
	visitor := h.ast.AddPhone("gst-w1-1", asterisk.Party{}, fake.Behaviour{})
	visitor.DialFrom("neopbx-guests", GuestTarget, "guest")
	h.settle()
	if d1.Ringing() || h.call("c1").Outcome != OutcomeFailed {
		t.Error("a guest call went through without a source")
	}
	h.assertClean()
}
