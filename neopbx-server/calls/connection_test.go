//go:build calls

package calls_test

import (
	"context"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/calls"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
)

// threeUsers adds carol (203, device c1) to alice and bob.
func threeUsers() []calls.Extension {
	return append(aliceAndBob(), calls.Extension{ID: "carol", Number: "203", Name: "Carol Example", Devices: []calls.Device{{ID: "c1"}}})
}

func TestCallGoesOnWhileTheEngineIsAway(t *testing.T) {
	t.Parallel()
	pbx := calls.Start(t, calls.Setup{Extensions: threeUsers()})
	ctx := pbx.Context()
	a1, b1 := pbx.Phone("a1"), pbx.Phone("b1")
	out, in := answered(t, pbx)

	pbx.CutAsterisk()
	// Asterisk keeps the call: both still hear each other.
	must(t, out.HearsOnly(ctx, b1.Tone()))
	must(t, in.HearsOnly(ctx, a1.Tone()))
	// A new call cannot reach the engine and takes the failsafe, which
	// refuses everything but emergency numbers (cause 34, SIP 503).
	other, err := pbx.Phone("c1").Dial(ctx, "201")
	must(t, err)
	code, err := other.WaitFailed(ctx)
	must(t, err)
	if code != 503 {
		t.Errorf("a call while the engine is away got %d, want 503", code)
	}

	pbx.RestoreAsterisk()
	must(t, out.HearsOnly(ctx, b1.Tone()))
	must(t, in.HearsOnly(ctx, a1.Tone()))
	must(t, in.Hangup(ctx))
	must(t, out.WaitEnded(ctx))
	rec, err := pbx.WaitEnded(ctx, "c1")
	must(t, err)
	wantOutcome(t, rec, engine.OutcomeAnswered, engine.EndedByCallee)
	if n := len(pbx.Journal.All()); n != 1 {
		t.Errorf("%d calls in the journal; the refused one must not be there", n)
	}
	pbx.AssertIdle(ctx)
}

func TestCallThatEndedWhileTheEngineWasAwayIsCleanedUp(t *testing.T) {
	t.Parallel()
	pbx := calls.Start(t, calls.Setup{Extensions: aliceAndBob()})
	ctx := pbx.Context()
	out, in := answered(t, pbx)

	pbx.CutAsterisk()
	must(t, in.Hangup(ctx))
	// Nobody is there to end alice's side.
	must(t, out.HearsSilence(ctx))

	pbx.RestoreAsterisk()
	must(t, out.WaitEnded(ctx))
	if !out.EndedByRemote() {
		t.Error("alice's phone did not get a BYE")
	}
	rec, err := pbx.WaitEnded(ctx, "c1")
	must(t, err)
	wantOutcome(t, rec, engine.OutcomeAnswered, engine.EndedByCallee)
	wantLeg(t, rec, "b1", engine.LegAnswered)
	pbx.AssertIdle(ctx)
}

// Asterisk refuses the engine's subscription to endpoint:PJSIP while no
// PJSIP endpoint exists. Registrations of the first device must still
// reach the engine once the client has subscribed again.
func TestEngineHearsRegistrationsOnceTheFirstDeviceExists(t *testing.T) {
	t.Parallel()
	pbx := calls.Start(t, calls.Setup{Extensions: []calls.Extension{{ID: "alice", Number: "201", Name: "Alice Example"}}})
	ctx := pbx.Context()
	phone := pbx.AddDevice(ctx, "alice", calls.Device{ID: "a1", Offline: true})
	registered := func(ev asterisk.Event) bool {
		c, ok := ev.(asterisk.ContactStatusChange)
		return ok && c.Endpoint.Resource == "dev-a1"
	}
	// The client tries the subscription again after a short pause; a
	// registration before that is not seen, so register until one is.
	for {
		must(t, phone.Register(ctx))
		wctx, cancel := context.WithTimeout(ctx, 2*time.Second)
		_, err := pbx.WaitEvent(wctx, registered)
		cancel()
		if err == nil {
			return
		}
		if ctx.Err() != nil {
			t.Fatal("the engine heard nothing of the device's registrations")
		}
		must(t, phone.Unregister(ctx))
	}
}
