package engine

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/astconf"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
)

var box1 = Ref{Kind: DestinationFax, ID: "box1"}

// listenDID makes +493023125001 (Alice) listen for fax machines into box1.
func listenDID(r *Routing) {
	d := r.DIDs["+493023125001"]
	d.FaxDetect = box1
	r.DIDs["+493023125001"] = d
}

// detectOff waits until the engine turned detection off on ch: it does
// that outside its loop (stopListening).
func (h *faxHarness) detectOff(ch asterisk.ChannelID) {
	h.t.Helper()
	for i := 0; i < 200; i++ {
		h.settle()
		if h.set(ch, "FAXOPT(faxdetect)", "no") {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	h.t.Fatalf("detection was not turned off: %v", h.ast.Actions())
}

// receiveDone plays the receive helper's return with a fax of three pages.
func (h *faxHarness) receiveDone(ch asterisk.ChannelID) {
	h.t.Helper()
	if got := h.in(ch); got != astconf.FaxReceiveContext {
		h.t.Fatalf("the fax went to %s", got)
	}
	if err := h.ast.ReturnToApp(ch, []string{astconf.FaxDoneArg}, successVars); err != nil {
		h.t.Fatal(err)
	}
	h.settle()
	if len(h.results) != 1 || !h.results[0].Success || h.results[0].Pages != 3 {
		h.t.Fatalf("results %+v", h.results)
	}
}

func legResult(rec CallRecord, device string) LegResult {
	for _, l := range rec.Legs {
		if l.DeviceID == device {
			return l.Result
		}
	}
	return ""
}

func TestAListeningNumberRingsItsDestinationAtOnce(t *testing.T) {
	h := newFaxHarness(t, listenDID)
	ch := h.carrierA.CallIn("03023125001", asterisk.Party{Number: "03023125950"}, nil)
	h.settle()
	if !h.a1.Ringing() || !h.a2.Ringing() {
		t.Fatal("Alice does not ring at once")
	}
	if !h.ast.Did("answer "+string(ch)) || !h.set(ch, "FAXOPT(faxdetect)", "cng,5") {
		t.Fatalf("the call was not answered and listened to: %v", h.ast.Actions())
	}
	if got := h.carrierA.Hears(); got != "ringback" {
		t.Fatalf("the caller hears %s", got)
	}
	h.advance(2 * time.Second)
	if !h.ast.FaxTone(ch) {
		t.Fatal("detection is off")
	}
	h.settle()
	if h.a1.Ringing() || h.a2.Ringing() {
		t.Fatal("Alice still rings for a fax")
	}
	h.receiveDone(ch)
	rec := h.call("c1")
	for _, d := range []string{"a1", "a2"} {
		if got := legResult(rec, d); got != LegAnsweredElsewhere {
			t.Errorf("%s ended %q, want answered elsewhere (no missed call)", d, got)
		}
	}
	if !h.ast.Did("hangup c1-1 answered_elsewhere") || !h.ast.Did("hangup c1-2 answered_elsewhere") {
		t.Errorf("the phones were not stopped as answered elsewhere: %v", h.ast.Actions())
	}
	s := rec.Segments[0]
	if s.Kind != SegmentFaxDetect || s.Result != FaxHeard || s.Target != box1 || s.EndedAt.Sub(s.StartedAt) != 2*time.Second {
		t.Fatalf("segments %+v", rec.Segments)
	}
	if last := rec.Segments[len(rec.Segments)-1]; last.Kind != SegmentFax || last.Result != "fax_done" || rec.Outcome != OutcomeAnswered {
		t.Fatalf("record %+v", rec)
	}
	h.assertClean()
}

func TestAVoiceCallOnAListeningNumberRingsOnWithoutTheTone(t *testing.T) {
	h := newFaxHarness(t, listenDID)
	ch := h.carrierA.CallIn("03023125001", asterisk.Party{Number: "03023125950"}, nil)
	h.settle()
	h.advance(5 * time.Second)
	h.detectOff(ch)
	if !h.a1.Ringing() {
		t.Fatal("Alice stopped ringing when the listening ended")
	}
	if h.ast.FaxTone(ch) {
		t.Fatal("detection still on after the listening time")
	}
	h.a1.Answer()
	h.advance(time.Second)
	if !h.a1.TalksTo(h.carrierA) {
		t.Fatal("Alice does not talk to the caller")
	}
	h.carrierA.HangUp()
	h.settle()
	rec := h.call("c1")
	if rec.Outcome != OutcomeAnswered || rec.AnsweredBy == nil || rec.AnsweredBy.DeviceID != "a1" {
		t.Fatalf("record %+v", rec)
	}
	if s := rec.Segments[0]; s.Kind != SegmentFaxDetect || s.Result != FaxNotHeard || s.EndedAt.Sub(s.StartedAt) != 5*time.Second {
		t.Fatalf("segments %+v", rec.Segments)
	}
	if len(h.results) != 0 {
		t.Fatal("a fax result for a voice call")
	}
	h.assertClean()
}

func TestAnsweringEndsTheListening(t *testing.T) {
	h := newFaxHarness(t, listenDID)
	ch := h.carrierA.CallIn("03023125001", asterisk.Party{Number: "03023125950"}, nil)
	h.settle()
	h.advance(time.Second)
	h.a2.Answer()
	h.settle()
	h.detectOff(ch)
	if h.ast.FaxTone(ch) {
		t.Fatal("detection still on while Alice talks")
	}
	h.carrierA.SendDTMF("1")
	h.advance(10 * time.Second)
	if !h.a2.TalksTo(h.carrierA) || len(h.results) != 0 {
		t.Fatal("the answered call did not stay a call")
	}
	h.a2.HangUp()
	h.settle()
	rec := h.call("c1")
	if s := rec.Segments[0]; s.Kind != SegmentFaxDetect || s.Result != FaxAnswered || s.EndedAt.Sub(s.StartedAt) != time.Second {
		t.Fatalf("segments %+v", rec.Segments)
	}
	h.assertClean()
}

// A tone Asterisk heard just as someone answered (the command that turns
// detection off was on its way) still takes the call: the jump is handled
// in every state, also while two parties talk.
func TestAFaxHeardWhileTalkingBecomesAFax(t *testing.T) {
	h := newFaxHarness(t, listenDID)
	ch := h.carrierA.CallIn("03023125001", asterisk.Party{Number: "03023125950"}, nil)
	h.settle()
	h.a1.Answer()
	h.settle()
	h.detectOff(ch)
	if err := h.ast.SetDialplanVars(ch, map[string]string{"FAXOPT(faxdetect)": "cng,5"}); err != nil {
		t.Fatal(err)
	}
	if !h.ast.FaxTone(ch) {
		t.Fatal("no tone")
	}
	h.settle()
	if h.a1.Calls() != 0 {
		t.Fatal("Alice is still in the call")
	}
	h.receiveDone(ch)
	rec := h.call("c1")
	if got := legResult(rec, "a1"); got != LegAnswered {
		t.Errorf("Alice's leg ended %q", got)
	}
	h.assertClean()
}

func TestABusyDestinationOfAListeningNumberSoundsBusy(t *testing.T) {
	h := newFaxHarness(t, listenDID)
	h.a1.SetBehaviour(fake.Behaviour{Busy: true})
	h.a2.SetBehaviour(fake.Behaviour{Busy: true})
	ch := h.carrierA.CallIn("03023125001", asterisk.Party{Number: "03023125950"}, nil)
	h.settle()
	h.advance(time.Second)
	if !h.ast.Did("play c1-p") || !strings.Contains(strings.Join(h.ast.Actions(), "\n"), "tone:busy") {
		t.Fatalf("the caller does not hear the busy tone: %v", h.ast.Actions())
	}
	if h.carrierA.Calls() != 1 {
		t.Fatal("the call ended without the tone")
	}
	h.advance(4 * time.Second)
	rec := h.call("c1")
	if rec.Outcome != OutcomeBusy || rec.Cause != asterisk.CauseBusy || rec.EndedBy != EndedBySystem {
		t.Fatalf("record %+v", rec)
	}
	if !h.ast.Did("hangup " + string(ch) + " busy") {
		t.Fatalf("the caller was not hung up as busy: %v", h.ast.Actions())
	}
	h.assertClean()
}

// A fax machine that calls a listening number whose voice destination is
// busy still reaches the box: the busy tone does not end the listening.
func TestAFaxReachesTheBoxWhileTheDestinationIsBusy(t *testing.T) {
	h := newFaxHarness(t, listenDID)
	h.a1.SetBehaviour(fake.Behaviour{Busy: true})
	h.a2.SetBehaviour(fake.Behaviour{Busy: true})
	ch := h.carrierA.CallIn("03023125001", asterisk.Party{Number: "03023125950"}, nil)
	h.settle()
	h.advance(time.Second)
	if !strings.Contains(strings.Join(h.ast.Actions(), "\n"), "tone:busy") {
		t.Fatalf("the caller does not hear the busy tone: %v", h.ast.Actions())
	}
	h.advance(time.Second)
	// Detection is turned off outside the loop: give that time to land.
	for i := 0; i < 40; i++ {
		h.settle()
		time.Sleep(5 * time.Millisecond)
	}
	if h.set(ch, "FAXOPT(faxdetect)", "no") || !h.ast.FaxTone(ch) {
		t.Fatal("the busy tone ended the listening")
	}
	h.settle()
	h.advance(4 * time.Second)
	h.receiveDone(ch)
	rec := h.call("c1")
	if s := rec.Segments[0]; s.Kind != SegmentFaxDetect || s.Result != FaxHeard {
		t.Fatalf("segments %+v", rec.Segments)
	}
	h.assertClean()
}

func TestTakingACallAsAFax(t *testing.T) {
	h := newFaxHarness(t)
	ctx := context.Background()
	ch := h.carrierA.CallIn("03023125001", asterisk.Party{Number: "03023125950"}, nil)
	h.settle()
	if err := h.eng.TakeAsFax(ctx, "c1", "alice", box1); !errors.Is(err, ErrNotAnswered) {
		t.Fatalf("taken while ringing: %v", err)
	}
	h.a1.Answer()
	h.advance(time.Second)
	if err := h.eng.TakeAsFax(ctx, "c1", "bob", box1); !errors.Is(err, ErrNotParty) {
		t.Fatalf("Bob, who is not on the call, took it: %v", err)
	}
	if err := h.eng.TakeAsFax(ctx, "c1", "alice", box1); err != nil {
		t.Fatal(err)
	}
	h.settle()
	if h.a1.Calls() != 0 {
		t.Fatal("Alice's side did not end")
	}
	if err := h.eng.Hold(ctx, "c1", "alice"); !errors.Is(err, ErrFaxCall) {
		t.Fatalf("hold on a fax: %v", err)
	}
	if err := h.eng.Transfer(ctx, "c1", "alice", "202"); !errors.Is(err, ErrFaxCall) {
		t.Fatalf("transfer of a fax: %v", err)
	}
	if err := h.eng.TakeAsFax(ctx, "c1", "alice", box1); !errors.Is(err, ErrFaxCall) {
		t.Fatalf("taken twice: %v", err)
	}
	h.receiveDone(ch)
	rec := h.call("c1")
	talk := -1
	for i, s := range rec.Segments {
		if s.Kind == "talk" {
			talk = i
		}
	}
	if talk < 0 || rec.Segments[talk].Result != SegmentTakenAsFax || rec.Segments[len(rec.Segments)-1].Kind != SegmentFax ||
		rec.Outcome != OutcomeAnswered || rec.AnsweredBy == nil || rec.AnsweredBy.DeviceID != "a1" {
		t.Fatalf("record %+v", rec)
	}
	h.assertClean()
}

func TestAnEmergencyCallCannotBeTakenAsAFax(t *testing.T) {
	h := newFaxHarness(t)
	h.carrierA.SetNumber("112", fake.Behaviour{AnswerAfter: time.Second})
	h.a1.Dial("112")
	h.advance(2 * time.Second)
	if err := h.eng.TakeAsFax(context.Background(), "c1", "alice", box1); !errors.Is(err, ErrEmergencyCall) {
		t.Fatalf("an emergency call taken as fax: %v", err)
	}
	h.settle()
	if !h.a1.TalksTo(h.carrierA) {
		t.Fatal("alice no longer talks to the emergency service")
	}
	h.a1.HangUp()
	h.settle()
	h.assertClean()
}

func TestAnInternalCallCannotBeTakenAsAFax(t *testing.T) {
	h := newFaxHarness(t)
	h.b1.Dial("201")
	h.settle()
	h.a1.Answer()
	h.advance(time.Second)
	if err := h.eng.TakeAsFax(context.Background(), "c1", "alice", box1); !errors.Is(err, ErrNotFaxable) {
		t.Fatalf("an internal call taken as fax: %v", err)
	}
	if !h.a1.TalksTo(h.b1) {
		t.Fatal("the refused request changed the call")
	}
	h.b1.HangUp()
	h.settle()
	h.assertClean()
}

func TestAFaxCallCannotBeListenedTo(t *testing.T) {
	h := newFaxHarness(t, listenDID)
	ch := h.carrierA.CallIn("03023125001", asterisk.Party{Number: "03023125950"}, nil)
	h.settle()
	h.ast.FaxTone(ch)
	h.settle()
	if _, err := h.eng.Target(context.Background(), "c1", "", ""); !errors.Is(err, ErrFaxCall) {
		t.Fatalf("listening in on a fax: %v", err)
	}
	if err := h.eng.Hold(context.Background(), "c1", "alice"); !errors.Is(err, ErrFaxCall) {
		t.Fatalf("hold on a detected fax: %v", err)
	}
	h.receiveDone(ch)
	h.assertClean()
}
