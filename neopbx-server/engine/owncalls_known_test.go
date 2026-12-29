package engine

import (
	"encoding/json"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
)

// The person's own calls are a list only while the engine knows every call
// that is up: an app takes a call that is gone from it as over (#3346).

func (s *twoUsers) ownCalls(t *testing.T) ([]OwnCall, error) {
	t.Helper()
	return s.eng.OwnCalls(t.Context(), Person{{ExtensionID: "bob"}})
}

func (s *twoUsers) unknown(t *testing.T, when string) {
	t.Helper()
	if list, err := s.ownCalls(t); !errors.Is(err, ErrCallsUnknown) || list != nil {
		t.Fatalf("%s: %+v, %v; want ErrCallsUnknown", when, list, err)
	}
}

func (s *twoUsers) rings(t *testing.T, when string) {
	t.Helper()
	list, err := s.ownCalls(t)
	if err != nil || len(list) != 1 || list[0].Call.ID != "c1" || list[0].Call.State != CallRinging {
		t.Fatalf("%s: %+v, %v; want the call that rings", when, list, err)
	}
}

func TestOwnCallsAreNotKnownUntilTheEngineTookThemOver(t *testing.T) {
	s := newTwoUsers(t, fake.Behaviour{}, fake.Behaviour{})
	s.a1.Dial("202")
	s.settle()
	s.rings(t, "before the restart")
	s.ast.Disconnect()
	s.rings(t, "without the connection, by an engine that knows its calls")
	s.stopEngine()
	s.cfg.CommandTimeout = 20 * time.Millisecond
	if _, err := s.ownCalls(t); !errors.Is(err, ErrStopped) {
		t.Fatalf("of a stopped engine: %v", err)
	}
	s.startEngine()
	s.unknown(t, "before Asterisk is there")
	s.ast.Stall("get application", 3) // the baselines of the orphan scan, and the takeover
	s.ast.Reconnect()
	s.advance(stockAgain - time.Second)
	s.unknown(t, "while Asterisk gives no answer")
	s.advance(2 * time.Second)
	s.rings(t, "once the call is taken over")
	s.a1.HangUp()
	s.settle()
	if list, err := s.ownCalls(t); err != nil || len(list) != 0 {
		t.Fatalf("after the call: %+v, %v", list, err)
	}
}

// Another client had the application. What it began is not taken over, so for
// as long as such a call may ring the engine does not say that there is none.
func TestOwnCallsAreNotKnownWhileACallOfAnotherClientMayRing(t *testing.T) {
	s := newTwoUsers(t, fake.Behaviour{}, fake.Behaviour{})
	s.settle()
	s.ast.Replace()
	s.ast.Reconnect()
	s.settle()
	s.unknown(t, "right after it")
	s.advance(ringsAtMost - 2*time.Second)
	s.unknown(t, "while a call may ring")
	s.advance(3 * time.Second)
	if list, err := s.ownCalls(t); err != nil || len(list) != 0 {
		t.Fatalf("later: %+v, %v", list, err)
	}
}

// channelsOf are the channels of a call that is up.
func (h *harness) channelsOf(call string) []asterisk.ChannelID {
	h.t.Helper()
	var ids []asterisk.ChannelID
	if err := h.eng.Exec(h.t.Context(), func() {
		for _, c := range h.eng.order {
			for _, l := range c.legs {
				if c.ID == call && !l.Gone {
					ids = append(ids, l.Channel)
				}
			}
		}
	}); err != nil || len(ids) == 0 {
		h.t.Fatalf("channels of %s: %v, %v", call, ids, err)
	}
	return ids
}

// Bob talks, and another call rings for him, about which Asterisk gives no
// answer at the restart. It stays in his list as it was saved, for as long as
// nobody knows better.
func TestACallAsteriskGivesNoAnswerAboutStaysInTheOwnCalls(t *testing.T) {
	s := newTwoUsers(t, fake.Behaviour{}, fake.Behaviour{})
	a2 := s.device(s.alice, "a2", fake.Behaviour{})
	s.a1.Dial("202")
	s.settle()
	s.b1.Answer()
	s.settle()
	a2.Dial("202")
	s.settle()
	list, err := s.ownCalls(t)
	if err != nil || len(list) != 2 || list[1].Call.State != CallRinging || len(list[1].RingingDeviceIDs) == 0 {
		t.Fatalf("before: %+v, %v", list, err)
	}
	was := list[1]
	silent := s.channelsOf(was.Call.ID)
	failing := func(n int) {
		for _, id := range silent {
			s.ast.FailChannelReads(id, n)
		}
	}

	s.stopEngine()
	failing(1 << 30)
	s.startEngine()
	s.ast.Disconnect()
	s.ast.Reconnect()
	s.settle()
	for _, after := range []time.Duration{0, 10 * time.Second, 3 * time.Minute} {
		s.advance(after)
		if live := s.liveCalls(); len(live) != 1 || live[0].ID != "c1" {
			t.Fatalf("after %s the engine has %+v, want only the call that talks", after, live)
		}
		list, err := s.ownCalls(t)
		if err != nil || len(list) != 2 || list[0].Call.ID != "c1" {
			t.Fatalf("after %s: %+v, %v; want both calls", after, list, err)
		}
		got := list[1]
		if got.Call.ID != was.Call.ID || got.Call.State != CallRinging || got.Call.Direction != was.Call.Direction || got.Movable || got.DeviceID != "" ||
			!slices.Equal(got.RingingDeviceIDs, was.RingingDeviceIDs) || got.Call.From.ExtensionID != "alice" || !got.Call.StartedAt.Equal(was.Call.StartedAt) {
			t.Errorf("after %s the call that rings is %+v, want %+v", after, got, was)
		}
		if other, err := s.eng.OwnCalls(t.Context(), Person{{ExtensionID: "carol"}}); err != nil || len(other) != 0 {
			t.Errorf("after %s somebody else has %+v, %v", after, other, err)
		}
	}

	// Asterisk answers: whatever became of the call, nothing saved is left
	failing(0)
	s.advance(2 * stockAgain)
	a2.HangUp()
	s.settle()
	if list, err := s.ownCalls(t); err != nil || len(list) != 1 || list[0].Call.ID != "c1" {
		t.Errorf("once Asterisk answered and the caller hung up: %+v, %v", list, err)
	}
}

// A takeover that waits for its destination's configuration (hold) keeps the
// call in the list in the same way, once.
func TestACallWhoseTakeoverIsHeldBackStaysInTheOwnCalls(t *testing.T) {
	s := newTwoUsers(t, fake.Behaviour{}, fake.Behaviour{})
	s.a1.Dial("202")
	s.settle()
	s.rings(t, "before")
	var heldBack, takenOver, callBack, emergency []OwnCall
	if err := s.eng.Exec(t.Context(), func() {
		e, bob, order := s.eng, Person{{ExtensionID: "bob"}}, s.eng.order
		var held adoptSnapshot
		if err := json.Unmarshal([]byte(order[0].adoptWritten), &held); err != nil {
			t.Errorf("the call's snapshot: %v", err)
		}
		e.held, e.order = []adoptSnapshot{held}, nil
		heldBack = e.savedOwnCalls(bob)
		alice := Person{{ExtensionID: "alice"}}
		e.held[0].Flags.CallBack = true
		callBack = e.savedOwnCalls(alice)
		e.held[0].Head.Emergency = true
		emergency = e.savedOwnCalls(alice)
		e.order = order
		takenOver = e.savedOwnCalls(bob)
		e.held = nil
	}); err != nil {
		t.Fatal(err)
	}
	if len(heldBack) != 1 || heldBack[0].Call.ID != "c1" || heldBack[0].Call.State != CallRinging || !slices.Equal(heldBack[0].RingingDeviceIDs, []string{"b1", "b2"}) {
		t.Errorf("held back: %+v", heldBack)
	}
	// Only an emergency call is said to outlive the session (OwnCall.Kept)
	if len(callBack) != 1 || callBack[0].DeviceID != "a1" || !callBack[0].Call.CallBack || callBack[0].Kept {
		t.Errorf("a possible call back: %+v", callBack)
	}
	if len(emergency) != 1 || !emergency[0].Kept {
		t.Errorf("an emergency call: %+v", emergency)
	}
	if len(takenOver) != 0 {
		t.Errorf("twice once it is taken over: %+v", takenOver)
	}
}

// Asterisk does not even say which call a channel belongs to: nothing is known
// of it, so there is no list, for as long as it may ring.
func TestOwnCallsAreNotKnownWhileAChannelsCallIsUntold(t *testing.T) {
	s := newTwoUsers(t, fake.Behaviour{}, fake.Behaviour{})
	s.a1.Dial("202")
	s.settle()
	s.stopEngine()
	s.cfg.CommandTimeout = 5 * time.Millisecond
	s.ast.Stall("get global variable", 1<<30)
	s.startEngine()
	s.ast.Disconnect()
	s.ast.Reconnect()
	s.settle()
	s.unknown(t, "after the restart")
	s.advance(ringsAtMost + time.Second)
	if _, err := s.ownCalls(t); err != nil {
		t.Errorf("after a call can have rung: %v", err)
	}
	s.ast.Stall("get global variable", -1<<30)
}
