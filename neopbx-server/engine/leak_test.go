package engine

import (
	"testing"
	"time"

	"github.com/neo-stk/neopbx/neopbx-server/asterisk"
	"github.com/neo-stk/neopbx/neopbx-server/asterisk/fake"
)

// Issue #56: Asterisk sends no ChannelDestroyed after StasisEnd for a
// channel the application no longer has a subscription for. The engine
// must forget such calls all the same.

// Without the endpoint:PJSIP subscription a phone's own channel sends
// nothing after StasisEnd. Every way a call ends must still leave nothing
// behind.
func TestCallsAreForgottenWithoutTheEndpointSubscription(t *testing.T) {
	cases := []struct {
		name string
		play func(s *twoUsers)
	}{
		{"caller hangs up while talking", func(s *twoUsers) {
			s.a1.Dial("202")
			s.advance(time.Second)
			s.a1.HangUp()
		}},
		{"callee hangs up while talking", func(s *twoUsers) {
			s.a1.Dial("202")
			s.advance(time.Second)
			s.b1.HangUp()
		}},
		{"caller gives up while it rings", func(s *twoUsers) {
			s.b1.SetBehaviour(fake.Behaviour{})
			s.a1.Dial("202")
			s.advance(time.Second)
			s.a1.HangUp()
		}},
		{"nobody answers", func(s *twoUsers) {
			s.b1.SetBehaviour(fake.Behaviour{})
			s.a1.Dial("202")
			s.advance(31 * time.Second)
		}},
		{"unknown number", func(s *twoUsers) {
			s.a1.Dial("299")
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			h := newHarnessWith(t, fake.Options{NoEndpointSubscription: true})
			s := &twoUsers{harness: h}
			s.alice = h.user("alice", "201", "Alice Example")
			s.bob = h.user("bob", "202", "Bob Example")
			s.a1 = h.device(s.alice, "a1", fake.Behaviour{})
			s.b1 = h.device(s.bob, "b1", fake.Behaviour{AnswerAfter: time.Second})
			s.b2 = h.device(s.bob, "b2", fake.Behaviour{})
			s.b2.SetOnline(false)
			tc.play(s)
			s.settle()
			if rec := s.call("c1"); !rec.Ended() {
				t.Fatalf("call did not end: %+v", rec)
			}
			s.advance(leftGrace)
			s.assertClean()
		})
	}
}

// With the subscription, ChannelDestroyed comes and the engine forgets the
// call at once, with the cause it carries.
func TestCallsAreForgottenAtOnceWhenChannelDestroyedComes(t *testing.T) {
	s := newTwoUsers(t, fake.Behaviour{}, fake.Behaviour{})
	s.b2.SetOnline(false)
	s.a1.Dial("202")
	s.advance(31 * time.Second)
	if st, _ := s.eng.Stats(t.Context()); st != (Stats{}) {
		t.Fatalf("left in the engine: %+v", st)
	}
	if got := s.legResult(s.call("c1"), "b1"); got.Cause != asterisk.CauseNormal {
		t.Errorf("b1's leg %+v", got)
	}
	s.assertClean()
}

// A channel that leaves the application by itself, as when Asterisk moves
// it into a bridge outside the application, sends no ChannelDestroyed.
func TestChannelThatLeavesStasisByItselfDoesNotLeak(t *testing.T) {
	for _, sub := range []bool{true, false} {
		name := "with endpoint subscription"
		if !sub {
			name = "without endpoint subscription"
		}
		t.Run(name, func(t *testing.T) {
			h := newHarnessWith(t, fake.Options{NoEndpointSubscription: !sub})
			alice := h.user("alice", "201", "Alice Example")
			bob := h.user("bob", "202", "Bob Example")
			a1 := h.device(alice, "a1", fake.Behaviour{})
			b1 := h.device(bob, "b1", fake.Behaviour{AnswerAfter: time.Second})
			a1.Dial("202")
			h.advance(time.Second)
			if !a1.TalksTo(b1) {
				t.Fatal("no call")
			}
			a1.LeaveApplication()
			h.settle()
			rec := h.call("c1")
			if rec.Outcome != OutcomeAnswered || rec.EndedBy != EndedByCaller {
				t.Errorf("record %+v", rec)
			}
			if b1.Calls() != 0 {
				t.Error("callee still has the call")
			}
			h.advance(leftGrace)
			// The caller's channel lives on outside the application; the
			// engine leaves it alone.
			if a1.Calls() != 1 {
				t.Errorf("caller has %d calls", a1.Calls())
			}
			a1.HangUp()
			h.assertClean()
		})
	}
}

// A blind transfer that Asterisk carries out itself (on a channel whose
// transfer handling the engine could not set) puts Local channels into the
// application. The engine cannot follow it: the call ends and nothing is
// left.
func TestBlindTransferEndsTheCallCleanly(t *testing.T) {
	for _, who := range []string{"callee", "caller"} {
		for _, sub := range []bool{true, false} {
			name := who
			if !sub {
				name += " without endpoint subscription"
			}
			t.Run(name, func(t *testing.T) {
				h := newHarnessWith(t, fake.Options{NoEndpointSubscription: !sub})
				alice := h.user("alice", "201", "Alice Example")
				bob := h.user("bob", "202", "Bob Example")
				h.user("carol", "203", "Carol Example")
				a1 := h.device(alice, "a1", fake.Behaviour{})
				b1 := h.device(bob, "b1", fake.Behaviour{AnswerAfter: time.Second})
				a1.Dial("202")
				h.advance(time.Second)
				h.advance(10 * time.Second)

				transferer, other := b1, a1
				if who == "caller" {
					transferer, other = a1, b1
				}
				transferer.LetAsteriskTransfer()
				if !transferer.Transfer("203") {
					t.Fatal("no call to transfer")
				}
				h.settle()

				rec := h.call("c1")
				wantBy := EndedByCallee
				leg := rec.Legs[1]
				if who == "caller" {
					wantBy = EndedByCaller
					leg = rec.Legs[0]
				}
				if rec.Outcome != OutcomeAnswered || rec.EndedBy != wantBy || rec.TalkDuration() != 10*time.Second {
					t.Errorf("record %+v", rec)
				}
				if leg.Result != LegTransferUnsupported {
					t.Errorf("transferring leg %+v", leg)
				}
				if last := rec.Segments[len(rec.Segments)-1]; last.Kind != "talk" || last.Result != "transfer_unsupported" {
					t.Errorf("segments %+v", rec.Segments)
				}
				if len(rec.Legs) != 3 || rec.Legs[2].Role != RoleTransfer {
					t.Errorf("legs %+v", rec.Legs)
				}
				if other.Calls() != 0 || transferer.Calls() != 0 {
					t.Errorf("phones still have calls: %v", h.ast.Leftovers())
				}
				h.advance(leftGrace)
				h.assertClean()
			})
		}
	}
}

func TestAttendedTransferEndsBothCallsCleanly(t *testing.T) {
	h := newHarness(t)
	alice := h.user("alice", "201", "Alice Example")
	bob := h.user("bob", "202", "Bob Example")
	carol := h.user("carol", "203", "Carol Example")
	a1 := h.device(alice, "a1", fake.Behaviour{})
	b1 := h.device(bob, "b1", fake.Behaviour{AnswerAfter: time.Second})
	c1 := h.device(carol, "c1", fake.Behaviour{AnswerAfter: time.Second})
	a1.Dial("202")
	h.advance(time.Second)
	b1.Dial("203")
	h.advance(time.Second)
	if !a1.TalksTo(b1) || !b1.TalksTo(c1) {
		t.Fatal("no two calls")
	}
	b1.LetAsteriskTransfer()
	if !b1.AttendedTransfer() {
		t.Fatal("no calls to transfer")
	}
	h.settle()
	first, consult := h.call("c1"), h.call("c2")
	if first.EndedBy != EndedByCallee || first.Legs[1].Result != LegTransferUnsupported {
		t.Errorf("first call %+v", first)
	}
	if consult.EndedBy != EndedByCaller || consult.Legs[0].Result != LegTransferUnsupported {
		t.Errorf("consultation call %+v", consult)
	}
	h.advance(leftGrace)
	h.assertClean()
}

// A leg that left keeps the cause of a ChannelDestroyed that follows its
// StasisEnd: the engine waits leftGrace for it before it forgets the call.
// Here the engine's hang-up of a ringing device got no answer, so the
// device rang on until Asterisk's own dial limit ended it with cause 19.
func TestALegThatLeftKeepsTheCauseOfALateChannelDestroyed(t *testing.T) {
	s := newTwoUsers(t, fake.Behaviour{}, fake.Behaviour{})
	s.cfg.CommandTimeout = 50 * time.Millisecond
	s.stopEngine()
	s.startEngine()
	s.b2.SetOnline(false)
	s.a1.Dial("202")
	s.settle()
	// RingExtension.Leave hangs b1 up, then Call.End's clean-up the caller and
	// b1 again, then the clean-up's retries after one and three seconds
	// try b1 twice more: all five get no answer.
	s.ast.Stall("hang up channel", 5)
	s.advance(30 * time.Second)
	if !s.b1.Ringing() {
		t.Fatalf("b1 stopped ringing although its hang-up stalled: %v", s.ast.Actions())
	}
	s.a1.HangUp()
	s.advance(5 * time.Second)
	if got := s.legResult(s.call("c1"), "b1"); got.Cause != asterisk.CauseNoAnswer || got.Result != LegNoAnswer {
		t.Errorf("b1's leg %+v, want no_answer with cause 19", got)
	}
	s.assertClean()
}
