package engine

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
)

// takeCodes is a table with the take code *88 and a code that sets a status.
func takeCodes(c *Config) {
	c.DialCodes = NewDialCodes(StaticDialCodes{{Code: "*88", Feature: FeatureTake}, {Code: "*30", Feature: "status.available"}})
}

func newTakeHarness(t *testing.T) *twoDevices {
	t.Helper()
	h := newHarness(t, takeCodes)
	s := &twoDevices{harness: h}
	s.alice = h.user("alice", "201", "Alice Example")
	s.bob = h.user("bob", "202", "Bob Example")
	s.a1 = h.device(s.alice, "a1", fake.Behaviour{})
	s.b1 = h.device(s.bob, "b1", fake.Behaviour{})
	s.b2 = h.device(s.bob, "b2", fake.Behaviour{})
	return s
}

// The person dials the take code on their other phone (#678): it has the
// call at once, the first phone is out, and the call keeps its record.
func TestADialCodeTakesTheCallFromThePersonsOtherDevice(t *testing.T) {
	for _, code := range []string{"*88", "*88#"} {
		t.Run(code, func(t *testing.T) {
			s := newTakeHarness(t)
			s.talkingOn()
			s.advance(10 * time.Second)
			s.b2.Dial(code)
			s.settle()
			if !s.a1.TalksTo(s.b2) || s.b1.Calls() != 0 {
				t.Fatalf("a1 hears %s, b1 has %d calls", s.a1.Hears(), s.b1.Calls())
			}
			if got := s.b2.ConnectedLine(); got != `"Alice Example" <201>` {
				t.Errorf("b2 shows %s", got)
			}
			if got := s.moves(); len(got) != 2 || got[1].State != MoveDone || got[1].FromDeviceID != "b1" || got[1].ToDeviceID != "b2" || !got[1].Take {
				t.Errorf("move events %v", got)
			}
			if calls := s.liveCalls(); len(calls) != 1 || calls[0].ID != "c1" {
				t.Errorf("live calls %+v", calls)
			}
			s.advance(5 * time.Second)
			s.b2.HangUp()
			s.settle()
			rec := s.call("c1")
			if rec.Outcome != OutcomeAnswered || rec.EndedBy != EndedByCallee {
				t.Errorf("record %+v", rec)
			}
			wantSegments(t, rec, "ring:bob:answered", "talk:bob:moved", "move:bob:moved", "talk:bob:answered")
			s.assertClean()
		})
	}
}

// The caller's side moves the same way, and the taken call can be taken
// back.
func TestADialCodeTakesACallThePersonPlacedAndBack(t *testing.T) {
	s := newTakeHarness(t)
	s.b1.Dial("201")
	s.settle()
	s.a1.Answer()
	s.settle()
	s.b2.Dial("*88")
	s.settle()
	if !s.a1.TalksTo(s.b2) || s.b1.Calls() != 0 {
		t.Fatal("b2 did not take the call bob placed on b1")
	}
	s.b1.Dial("*88")
	s.settle()
	if !s.a1.TalksTo(s.b1) || s.b2.Calls() != 0 {
		t.Fatal("b1 did not take the call back")
	}
	s.a1.HangUp()
	s.settle()
	if rec := s.call("c1"); rec.Outcome != OutcomeAnswered || rec.EndedBy != EndedByCallee {
		t.Errorf("record %+v", rec)
	}
	s.assertClean()
}

// Only the person's own live call on another device comes over: not a
// colleague's, not one that still rings, and not the call of the phone
// that dials. Nothing changes for the call that was up.
func TestTheTakeCodeTakesNobodyElsesCall(t *testing.T) {
	s := newTakeHarness(t)
	carol := s.user("carol", "203", "Carol Example")
	c1 := s.device(carol, "c1", fake.Behaviour{})
	nothing := func(id string) {
		t.Helper()
		if rec := s.call(id); rec.Outcome != OutcomeNothingToPickUp {
			t.Errorf("%s ended %s", id, rec.Outcome)
		}
	}
	s.a1.Dial("202")
	s.settle()
	s.b2.Dial("*88")
	s.settle()
	nothing("c2")
	s.b1.Answer()
	s.settle()
	c1.Dial("*88")
	s.settle()
	nothing("c3")
	if !s.a1.TalksTo(s.b1) {
		t.Fatal("the call did not stay with bob")
	}
	s.b1.HangUp()
	s.settle()
	s.b1.Dial("*88")
	s.settle()
	nothing("c4")
	s.assertClean()
}

// With two calls the one that talks comes over, not the one on hold.
func TestTheTakeCodeTakesTheCallThatTalks(t *testing.T) {
	s := newTakeHarness(t)
	carol := s.user("carol", "203", "Carol Example")
	c1 := s.device(carol, "c1", fake.Behaviour{})
	c1.Dial("202")
	s.settle()
	s.b1.Answer()
	s.settle()
	s.talkingOnSecond()
	s.b1.Hold()
	s.settle()
	s.b2.Dial("*88")
	s.settle()
	if !c1.TalksTo(s.b2) {
		t.Fatal("b2 did not take the call that talks")
	}
	c1.HangUp()
	s.a1.HangUp()
	s.settle()
	s.assertClean()
}

// talkingOnSecond has alice call bob on b1, which already has a call.
func (s *twoDevices) talkingOnSecond() {
	s.t.Helper()
	s.a1.Dial("202")
	s.settle()
	s.b1.AnswerNewest()
	s.settle()
}

// An emergency call can be taken, its new channel is marked as one, and a
// take that fails leaves it where it is (#678).
func TestAnEmergencyCallIsTakenAndNeverLostByAFailedTake(t *testing.T) {
	port := &noBridge{}
	h := newRoutingHarnessWith(t, func(c *Config) {
		takeCodes(c)
		port.Fake = c.Asterisk.(*fake.Fake)
		c.Asterisk = port
	})
	h.a1.Dial("112")
	h.advance(2 * time.Second)
	if !h.a1.TalksTo(h.carrierA) {
		t.Fatal("the emergency call is not up")
	}
	port.refuse.Store(true)
	h.a2.Dial("*88")
	h.settle()
	port.refuse.Store(false)
	if !h.a1.TalksTo(h.carrierA) || h.a2.Calls() != 0 {
		t.Fatal("a failed take changed the emergency call")
	}
	h.a2.Dial("*88")
	h.settle()
	if !h.a2.TalksTo(h.carrierA) || h.a1.Calls() != 0 {
		t.Fatal("a2 did not take the emergency call")
	}
	if h.a2.Variables()[EmergencyVar] == "" {
		t.Error("the new channel is not marked as an emergency call's")
	}
	h.carrierA.HangUp()
	h.settle()
	if rec := h.call("c1"); !rec.Emergency || rec.Outcome != OutcomeAnswered {
		t.Errorf("record %+v", rec)
	}
	h.assertClean()
}

// noBridge refuses to put a channel into a bridge while refuse is set.
type noBridge struct {
	*fake.Fake
	refuse atomic.Bool
}

func (p *noBridge) AddToBridge(ctx context.Context, id asterisk.BridgeID, ch asterisk.ChannelID, opts asterisk.BridgeOptions) error {
	if p.refuse.Load() {
		return asterisk.ErrUnavailable
	}
	return p.Fake.AddToBridge(ctx, id, ch, opts)
}
