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
