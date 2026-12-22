//go:build calls

package faxcalls_test

import (
	"os"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/calls"
	"github.com/neodeskapp/neopbx/neopbx-server/calls/sandbox"
	"github.com/neodeskapp/neopbx/neopbx-server/carriersim"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
)

// Calls on a listening number that end without a person, with the real
// Asterisk (#1461, #1462). Both take seconds; the fax transfers are in
// faxlisten_test.go.

// The fax peer calls a listening number, Alice's phone rings, the
// calling tone takes the call from it, and the fax machine hangs up before
// a page: Alice's phone stopped as answered elsewhere, and the call is a
// missed call for her all the same.
func TestAFaxMachineThatHangsUpAfterTheToneLeavesAMissedCall(t *testing.T) {
	t.Parallel()
	results := make(chan engine.FaxResult, 1)
	pbx := calls.Start(t, listenSetup(t, results))
	ctx := pbx.Context()
	_, tiff := testPage(t)
	key, err := pbx.Carrier.SendFax(ctx, carriersim.FaxRequest{Trunk: carriersim.Address, To: listening,
		From: "+493023125706", Pages: tiff, AudioOnly: true})
	must(t, err)
	in, err := pbx.Phone("a1").WaitCall(ctx)
	must(t, err)
	must(t, in.Ring(ctx))
	waitCancelledElsewhere(t, ctx, in)
	must(t, pbx.Carrier.Hangup(ctx, key))
	r := waitResult(t, ctx, results)
	if r.Success || r.Pages != 0 {
		t.Fatalf("result %+v", r)
	}
	rec, err := pbx.WaitEnded(ctx, r.CallID)
	must(t, err)
	wantLeg(t, rec, "a1", engine.LegAnsweredElsewhere)
	if s := rec.Segments[0]; s.Kind != engine.SegmentFaxDetect || s.Result != engine.FaxHeard || s.Detail != engine.FaxMissed {
		t.Fatalf("segments %+v", rec.Segments)
	}
	pbx.AssertIdle(ctx)
}

// A voice call on a listening number that nobody answers: after the ring
// time the caller, answered for the listening, hears the congestion tone
// (the harness has no announcements) instead of a silent hang-up, and the
// call ends as not answered with cause 19 once the listening is over.
func TestAnUnansweredCallOnAListeningNumberDoesNotEndInSilence(t *testing.T) {
	t.Parallel()
	results := make(chan engine.FaxResult, 1)
	s := listenSetup(t, results)
	s.RingTimeout = 2 * time.Second
	pbx := calls.Start(t, s)
	ctx := pbx.WaitRegistered()
	outside, err := pbx.Carrier.RegisterPhone(ctx, pbx.Farm, "outside")
	must(t, err)
	_, out, in := ringDelay(t, ctx, pbx, outside, listening)
	must(t, out.WaitAnswered(ctx))
	start := time.Now()
	must(t, in.WaitEnded(ctx))
	must(t, out.HearsOtherAudio(ctx))
	must(t, out.WaitEnded(ctx))
	took := time.Since(start)
	rec, err := pbx.WaitEnded(ctx, "c1")
	must(t, err)
	t.Logf("ended %v after the phone stopped ringing: outcome %s cause %d", took, rec.Outcome, rec.Cause)
	if rec.Outcome != engine.OutcomeNoAnswer || rec.Cause != 19 || took < 2*time.Second {
		t.Fatalf("outcome %s cause %d after %v", rec.Outcome, rec.Cause, took)
	}
	pbx.AssertIdle(ctx)
}

// A calling fax machine waits for the answering one only so long: Alice
// takes the call as a fax half a minute after she answered (or after
// NEOPBX_TAKE_AS_FAX_AFTER, such as 50s or 60s), and the page still
// arrives whole. The simulator's fax peer gives up 60 seconds after the
// answer (docs/fax.md, Take as fax).
func TestAFaxTakenHalfAMinuteAfterTheAnswerStillArrives(t *testing.T) {
	t.Parallel()
	after := 30 * time.Second
	if v := os.Getenv("NEOPBX_TAKE_AS_FAX_AFTER"); v != "" {
		d, err := time.ParseDuration(v)
		must(t, err)
		after = d
	}
	results := make(chan engine.FaxResult, 1)
	pbx := calls.Start(t, listenSetup(t, results))
	ctx := faxContext(t)
	page, tiff := testPage(t)
	_, err := pbx.Carrier.SendFax(ctx, carriersim.FaxRequest{Trunk: carriersim.Address, To: plain,
		From: "+493023125707", Pages: tiff, AudioOnly: true})
	must(t, err)
	in, err := pbx.Phone("a1").WaitCall(ctx)
	must(t, err)
	must(t, in.Answer(ctx))
	rec, err := pbx.WaitRecord(ctx, "c1", func(r engine.CallRecord) bool { return !r.AnsweredAt.IsZero() })
	must(t, err)
	select {
	case <-time.After(time.Until(rec.AnsweredAt.Add(after))):
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	if err := pbx.Engine().TakeAsFax(ctx, rec.ID, "alice", engine.Ref{Kind: engine.DestinationFax, ID: "box1"}); err != nil {
		t.Fatal(err)
	}
	r := waitResult(t, ctx, results)
	t.Logf("taken %v after the answer: %+v", after, r)
	if !r.Success || r.Pages != 1 {
		t.Fatalf("result %+v", r)
	}
	got, err := sandbox.ReadBinary(ctx, pbx.Asterisk, "/var/spool/asterisk/fax-in-"+r.CallID+".tif")
	must(t, err)
	samePage(t, page, got)
	if _, err := pbx.WaitEnded(ctx, rec.ID); err != nil {
		t.Fatal(err)
	}
	pbx.AssertIdle(ctx)
}
