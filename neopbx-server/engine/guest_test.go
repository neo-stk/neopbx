package engine

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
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

// A guest whose browser is gone rings nobody and keeps nobody in a call.
func TestHangUpGuest(t *testing.T) {
	src := newGuests()
	h := newHarness(t, func(c *Config) { c.Guests = src })
	desk := h.user("desk", "301", "Support desk")
	d1 := h.device(desk, "d1", fake.Behaviour{})
	visitor := h.ast.AddPhone("gst-w1-1", asterisk.Party{Name: "Website"}, fake.Behaviour{})
	hangUp := func(id string, want bool) {
		t.Helper()
		up, err := h.eng.HangUpGuest(context.Background(), id)
		if err != nil || up != want {
			t.Fatalf("hang up %q: %v %v", id, up, err)
		}
		h.settle()
	}
	for _, answered := range []bool{false, true} {
		src.claimed = map[string]bool{}
		src.grants["gst-w1-1"] = Guest{ID: "gst-w1-1/a", Name: "Pia Winter", Destination: Ref{Kind: DestinationExtension, ID: desk.ID}}
		visitor.DialFrom("neopbx-guests", GuestTarget, "guest")
		h.settle()
		if answered {
			d1.Answer()
			h.settle()
		}
		hangUp("", false)
		hangUp("gst-w1-1/b", false)
		if d1.Calls() != 1 {
			t.Fatal("another call's end ended this one")
		}
		hangUp("gst-w1-1/a", true)
		if d1.Calls() != 0 || visitor.Calls() != 0 {
			t.Errorf("answered %v: the call goes on without its guest", answered)
		}
		hangUp("gst-w1-1/a", false)
	}
	h.assertClean()
}

// A guest whose page was loaded again calls anew and is back in their call:
// while they talk, and while they wait with music. Where only their old
// channel hears what plays, the new one is refused and the call stays.
func TestAGuestComesBackIntoTheirCall(t *testing.T) {
	for _, tc := range []struct {
		name  string
		dest  DestinationKind
		stage func(h *harness, desk *fake.Phone)
		back  bool
	}{
		{"talking", DestinationExtension, func(h *harness, desk *fake.Phone) { desk.Answer(); h.settle() }, true},
		{"waiting with music", "wait", func(*harness, *fake.Phone) {}, true},
		{"an announcement", "wait", func(h *harness, _ *fake.Phone) { h.advance(1100 * time.Millisecond) }, false},
		{"ringing", DestinationExtension, func(*harness, *fake.Phone) {}, false},
		{"music before the answer", "early", func(*harness, *fake.Phone) {}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src := newGuests()
			dests := NewDestinations(30 * time.Second)
			dests.Register("wait", ResolverFunc(func(*Call, Ref) (Application, error) { return waitThenAnnounce{}, nil }))
			dests.Register("early", ResolverFunc(func(*Call, Ref) (Application, error) { return earlyMusic{}, nil }))
			h := newHarness(t, func(c *Config) { c.Guests, c.Destinations = src, dests })
			desk := h.user("desk", "301", "Support desk")
			d1 := h.device(desk, "d1", fake.Behaviour{})
			before := h.ast.AddPhone("gst-w1-1", asterisk.Party{Name: "Website"}, fake.Behaviour{})
			after := h.ast.AddPhone("gst-w1-2", asterisk.Party{Name: "Website"}, fake.Behaviour{})
			own := Guest{ID: "a", Name: "Pia Winter", Destination: Ref{Kind: tc.dest, ID: desk.ID}}
			src.grants["gst-w1-1"] = own
			own.Back = true
			src.grants["gst-w1-2"] = own
			before.DialFrom("neopbx-guests", GuestTarget, "guest")
			h.settle()
			tc.stage(h, d1)
			answers, legs := h.ast.Count("answer "), len(h.call("c1").Legs)
			after.DialFrom("neopbx-guests", GuestTarget, "guest")
			h.settle()
			if got := after.Calls() == 1; got != tc.back {
				t.Fatalf("the new page is in the call: %v", got)
			}
			if got := before.Calls() == 1; got == tc.back {
				t.Fatalf("the old page is in the call: %v", got)
			}
			// One that is refused is refused at once, not taken into the call first
			if !tc.back && (h.ast.Count("answer ") != answers || len(h.call("c1").Legs) != legs) {
				t.Errorf("the new page was answered, or is in the record of the call: %+v", h.call("c1").Legs)
			}
			if tc.dest == DestinationExtension && tc.back && !after.TalksTo(d1) {
				t.Error("the guest does not talk to the desk")
			}
			if len(src.endedIDs()) != 0 {
				t.Error("the call ended")
			}
			if up, err := h.eng.HangUpGuest(context.Background(), "a"); !up || err != nil {
				t.Fatalf("hang up: %v %v", up, err)
			}
			h.settle()
			if after.Calls()+before.Calls()+d1.Calls() != 0 {
				t.Error("somebody is left in the call")
			}
			if rec := h.call("c1"); rec.Outcome == "" || rec.EndedBy != EndedByCaller {
				t.Errorf("record %+v", rec)
			}
			h.advance(5 * time.Second)
			h.assertClean()
		})
	}
}

// earlyMusic lets the caller hear music in a bridge without answering them.
type earlyMusic struct{}

func (earlyMusic) Name() string                               { return "early" }
func (earlyMusic) Event(c *Call, leg *Leg, ev asterisk.Event) {}
func (earlyMusic) Leave(c *Call)                              {}
func (earlyMusic) Timer(c *Call, name string)                 {}
func (earlyMusic) Enter(c *Call) {
	id := asterisk.BridgeID(c.ID + "-early")
	c.e.bridges[id] = c
	_ = c.Do("early music", func(ctx context.Context, p asterisk.Port) error {
		if _, err := p.CreateBridge(ctx, asterisk.BridgeRequest{ID: id, Type: asterisk.BridgeHolding}); err != nil {
			return err
		}
		return p.AddToBridge(ctx, id, c.caller.Channel, asterisk.BridgeOptions{Role: "participant"})
	})
	c.holdBridge, c.holdBridgeAlive = id, true
}

// A visitor chooses their name, a colleague's or a number too. What the phones,
// the call log and the live board show says that they are on the website.
func TestAGuestIsShownAsAWebsiteVisitor(t *testing.T) {
	src := newGuests()
	h := newHarness(t, func(c *Config) {
		c.Guests, c.GuestText = src, func(name string) string { return "Website: " + name }
	})
	desk := h.user("desk", "301", "Support desk")
	d1 := h.device(desk, "d1", fake.Behaviour{})
	src.grants["gst-w1-1"] = Guest{ID: "a", Name: "301", Destination: Ref{Kind: DestinationExtension, ID: desk.ID}}
	visitor := h.ast.AddPhone("gst-w1-1", asterisk.Party{Name: "Website"}, fake.Behaviour{})
	visitor.DialFrom("neopbx-guests", GuestTarget, "guest")
	h.settle()
	if got := d1.ShownCaller(); got.Name != "Website: 301" || got.Number != "website" {
		t.Errorf("the phone shows %+v", got)
	}
	if from := h.call("c1").From; from.Name != "Website: 301" || from.Number != "" || from.Extension != "" {
		t.Errorf("the call log has %+v", from)
	}
	if live := h.liveCalls(); len(live) != 1 || live[0].From.Name != "Website: 301" {
		t.Errorf("the live board has %+v", live)
	}
	visitor.HangUp()
	h.settle()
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
