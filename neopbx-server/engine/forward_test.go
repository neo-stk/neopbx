package engine

import (
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
)

// endNow is an application that ends the call at once and notes it ran.
type endNow struct{ ran *int }

func (a endNow) Name() string { return "end_now" }
func (a endNow) Enter(c *Call) {
	*a.ran++
	c.End(OutcomeFeature, EndedBySystem, asterisk.CauseNormal)
}
func (a endNow) Event(*Call, *Leg, asterisk.Event) {}
func (a endNow) Timer(*Call, string)               {}
func (a endNow) Leave(*Call)                       {}

func TestFeatureCodesRunTheirHandler(t *testing.T) {
	ran := 0
	var got FeatureCall
	features := NewDialCodes(StaticDialCodes{{Code: "*30", Feature: "status.available"}, {Code: "*8", Feature: "test.with_arg"}})
	features.Handle("status.available", false, func(c *Call, fc FeatureCall) Application {
		got = fc
		return endNow{&ran}
	})
	features.Handle("test.with_arg", true, func(c *Call, fc FeatureCall) Application {
		got = fc
		return endNow{&ran}
	})
	h := newHarness(t, func(c *Config) { c.DialCodes = features })
	alice := h.user("alice", "201", "Alice")
	a1 := h.device(alice, "a1", fake.Behaviour{})
	a1.Dial("*30")
	h.settle()
	if ran != 1 || got.Code.Feature != "status.available" || got.From.ID != "alice" || got.Device.ID != "a1" {
		t.Fatalf("ran %d, got %+v", ran, got)
	}
	if rec := h.call("c1"); rec.Outcome != OutcomeFeature || rec.To.Number != "*30" || rec.Direction != DirectionInternal {
		t.Fatalf("record %+v", rec)
	}
	// A feature that takes an argument gets what followed its code.
	a1.Dial("*8202")
	h.settle()
	if ran != 2 || got.Code.Feature != "test.with_arg" || got.Arg != "202" {
		t.Fatalf("ran %d, got %+v", ran, got)
	}
	// A code with no handler, or one that takes no argument followed by
	// digits, is no feature: the number is unknown.
	a1.Dial("*309")
	h.settle()
	if ran != 2 || h.call("c3").Outcome != OutcomeUnknownNumber {
		t.Fatalf("ran %d, record %+v", ran, h.call("c3"))
	}
	h.assertClean()
}

// An emergency number and a number behind the anonymous prefix are never
// feature codes, even when someone saved such a code.
func TestEmergencyNumbersAreNeverFeatureCodes(t *testing.T) {
	ran := 0
	features := NewDialCodes(StaticDialCodes{{Code: "#31#", Feature: "x"}, {Code: "#", Feature: "y"}})
	features.Handle("x", false, func(c *Call, fc FeatureCall) Application { return endNow{&ran} })
	features.Handle("y", true, func(c *Call, fc FeatureCall) Application { return endNow{&ran} })
	h := newHarness(t, func(c *Config) {
		c.DialCodes = features
		c.Routing = StaticRouting{R: &Routing{Plan: germany(t), Emergency: EmergencyRoute{TrunkID: "1", CallerID: "+493023125000"},
			Trunks: map[string]Trunk{"1": {ID: "1", Enabled: true, Outbound: true, MainNumber: "+493023125000"}}}}
	})
	alice := h.user("alice", "201", "Alice")
	a1 := h.device(alice, "a1", fake.Behaviour{})
	carrier := h.ast.AddPhone("trk-1", asterisk.Party{}, fake.Behaviour{AnswerAfter: time.Second})
	a1.Dial("#31#112")
	h.advance(2 * time.Second)
	if ran != 0 {
		t.Fatal("the anonymous prefix ran a feature")
	}
	if d := carrier.Dials(); len(d) != 1 || d[0].Number != "112" || !a1.TalksTo(carrier) {
		t.Fatalf("the emergency call did not go out: %+v", d)
	}
	a1.HangUp()
	h.assertClean()
}

func TestForwardRefusesLoopsAndEndsAfterMaxForwards(t *testing.T) {
	c := &Call{}
	a, b := Ref{Kind: DestinationExtension, ID: "a"}, Ref{Kind: DestinationExtension, ID: "b"}
	if r := c.countForward(a, b); r != "" {
		t.Fatalf("a to b: %q", r)
	}
	if r := c.countForward(b, a); r != ForwardLoop {
		t.Fatalf("b back to a: %q", r)
	}
	for i := 0; i < MaxForwards-1; i++ {
		if r := c.countForward(Ref{}, Ref{Kind: "external_number", ID: string(rune('0' + i))}); r != "" {
			t.Fatalf("forward %d: %q", i+2, r)
		}
	}
	if r := c.countForward(Ref{}, Ref{Kind: "external_number", ID: "x"}); r != ForwardLimit || c.Forwards() != MaxForwards {
		t.Fatalf("forward past the limit: %q after %d", r, c.Forwards())
	}
}

// busyProbe records whether the callee's extension was on another call
// when the call reached it.
type busyProbe struct {
	user   string
	onCall *bool
}

func (p busyProbe) Name() string { return "probe" }
func (p busyProbe) Enter(c *Call) {
	*p.onCall = c.ExtensionOnCall(p.user)
	c.End(OutcomeBusy, EndedBySystem, asterisk.CauseBusy)
}
func (p busyProbe) Event(*Call, *Leg, asterisk.Event) {}
func (p busyProbe) Timer(*Call, string)               {}
func (p busyProbe) Leave(*Call)                       {}

func TestExtensionOnCallSeesAnsweredAndPlacedCalls(t *testing.T) {
	var onCall bool
	probing := false
	dests := NewDestinations(30 * time.Second)
	base, _ := dests.m[DestinationExtension]
	dests.Register(DestinationExtension, ResolverFunc(func(c *Call, ref Ref) (Application, error) {
		if probing {
			return busyProbe{user: ref.ID, onCall: &onCall}, nil
		}
		return base.Resolve(c, ref)
	}))
	h := newHarness(t, func(c *Config) { c.Destinations = dests })
	alice := h.user("alice", "201", "Alice")
	bob := h.user("bob", "202", "Bob")
	carol := h.user("carol", "203", "Carol")
	a1 := h.device(alice, "a1", fake.Behaviour{})
	b1 := h.device(bob, "b1", fake.Behaviour{AnswerAfter: time.Second})
	c1 := h.device(carol, "c1", fake.Behaviour{})

	// Bob rings: not on a call yet.
	probing = true
	c1.Dial("202")
	h.settle()
	if onCall {
		t.Fatal("Bob counts as on a call with no call")
	}
	probing = false
	a1.Dial("202")
	h.settle()
	// Alice placed a call that still rings: she is on a call, Bob not
	// yet.
	probing = true
	c1.Dial("201")
	h.settle()
	if !onCall {
		t.Fatal("Alice placed a call and does not count as on a call")
	}
	c1.Dial("202")
	h.settle()
	if onCall {
		t.Fatal("Bob counts as on a call while it only rings")
	}
	probing = false
	h.advance(2 * time.Second)
	if !b1.TalksTo(a1) {
		t.Fatal("Alice and Bob do not talk")
	}
	probing = true
	c1.Dial("202")
	h.settle()
	if !onCall {
		t.Fatal("Bob answered a call and does not count as on a call")
	}
	a1.HangUp()
	h.settle()
	c1.Dial("202")
	h.settle()
	if onCall {
		t.Fatal("Bob still counts as on a call after it ended")
	}
	h.assertClean()
}
