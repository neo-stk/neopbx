package engine

import (
	"context"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
)

func hangUpDevice(t *testing.T, h *harness, device string, invites ...string) int {
	t.Helper()
	n, err := h.eng.HangUpDevice(context.Background(), device, invites)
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

// The emergency service calls back and the session ends: a client that is
// still there keeps that call, and no other one. With its tab closed the call
// back ends, as every call it answered (#2598).
func TestEndOtherCallsLeavesTheCallBackOfAnEmergency(t *testing.T) {
	h := keptHarness(t)
	h.callBackAnswered()
	ctx := context.Background()
	if got := emergencyDevices(t, h)["a1"]; !got.OnCall || got.SIPCalls != nil {
		t.Fatalf("on the call back: %+v", got)
	}
	if n, err := h.eng.EndOtherCalls(ctx, "a1", nil); n != 0 || err != nil {
		t.Fatalf("hung up %d legs of the call back (%v)", n, err)
	}
	h.settle()
	if live := h.liveCalls(); len(live) != 1 {
		t.Fatalf("live calls %+v", live)
	}
	if n := hangUpDevice(t, h.harness, "a1"); n != 1 {
		t.Fatalf("a closed tab hung up %d legs, want 1", n)
	}
	h.settle()

	s := newTwoUsers(t, fake.Behaviour{}, fake.Behaviour{})
	s.a1.Dial("202")
	s.settle()
	s.b1.Answer()
	s.settle()
	if n, err := s.eng.EndOtherCalls(ctx, "a1", nil); n != 1 || err != nil {
		t.Fatalf("an ordinary call: hung up %d legs (%v)", n, err)
	}
	s.settle()
}

// A client that left as it dialled: its INVITE reaches the engine after the
// client is gone, and the call is cancelled then (#2599). The device's next
// call, from a page loaded meanwhile, is another INVITE and goes on.
func TestHangUpDeviceCancelsACallThatComesLate(t *testing.T) {
	s := newTwoUsers(t, fake.Behaviour{}, fake.Behaviour{})
	if n := hangUpDevice(t, s.harness, "a1", s.ast.NextSIPCallID()); n != 0 {
		t.Fatalf("hung up %d legs with no call", n)
	}
	s.a1.Dial("202")
	s.settle()
	if live := s.liveCalls(); len(live) != 0 || s.b1.Ringing() {
		t.Fatalf("still rings: %+v", live)
	}
	s.a1.Dial("202")
	s.settle()
	if !s.b1.Ringing() {
		t.Fatal("the next call was cancelled too")
	}
	s.a1.HangUp()
	s.assertClean()
}

// An emergency call that comes late goes on all the same.
func TestHangUpDeviceNeverCancelsALateEmergencyCall(t *testing.T) {
	h := newRoutingHarness(t)
	h.carrierA.SetNumber("112", fake.Behaviour{AnswerAfter: 5 * time.Second})
	hangUpDevice(t, h.harness, "a1", h.ast.NextSIPCallID())
	h.a1.Dial("112")
	h.settle()
	h.advance(6 * time.Second)
	if live := h.liveCalls(); len(live) != 1 {
		t.Fatalf("the emergency call ended: %+v", live)
	}
}

// What the device handed on is no longer its own: a transferred or parked
// call and the others of a conference go on.
func TestHangUpDeviceLeavesTheCallsOfOthers(t *testing.T) {
	t.Run("transferred", func(t *testing.T) {
		s := newThreeUsers(t, defaults(), fake.Behaviour{AnswerAfter: time.Second})
		s.talking()
		s.b1.Transfer("203")
		s.advance(2 * time.Second)
		if n := hangUpDevice(t, s.harness, "b1"); n != 0 || !s.a1.TalksTo(s.c1) {
			t.Errorf("hung up %d legs, the other two talk: %v", n, s.a1.TalksTo(s.c1))
		}
	})
	t.Run("parked", func(t *testing.T) {
		w := newParkWorld(t, twoSlots())
		w.talking()
		w.b1.Transfer("701")
		w.settle()
		if n := hangUpDevice(t, w.harness, "b1"); n != 0 || len(w.parked("s1")) != 1 {
			t.Errorf("hung up %d legs, parked %+v", n, w.parked("s1"))
		}
	})
	t.Run("conference", func(t *testing.T) {
		w := newConfWorld(t, openRoom(), [2]string{}, false)
		for _, p := range []*fake.Phone{w.a1, w.b1, w.c1} {
			p.Dial("800")
			w.settle()
		}
		if n := hangUpDevice(t, w.harness, "b1"); n != 1 || !w.a1.TalksTo(w.c1) {
			t.Errorf("hung up %d legs, the other two talk: %v", n, w.a1.TalksTo(w.c1))
		}
	})
}

// A Call-ID is the client's own choice: one that names another device's
// call ends nothing, and a named one is forgotten after goneINVITEWait.
func TestHangUpDeviceOnlyCancelsTheDevicesOwnLateCall(t *testing.T) {
	s := newTwoUsers(t, fake.Behaviour{}, fake.Behaviour{})
	hangUpDevice(t, s.harness, "b1", s.ast.NextSIPCallID())
	s.a1.Dial("202")
	s.settle()
	if !s.b1.Ringing() {
		t.Fatal("another device's hang-up cancelled the call")
	}
	s.a1.HangUp()
	s.settle()
	// The fake's Call-IDs hold the time: name the one the next call has then
	now := s.clk.Now()
	id := strings.Replace(s.ast.NextSIPCallID(), strconv.FormatInt(now.Unix(), 10), strconv.FormatInt(now.Add(goneINVITEWait).Unix(), 10), 1)
	hangUpDevice(t, s.harness, "a1", id)
	s.advance(goneINVITEWait)
	if next := s.ast.NextSIPCallID(); next != id {
		t.Fatalf("the next call's Call-ID is %s, not %s", next, id)
	}
	s.a1.Dial("202")
	s.settle()
	if !s.b1.Ringing() {
		t.Fatal("a Call-ID named too long ago cancelled the call")
	}
	s.a1.HangUp()
	s.assertClean()
}
