package engine

import (
	"context"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
)

func hangUpDevice(t *testing.T, h *harness, device string) int {
	t.Helper()
	n, err := h.eng.HangUpDevice(context.Background(), device)
	if err != nil {
		t.Fatal(err)
	}
	h.settle()
	return n
}

// A client that is gone for good ends the calls it placed and answered for
// the far side too, as its own hang-up would (#1834).
func TestHangUpDeviceEndsWhatTheDevicePlacedOrAnswered(t *testing.T) {
	for name, device := range map[string]string{"placed": "a1", "answered": "b1"} {
		t.Run(name, func(t *testing.T) {
			s := newTwoUsers(t, fake.Behaviour{}, fake.Behaviour{})
			s.a1.Dial("202")
			s.settle()
			s.b1.Answer()
			s.settle()
			if !s.a1.TalksTo(s.b1) {
				t.Fatal("the two do not talk")
			}
			if n := hangUpDevice(t, s.harness, device); n != 1 {
				t.Fatalf("hung up %d legs, want 1", n)
			}
			if rec := s.call("c1"); rec.Outcome != OutcomeAnswered || rec.EndedAt.IsZero() {
				t.Errorf("record %+v", rec)
			}
			if live := s.liveCalls(); len(live) != 0 {
				t.Errorf("still up: %+v", live)
			}
			s.assertClean()
		})
	}
}

// A call that only rings on the gone client goes on ringing on the
// person's other devices, and one it dials stops ringing.
func TestHangUpDeviceLeavesACallThatRingsAndCancelsOneItDials(t *testing.T) {
	s := newTwoUsers(t, fake.Behaviour{}, fake.Behaviour{})
	s.a1.Dial("202")
	s.settle()
	if n := hangUpDevice(t, s.harness, "b1"); n != 0 {
		t.Fatalf("hung up %d legs of a device that only rings", n)
	}
	if !s.b2.Ringing() {
		t.Fatal("the other device stopped ringing")
	}
	if n := hangUpDevice(t, s.harness, "a1"); n != 1 {
		t.Fatalf("hung up %d legs of the caller, want 1", n)
	}
	if s.b1.Ringing() || s.b2.Ringing() {
		t.Error("the callee rings on after its caller is gone")
	}
	s.assertClean()
}

// An emergency call is never hung up because a socket closed, neither while
// it rings nor once the service answered.
func TestHangUpDeviceNeverEndsAnEmergencyCall(t *testing.T) {
	h := newRoutingHarness(t)
	h.carrierA.SetNumber("112", fake.Behaviour{AnswerAfter: 5 * time.Second})
	h.a1.Dial("112")
	h.settle()
	for _, when := range []string{"ringing", "answered"} {
		if live := h.liveCalls(); len(live) != 1 {
			t.Fatalf("%s: live calls %+v", when, live)
		}
		if n := hangUpDevice(t, h.harness, "a1"); n != 0 {
			t.Errorf("%s: hung up %d legs of an emergency call", when, n)
		}
		if live := h.liveCalls(); len(live) != 1 {
			t.Fatalf("%s: the emergency call ended", when)
		}
		h.advance(6 * time.Second)
	}
}
