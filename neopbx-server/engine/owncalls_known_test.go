package engine

import (
	"errors"
	"testing"
	"time"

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
