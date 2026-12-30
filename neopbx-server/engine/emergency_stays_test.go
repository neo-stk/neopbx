package engine

import (
	"context"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
)

// The emergency service plays that all its lines are busy: the caller is in its queue. The call
// stays there for two minutes although another line is to go, and then has its turn there.
func TestALineThatPlaysKeepsTheCallForTwoMinutes(t *testing.T) {
	for name, answers := range map[string]time.Duration{"it answers": 110 * time.Second, "it does not": 0} {
		t.Run(name, func(t *testing.T) {
			h, _, _ := checkedHarness(t)
			onlyLines(h, "1", "2")
			h.carrierA.SetNumber("112", fake.Behaviour{Progress: true, AnswerAfter: answers})
			h.carrierB.SetNumber("112", fake.Behaviour{AnswerAfter: time.Second})
			h.a1.Dial("112")
			h.advance(DefaultEmergencyRing + time.Second)
			h.advance(h.eng.cfg.OutboundRingTimeout - DefaultEmergencyRing - 5*time.Second)
			wantDials(t, h, "1")
			h.advance(10 * time.Second)
			if answers > 0 {
				wantTalk(t, h, h.carrierA, "after its queue")
				wantDials(t, h, "1")
			} else {
				wantTalk(t, h, h.carrierB, "after two minutes at line 1")
			}
			h.overAndClean()
		})
	}
}

// The server restarts while the line plays, before and after its ring time: the caller keeps their
// place in the queue for the rest of the two minutes.
func TestTheCallStaysWhereALinePlaysOverARestart(t *testing.T) {
	for _, at := range []time.Duration{5 * time.Second, time.Minute} {
		for name, answers := range map[string]time.Duration{"it answers": 110 * time.Second, "it does not": 0} {
			t.Run(at.String()+", "+name, func(t *testing.T) {
				h, _, _ := checkedHarness(t)
				onlyLines(h, "1", "2")
				h.carrierA.SetNumber("112", fake.Behaviour{Progress: true, AnswerAfter: answers})
				h.carrierB.SetNumber("112", fake.Behaviour{AnswerAfter: time.Second})
				h.a1.Dial("112")
				h.advance(at)
				h.restart(nil)
				for past := at; past < 2*time.Minute-5*time.Second; past += 5 * time.Second {
					h.advance(5 * time.Second)
				}
				wantDials(t, h, "1")
				h.advance(10 * time.Second)
				if answers > 0 {
					wantTalk(t, h, h.carrierA, "after its queue")
				} else {
					wantTalk(t, h, h.carrierB, "after two minutes at line 1")
				}
				h.overAndClean()
			})
		}
	}
}

// noSoundTold is an Asterisk that does not say whether sound arrives.
type noSoundTold struct{ asterisk.Port }

func (p noSoundTold) Variable(ctx context.Context, id asterisk.ChannelID, name string) (string, error) {
	if name == soundVar {
		return "", &asterisk.Error{Op: "get channel variable", Kind: asterisk.ErrUnavailable, Err: context.DeadlineExceeded}
	}
	return p.Port.Variable(ctx, id, name)
}

// Nobody knows whether sound arrives from the line: it counts as one that rings.
func TestALineCountsAsRingingWhenAsteriskDoesNotTellOfItsSound(t *testing.T) {
	h, _, _ := checkedHarness(t)
	onlyLines(h, "1", "2")
	h.stopEngine()
	h.cfg.Asterisk = noSoundTold{h.ast}
	h.startEngine()
	h.settle()
	h.carrierA.SetNumber("112", fake.Behaviour{Progress: true})
	h.carrierB.SetNumber("112", answers)
	h.a1.Dial("112")
	h.advance(DefaultEmergencyRing + time.Second)
	h.advance(9 * time.Second)
	wantTalk(t, h, h.carrierB, "after the ring time")
	h.overAndClean()
}

// Nothing else is left to try: the line that rings has the call until ten minutes after its
// start, also over a restart, and the caller hears the announcement when nobody answered.
func TestTheLastLineStaysUntilTenMinutesAfterTheStart(t *testing.T) {
	for name, tc := range map[string]struct {
		does    fake.Behaviour
		restart bool
		answers bool
	}{
		"it answers after nine minutes":             {does: fake.Behaviour{AnswerAfter: 9 * time.Minute}, answers: true},
		"it plays and answers":                      {does: fake.Behaviour{Progress: true, AnswerAfter: 9 * time.Minute}, answers: true},
		"it answers, and the server restarts twice": {does: fake.Behaviour{AnswerAfter: 9 * time.Minute}, restart: true, answers: true},
		"nobody answers":                            {does: rings},
		"nobody answers, and the server restarts":   {does: rings, restart: true},
	} {
		t.Run(name, func(t *testing.T) {
			h, _, _ := checkedHarness(t)
			onlyLines(h, "1")
			h.stopEngine()
			h.cfg.Announcements = announced
			h.startEngine()
			h.settle()
			h.carrierA.SetNumber("112", tc.does)
			h.a1.Dial("112")
			for minute := range 9 {
				h.advance(time.Minute)
				if tc.restart && minute%4 == 2 {
					h.restart(nil)
				}
			}
			h.advance(50 * time.Second)
			if tc.answers {
				wantTalk(t, h, h.carrierA, "after nine minutes")
				wantDials(t, h, "1")
				h.overAndClean()
				return
			}
			if h.carrierA.Calls() != 1 {
				t.Fatalf("the line lost the call: %q, %v", lineDials(h), h.ast.Leftovers())
			}
			h.advance(20 * time.Second)
			h.advance(time.Minute)
			if rec := h.call("c1"); h.a1.Calls() != 0 || rec.Outcome != OutcomeNoAnswer {
				t.Errorf("after ten minutes the caller has %d calls, the record says %q", h.a1.Calls(), rec.Outcome)
			} else if last := rec.Segments[len(rec.Segments)-1]; last.Kind != SegmentRefusal || last.Result != PromptEmergencyNoRoute {
				t.Errorf("the caller did not hear the announcement: %+v", rec.Segments)
			}
			wantDials(t, h, "1")
			h.assertClean()
		})
	}
}

// The last line of a long call is dialled late: it has five minutes of its own.
func TestTheLastLineHasFiveMinutesHoweverLongTheCallIs(t *testing.T) {
	h, _, _ := checkedHarness(t)
	onlyLines(h, "1")
	h.carrierA.SetNumber("112", rings)
	h.a1.Dial("112")
	h.settle()
	if err := h.eng.Exec(t.Context(), func() {
		h.eng.calls["c1"].app.(*OutboundDial).began = h.clk.Now().Add(-8 * time.Minute)
	}); err != nil {
		t.Fatal(err)
	}
	h.advance(h.eng.cfg.OutboundRingTimeout + time.Second)
	h.advance(3*time.Minute - 10*time.Second)
	if h.carrierA.Calls() != 1 {
		t.Fatal("the line lost the call before its five minutes")
	}
	h.advance(20 * time.Second)
	if h.a1.Calls() != 0 {
		t.Error("the call goes on")
	}
	h.assertClean()
}
