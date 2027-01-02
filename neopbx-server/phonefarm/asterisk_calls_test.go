//go:build calls

package phonefarm_test

import (
	"os"
	"testing"

	"github.com/neo-stk/neopbx/neopbx-server/calls"
	"github.com/neo-stk/neopbx/neopbx-server/calls/sandbox"
)

// With the tag "calls" the package's tests run in the sandbox (package
// calls/sandbox), and this test calls through NeoPBX's Asterisk image and
// the call engine:
//
//	go test -tags calls ./phonefarm/
func TestMain(m *testing.M) { os.Exit(sandbox.Main(m)) }

// TestAsteriskCallBothWays runs what a phone does in a call through a real
// Asterisk: register, call, ring, answer, audio both ways, hold and
// resume with music on hold, RFC 4733 DTMF both ways, hang up and unregister.
func TestAsteriskCallBothWays(t *testing.T) {
	t.Parallel()
	pbx := calls.Start(t, calls.Setup{Extensions: []calls.Extension{
		{ID: "alice", Number: "201", Name: "Alice Example", Devices: []calls.Device{{ID: "a1"}}},
		{ID: "bob", Number: "202", Name: "Bob Example", Devices: []calls.Device{{ID: "b1"}}},
	}})
	ctx := pbx.Context()
	alice, bob := pbx.Phone("a1"), pbx.Phone("b1")

	out, err := alice.Dial(ctx, "202")
	must(t, err)
	in, err := bob.WaitCall(ctx)
	must(t, err)
	must(t, in.Ring(ctx))
	must(t, out.WaitRinging(ctx))
	must(t, in.Answer(ctx))
	must(t, out.WaitAnswered(ctx))

	// Audio crosses Asterisk in both directions, and nothing else is mixed in.
	must(t, out.HearsOnly(ctx, bob.Tone()))
	must(t, in.HearsOnly(ctx, alice.Tone()))
	if got := in.Remote(); got.User != "201" || got.DisplayName != "Alice Example" {
		t.Errorf("bob sees the caller as %+v", got)
	}

	// Hold through Asterisk: the other side hears music on hold (see
	// TestHoldPlaysMusicToTheOtherSide in package calls for why the
	// holding side is not checked).
	must(t, out.Hold(ctx))
	must(t, in.HearsOtherAudio(ctx))
	must(t, out.Resume(ctx))
	must(t, out.HearsOnly(ctx, bob.Tone()))
	must(t, in.HearsOnly(ctx, alice.Tone()))

	// DTMF as RFC 4733 events through Asterisk.
	must(t, out.SendDTMF(ctx, "159#"))
	must(t, in.WaitDTMF(ctx, "159#"))
	must(t, in.SendDTMF(ctx, "0*"))
	must(t, out.WaitDTMF(ctx, "0*"))

	must(t, in.Hangup(ctx))
	must(t, out.WaitEnded(ctx))
	must(t, alice.Unregister(ctx))
	must(t, bob.Unregister(ctx))
	pbx.AssertIdle(ctx)
}
