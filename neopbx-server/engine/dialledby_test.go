package engine

import (
	"context"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
)

// probeDir gives 800 to a destination that notes Call.DialledBy.
type probeDir struct{ Directory }

func (d probeDir) ResolveNumber(ctx context.Context, number string) (Destination, error) {
	if number == "800" {
		return Destination{Kind: "probe", ID: "1", Number: number}, nil
	}
	return d.Directory.ResolveNumber(ctx, number)
}

type probeApp struct{ got *[]string }

func (a probeApp) Name() string { return "probe" }
func (a probeApp) Enter(c *Call) {
	*a.got = append(*a.got, c.DialledBy())
	c.End(OutcomeFeature, EndedBySystem, asterisk.CauseNormal)
}
func (a probeApp) Event(*Call, *Leg, asterisk.Event) {}
func (a probeApp) Timer(*Call, string)               {}
func (a probeApp) Leave(*Call)                       {}

// DialledBy names the extension whose own phone dialled the number, on a
// call that came there directly, and nobody on a call that someone else
// put there (P147a).
func TestDialledByIsOnlyWhoseOwnPhoneDialled(t *testing.T) {
	var got []string
	dests := NewDestinations(30 * time.Second)
	dests.Register("probe", ResolverFunc(func(c *Call, ref Ref) (Application, error) { return probeApp{&got}, nil }))
	h := newHarness(t, func(c *Config) { c.Directory, c.Destinations = probeDir{c.Directory}, dests })
	alice := h.user("alice", "201", "Alice")
	bob := h.user("bob", "202", "Bob")
	a1 := h.device(alice, "a1", fake.Behaviour{})
	b1 := h.device(bob, "b1", fake.Behaviour{})
	ctx := context.Background()
	want := func(step string, ext string) {
		t.Helper()
		h.settle()
		if len(got) != 1 || got[0] != ext {
			t.Fatalf("%s: DialledBy %q, want %q", step, got, ext)
		}
		got = nil
	}

	a1.Dial("800")
	want("Alice dials it", "alice")

	b1.Dial("201")
	h.settle()
	a1.Answer()
	h.settle()
	calls, _ := h.eng.Calls(ctx)
	if err := h.eng.Transfer(ctx, calls[0].ID, "bob", "800"); err != nil {
		t.Fatal(err)
	}
	want("Bob transfers Alice there", "")

	if _, err := h.eng.MakeCall(ctx, CallRequest{ExtensionID: "alice", DeviceID: "a1", Number: "800", Own: true}); err != nil {
		t.Fatal(err)
	}
	h.settle()
	a1.Answer()
	want("Alice's own click to call", "alice")

	if _, err := h.eng.MakeCall(ctx, CallRequest{ExtensionID: "alice", DeviceID: "a1", Number: "800"}); err != nil {
		t.Fatal(err)
	}
	h.settle()
	a1.Answer()
	want("a call placed for Alice by someone else", "")
	h.assertClean()
}

// dialledByIn reads DialledBy of a live call in the engine's loop.
func dialledByIn(t *testing.T, h *harness, id string) string {
	t.Helper()
	out := make(chan string, 1)
	if !h.eng.post(func() {
		if c := h.eng.calls[id]; c != nil {
			out <- c.DialledBy()
			return
		}
		out <- "no call"
	}) {
		t.Fatal("the engine stopped")
	}
	return <-out
}

// Every way someone else puts a call somewhere marks it handed on, also
// when the person who dialled is still its caller (P147a): Bob transfers
// Alice, who called him; Bob diverts Alice's ringing call, to a number or
// a destination; Bob joins Alice's call with his call to Carol; Carol
// picks up Alice's call to Bob; a forward takes the call on.
func TestEveryHandOverMarksTheCall(t *testing.T) {
	newProbe := func(t *testing.T) (*harness, *[]string, *fake.Phone, *fake.Phone, *fake.Phone) {
		var got []string
		dests := NewDestinations(30 * time.Second)
		dests.Register("probe", ResolverFunc(func(c *Call, ref Ref) (Application, error) { return probeApp{&got}, nil }))
		h := newHarness(t, func(c *Config) {
			c.Directory, c.Destinations = probeDir{c.Directory}, dests
			c.Pickup.Code = "*20*"
		})
		add := func(id, number, name string) Extension {
			u := Extension{ID: id, Number: number, Name: name, DepartmentID: "d1"}
			h.dir.AddExtension(u)
			return u
		}
		a1 := h.device(add("alice", "201", "Alice"), "a1", fake.Behaviour{})
		b1 := h.device(add("bob", "202", "Bob"), "b1", fake.Behaviour{})
		c1 := h.device(add("carol", "203", "Carol"), "c1", fake.Behaviour{})
		return h, &got, a1, b1, c1
	}
	ctx := context.Background()
	t.Run("transfer of the one who dialled", func(t *testing.T) {
		h, got, a1, b1, _ := newProbe(t)
		a1.Dial("202")
		h.settle()
		b1.Answer()
		h.settle()
		if err := h.eng.Transfer(ctx, "c1", "bob", "800"); err != nil {
			t.Fatal(err)
		}
		h.settle()
		if len(*got) != 1 || (*got)[0] != "" {
			t.Fatalf("DialledBy %q after Bob transferred Alice, who dialled him", *got)
		}
	})
	t.Run("divert to a number", func(t *testing.T) {
		h, got, a1, _, _ := newProbe(t)
		a1.Dial("202")
		h.settle()
		if err := h.eng.Divert(ctx, "c1", "800", "bob"); err != nil {
			t.Fatal(err)
		}
		h.settle()
		if len(*got) != 1 || (*got)[0] != "" {
			t.Fatalf("DialledBy %q after Bob diverted Alice's call", *got)
		}
	})
	t.Run("divert to a destination", func(t *testing.T) {
		h, got, a1, _, _ := newProbe(t)
		a1.Dial("202")
		h.settle()
		if err := h.eng.DivertTo(ctx, "c1", Destination{Kind: "probe", ID: "1"}, "bob"); err != nil {
			t.Fatal(err)
		}
		h.settle()
		if len(*got) != 1 || (*got)[0] != "" {
			t.Fatalf("DialledBy %q after Bob sent Alice's call on", *got)
		}
	})
	t.Run("join", func(t *testing.T) {
		h, _, a1, b1, c1 := newProbe(t)
		a1.Dial("202")
		h.settle()
		b1.Answer()
		h.settle()
		b1.Hold()
		b1.Dial("203")
		h.settle()
		c1.Answer()
		h.settle()
		if err := h.eng.JoinCalls(ctx, "c1", "c2", "bob"); err != nil {
			t.Fatal(err)
		}
		h.settle()
		if !a1.TalksTo(c1) {
			t.Fatal("Alice does not talk to Carol")
		}
		if got := dialledByIn(t, h, "c1"); got != "" {
			t.Fatalf("DialledBy %q after Bob joined Alice with Carol", got)
		}
	})
	t.Run("pick-up", func(t *testing.T) {
		h, _, a1, b1, c1 := newProbe(t)
		a1.Dial("202")
		h.advance(time.Second)
		if !b1.Ringing() {
			t.Fatal("Bob does not ring")
		}
		c1.Dial("*20*202")
		h.settle()
		if !a1.TalksTo(c1) {
			t.Fatal("Carol did not pick up")
		}
		if got := dialledByIn(t, h, "c1"); got != "" {
			t.Fatalf("DialledBy %q after Carol picked up", got)
		}
	})
	t.Run("forward", func(t *testing.T) {
		h, _, a1, _, _ := newProbe(t)
		a1.Dial("202")
		h.settle()
		out := make(chan string, 1)
		h.eng.post(func() {
			c := h.eng.calls["c1"]
			c.Forward(Ref{Kind: DestinationExtension, ID: "bob"}, Ref{Kind: "probe", ID: "1"})
			out <- c.DialledBy()
		})
		if got := <-out; got != "" {
			t.Fatalf("DialledBy %q after a forward", got)
		}
	})
}

// A dial code on a call the server placed for an extension without its
// own request (a supervisor's call for Alice, a flow's make_call) runs for
// nobody, and Alice hears that this is not possible from this call; her
// own call from the console runs it (P147a).
func TestADialCodeRunsOnlyOnTheExtensionsOwnCall(t *testing.T) {
	for _, own := range []bool{false, true} {
		t.Run(map[bool]string{false: "placed for her", true: "her own"}[own], func(t *testing.T) {
			ran := 0
			features := NewDialCodes(StaticDialCodes{{Code: "*30", Feature: "status.available"}})
			features.Handle("status.available", false, func(c *Call, fc FeatureCall) Application { return endNow{&ran} })
			h := newHarness(t, func(c *Config) {
				c.DialCodes = features
				c.Announcements = AnnouncementsFunc(func(c *Call, prompt string) []string { return []string{"sound:" + prompt} })
			})
			a1 := h.device(h.user("alice", "201", "Alice"), "a1", fake.Behaviour{})
			if _, err := h.eng.MakeCall(context.Background(), CallRequest{ExtensionID: "alice", DeviceID: "a1", Number: "*30", Own: own}); err != nil {
				t.Fatal(err)
			}
			h.settle()
			a1.Answer()
			h.advance(10 * time.Second)
			if (ran == 1) != own {
				t.Fatalf("the feature ran %d times", ran)
			}
			if !own && !heard(h, PromptNotFromThisCall) {
				t.Fatalf("Alice did not hear that this is not possible from this call: %v", h.ast.Actions())
			}
			h.assertClean()
		})
	}
}

// A divert that is refused leaves the call as it was: still Alice's own
// direct call (P147a).
func TestARefusedDivertLeavesTheCallUnmarked(t *testing.T) {
	h := newHarness(t)
	a1 := h.device(h.user("alice", "201", "Alice"), "a1", fake.Behaviour{})
	h.device(h.user("bob", "202", "Bob"), "b1", fake.Behaviour{})
	a1.Dial("202")
	h.settle()
	if err := h.eng.DivertTo(context.Background(), "c1", Destination{Kind: "nowhere", ID: "1"}, "bob"); err == nil {
		t.Fatal("a divert to nowhere was taken")
	}
	if got := dialledByIn(t, h, "c1"); got != "alice" {
		t.Fatalf("DialledBy %q after a refused divert, want alice", got)
	}
	a1.HangUp()
	h.settle()
}
