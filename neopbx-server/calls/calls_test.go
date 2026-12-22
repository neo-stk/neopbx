//go:build calls

package calls_test

import (
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/calls"
	"github.com/neodeskapp/neopbx/neopbx-server/calls/sandbox"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/phonefarm"
)

func TestMain(m *testing.M) { os.Exit(sandbox.Main(m)) }

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		calls.Explain(t)
		t.Fatal(err)
	}
}

// alice (201, device a1) and bob (202, devices as given).
func aliceAndBob(bob ...calls.Device) []calls.Extension {
	if len(bob) == 0 {
		bob = []calls.Device{{ID: "b1"}}
	}
	return []calls.Extension{
		{ID: "alice", Number: "201", Name: "Alice Example", Devices: []calls.Device{{ID: "a1"}}},
		{ID: "bob", Number: "202", Name: "Bob Example", Devices: bob},
	}
}

// answered places a call from alice to bob, answers it on b1 and returns
// once the engine has connected both sides (call c1).
func answered(t *testing.T, pbx *calls.PBX) (out, in *phonefarm.Call) {
	t.Helper()
	ctx := pbx.Context()
	out, err := pbx.Phone("a1").Dial(ctx, "202")
	must(t, err)
	in, err = pbx.Phone("b1").WaitCall(ctx)
	must(t, err)
	must(t, in.Ring(ctx))
	must(t, out.WaitRinging(ctx))
	must(t, in.Answer(ctx))
	must(t, out.WaitAnswered(ctx))
	// Alice's phone sees the answer before the engine has bridged the
	// two sides.
	_, err = pbx.WaitRecord(ctx, "c1", func(r engine.CallRecord) bool { return !r.AnsweredAt.IsZero() })
	must(t, err)
	return out, in
}

// wantOutcome checks how a call ended.
func wantOutcome(t *testing.T, rec engine.CallRecord, outcome engine.Outcome, by engine.EndedBy) {
	t.Helper()
	if rec.Outcome != outcome || rec.EndedBy != by {
		t.Errorf("call %s: outcome %s ended by %s, want %s ended by %s", rec.ID, rec.Outcome, rec.EndedBy, outcome, by)
	}
}

// wantLeg checks how the leg of a device ended.
func wantLeg(t *testing.T, rec engine.CallRecord, device string, result engine.LegResult) {
	t.Helper()
	leg, ok := calls.Leg(rec, device)
	if !ok {
		t.Errorf("call %s has no leg for %s", rec.ID, device)
		return
	}
	if leg.Result != result {
		t.Errorf("call %s: leg of %s ended %s (cause %d), want %s", rec.ID, device, leg.Result, leg.Cause, result)
	}
}

func TestCallBetweenTwoPhones(t *testing.T) {
	t.Parallel()
	pbx := calls.Start(t, calls.Setup{Extensions: aliceAndBob()})
	ctx := pbx.Context()
	a1, b1 := pbx.Phone("a1"), pbx.Phone("b1")

	out, in := answered(t, pbx)
	// Both hear each other and nothing else.
	must(t, out.HearsOnly(ctx, b1.Tone()))
	must(t, in.HearsOnly(ctx, a1.Tone()))
	if got := in.Remote(); got.User != "201" || got.DisplayName != "Alice Example" {
		t.Errorf("bob sees the caller as %+v", got)
	}

	must(t, in.Hangup(ctx))
	must(t, out.WaitEnded(ctx))
	rec, err := pbx.WaitEnded(ctx, "c1")
	must(t, err)
	wantOutcome(t, rec, engine.OutcomeAnswered, engine.EndedByCallee)
	wantLeg(t, rec, "b1", engine.LegAnswered)
	if rec.AnsweredBy == nil || rec.AnsweredBy.DeviceID != "b1" || rec.From.DeviceID != "a1" {
		t.Errorf("record: from %+v, answered by %+v", rec.From, rec.AnsweredBy)
	}
	if rec.TalkDuration() <= 0 {
		t.Errorf("talk time %v", rec.TalkDuration())
	}
	pbx.AssertIdle(ctx)
}

func TestCallerHangsUp(t *testing.T) {
	t.Parallel()
	pbx := calls.Start(t, calls.Setup{Extensions: aliceAndBob()})
	ctx := pbx.Context()
	out, in := answered(t, pbx)
	must(t, in.HearsOnly(ctx, pbx.Phone("a1").Tone()))

	must(t, out.Hangup(ctx))
	must(t, in.WaitEnded(ctx))
	if !in.EndedByRemote() {
		t.Error("bob's phone did not get a BYE")
	}
	rec, err := pbx.WaitEnded(ctx, "c1")
	must(t, err)
	wantOutcome(t, rec, engine.OutcomeAnswered, engine.EndedByCaller)
	pbx.AssertIdle(ctx)
}

func TestFirstDeviceToAnswerWins(t *testing.T) {
	t.Parallel()
	pbx := calls.Start(t, calls.Setup{Extensions: aliceAndBob(calls.Device{ID: "b1"}, calls.Device{ID: "b2"})})
	ctx := pbx.Context()
	a1, b2 := pbx.Phone("a1"), pbx.Phone("b2")

	out, err := a1.Dial(ctx, "202")
	must(t, err)
	in1, err := pbx.Phone("b1").WaitCall(ctx)
	must(t, err)
	in2, err := b2.WaitCall(ctx)
	must(t, err)
	must(t, in1.Ring(ctx))
	must(t, in2.Ring(ctx))
	must(t, out.WaitRinging(ctx))

	must(t, in2.Answer(ctx))
	must(t, out.WaitAnswered(ctx))
	// The other device stops ringing.
	must(t, in1.WaitEnded(ctx))
	if !in1.EndedByRemote() {
		t.Error("b1 did not get a CANCEL")
	}
	must(t, out.HearsOnly(ctx, b2.Tone()))
	must(t, in2.HearsOnly(ctx, a1.Tone()))

	must(t, out.Hangup(ctx))
	must(t, in2.WaitEnded(ctx))
	rec, err := pbx.WaitEnded(ctx, "c1")
	must(t, err)
	wantOutcome(t, rec, engine.OutcomeAnswered, engine.EndedByCaller)
	wantLeg(t, rec, "b1", engine.LegAnsweredElsewhere)
	wantLeg(t, rec, "b2", engine.LegAnswered)
	pbx.AssertIdle(ctx)
}

func TestCallerGivesUpWhileItRings(t *testing.T) {
	t.Parallel()
	pbx := calls.Start(t, calls.Setup{Extensions: aliceAndBob()})
	ctx := pbx.Context()
	out, err := pbx.Phone("a1").Dial(ctx, "202")
	must(t, err)
	in, err := pbx.Phone("b1").WaitCall(ctx)
	must(t, err)
	must(t, in.Ring(ctx))
	must(t, out.WaitRinging(ctx))

	must(t, out.Hangup(ctx))
	must(t, out.WaitEnded(ctx))
	must(t, in.WaitEnded(ctx))
	if !in.EndedByRemote() {
		t.Error("bob's phone did not get a CANCEL")
	}
	rec, err := pbx.WaitEnded(ctx, "c1")
	must(t, err)
	wantOutcome(t, rec, engine.OutcomeCancelled, engine.EndedByCaller)
	wantLeg(t, rec, "b1", engine.LegCancelled)
	if rec.AnsweredBy != nil || !rec.AnsweredAt.IsZero() {
		t.Errorf("a cancelled call was answered: %+v", rec.AnsweredBy)
	}
	pbx.AssertIdle(ctx)
}

func TestNobodyAnswersBeforeTheRingTimeout(t *testing.T) {
	t.Parallel()
	pbx := calls.Start(t, calls.Setup{Extensions: aliceAndBob(), RingTimeout: 3 * time.Second})
	ctx := pbx.Context()
	out, err := pbx.Phone("a1").Dial(ctx, "202")
	must(t, err)
	in, err := pbx.Phone("b1").WaitCall(ctx)
	must(t, err)
	must(t, in.Ring(ctx))
	must(t, out.WaitRinging(ctx))

	code, err := out.WaitFailed(ctx)
	must(t, err)
	if code != 480 {
		t.Errorf("alice got %d, want 480", code)
	}
	must(t, in.WaitEnded(ctx))
	rec, err := pbx.WaitEnded(ctx, "c1")
	must(t, err)
	wantOutcome(t, rec, engine.OutcomeNoAnswer, engine.EndedBySystem)
	wantLeg(t, rec, "b1", engine.LegNoAnswer)
	if d := rec.RingDuration(); d < 3*time.Second || d > 5*time.Second {
		t.Errorf("it rang for %v, want about 3s", d)
	}
	pbx.AssertIdle(ctx)
}

func TestBusyOnEveryDevice(t *testing.T) {
	t.Parallel()
	pbx := calls.Start(t, calls.Setup{Extensions: aliceAndBob(calls.Device{ID: "b1"}, calls.Device{ID: "b2"})})
	ctx := pbx.Context()
	out, err := pbx.Phone("a1").Dial(ctx, "202")
	must(t, err)
	for _, dev := range []string{"b1", "b2"} {
		in, err := pbx.Phone(dev).WaitCall(ctx)
		must(t, err)
		must(t, in.Reject(ctx, phonefarm.Busy))
	}
	code, err := out.WaitFailed(ctx)
	must(t, err)
	if code != 486 {
		t.Errorf("alice got %d, want 486", code)
	}
	rec, err := pbx.WaitEnded(ctx, "c1")
	must(t, err)
	wantOutcome(t, rec, engine.OutcomeBusy, engine.EndedBySystem)
	wantLeg(t, rec, "b1", engine.LegBusy)
	wantLeg(t, rec, "b2", engine.LegBusy)
	pbx.AssertIdle(ctx)
}

func TestOneDeviceBusyAndOneRinging(t *testing.T) {
	t.Parallel()
	pbx := calls.Start(t, calls.Setup{Extensions: aliceAndBob(calls.Device{ID: "b1"}, calls.Device{ID: "b2"})})
	ctx := pbx.Context()
	a1, b2 := pbx.Phone("a1"), pbx.Phone("b2")
	out, err := a1.Dial(ctx, "202")
	must(t, err)
	in1, err := pbx.Phone("b1").WaitCall(ctx)
	must(t, err)
	in2, err := b2.WaitCall(ctx)
	must(t, err)
	must(t, in2.Ring(ctx))
	must(t, in1.Reject(ctx, phonefarm.Busy))
	must(t, out.WaitRinging(ctx))
	// The busy device drops out; the call still rings on the other one.
	if _, err := pbx.WaitRecord(ctx, "c1", func(r engine.CallRecord) bool {
		l, ok := calls.Leg(r, "b1")
		return ok && l.Result != ""
	}); err != nil {
		t.Fatal(err)
	}
	if st := out.State(); st != phonefarm.Calling {
		t.Fatalf("alice's call is %s after b1 said busy, want calling", st)
	}

	must(t, in2.Answer(ctx))
	must(t, out.WaitAnswered(ctx))
	must(t, out.HearsOnly(ctx, b2.Tone()))
	must(t, in2.HearsOnly(ctx, a1.Tone()))
	must(t, in2.Hangup(ctx))
	must(t, out.WaitEnded(ctx))
	rec, err := pbx.WaitEnded(ctx, "c1")
	must(t, err)
	wantOutcome(t, rec, engine.OutcomeAnswered, engine.EndedByCallee)
	wantLeg(t, rec, "b1", engine.LegBusy)
	wantLeg(t, rec, "b2", engine.LegAnswered)
	pbx.AssertIdle(ctx)
}

func TestCalleeNotRegistered(t *testing.T) {
	t.Parallel()
	pbx := calls.Start(t, calls.Setup{Extensions: aliceAndBob(calls.Device{ID: "b1", Offline: true})})
	ctx := pbx.Context()
	out, err := pbx.Phone("a1").Dial(ctx, "202")
	must(t, err)
	code, err := out.WaitFailed(ctx)
	must(t, err)
	if code != 480 {
		t.Errorf("alice got %d, want 480", code)
	}
	rec, err := pbx.WaitEnded(ctx, "c1")
	must(t, err)
	wantOutcome(t, rec, engine.OutcomeUnavailable, engine.EndedBySystem)
	if len(rec.Legs) != 1 {
		t.Errorf("the engine dialled an offline device: %d legs", len(rec.Legs))
	}
	// Not dialled at all: Asterisk's log has no error for it (#255).
	full, err := pbx.Asterisk.ReadFile(ctx, sandbox.LogDir+"/full.log")
	must(t, err)
	if strings.Contains(full, "Could not create dialog") || strings.Contains(full, "Failed to create outgoing session") {
		t.Error("Asterisk logged errors for the offline device")
	}
	pbx.AssertIdle(ctx)
}

func TestUnknownNumber(t *testing.T) {
	t.Parallel()
	pbx := calls.Start(t, calls.Setup{Extensions: aliceAndBob()})
	ctx := pbx.Context()
	out, err := pbx.Phone("a1").Dial(ctx, "299")
	must(t, err)
	code, err := out.WaitFailed(ctx)
	must(t, err)
	if code != 404 {
		t.Errorf("alice got %d, want 404", code)
	}
	rec, err := pbx.WaitEnded(ctx, "c1")
	must(t, err)
	wantOutcome(t, rec, engine.OutcomeUnknownNumber, engine.EndedBySystem)
	if rec.To.Number != "299" {
		t.Errorf("dialled number %q", rec.To.Number)
	}
	pbx.AssertIdle(ctx)
}

func TestTwoCallsAtOnceDoNotHearEachOther(t *testing.T) {
	t.Parallel()
	pbx := calls.Start(t, calls.Setup{Extensions: []calls.Extension{
		{ID: "alice", Number: "201", Name: "Alice", Devices: []calls.Device{{ID: "a1"}}},
		{ID: "bob", Number: "202", Name: "Bob", Devices: []calls.Device{{ID: "b1"}}},
		{ID: "carol", Number: "203", Name: "Carol", Devices: []calls.Device{{ID: "c1"}}},
		{ID: "dave", Number: "204", Name: "Dave", Devices: []calls.Device{{ID: "d1"}}},
	}})
	ctx := pbx.Context()
	a1, b1, c1, d1 := pbx.Phone("a1"), pbx.Phone("b1"), pbx.Phone("c1"), pbx.Phone("d1")

	out1, err := a1.Dial(ctx, "202")
	must(t, err)
	out2, err := c1.Dial(ctx, "204")
	must(t, err)
	in1, err := b1.WaitCall(ctx)
	must(t, err)
	in2, err := d1.WaitCall(ctx)
	must(t, err)
	must(t, in1.Answer(ctx))
	must(t, in2.Answer(ctx))
	must(t, out1.WaitAnswered(ctx))
	must(t, out2.WaitAnswered(ctx))

	must(t, out1.HearsOnly(ctx, b1.Tone()))
	must(t, in1.HearsOnly(ctx, a1.Tone()))
	must(t, out2.HearsOnly(ctx, d1.Tone()))
	must(t, in2.HearsOnly(ctx, c1.Tone()))

	must(t, out1.Hangup(ctx))
	must(t, in1.WaitEnded(ctx))
	// The other call goes on.
	must(t, out2.HearsOnly(ctx, d1.Tone()))
	must(t, in2.Hangup(ctx))
	must(t, out2.WaitEnded(ctx))
	for _, id := range []string{"c1", "c2"} {
		rec, err := pbx.WaitEnded(ctx, id)
		must(t, err)
		if rec.Outcome != engine.OutcomeAnswered {
			t.Errorf("call %s: %s", id, rec.Outcome)
		}
	}
	pbx.AssertIdle(ctx)
}

func TestDTMFCrossesTheCall(t *testing.T) {
	t.Parallel()
	pbx := calls.Start(t, calls.Setup{Extensions: aliceAndBob()})
	ctx := pbx.Context()
	out, in := answered(t, pbx)
	must(t, out.SendDTMF(ctx, "159#"))
	must(t, in.WaitDTMF(ctx, "159#"))
	must(t, in.SendDTMF(ctx, "*0"))
	must(t, out.WaitDTMF(ctx, "*0"))
	// The keys did not stop the audio.
	must(t, out.HearsOnly(ctx, pbx.Phone("b1").Tone()))
	must(t, out.Hangup(ctx))
	must(t, in.WaitEnded(ctx))
	_, err := pbx.WaitEnded(ctx, "c1")
	must(t, err)
	pbx.AssertIdle(ctx)
}

func TestHoldPlaysMusicToTheOtherSide(t *testing.T) {
	t.Parallel()
	pbx := calls.Start(t, calls.Setup{Extensions: aliceAndBob()})
	ctx := pbx.Context()
	out, in := answered(t, pbx)
	a1, b1 := pbx.Phone("a1"), pbx.Phone("b1")

	// The mixing bridge passes alice's hold on: Asterisk plays music on
	// hold to bob, without putting his phone on hold. What alice hears
	// while she holds is not checked: Asterisk 24 usually sends her
	// nothing, but right after the bridge formed it can go on sending
	// bob's audio (seen once in 20 runs).
	must(t, out.Hold(ctx))
	must(t, in.HearsOtherAudio(ctx))
	if in.RemoteHold() {
		t.Error("bob's phone was put on hold too")
	}
	must(t, out.Resume(ctx))
	must(t, out.HearsOnly(ctx, b1.Tone()))
	must(t, in.HearsOnly(ctx, a1.Tone()))

	must(t, in.Hangup(ctx))
	must(t, out.WaitEnded(ctx))
	_, err := pbx.WaitEnded(ctx, "c1")
	must(t, err)
	pbx.AssertIdle(ctx)
}

// Desk phones on SIP over TLS with SDES-SRTP call each other and a phone
// on plain RTP, through the engine, with audio both ways (#5). The SRTP
// phones refuse plain RTP, so a call that works was encrypted on their
// side.
func TestSRTPDeskPhonesOverTLS(t *testing.T) {
	t.Parallel()
	pbx := calls.Start(t, calls.Setup{Extensions: []calls.Extension{
		{ID: "alice", Number: "201", Name: "Alice", Devices: []calls.Device{{ID: "a1", SRTP: true}}},
		{ID: "bob", Number: "202", Name: "Bob", Devices: []calls.Device{{ID: "b1", SRTP: true}}},
		{ID: "carol", Number: "203", Name: "Carol", Devices: []calls.Device{{ID: "c1"}}},
	}})
	ctx := pbx.Context()
	a1, b1, c1 := pbx.Phone("a1"), pbx.Phone("b1"), pbx.Phone("c1")

	out, err := a1.Dial(ctx, "202")
	must(t, err)
	in, err := b1.WaitCall(ctx)
	must(t, err)
	must(t, in.Answer(ctx))
	must(t, out.HearsOnly(ctx, b1.Tone()))
	must(t, in.HearsOnly(ctx, a1.Tone()))
	must(t, out.Hangup(ctx))
	if _, err := pbx.WaitEnded(ctx, "c1"); err != nil {
		t.Fatal(err)
	}

	out, err = c1.Dial(ctx, "201")
	must(t, err)
	in, err = a1.WaitCall(ctx)
	must(t, err)
	must(t, in.Answer(ctx))
	must(t, out.HearsOnly(ctx, a1.Tone()))
	must(t, in.HearsOnly(ctx, c1.Tone()))
	must(t, in.Hangup(ctx))
	rec, err := pbx.WaitEnded(ctx, "c2")
	must(t, err)
	if rec.Outcome != engine.OutcomeAnswered {
		t.Errorf("outcome %s", rec.Outcome)
	}
	if !strings.Contains(a1.Log(), "Via: SIP/2.0/TLS") || !strings.Contains(a1.Log(), "RTP/SAVP") {
		t.Error("a1 did not call over TLS with SRTP")
	}
	pbx.AssertIdle(ctx)
}

// A phone that speaks only G.722 calls a phone that speaks only G.711:
// Asterisk transcodes, and the tones arrive both ways (#7).
func TestG722PhoneCallsAG711Phone(t *testing.T) {
	t.Parallel()
	pbx := calls.Start(t, calls.Setup{Extensions: []calls.Extension{
		{ID: "alice", Number: "201", Name: "Alice", Devices: []calls.Device{{ID: "a1", Codecs: []phonefarm.Codec{phonefarm.G722}}}},
		{ID: "bob", Number: "202", Name: "Bob", Devices: []calls.Device{{ID: "b1", Codecs: []phonefarm.Codec{phonefarm.PCMA}}}},
	}})
	ctx := pbx.Context()
	a1, b1 := pbx.Phone("a1"), pbx.Phone("b1")
	out, err := a1.Dial(ctx, "202")
	must(t, err)
	in, err := b1.WaitCall(ctx)
	must(t, err)
	must(t, in.Answer(ctx))
	must(t, out.HearsOnly(ctx, b1.Tone()))
	must(t, in.HearsOnly(ctx, a1.Tone()))
	if !strings.Contains(a1.Log(), "media: G722/9") {
		t.Error("a1 did not use G.722")
	}
	must(t, out.Hangup(ctx))
	if _, err := pbx.WaitEnded(ctx, "c1"); err != nil {
		t.Fatal(err)
	}
	pbx.AssertIdle(ctx)
}

// A phone of the farm in the browser's place (SIP over WebSocket, ICE,
// DTLS-SRTP, Opus) and a desk phone on plain RTP call each other, each way
// round, with audio both ways, also after a hold (#5). The WebRTC phone
// takes only UDP/TLS/RTP/SAVPF and drops what fails the SRTP check.
func TestWebRTCPhoneAndDeskPhoneCallEachOther(t *testing.T) {
	t.Parallel()
	pbx := calls.Start(t, calls.Setup{Extensions: []calls.Extension{
		{ID: "alice", Number: "201", Name: "Alice", Devices: []calls.Device{{ID: "a1", WebRTC: true, FarmPhone: true}}},
		{ID: "bob", Number: "202", Name: "Bob", Devices: []calls.Device{{ID: "b1"}}},
	}})
	ctx := pbx.Context()
	a1, b1 := pbx.Phone("a1"), pbx.Phone("b1")
	for i, leg := range []struct {
		from, to *phonefarm.Phone
		number   string
	}{{a1, b1, "202"}, {b1, a1, "201"}} {
		out, err := leg.from.Dial(ctx, leg.number)
		must(t, err)
		in, err := leg.to.WaitCall(ctx)
		must(t, err)
		must(t, in.Answer(ctx))
		must(t, out.HearsOnly(ctx, leg.to.Tone()))
		must(t, in.HearsOnly(ctx, leg.from.Tone()))
		must(t, out.Hold(ctx))
		must(t, in.HearsOtherAudio(ctx))
		must(t, out.Resume(ctx))
		must(t, out.HearsOnly(ctx, leg.to.Tone()))
		must(t, in.HearsOnly(ctx, leg.from.Tone()))
		must(t, in.Hangup(ctx))
		if _, err := pbx.WaitEnded(ctx, fmt.Sprintf("c%d", i+1)); err != nil {
			t.Fatal(err)
		}
	}
	log := a1.Log()
	if n := strings.Count(log, "media: DTLS-SRTP as the DTLS "); n != 2 {
		t.Errorf("a1 made %d DTLS connections in 2 calls, want one each", n)
	}
	if !strings.Contains(log, "media: opus/") || strings.Contains(log, "dropped an SRTP packet") {
		t.Error("a1 did not speak Opus over a clean SRTP stream")
	}
	pbx.AssertIdle(ctx)
}

// A phone that speaks only Opus and a phone that speaks only G.711 call
// each other, each way round: Asterisk transcodes with its open-source Opus
// module, the tones arrive both ways, and keys do too (#7, #29).
func TestOpusPhoneAndG711PhoneCallEachOther(t *testing.T) {
	t.Parallel()
	pbx := calls.Start(t, calls.Setup{Extensions: []calls.Extension{
		{ID: "alice", Number: "201", Name: "Alice", Devices: []calls.Device{{ID: "a1", Codecs: []phonefarm.Codec{phonefarm.Opus}}}},
		{ID: "bob", Number: "202", Name: "Bob", Devices: []calls.Device{{ID: "b1", Codecs: []phonefarm.Codec{phonefarm.PCMA}}}},
	}})
	ctx := pbx.Context()
	a1, b1 := pbx.Phone("a1"), pbx.Phone("b1")
	for i, leg := range []struct {
		from, to *phonefarm.Phone
		number   string
	}{{a1, b1, "202"}, {b1, a1, "201"}} {
		out, err := leg.from.Dial(ctx, leg.number)
		must(t, err)
		in, err := leg.to.WaitCall(ctx)
		must(t, err)
		must(t, in.Answer(ctx))
		must(t, out.HearsOnly(ctx, leg.to.Tone()))
		must(t, in.HearsOnly(ctx, leg.from.Tone()))
		must(t, out.SendDTMF(ctx, "15#"))
		must(t, in.WaitDTMF(ctx, "15#"))
		must(t, in.HearsOnly(ctx, leg.from.Tone()))
		must(t, out.Hangup(ctx))
		if _, err := pbx.WaitEnded(ctx, fmt.Sprintf("c%d", i+1)); err != nil {
			t.Fatal(err)
		}
	}
	if n := strings.Count(a1.Log(), "media: opus/"); n < 2 {
		t.Errorf("a1 used Opus in %d of 2 calls", n)
	}
	if strings.Contains(b1.Log(), "media: opus/") {
		t.Error("b1 used Opus, so nothing was transcoded")
	}
	pbx.AssertIdle(ctx)
}
