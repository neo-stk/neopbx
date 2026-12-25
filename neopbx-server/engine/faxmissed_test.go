package engine

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/astconf"
)

// Calls on listening numbers that end without a person (#1461, #1462):
// a call detection took from ringing phones is a missed call for them
// when no page arrives, and an answered caller whom nobody takes hears why
// before the call ends.

var failedVars = map[string]string{
	astconf.FaxVarStatus: "FAILED", astconf.FaxVarError: "NO_FAX", astconf.FaxVarPages: "0",
}

// lastEnded returns the snapshot of the call's call.ended event.
func (h *faxHarness) lastEnded(id string) CallSnapshot {
	h.t.Helper()
	for _, ev := range h.sink.Events() {
		if ev.Type == LiveCallEnded && ev.Call != nil && ev.Call.ID == id {
			return *ev.Call
		}
	}
	h.t.Fatalf("no call.ended for %s", id)
	return CallSnapshot{}
}

// answeredSnapshot returns the snapshot of the call's call.answered event.
func (h *faxHarness) answeredSnapshot(id string) (CallSnapshot, bool) {
	for _, ev := range h.sink.Events() {
		if ev.Type == LiveCallAnswered && ev.Call != nil && ev.Call.ID == id {
			return *ev.Call, true
		}
	}
	return CallSnapshot{}, false
}

// negotiatedSessions says of every channel that its fax machines agreed
// and the first page goes over.
type negotiatedSessions struct{}

func (negotiatedSessions) FaxSession(context.Context, string) (FaxSessionState, error) {
	return FaxSessionState{Page: 1, Negotiated: true, RateBPS: 9600}, nil
}

// A "fax" that brings no page after it took the call from Alice's ringing
// phones is a missed call for her: the listening segment says "missed",
// and the call's end says MissedAsFax. A fax with pages is none, nor is
// one whose first page began and broke off: that is a failed fax in the
// box (FaxResult.PageStarted), so it is no missed call as well.
func TestADetectedFaxWithoutAPageIsAMissedCall(t *testing.T) {
	for _, tc := range []struct {
		name   string
		vars   map[string]string
		began  bool
		missed bool
	}{
		{"no page", failedVars, false, true},
		{"three pages", successVars, false, false},
		{"a page began and broke off", failedVars, true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newFaxHarness(t, listenDID)
			if tc.began {
				h.eng.cfg.FaxSessions = negotiatedSessions{}
			}
			ch := h.carrierA.CallIn("03023125001", asterisk.Party{Number: "03023125950"}, nil)
			h.settle()
			if !h.a1.Ringing() {
				t.Fatal("Alice does not ring")
			}
			h.advance(time.Second)
			h.ast.FaxTone(ch)
			h.settle()
			if s, ok := h.answeredSnapshot("c1"); !ok || !s.FaxDiverted {
				t.Fatalf("the fax's answer does not say the call was diverted from ringing phones: %+v", s)
			}
			for range 20 {
				h.advance(time.Second)
				time.Sleep(2 * time.Millisecond)
				h.settle()
			}
			if err := h.ast.ReturnToApp(ch, []string{astconf.FaxDoneArg}, tc.vars); err != nil {
				t.Fatal(err)
			}
			h.settle()
			rec := h.call("c1")
			if got := rec.Segments[0].Detail == FaxMissed; got != tc.missed {
				t.Fatalf("missed %v, want %v: %+v", got, tc.missed, rec.Segments)
			}
			if s := h.lastEnded("c1"); s.MissedAsFax != tc.missed || !s.FaxDiverted {
				t.Fatalf("call.ended %+v", s)
			}
			if len(h.results) != 1 || h.results[0].PageStarted != (tc.began || !tc.missed) {
				t.Fatalf("results %+v", h.results)
			}
			h.assertClean()
		})
	}
}

// A caller whose call the detection took and who hangs up before a page
// arrived (the detection was wrong) leaves a missed call too.
func TestACallerWhoHangsUpAfterAWrongDetectionLeavesAMissedCall(t *testing.T) {
	h := newFaxHarness(t, listenDID)
	ch := h.carrierA.CallIn("03023125001", asterisk.Party{Number: "03023125950"}, nil)
	h.settle()
	h.ast.FaxTone(ch)
	h.settle()
	h.advance(3 * time.Second)
	if err := h.ast.HangUpRunningHandler(ch, failedVars); err != nil {
		t.Fatal(err)
	}
	h.advance(5 * time.Second)
	rec := h.call("c1")
	if rec.Segments[0].Detail != FaxMissed || !h.lastEnded("c1").MissedAsFax {
		t.Fatalf("no missed call: %+v", rec.Segments)
	}
	h.assertClean()
}

// A fax detected on a line without a default destination rang no phone:
// whatever it brings, it is nobody's missed call.
func TestAFaxThatRangNoPhoneIsNoMissedCall(t *testing.T) {
	h := newFaxHarness(t, lineDetect(Ref{}))
	ch := h.carrierA.CallIn("150", asterisk.Party{Number: "03023125950"}, nil)
	h.settle()
	h.ast.FaxTone(ch)
	h.settle()
	if err := h.ast.ReturnToApp(ch, []string{astconf.FaxDoneArg}, failedVars); err != nil {
		t.Fatal(err)
	}
	h.settle()
	rec := h.call("c1")
	if rec.Segments[0].Detail != "" || h.lastEnded("c1").MissedAsFax || h.lastEnded("c1").FaxDiverted {
		t.Fatalf("a fax that rang nobody is a missed call: %+v", rec.Segments)
	}
	h.assertClean()
}

// A voice call on a listening number that nobody answers and nothing
// takes hears that nobody is available and then ends as not answered
// with cause 19, never in silence (#1462).
func TestAnUnansweredCallOnAListeningNumberHearsThatNobodyIsAvailable(t *testing.T) {
	h := newFaxHarness(t, listenDID)
	h.restart(func(c *Config) {
		c.Announcements = AnnouncementsFunc(func(c *Call, prompt string) []string { return []string{"sound:" + prompt} })
	})
	ch := h.carrierA.CallIn("03023125001", asterisk.Party{Number: "03023125950"}, nil)
	h.settle()
	h.advance(30 * time.Second)
	acts := strings.Join(h.ast.Actions(), "\n")
	if !strings.Contains(acts, "sound:"+PromptPersonUnavailable+",sound:"+PromptTryLater) {
		t.Fatalf("the caller does not hear that nobody is available: %v", h.ast.Actions())
	}
	if h.carrierA.Calls() != 1 || h.a1.Ringing() {
		t.Fatal("the call did not wait for the announcement")
	}
	// Both prompts play two seconds each in the fake.
	h.advance(4 * time.Second)
	rec := h.call("c1")
	if rec.Outcome != OutcomeNoAnswer || rec.Cause != asterisk.CauseNoAnswer || rec.EndedBy != EndedBySystem || !rec.AnsweredAt.IsZero() {
		t.Fatalf("record %+v", rec)
	}
	if !h.ast.Did("hangup " + string(ch) + " no_answer") {
		t.Fatalf("the caller was not hung up with no answer: %v", h.ast.Actions())
	}
	h.assertClean()
}

// Without announcements the caller hears the congestion tone instead.
func TestAnUnansweredCallWithoutAnnouncementsHearsTheCongestionTone(t *testing.T) {
	h := newFaxHarness(t, listenDID)
	h.carrierA.CallIn("03023125001", asterisk.Party{Number: "03023125950"}, nil)
	h.settle()
	h.advance(31 * time.Second)
	if !strings.Contains(strings.Join(h.ast.Actions(), "\n"), "tone:congestion") || h.carrierA.Calls() != 1 {
		t.Fatalf("no congestion tone before the end: %v", h.ast.Actions())
	}
	h.advance(4 * time.Second)
	if rec := h.call("c1"); rec.Outcome != OutcomeNoAnswer || rec.Cause != asterisk.CauseNoAnswer {
		t.Fatalf("record %+v", rec)
	}
	h.assertClean()
}

// A phone that answered as the bridge failed does not stay in the call
// in silence while the caller hears the congestion tone (#1462).
func TestNoLegStaysUpWhileARefusedCallerHearsTheTone(t *testing.T) {
	h := newFaxHarness(t, listenDID)
	h.restart(func(c *Config) { c.CommandTimeout = 5 * time.Millisecond })
	h.a2.SetOnline(false)
	h.ast.Stall("create bridge", 1000)
	h.carrierA.CallIn("03023125001", asterisk.Party{Number: "03023125950"}, nil)
	h.settle()
	h.a1.Answer()
	h.advance(connectFor + 2*time.Second)
	if !strings.Contains(strings.Join(h.ast.Actions(), "\n"), "tone:congestion") {
		t.Fatalf("the failed call does not sound: %v", h.ast.Actions())
	}
	if h.a1.Calls() != 0 {
		t.Fatal("Alice's phone stays in the call during the tone")
	}
	if l := h.legResult(h.call("c1"), "a1"); l.EndedAt.IsZero() {
		t.Errorf("Alice's leg did not end before the tone: %+v", l)
	}
	h.advance(5 * time.Second)
	if rec := h.call("c1"); rec.Outcome != OutcomeFailed {
		t.Fatalf("record %+v", rec)
	}
	h.advance(2 * lateBridgeFor)
	h.assertClean()
}
