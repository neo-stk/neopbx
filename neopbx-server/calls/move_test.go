//go:build calls

package calls_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/calls"
	"github.com/neodeskapp/neopbx/neopbx-server/carriersim"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/phonefarm"
	"github.com/neodeskapp/neopbx/neopbx-server/queues"
	"github.com/neodeskapp/neopbx/neopbx-server/recording"
)

// A person's devices through the real Asterisk (docs/own-devices.md): the
// others stop ringing with "Reason: SIP;cause=200" when one answers or
// declines, and a live call moves from one device to another with audio
// both ways before and after, for internal calls, calls over a trunk both
// ways, queue calls and recorded calls.

// twoDeviceUsers are alice (201, a1) and bob (202) with b1 and b2.
func twoDeviceUsers() []calls.Extension {
	return []calls.Extension{
		{ID: "alice", Number: "201", Name: "Alice Example", DepartmentID: "d1", OutboundCallerID: carriersim.AddressDID(1),
			Devices: []calls.Device{{ID: "a1"}}},
		{ID: "bob", Number: "202", Name: "Bob Example", DepartmentID: "d1", OutboundCallerID: carriersim.AddressDID(2),
			Devices: []calls.Device{{ID: "b1"}, {ID: "b2"}}},
	}
}

// waitCancelledElsewhere waits until a ringing call was cancelled with the
// Reason that tells a phone another device took the call.
func waitCancelledElsewhere(t *testing.T, ctx context.Context, c *phonefarm.Call) {
	t.Helper()
	must(t, c.WaitEnded(ctx))
	for !strings.Contains(c.CancelReason(), "cause=200") {
		select {
		case <-ctx.Done():
			t.Fatalf("the CANCEL's Reason is %q, want SIP;cause=200", c.CancelReason())
		case <-time.After(10 * time.Millisecond):
		}
	}
}

// moveTo moves extension ext's part of call c1 to device and lets the
// device answer; it returns the new call on that device.
func moveTo(t *testing.T, pbx *calls.PBX, ext, device string) *phonefarm.Call {
	t.Helper()
	ctx := pbx.Context()
	if _, err := pbx.Engine().MoveCall(ctx, engine.MoveRequest{CallID: "c1", ExtensionID: ext, DeviceID: device}); err != nil {
		t.Fatalf("move: %v", err)
	}
	// The device rang for the call before, when it came in; take the new
	// call.
	in, err := pbx.Phone(device).WaitCall(ctx)
	must(t, err)
	for in.State() == phonefarm.Ended {
		in, err = pbx.Phone(device).WaitCall(ctx)
		must(t, err)
	}
	must(t, in.Answer(ctx))
	must(t, in.WaitAnswered(ctx))
	if _, err := pbx.WaitRecord(ctx, "c1", func(r engine.CallRecord) bool {
		for _, s := range r.Segments {
			if s.Kind == engine.SegmentMove && s.DeviceID == device {
				return true
			}
		}
		return false
	}); err != nil {
		t.Fatalf("no move to %s in the record: %v", device, err)
	}
	return in
}

func TestAnInternalCallMovesToAnotherDeviceWithAudioBothWays(t *testing.T) {
	t.Parallel()
	pbx := calls.Start(t, calls.Setup{Extensions: twoDeviceUsers()})
	ctx := pbx.Context()
	a1, b1, b2 := pbx.Phone("a1"), pbx.Phone("b1"), pbx.Phone("b2")
	out, err := a1.Dial(ctx, "202")
	must(t, err)
	in1, err := b1.WaitCall(ctx)
	must(t, err)
	ring2, err := b2.WaitCall(ctx)
	must(t, err)
	must(t, in1.Answer(ctx))
	// b2 stops ringing as answered elsewhere: no missed call there.
	waitCancelledElsewhere(t, ctx, ring2)
	must(t, out.HearsOnly(ctx, b1.Tone()))
	must(t, in1.HearsOnly(ctx, a1.Tone()))

	in2 := moveTo(t, pbx, "bob", "b2")
	must(t, in1.WaitEnded(ctx))
	if got := in2.Remote(); got.User != "201" {
		t.Errorf("b2 shows %+v, want alice", got)
	}
	must(t, out.HearsOnly(ctx, b2.Tone()))
	must(t, in2.HearsOnly(ctx, a1.Tone()))
	must(t, out.Hangup(ctx))
	rec, err := pbx.WaitEnded(ctx, "c1")
	must(t, err)
	if rec.Outcome != engine.OutcomeAnswered || rec.AnsweredBy == nil || rec.AnsweredBy.DeviceID != "b1" {
		t.Errorf("record %+v", rec)
	}
	pbx.AssertIdle(ctx)
}

func TestDecliningOnOneDeviceStopsTheOthers(t *testing.T) {
	t.Parallel()
	pbx := calls.Start(t, calls.Setup{Extensions: twoDeviceUsers()})
	ctx := pbx.Context()
	out, err := pbx.Phone("a1").Dial(ctx, "202")
	must(t, err)
	in1, err := pbx.Phone("b1").WaitCall(ctx)
	must(t, err)
	ring2, err := pbx.Phone("b2").WaitCall(ctx)
	must(t, err)
	must(t, in1.Reject(ctx, 603))
	waitCancelledElsewhere(t, ctx, ring2)
	if _, err := out.WaitFailed(ctx); err != nil {
		t.Fatal(err)
	}
	rec, err := pbx.WaitEnded(ctx, "c1")
	must(t, err)
	if rec.Outcome != engine.OutcomeBusy {
		t.Errorf("outcome %s", rec.Outcome)
	}
	pbx.AssertIdle(ctx)
}

func outsideTwoDevices() calls.Setup {
	return calls.Setup{
		Extensions: twoDeviceUsers(),
		Carrier:    &carriersim.Options{Phones: []carriersim.Phone{{User: "outside"}}},
		Routing: func(p *calls.PBX) *engine.Routing {
			return calls.SimRouting(p, map[string]string{carriersim.RegistrationDID(2): "bob"})
		},
	}
}

func TestACallFromOutsideMovesToAnotherDevice(t *testing.T) {
	t.Parallel()
	pbx := calls.Start(t, outsideTwoDevices())
	ctx := pbx.WaitRegistered()
	outside, err := pbx.Carrier.RegisterPhone(ctx, pbx.Farm, "outside")
	must(t, err)
	out, err := outside.Dial(ctx, carriersim.RegistrationDID(2))
	must(t, err)
	in1, err := pbx.Phone("b1").WaitCall(ctx)
	must(t, err)
	must(t, in1.Answer(ctx))
	must(t, out.WaitAnswered(ctx))
	must(t, out.HearsOnly(ctx, pbx.Phone("b1").Tone()))
	must(t, in1.HearsOnly(ctx, outside.Tone()))
	in2 := moveTo(t, pbx, "bob", "b2")
	must(t, in1.WaitEnded(ctx))
	must(t, out.HearsOnly(ctx, pbx.Phone("b2").Tone()))
	must(t, in2.HearsOnly(ctx, outside.Tone()))
	must(t, out.Hangup(ctx))
	rec, err := pbx.WaitEnded(ctx, "c1")
	must(t, err)
	if rec.Direction != engine.DirectionInbound || rec.Outcome != engine.OutcomeAnswered {
		t.Errorf("record %+v", rec)
	}
	pbx.AssertIdle(ctx)
}

func TestACallToOutsideMovesToAnotherDevice(t *testing.T) {
	t.Parallel()
	pbx := calls.Start(t, outsideTwoDevices())
	ctx := pbx.Context()
	outside, err := pbx.Carrier.RegisterPhone(ctx, pbx.Farm, "outside")
	must(t, err)
	number := pbx.Carrier.Phones()[0].Number
	out, err := pbx.Phone("b1").Dial(ctx, carriersim.National(number))
	must(t, err)
	in, err := outside.WaitCall(ctx)
	must(t, err)
	must(t, in.Answer(ctx))
	must(t, out.WaitAnswered(ctx))
	must(t, out.HearsOnly(ctx, outside.Tone()))
	must(t, in.HearsOnly(ctx, pbx.Phone("b1").Tone()))
	if _, err := pbx.WaitRecord(ctx, "c1", func(r engine.CallRecord) bool { return !r.AnsweredAt.IsZero() }); err != nil {
		t.Fatal(err)
	}
	in2 := moveTo(t, pbx, "bob", "b2")
	if got := in2.Remote(); got.User == "202" || got.User == "" {
		t.Errorf("bob's other device shows %+v, want whom he called", got)
	}
	must(t, out.WaitEnded(ctx))
	must(t, in.HearsOnly(ctx, pbx.Phone("b2").Tone()))
	must(t, in2.HearsOnly(ctx, outside.Tone()))
	must(t, in.Hangup(ctx))
	rec, err := pbx.WaitEnded(ctx, "c1")
	must(t, err)
	if rec.Direction != engine.DirectionOutbound || rec.Outcome != engine.OutcomeAnswered {
		t.Errorf("record %+v", rec)
	}
	pbx.AssertIdle(ctx)
}

func TestAQueueCallMovesToAnotherDeviceOfTheAgent(t *testing.T) {
	t.Parallel()
	q := queues.Queue{ID: "q1", Number: "801", Name: "Support", Strategy: queues.RingAll, Ring: 15 * time.Second,
		StatsReset: queues.ResetNever, Agents: []queues.Agent{{ExtensionID: "bob", Skill: 1, LoggedIn: true}}}
	m, hook := withQueues(t, q)
	pbx := calls.Start(t, calls.Setup{Extensions: twoDeviceUsers(), RunInEngine: hook})
	ctx := pbx.Context()
	out, err := pbx.Phone("a1").Dial(ctx, "801")
	must(t, err)
	must(t, out.WaitAnswered(ctx))
	in1, err := pbx.Phone("b1").WaitCall(ctx)
	must(t, err)
	must(t, in1.Answer(ctx))
	if _, err := pbx.WaitRecord(ctx, "c1", func(r engine.CallRecord) bool { return !r.AnsweredAt.IsZero() }); err != nil {
		t.Fatal(err)
	}
	must(t, out.HearsOnly(ctx, pbx.Phone("b1").Tone()))
	in2 := moveTo(t, pbx, "bob", "b2")
	must(t, in1.WaitEnded(ctx))
	must(t, out.HearsOnly(ctx, pbx.Phone("b2").Tone()))
	must(t, in2.HearsOnly(ctx, pbx.Phone("a1").Tone()))
	must(t, out.Hangup(ctx))
	if _, err := pbx.WaitEnded(ctx, "c1"); err != nil {
		t.Fatal(err)
	}
	live, err := m.Live(ctx, "q1")
	must(t, err)
	if live.Counters.Answered != 1 || live.Counters.Calls != 1 {
		t.Errorf("the queue counted %+v", live.Counters)
	}
	pbx.AssertIdle(ctx)
}

// A recorded call that moves stays one recording, with each party in its
// channel before and after the move: Bob's channel holds b1's tone before
// and b2's after.
func TestARecordedCallMovesAndStaysOneRecording(t *testing.T) {
	t.Parallel()
	exts := []calls.Extension{
		{ID: "1", Number: "201", Name: "Alice", Devices: []calls.Device{{ID: "a1"}}},
		{ID: "2", Number: "202", Name: "Bob", Devices: []calls.Device{{ID: "b1"}, {ID: "b2"}}},
	}
	pbx, svc := recordingPBXFor(t, exts, []recording.RuleRow{{Name: "All", AppliesTo: recording.AppliesServer, Mode: recording.ModeAlways}}, nil)
	ctx := pbx.Context()
	alice, b1, b2 := pbx.Phone("a1"), pbx.Phone("b1"), pbx.Phone("b2")
	out, err := alice.Dial(ctx, "202")
	must(t, err)
	in1, err := b1.WaitCall(ctx)
	must(t, err)
	must(t, in1.Answer(ctx))
	must(t, out.HearsOnly(ctx, b1.Tone()))
	waitSegment(t, pbx, "recording")
	talk(t, pbx, out, in1, alice.Tone(), b1.Tone(), 3*time.Second)
	in2 := moveTo(t, pbx, "2", "b2")
	must(t, in1.WaitEnded(ctx))
	must(t, out.HearsOnly(ctx, b2.Tone()))
	talk(t, pbx, out, in2, alice.Tone(), b2.Tone(), 3*time.Second)
	must(t, out.Hangup(ctx))
	rec, err := pbx.WaitEnded(ctx, "c1")
	must(t, err)
	r := waitReady(t, svc, "c1")
	if r.Channels != 2 || !r.Stereo {
		t.Fatalf("recording %+v", r)
	}
	var recStart, moved time.Time
	for _, s := range rec.Segments {
		switch s.Kind {
		case "recording":
			if !recStart.IsZero() {
				t.Fatalf("more than one recording span: %+v", rec.Segments)
			}
			recStart = s.StartedAt
		case engine.SegmentMove:
			moved = s.StartedAt
		}
	}
	at := moved.Sub(recStart).Milliseconds()
	ch := channels(t, svc, r)
	cut := func(s []int16, fromMS, toMS int64) []int16 {
		a, b := int(fromMS*8), int(toMS*8)
		if a < 0 {
			a = 0
		}
		if b > len(s) {
			b = len(s)
		}
		if a > b {
			return nil
		}
		return s[a:b]
	}
	end := int64(len(ch[0]) / 8)
	if at < 2000 || end-at < 2000 {
		t.Fatalf("the move at %d ms of %d ms", at, end)
	}
	if !heard(cut(ch[0], 0, at-500), alice.Tone()) || !heard(cut(ch[0], at+500, end), alice.Tone()) {
		t.Error("Alice's channel does not hold her before and after the move")
	}
	if !heard(cut(ch[1], 0, at-500), b1.Tone()) {
		t.Error("Bob's channel does not hold b1 before the move")
	}
	if !heard(cut(ch[1], at+500, end), b2.Tone()) {
		t.Error("Bob's channel does not hold b2 after the move")
	}
	if anyHeard(ch[1], alice.Tone()) || anyHeard(ch[0], b1.Tone()) || anyHeard(ch[0], b2.Tone()) {
		t.Error("a channel holds the other party")
	}
	pbx.AssertIdle(pbx.Context())
}
