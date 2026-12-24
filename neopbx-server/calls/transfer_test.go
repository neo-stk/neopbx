//go:build calls

package calls_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/calls"
	"github.com/neodeskapp/neopbx/neopbx-server/carriersim"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/phonefarm"
)

// alice (201, a1), bob (202, b1) and carol (203, c1).
func aliceBobCarol() []calls.Extension {
	return append(aliceAndBob(), calls.Extension{ID: "carol", Number: "203", Name: "Carol Example", Devices: []calls.Device{{ID: "c1"}}})
}

// segments lists a record's segments as kind:user:result.
func segments(rec engine.CallRecord) []string {
	var out []string
	for _, s := range rec.Segments {
		out = append(out, s.Kind+":"+s.ExtensionID+":"+s.Result)
	}
	return out
}

func wantSegments(t *testing.T, rec engine.CallRecord, want ...string) {
	t.Helper()
	got := segments(rec)
	if len(got) != len(want) {
		t.Errorf("call %s segments %q, want %q", rec.ID, got, want)
		return
	}
	for i := range got {
		if got[i] != want[i] {
			t.Errorf("call %s segments %q, want %q", rec.ID, got, want)
			return
		}
	}
}

// Bob's phone transfers alice to carol with a REFER: bob's phone is told
// the transfer worked and its call ends, alice hears music while carol
// rings, carol's phone shows alice, and once carol answers alice and carol
// hear each other and both phones show who they talk to.
func TestBlindTransferByAPhone(t *testing.T) {
	t.Parallel()
	pbx := calls.Start(t, calls.Setup{Extensions: aliceBobCarol()})
	ctx := pbx.Context()
	out, in := answered(t, pbx)
	a1, c1 := pbx.Phone("a1"), pbx.Phone("c1")
	// Once bob answers, alice's phone shows bob, not her own number.
	must(t, out.WaitIdentity(ctx, "202"))

	must(t, in.Transfer(ctx, "203"))
	if code, err := in.WaitTransferResult(ctx); err != nil || code != 200 {
		t.Fatalf("bob's transfer: %d %v", code, err)
	}
	must(t, in.WaitEnded(ctx))
	target, err := c1.WaitCall(ctx)
	must(t, err)
	if got := target.Remote(); got.User != "201" || got.DisplayName != "Alice Example" {
		t.Errorf("carol's phone shows %+v, want alice", got)
	}
	// Alice waits with music on hold, not with silence.
	must(t, out.HearsOtherAudio(ctx))
	must(t, target.Answer(ctx))
	must(t, out.HearsOnly(ctx, c1.Tone()))
	must(t, target.HearsOnly(ctx, a1.Tone()))
	must(t, out.WaitIdentity(ctx, "203"))
	if got := out.Identity(); got.DisplayName != "Carol Example" {
		t.Errorf("alice's phone shows %+v after the transfer", got)
	}

	must(t, target.Hangup(ctx))
	must(t, out.WaitEnded(ctx))
	rec, err := pbx.WaitEnded(ctx, "c1")
	must(t, err)
	wantOutcome(t, rec, engine.OutcomeAnswered, engine.EndedByCallee)
	wantSegments(t, rec, "ring:bob:answered", "talk:bob:transferred", "ring:carol:answered", "talk:carol:answered")
	if l, ok := calls.Leg(rec, "b1"); !ok || l.Result != engine.LegTransferred {
		t.Errorf("bob's leg %+v", l)
	}
	if n := len(pbx.Journal.All()); n != 1 {
		t.Errorf("%d journal records, want the one call", n)
	}
	pbx.AssertIdle(ctx)
}

// When carol does not answer, bob's phone rings again with alice, and
// alice and bob talk again.
func TestBlindTransferRingsTheTransferrerBack(t *testing.T) {
	t.Parallel()
	f := engine.DefaultFeatures()
	f.TransferRingTimeout = 3 * time.Second
	pbx := calls.Start(t, calls.Setup{Extensions: aliceBobCarol(), Features: &f})
	ctx := pbx.Context()
	out, in := answered(t, pbx)
	b1 := pbx.Phone("b1")

	must(t, pbx.Engine().Transfer(ctx, "c1", "bob", "203"))
	must(t, in.WaitEnded(ctx))
	target, err := pbx.Phone("c1").WaitCall(ctx)
	must(t, err)
	must(t, target.Ring(ctx))
	must(t, target.WaitEnded(ctx))
	back, err := b1.WaitCall(ctx)
	must(t, err)
	if got := back.Remote(); got.User != "201" {
		t.Errorf("bob's phone shows %+v when it rings again, want alice", got)
	}
	must(t, back.Answer(ctx))
	must(t, out.HearsOnly(ctx, b1.Tone()))
	must(t, back.HearsOnly(ctx, pbx.Phone("a1").Tone()))
	must(t, out.Hangup(ctx))
	must(t, back.WaitEnded(ctx))
	rec, err := pbx.WaitEnded(ctx, "c1")
	must(t, err)
	wantSegments(t, rec, "ring:bob:answered", "talk:bob:transferred", "ring:carol:no_answer", "ring:bob:answered", "talk:bob:answered")
	pbx.AssertIdle(ctx)
}

// Alice holds bob (bob hears music), calls carol, and her phone joins the
// two with a REFER that replaces the second call: bob and carol hear each
// other, alice's phone ends both calls.
func TestAttendedTransferByAPhone(t *testing.T) {
	t.Parallel()
	pbx := calls.Start(t, calls.Setup{Extensions: aliceBobCarol()})
	ctx := pbx.Context()
	first, in := answered(t, pbx)
	a1, b1, c1 := pbx.Phone("a1"), pbx.Phone("b1"), pbx.Phone("c1")

	must(t, first.Hold(ctx))
	must(t, in.HearsOtherAudio(ctx))
	consult, err := a1.Dial(ctx, "203")
	must(t, err)
	carol, err := c1.WaitCall(ctx)
	must(t, err)
	must(t, carol.Answer(ctx))
	must(t, consult.HearsOnly(ctx, c1.Tone()))
	_, err = pbx.WaitRecord(ctx, "c2", func(r engine.CallRecord) bool { return !r.AnsweredAt.IsZero() })
	must(t, err)

	must(t, first.AttendedTransfer(ctx, consult))
	if code, err := first.WaitTransferResult(ctx); err != nil || code != 200 {
		t.Fatalf("alice's transfer: %d %v", code, err)
	}
	must(t, first.WaitEnded(ctx))
	must(t, consult.WaitEnded(ctx))
	must(t, in.HearsOnly(ctx, c1.Tone()))
	must(t, carol.HearsOnly(ctx, b1.Tone()))
	must(t, in.WaitIdentity(ctx, "203"))
	must(t, carol.WaitIdentity(ctx, "202"))

	must(t, in.Hangup(ctx))
	must(t, carol.WaitEnded(ctx))
	rec, err := pbx.WaitEnded(ctx, "c1")
	must(t, err)
	wantSegments(t, rec, "ring:bob:answered", "talk:bob:held", "hold:alice:transferred", "talk:carol:answered")
	second, err := pbx.WaitEnded(ctx, "c2")
	must(t, err)
	wantOutcome(t, second, engine.OutcomeAnswered, engine.EndedByCaller)
	pbx.AssertIdle(ctx)
}

// Desk phones, baresip and Linphone name the target in Refer-To as well
// as in Replaces: the number, or a URI of another domain. The two calls
// are still joined: bob and carol hear each other, carol's phone does not
// ring a second time and bob hears no music on hold.
func TestAttendedTransferWithTheTargetInReferTo(t *testing.T) {
	t.Parallel()
	for _, target := range []string{"203", "sip:+493023125203@pbx.other.example"} {
		t.Run(target, func(t *testing.T) {
			t.Parallel()
			pbx := calls.Start(t, calls.Setup{Extensions: aliceBobCarol()})
			ctx := pbx.Context()
			first, in := answered(t, pbx)
			a1, b1, c1 := pbx.Phone("a1"), pbx.Phone("b1"), pbx.Phone("c1")

			must(t, first.Hold(ctx))
			must(t, in.HearsOtherAudio(ctx))
			consult, err := a1.Dial(ctx, "203")
			must(t, err)
			carol, err := c1.WaitCall(ctx)
			must(t, err)
			must(t, carol.Answer(ctx))
			must(t, consult.HearsOnly(ctx, c1.Tone()))
			_, err = pbx.WaitRecord(ctx, "c2", func(r engine.CallRecord) bool { return !r.AnsweredAt.IsZero() })
			must(t, err)

			must(t, first.AttendedTransferTo(ctx, consult, target))
			if code, err := first.WaitTransferResult(ctx); err != nil || code != 200 {
				t.Fatalf("alice's transfer: %d %v", code, err)
			}
			must(t, first.WaitEnded(ctx))
			must(t, consult.WaitEnded(ctx))
			must(t, in.HearsOnly(ctx, c1.Tone()))
			must(t, carol.HearsOnly(ctx, b1.Tone()))
			must(t, in.WaitIdentity(ctx, "203"))
			must(t, carol.WaitIdentity(ctx, "202"))
			short, cancel := context.WithTimeout(ctx, 2*time.Second)
			again, err := c1.WaitCall(short)
			cancel()
			if err == nil {
				t.Errorf("carol's phone rang a second time, from %+v", again.Remote())
			}

			must(t, in.Hangup(ctx))
			must(t, carol.WaitEnded(ctx))
			rec, err := pbx.WaitEnded(ctx, "c1")
			must(t, err)
			wantSegments(t, rec, "ring:bob:answered", "talk:bob:held", "hold:alice:transferred", "talk:carol:answered")
			second, err := pbx.WaitEnded(ctx, "c2")
			must(t, err)
			wantOutcome(t, second, engine.OutcomeAnswered, engine.EndedByCaller)
			if n := len(pbx.Journal.All()); n != 2 {
				t.Errorf("%d journal records, want the two calls", n)
			}
			pbx.AssertIdle(ctx)
		})
	}
}

// Alice's consultation call to carol still rings when her phone joins it
// with bob's call, naming carol's number in Refer-To. The ringing call
// ends and bob's call rings carol instead; once she answers, bob and carol
// hear each other.
func TestAttendedTransferToAConsultationCallThatStillRings(t *testing.T) {
	t.Parallel()
	pbx := calls.Start(t, calls.Setup{Extensions: aliceBobCarol()})
	ctx := pbx.Context()
	first, in := answered(t, pbx)
	b1, c1 := pbx.Phone("b1"), pbx.Phone("c1")

	must(t, first.Hold(ctx))
	must(t, in.HearsOtherAudio(ctx))
	consult, err := pbx.Phone("a1").Dial(ctx, "203")
	must(t, err)
	ringing, err := c1.WaitCall(ctx)
	must(t, err)
	must(t, ringing.Ring(ctx))
	must(t, consult.WaitRinging(ctx))

	must(t, first.AttendedTransferTo(ctx, consult, "203"))
	if code, err := first.WaitTransferResult(ctx); err != nil || code != 200 {
		t.Fatalf("alice's transfer: %d %v", code, err)
	}
	must(t, first.WaitEnded(ctx))
	must(t, consult.WaitEnded(ctx))
	must(t, ringing.WaitEnded(ctx))
	target, err := c1.WaitCall(ctx)
	must(t, err)
	if got := target.Remote(); got.User != "202" {
		t.Errorf("carol's phone shows %+v, want bob", got)
	}
	must(t, in.HearsOtherAudio(ctx))
	must(t, target.Answer(ctx))
	must(t, in.HearsOnly(ctx, c1.Tone()))
	must(t, target.HearsOnly(ctx, b1.Tone()))
	short, cancel := context.WithTimeout(ctx, 2*time.Second)
	again, err := c1.WaitCall(short)
	cancel()
	if err == nil {
		t.Errorf("carol's phone rang a third time, from %+v", again.Remote())
	}

	must(t, target.Hangup(ctx))
	must(t, in.WaitEnded(ctx))
	rec, err := pbx.WaitEnded(ctx, "c1")
	must(t, err)
	wantSegments(t, rec, "ring:bob:answered", "talk:bob:held", "hold:alice:transferred", "ring:carol:answered", "talk:carol:answered")
	second, err := pbx.WaitEnded(ctx, "c2")
	must(t, err)
	wantOutcome(t, second, engine.OutcomeCancelled, engine.EndedByCaller)
	pbx.AssertIdle(ctx)
}

// Bob has alice on one call and takes a second one from carol: it rings
// while he talks (call waiting), he holds alice, answers carol, and
// switches back.
func TestCallWaitingAndSwitchingBetweenCalls(t *testing.T) {
	t.Parallel()
	pbx := calls.Start(t, calls.Setup{Extensions: aliceBobCarol()})
	ctx := pbx.Context()
	out, first := answered(t, pbx)
	a1, b1, c1 := pbx.Phone("a1"), pbx.Phone("b1"), pbx.Phone("c1")

	fromCarol, err := c1.Dial(ctx, "202")
	must(t, err)
	second, err := b1.WaitCall(ctx)
	must(t, err)
	must(t, second.Ring(ctx))
	must(t, fromCarol.WaitRinging(ctx))
	must(t, first.Hold(ctx))
	must(t, out.HearsOtherAudio(ctx))
	must(t, second.Answer(ctx))
	must(t, second.HearsOnly(ctx, c1.Tone()))
	must(t, fromCarol.HearsOnly(ctx, b1.Tone()))

	must(t, second.Hold(ctx))
	must(t, fromCarol.HearsOtherAudio(ctx))
	must(t, first.Resume(ctx))
	must(t, first.HearsOnly(ctx, a1.Tone()))
	must(t, out.HearsOnly(ctx, b1.Tone()))

	must(t, fromCarol.Hangup(ctx))
	must(t, out.Hangup(ctx))
	must(t, first.WaitEnded(ctx))
	must(t, second.WaitEnded(ctx))
	rec, err := pbx.WaitEnded(ctx, "c1")
	must(t, err)
	wantSegments(t, rec, "ring:bob:answered", "talk:bob:held", "hold:bob:resumed", "talk:bob:answered")
	_, err = pbx.WaitEnded(ctx, "c2")
	must(t, err)
	pbx.AssertIdle(ctx)
}

// Hold through the API: alice hears music, bob hears nothing, and both
// hear each other again after resume.
func TestHoldThroughTheAPI(t *testing.T) {
	t.Parallel()
	pbx := calls.Start(t, calls.Setup{Extensions: aliceAndBob()})
	ctx := pbx.Context()
	out, in := answered(t, pbx)
	a1, b1 := pbx.Phone("a1"), pbx.Phone("b1")
	eng := pbx.Engine()

	must(t, eng.Hold(ctx, "c1", "bob"))
	must(t, out.HearsOtherAudio(ctx))
	must(t, in.HearsSilence(ctx))
	if err := eng.Resume(ctx, "c1", "alice"); !errors.Is(err, engine.ErrHeldByOther) {
		t.Errorf("alice resumed bob's hold: %v", err)
	}
	must(t, eng.Resume(ctx, "c1", "bob"))
	must(t, out.HearsOnly(ctx, b1.Tone()))
	must(t, in.HearsOnly(ctx, a1.Tone()))
	must(t, out.Hangup(ctx))
	must(t, in.WaitEnded(ctx))
	rec, err := pbx.WaitEnded(ctx, "c1")
	must(t, err)
	wantSegments(t, rec, "ring:bob:answered", "talk:bob:held", "hold:bob:resumed", "talk:bob:answered")
	pbx.AssertIdle(ctx)
}

// Bob talks to alice and to carol and merges the two calls: each of the
// three hears the other two, and when alice leaves bob and carol go on.
func TestMergeMakesAConferenceOfThree(t *testing.T) {
	t.Parallel()
	pbx := calls.Start(t, calls.Setup{Extensions: aliceBobCarol()})
	ctx := pbx.Context()
	out, first := answered(t, pbx)
	a1, b1, c1 := pbx.Phone("a1"), pbx.Phone("b1"), pbx.Phone("c1")

	must(t, first.Hold(ctx))
	consult, err := b1.Dial(ctx, "203")
	must(t, err)
	carol, err := c1.WaitCall(ctx)
	must(t, err)
	must(t, carol.Answer(ctx))
	must(t, consult.HearsOnly(ctx, c1.Tone()))
	_, err = pbx.WaitRecord(ctx, "c2", func(r engine.CallRecord) bool { return !r.AnsweredAt.IsZero() })
	must(t, err)

	must(t, pbx.Engine().Merge(ctx, "c1", "c2", "bob"))
	must(t, consult.WaitEnded(ctx))
	must(t, first.Resume(ctx))
	for _, check := range []struct {
		who   *phonefarm.Call
		hears []float64
	}{
		{out, []float64{b1.Tone(), c1.Tone()}},
		{first, []float64{a1.Tone(), c1.Tone()}},
		{carol, []float64{a1.Tone(), b1.Tone()}},
	} {
		for _, f := range check.hears {
			must(t, check.who.Hears(ctx, f))
		}
	}

	must(t, out.Hangup(ctx))
	must(t, first.StopsHearing(ctx, a1.Tone()))
	must(t, carol.StopsHearing(ctx, a1.Tone()))
	must(t, first.HearsOnly(ctx, c1.Tone()))
	must(t, carol.HearsOnly(ctx, b1.Tone()))
	must(t, carol.Hangup(ctx))
	must(t, first.WaitEnded(ctx))
	rec, err := pbx.WaitEnded(ctx, "c1")
	must(t, err)
	wantSegments(t, rec, "ring:bob:answered", "talk:bob:held", "hold:bob:merged", "conference::left", "talk:carol:answered")
	pbx.AssertIdle(ctx)
}

// A call from the outside world that alice answers and transfers to an
// outside number: the target is dialled with alice's rights and caller ID,
// and the outside caller hears it. Both ends are the carrier simulator.
func TestInboundCallTransferredToAnOutsideNumber(t *testing.T) {
	t.Parallel()
	pbx := calls.Start(t, outsideSetup(nil))
	ctx := pbx.WaitRegistered()
	outside, err := pbx.Carrier.RegisterPhone(ctx, pbx.Farm, "outside")
	must(t, err)
	out, err := outside.Dial(ctx, carriersim.RegistrationDID(1))
	must(t, err)
	in, err := pbx.Phone("a1").WaitCall(ctx)
	must(t, err)
	must(t, in.Answer(ctx))
	must(t, out.HearsOnly(ctx, pbx.Phone("a1").Tone()))
	_, err = pbx.WaitRecord(ctx, "c1", func(r engine.CallRecord) bool { return !r.AnsweredAt.IsZero() })
	must(t, err)

	tone := phonefarm.Tones[6]
	must(t, in.Transfer(ctx, carriersim.National(carriersim.ToneNumber(tone))))
	must(t, in.WaitEnded(ctx))
	must(t, out.HearsOnly(ctx, tone))
	sim, err := pbx.Carrier.WaitRecord(pbx.Context(), func(r carriersim.Record) bool { return r.Source == "pbx" })
	must(t, err)
	if sim.Number != carriersim.National(carriersim.ToneNumber(tone)) || sim.CallerNumber != carriersim.AddressDID(1) {
		t.Errorf("the simulator saw %+v; want the number from alice with her caller ID", sim)
	}
	must(t, out.Hangup(ctx))
	rec, err := pbx.WaitEnded(ctx, "c1")
	must(t, err)
	wantSegments(t, rec, "ring:alice:answered", "talk:alice:transferred", "talk::answered")
	if rec.Direction != engine.DirectionInbound || rec.Outcome != engine.OutcomeAnswered {
		t.Errorf("record %+v", rec)
	}
	pbx.AssertIdle(ctx)
}
