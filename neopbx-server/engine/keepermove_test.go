package engine

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
)

// originates counts the dials of a phone's endpoint.
func originates(h *harness, p *fake.Phone) int {
	n := 0
	for _, a := range h.ast.Actions() {
		if strings.HasPrefix(a, "originate ") && strings.HasSuffix(a, p.Endpoint()) {
			n++
		}
	}
	return n
}

func startMove(t *testing.T, h *harness, device string) bool {
	t.Helper()
	ok, err := h.eng.DeviceMoving(context.Background(), device)
	if err != nil {
		t.Fatal(err)
	}
	return ok
}

// A call to a device that moves to another SIP keeper waits for its new
// contact and rings it once the move ends (#2319).
func TestADialToAMovingDeviceWaitsForTheMove(t *testing.T) {
	s := newTwoUsers(t, fake.Behaviour{}, fake.Behaviour{})
	if !startMove(t, s.harness, "b1") {
		t.Fatal("an idle device may not move")
	}
	s.a1.Dial("202")
	s.settle()
	if n := originates(s.harness, s.b1); n != 0 {
		t.Fatalf("the moving device was dialled before its move ended: %v", s.ast.Actions())
	}
	if !s.b2.Ringing() {
		t.Fatal("the other device does not ring")
	}
	if s.a1.Hears() != "ringback" {
		t.Errorf("the caller hears %q while a device moves", s.a1.Hears())
	}
	s.advance(time.Second)
	if err := s.eng.DeviceMoved(context.Background(), "b1"); err != nil {
		t.Fatal(err)
	}
	s.settle()
	if !s.b1.Ringing() {
		t.Fatalf("the device does not ring after its move: %v", s.ast.Actions())
	}
	s.b1.Answer()
	s.settle()
	if !s.a1.TalksTo(s.b1) {
		t.Fatal("the caller does not talk to the moved device")
	}
	s.a1.HangUp()
	s.settle()
	if rec := s.call("c1"); rec.Outcome != OutcomeAnswered || len(rec.Legs) != 3 {
		t.Errorf("record %+v", rec)
	}
	s.assertClean()
}

// A move the server never ends lets the dial go after MoveWait, to the
// contact Asterisk has.
func TestAMoveThatDoesNotEndLetsTheDialGoAfterFiveSeconds(t *testing.T) {
	s := newTwoUsers(t, fake.Behaviour{}, fake.Behaviour{})
	startMove(t, s.harness, "b1")
	s.a1.Dial("202")
	s.advance(MoveWait - time.Millisecond)
	if n := originates(s.harness, s.b1); n != 0 {
		t.Fatalf("the device was dialled before MoveWait: %v", s.ast.Actions())
	}
	s.advance(time.Millisecond)
	if !s.b1.Ringing() {
		t.Fatalf("the device does not ring after MoveWait: %v", s.ast.Actions())
	}
	// The move is over: the next call goes out at once.
	s.a1.HangUp()
	s.settle()
	s.a1.Dial("202")
	s.settle()
	if !s.b1.Ringing() {
		t.Fatal("a call after the move waits")
	}
	s.a1.HangUp()
	s.assertClean()
}

// A device whose contact is gone when the move ends counts as
// unavailable, and a callee without another device hears so.
func TestADeviceGoneAfterItsMoveEndsAsUnavailable(t *testing.T) {
	s := newTwoUsers(t, fake.Behaviour{}, fake.Behaviour{})
	s.b2.SetOnline(false)
	s.settle()
	startMove(t, s.harness, "b1")
	s.a1.Dial("202")
	s.settle()
	s.b1.SetOnline(false)
	if err := s.eng.DeviceMoved(context.Background(), "b1"); err != nil {
		t.Fatal(err)
	}
	s.settle()
	if rec := s.call("c1"); rec.Outcome != OutcomeUnavailable {
		t.Errorf("outcome %s, want unavailable: %+v", rec.Outcome, rec)
	}
	s.assertClean()
}

// A caller who hangs up while the device moves leaves nothing to dial.
func TestACallEndedDuringTheMoveIsNotDialled(t *testing.T) {
	s := newTwoUsers(t, fake.Behaviour{}, fake.Behaviour{})
	startMove(t, s.harness, "b1")
	s.a1.Dial("202")
	s.settle()
	s.a1.HangUp()
	s.settle()
	if err := s.eng.DeviceMoved(context.Background(), "b1"); err != nil {
		t.Fatal(err)
	}
	s.settle()
	if n := originates(s.harness, s.b1); n != 0 {
		t.Fatalf("an ended call dialled the device after its move: %v", s.ast.Actions())
	}
	s.assertClean()
}

// A device that rings or talks, or is being dialled, does not move.
func TestADeviceInACallDoesNotMove(t *testing.T) {
	s := newTwoUsers(t, fake.Behaviour{}, fake.Behaviour{})
	s.a1.Dial("202")
	s.settle()
	if startMove(t, s.harness, "b1") {
		t.Fatal("a ringing device may move")
	}
	if startMove(t, s.harness, "a1") {
		t.Fatal("the caller's device may move")
	}
	if !startMove(t, s.harness, "b9") {
		t.Fatal("a device in no call may not move")
	}
	s.b1.Answer()
	s.settle()
	if startMove(t, s.harness, "b1") {
		t.Fatal("a device in a call may move")
	}
	s.a1.HangUp()
	s.settle()
	if !startMove(t, s.harness, "b1") {
		t.Fatal("a device whose call ended may not move")
	}
	if err := s.eng.DeviceMoved(context.Background(), "b1"); err != nil {
		t.Fatal(err)
	}
	if err := s.eng.DeviceMoved(context.Background(), "b9"); err != nil {
		t.Fatal(err)
	}
	s.assertClean()
}

// The device comes back on its new connection while a dial waits: the
// server says so with DeviceMoving again, which the waiting dial does not
// refuse, and the dial still goes out MoveWait after it began.
func TestAComingBackDeviceKeepsItsWaitingDialWithinFiveSeconds(t *testing.T) {
	s := newTwoUsers(t, fake.Behaviour{}, fake.Behaviour{})
	startMove(t, s.harness, "b1")
	s.advance(3 * time.Second)
	s.a1.Dial("202")
	s.settle()
	s.advance(time.Second)
	if !startMove(t, s.harness, "b1") {
		t.Fatal("the dial that waits for the move refuses the device's return")
	}
	s.advance(MoveWait - time.Second - time.Millisecond)
	if n := originates(s.harness, s.b1); n != 0 {
		t.Fatalf("the dial went out before it waited MoveWait: %v", s.ast.Actions())
	}
	s.advance(time.Millisecond)
	if !s.b1.Ringing() {
		t.Fatalf("the dial waits longer than MoveWait: %v", s.ast.Actions())
	}
	if startMove(t, s.harness, "b1") {
		t.Fatal("a device rung on its old contact may move")
	}
	s.a1.HangUp()
	s.advance(MoveWait)
	s.assertClean()
}

// Without its connection the engine does not see the failsafe's calls,
// which ring devices with a plain Dial: no device moves then (review 109).
func TestNoDeviceMovesWhileTheEngineHasNoConnection(t *testing.T) {
	s := newTwoUsers(t, fake.Behaviour{}, fake.Behaviour{})
	s.ast.Disconnect()
	s.settle()
	if startMove(t, s.harness, "b1") {
		t.Fatal("a device may move while the engine has no connection to Asterisk")
	}
	s.ast.Reconnect()
	s.settle()
	if !startMove(t, s.harness, "b1") {
		t.Fatal("an idle device may not move once the engine is connected again")
	}
	if err := s.eng.DeviceMoved(context.Background(), "b1"); err != nil {
		t.Fatal(err)
	}
	s.assertClean()
}

// An emergency call's dial never waits for a move: it goes to the old
// contact at once, whose keeper hands it to the client (review 109).
func TestAnEmergencyCallsDialDoesNotWaitForAMove(t *testing.T) {
	s := newTwoUsers(t, fake.Behaviour{}, fake.Behaviour{})
	carol := s.user("carol", "203", "Carol Example")
	c1 := s.device(carol, "c1", fake.Behaviour{})
	startMove(t, s.harness, "c1")
	s.a1.Dial("202")
	s.settle()
	err := s.eng.inLoop(context.Background(), func() error {
		c := s.eng.calls["c1"]
		c.becomeEmergency()
		_, err := c.Dial(Device{ID: "c1", ExtensionID: carol.ID, Name: "c1"}, 30*time.Second)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	s.settle()
	if n := originates(s.harness, c1); n != 1 {
		t.Fatalf("the emergency call's dial waits for the move: %v", s.ast.Actions())
	}
	if err := s.eng.DeviceMoved(context.Background(), "c1"); err != nil {
		t.Fatal(err)
	}
	s.a1.HangUp()
	s.advance(MoveWait)
	s.assertClean()
}

// A dial that waits for its device's move takes nothing from the ring
// time: the extension's ring timer starts when the dial goes out (review
// 109).
func TestAWaitingDialTakesNothingFromTheRingTime(t *testing.T) {
	s := newTwoUsers(t, fake.Behaviour{}, fake.Behaviour{})
	s.b2.SetOnline(false)
	s.settle()
	startMove(t, s.harness, "b1")
	s.a1.Dial("202")
	s.advance(3 * time.Second)
	if err := s.eng.DeviceMoved(context.Background(), "b1"); err != nil {
		t.Fatal(err)
	}
	s.settle()
	if !s.b1.Ringing() {
		t.Fatal("the device does not ring after its move")
	}
	// The ring time is 30 s from the dial that went out at 3 s
	s.advance(30*time.Second - time.Millisecond)
	if !s.b1.Ringing() {
		t.Fatal("the wait for the move took from the ring time")
	}
	s.advance(time.Millisecond)
	if s.b1.Ringing() {
		t.Fatal("the device rings past its ring time")
	}
	s.assertClean()
}

// A call that becomes an emergency call sends its dials that wait for a
// move out at once (review 111).
func TestACallThatBecomesAnEmergencyReleasesItsWaitingDials(t *testing.T) {
	s := newTwoUsers(t, fake.Behaviour{}, fake.Behaviour{})
	carol := s.user("carol", "203", "Carol Example")
	c1 := s.device(carol, "c1", fake.Behaviour{})
	startMove(t, s.harness, "c1")
	s.a1.Dial("202")
	s.settle()
	err := s.eng.inLoop(context.Background(), func() error {
		c := s.eng.calls["c1"]
		if _, err := c.Dial(Device{ID: "c1", ExtensionID: carol.ID, Name: "c1"}, 30*time.Second); err != nil {
			return err
		}
		if in := s.eng.deviceInCall("c1") || len(s.eng.keeperWaits["c1"]) > 0; !in {
			t.Error("the dial does not wait for the move")
		}
		c.becomeEmergency()
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	s.settle()
	if n := originates(s.harness, c1); n != 1 {
		t.Fatalf("the waiting dial did not go out when the call became an emergency call: %v", s.ast.Actions())
	}
	if in, err := s.eng.DeviceInCall(context.Background(), "c1"); err != nil || !in {
		t.Fatalf("the engine does not report the dialled device in a call: %v %v", in, err)
	}
	if err := s.eng.DeviceMoved(context.Background(), "c1"); err != nil {
		t.Fatal(err)
	}
	s.a1.HangUp()
	s.advance(MoveWait)
	s.assertClean()
}
