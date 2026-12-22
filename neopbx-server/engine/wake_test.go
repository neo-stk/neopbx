package engine

import (
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
)

func TestWakeableOfflineDeviceKeepsRingAliveAndCanPickUp(t *testing.T) {
	wakeable := map[string]bool{"b-online": true, "b-sleep": true}
	h := newHarness(t, func(c *Config) {
		c.Pickup.Code = "*20*"
		c.Wakeable = func(id string) bool { return wakeable[id] }
	})
	alice := Extension{ID: "alice", Number: "201", Name: "Alice", DepartmentID: "d1"}
	bob := Extension{ID: "bob", Number: "202", Name: "Bob", DepartmentID: "d1"}
	h.dir.AddExtension(alice)
	h.dir.AddExtension(bob)
	a1 := h.device(alice, "a1", fake.Behaviour{})
	bOnline := h.device(bob, "b-online", fake.Behaviour{})
	bSleep := h.device(bob, "b-sleep", fake.Behaviour{})
	bSleep.SetOnline(false)

	// One online device and one sleeping wakeable device: only the sleeping device is offered a wake.
	a1.Dial("202")
	h.settle()
	if !bOnline.Ringing() {
		t.Fatal("online device is not ringing")
	}
	live := h.liveCalls()
	if len(live) != 1 || !slices.Equal(live[0].WakeDevices, []string{"b-sleep"}) {
		t.Fatalf("wake devices = %v, want [b-sleep]", live)
	}
	if live[0].WakeCaller.Name != "Alice" || live[0].WakeCaller.Number != "201" {
		t.Fatalf("wake caller = %+v", live[0].WakeCaller)
	}
	if !bOnline.Answer() {
		t.Fatal("online device could not answer")
	}
	h.settle()
	bOnline.HangUp()
	h.settle()

	// Only a sleeping wakeable device: the call stays ringing instead of failing with unavailable,
	// and the waking phone can come online and pick it up via directed pickup.
	bOnline.SetOnline(false)
	wakeable["b-online"] = false
	a1.Dial("202")
	h.settle()
	live = h.liveCalls()
	if len(live) != 1 || live[0].State != CallRinging || !slices.Equal(live[0].WakeDevices, []string{"b-sleep"}) {
		t.Fatalf("sleeping call state = %+v", live)
	}
	bSleep.SetOnline(true)
	bSleep.Dial("*20*202")
	h.settle()
	if !a1.TalksTo(bSleep) || !bSleep.TalksTo(a1) {
		t.Fatal("woken device did not pick up the ringing call")
	}
	bSleep.HangUp()
	h.settle()

	// When no device is online and none is wakeable, the call gives up immediately.
	bSleep.SetOnline(false)
	wakeable["b-sleep"] = false
	a1.Dial("202")
	h.settle()
	rec := h.call("c4")
	if rec.Outcome != OutcomeUnavailable {
		t.Fatalf("outcome without wakeable device = %q, want %q", rec.Outcome, OutcomeUnavailable)
	}
}

func TestAnsweredCallClearsWakeAndRefusesLateDirectedPickup(t *testing.T) {
	wakeable := map[string]bool{"b-sleep": true}
	h := newHarness(t, func(c *Config) {
		c.Pickup.Code = "*20*"
		c.Wakeable = func(id string) bool { return wakeable[id] }
	})
	alice := Extension{ID: "alice", Number: "201", Name: "Alice", DepartmentID: "d1"}
	bob := Extension{ID: "bob", Number: "202", Name: "Bob", DepartmentID: "d1"}
	h.dir.AddExtension(alice)
	h.dir.AddExtension(bob)
	a1 := h.device(alice, "a1", fake.Behaviour{})
	bOnline := h.device(bob, "b-online", fake.Behaviour{})
	bSleep := h.device(bob, "b-sleep", fake.Behaviour{})
	bSleep.SetOnline(false)

	a1.Dial("202")
	h.settle()
	if !bOnline.Answer() {
		t.Fatal("online device could not answer")
	}
	h.settle()
	live := h.liveCalls()
	if len(live) != 1 || len(live[0].WakeDevices) != 0 {
		t.Fatalf("answered call kept wake devices: %+v", live)
	}

	// The woken phone registers late and tries directed pickup while Bob is already talking.
	bSleep.SetOnline(true)
	bSleep.Dial("*20*202")
	h.settle()
	if !a1.TalksTo(bOnline) || !bOnline.TalksTo(a1) || a1.TalksTo(bSleep) {
		t.Fatal("late directed pickup hijacked an already-answered call")
	}
	if rec := h.call("c2"); rec.Outcome != OutcomeNothingToPickUp {
		t.Fatalf("late pickup outcome = %q, want %q", rec.Outcome, OutcomeNothingToPickUp)
	}
	bOnline.HangUp()
	h.settle()
}

func TestDecliningOnOneDeviceClearsWakeAndEndsBusy(t *testing.T) {
	wakeable := map[string]bool{"b-sleep": true}
	h := newHarness(t, func(c *Config) {
		c.Pickup.Code = "*20*"
		c.Wakeable = func(id string) bool { return wakeable[id] }
	})
	alice := Extension{ID: "alice", Number: "201", Name: "Alice", DepartmentID: "d1"}
	bob := Extension{ID: "bob", Number: "202", Name: "Bob", DepartmentID: "d1"}
	h.dir.AddExtension(alice)
	h.dir.AddExtension(bob)
	a1 := h.device(alice, "a1", fake.Behaviour{})
	b1 := h.device(bob, "b1", fake.Behaviour{})
	b2 := h.device(bob, "b2", fake.Behaviour{})
	bSleep := h.device(bob, "b-sleep", fake.Behaviour{})
	bSleep.SetOnline(false)

	a1.Dial("202")
	h.settle()
	if live := h.liveCalls(); len(live) != 1 || !slices.Equal(live[0].WakeDevices, []string{"b-sleep"}) {
		t.Fatalf("wake devices before decline = %+v", live)
	}
	// Bob declines on b1: b2 stops as declined elsewhere, b-sleep's wake is cleared,
	// and the call ends immediately as busy without waiting for the sleeping phone.
	b1.HangUp()
	h.settle()
	if b2.Ringing() || a1.Calls() != 0 || len(h.liveCalls()) != 0 {
		t.Fatalf("call kept ringing after decline: live=%+v", h.liveCalls())
	}
	rec := h.call("c1")
	if rec.Outcome != OutcomeBusy {
		t.Fatalf("outcome = %q, want %q", rec.Outcome, OutcomeBusy)
	}
	bSleep.SetOnline(true)
	bSleep.Dial("*20*202")
	h.settle()
	if rec2 := h.call("c2"); rec2.Outcome != OutcomeNothingToPickUp {
		t.Fatalf("late pickup after decline = %q, want %q", rec2.Outcome, OutcomeNothingToPickUp)
	}
}

func TestRingDevicesStopsWakesWhenRingerStops(t *testing.T) {
	wakeable := map[string]bool{"b-sleep": true}
	bob := Extension{ID: "bob", Number: "202", Name: "Bob", DepartmentID: "d1"}
	var ringer *Ringer
	var call *Call
	dests := NewDestinations(30 * time.Second)
	dests.Register(DestinationExtension, ResolverFunc(func(c *Call, ref Ref) (Application, error) {
		return &wakeStopApp{ext: bob, onRing: func(cl *Call, r *Ringer) { call, ringer = cl, r }}, nil
	}))
	h := newHarness(t, func(c *Config) {
		c.Wakeable = func(id string) bool { return wakeable[id] }
		c.Destinations = dests
	})
	alice := Extension{ID: "alice", Number: "201", Name: "Alice", DepartmentID: "d1"}
	h.dir.AddExtension(alice)
	h.dir.AddExtension(bob)
	a1 := h.device(alice, "a1", fake.Behaviour{})
	bSleep := h.device(bob, "b-sleep", fake.Behaviour{})
	bSleep.SetOnline(false)

	a1.Dial("202")
	h.settle()
	if ringer == nil || call == nil {
		t.Fatal("ringer was not created for sleeping device")
	}
	if live := h.liveCalls(); len(live) != 1 || !slices.Equal(live[0].WakeDevices, []string{"b-sleep"}) {
		t.Fatalf("wake devices before stop = %+v", live)
	}
	h.advance(5 * time.Second)
	if live := h.liveCalls(); len(live) != 1 || len(live[0].WakeDevices) != 0 {
		t.Fatalf("wake devices after ringer stop = %+v, want empty", live)
	}
	a1.HangUp()
	h.settle()
}

func TestAnswerPendingTakesExactCallAmongTwoRingingCalls(t *testing.T) {
	wakeable := map[string]bool{"b-sleep": true}
	h := newHarness(t, func(c *Config) {
		c.Pickup.Code = "*20*"
		c.Wakeable = func(id string) bool { return wakeable[id] }
	})
	alice := Extension{ID: "alice", Number: "201", Name: "Alice", DepartmentID: "d1"}
	bob := Extension{ID: "bob", Number: "202", Name: "Bob", DepartmentID: "d1"}
	carol := Extension{ID: "carol", Number: "203", Name: "Carol", DepartmentID: "d1"}
	dave := Extension{ID: "dave", Number: "204", Name: "Dave", DepartmentID: "d1"}
	for _, x := range []Extension{alice, bob, carol, dave} {
		h.dir.AddExtension(x)
	}
	a1 := h.device(alice, "a1", fake.Behaviour{})
	c1 := h.device(carol, "c1", fake.Behaviour{})
	_ = h.device(dave, "d1", fake.Behaviour{})
	bSleep := h.device(bob, "b-sleep", fake.Behaviour{})
	bSleep.SetOnline(false)

	// Two calls arrive for Bob while only his sleeping app device is wakeable.
	a1.Dial("202")
	h.advance(time.Second)
	c1.Dial("202")
	h.settle()

	live := h.liveCalls()
	if len(live) != 2 {
		t.Fatalf("expected 2 ringing calls, got %+v", live)
	}
	firstID, secondID := live[0].ID, live[1].ID

	// Unauthorized callers and devices cannot take Bob's call.
	if _, err := h.eng.AnswerPending(t.Context(), AnswerPendingRequest{CallID: secondID, ExtensionID: "dave", DeviceID: "d1"}); err != ErrNotParty {
		t.Fatalf("another extension taking Bob's call: %v, want %v", err, ErrNotParty)
	}
	if _, err := h.eng.AnswerPending(t.Context(), AnswerPendingRequest{CallID: secondID, ExtensionID: "bob", DeviceID: "d1"}); err != ErrDeviceNotMine {
		t.Fatalf("another extension's device: %v, want %v", err, ErrDeviceNotMine)
	}

	// Bob's phone wakes up, registers, and takes the SECOND call specifically.
	bSleep.SetOnline(true)
	st, err := h.eng.AnswerPending(t.Context(), AnswerPendingRequest{CallID: secondID, ExtensionID: "bob", DeviceID: "b-sleep"})
	if err != nil {
		t.Fatalf("AnswerPending(%s): %v", secondID, err)
	}
	if st.CallID != secondID || st.DeviceID != "b-sleep" || st.State != MoveRinging {
		t.Fatalf("AnswerPending state = %+v", st)
	}
	h.settle()
	if !bSleep.Ringing() {
		t.Fatal("woken device did not ring for exact pending call")
	}
	if got := bSleep.Variables()["PJSIP_HEADER(add,"+TakeHeader+")"]; got != secondID {
		t.Fatalf("take header = %q, want %q", got, secondID)
	}
	// Duplicate attempt on the same device while already ringing is refused.
	if _, err := h.eng.AnswerPending(t.Context(), AnswerPendingRequest{CallID: secondID, ExtensionID: "bob", DeviceID: "b-sleep"}); err != ErrAnswerInProgress {
		t.Fatalf("duplicate AnswerPending: %v, want %v", err, ErrAnswerInProgress)
	}

	// Answering connects Carol (second call) while Alice (first call) stays ringing.
	if !bSleep.Answer() {
		t.Fatal("woken device could not answer")
	}
	h.settle()
	if !c1.TalksTo(bSleep) || !bSleep.TalksTo(c1) {
		t.Fatal("woken device is not talking to second caller (Carol)")
	}
	if a1.TalksTo(bSleep) {
		t.Fatal("woken device picked up the first caller (Alice) instead of the second")
	}
	if _, err := h.eng.AnswerPending(t.Context(), AnswerPendingRequest{CallID: secondID, ExtensionID: "bob", DeviceID: "b-sleep"}); err != ErrCallNotRinging {
		t.Fatalf("AnswerPending after answer: %v, want %v", err, ErrCallNotRinging)
	}

	// Alice's call is still ringing and a desk phone can still take it via directed pickup.
	var firstStillRinging bool
	for _, call := range h.liveCalls() {
		if call.ID == firstID && call.State == CallRinging {
			firstStillRinging = true
		}
	}
	if !firstStillRinging {
		t.Fatalf("first call %s did not remain ringing: %+v", firstID, h.liveCalls())
	}
	bDesk := h.device(bob, "b-desk", fake.Behaviour{})
	bDesk.Dial("*20*202")
	h.settle()
	if !a1.TalksTo(bDesk) || !bDesk.TalksTo(a1) {
		t.Fatal("directed pickup did not take the remaining ringing call")
	}

	bSleep.HangUp()
	bDesk.HangUp()
	h.settle()
	h.assertClean()
}

type wakeStopApp struct {
	ext    Extension
	ringer *Ringer
	onRing func(*Call, *Ringer)
}

func (a *wakeStopApp) Name() string { return "wake_stop_test" }
func (a *wakeStopApp) Enter(c *Call) {
	a.ringer = c.RingDevices(a.ext, 10*time.Second)
	a.onRing(c, a.ringer)
	c.SetRinging(a.ext.ID)
	c.After("stop", 5*time.Second)
}
func (a *wakeStopApp) Event(c *Call, leg *Leg, _ asterisk.Event) {
	if leg == c.Caller() && leg.Gone {
		c.End(OutcomeCancelled, EndedByCaller, asterisk.CauseNormal)
	}
}
func (a *wakeStopApp) Timer(c *Call, name string) {
	if name == "stop" && a.ringer != nil {
		a.ringer.Stop(c, nil, asterisk.CauseNormal, LegNoAnswer)
	}
}
func (a *wakeStopApp) Leave(_ *Call) {}

func TestASilentRegisteredDeviceRingsAndIsOfferedAWake(t *testing.T) {
	silent := map[string]bool{}
	h := newHarness(t, func(c *Config) {
		c.Wakeable = func(id string) bool { return id == "b-app" }
		c.Silent = func(id string) bool { return silent[id] }
	})
	alice := Extension{ID: "alice", Number: "201", Name: "Alice", DepartmentID: "d1"}
	bob := Extension{ID: "bob", Number: "202", Name: "Bob", DepartmentID: "d1"}
	h.dir.AddExtension(alice)
	h.dir.AddExtension(bob)
	a1 := h.device(alice, "a1", fake.Behaviour{})
	bApp := h.device(bob, "b-app", fake.Behaviour{})

	// A registered app that answers keep-alives rings over SIP only.
	a1.Dial("202")
	h.settle()
	if !bApp.Ringing() {
		t.Fatal("the registered app does not ring")
	}
	if live := h.liveCalls(); len(live) != 1 || len(live[0].WakeDevices) != 0 {
		t.Fatalf("wake devices of a heard app = %+v", live)
	}
	a1.HangUp()
	h.settle()

	// One whose socket went silent (a frozen app) rings and gets a wake.
	silent["b-app"] = true
	a1.Dial("202")
	h.settle()
	if !bApp.Ringing() {
		t.Fatal("the silent app does not ring over SIP")
	}
	live := h.liveCalls()
	if len(live) != 1 || !slices.Equal(live[0].WakeDevices, []string{"b-app"}) {
		t.Fatalf("wake devices of a silent app = %+v, want [b-app]", live)
	}
	if !bApp.Answer() {
		t.Fatal("the woken app could not answer over SIP")
	}
	h.settle()
	if live := h.liveCalls(); len(live) != 1 || len(live[0].WakeDevices) != 0 {
		t.Fatalf("answered call kept wake devices: %+v", live)
	}
}

// An app that leaves SIP to sleep in the moment a call reaches the server
// was still registered when the call chose its devices: its leg fails, and it
// gets a wake instead of a lost call (#903).
func TestAnAppThatUnregisteredAsTheCallCameIsWoken(t *testing.T) {
	registered := true
	h := newHarness(t, func(c *Config) {
		c.Wakeable = func(id string) bool { return id == "b-app" && !registered }
	})
	alice := Extension{ID: "alice", Number: "201", Name: "Alice", DepartmentID: "d1"}
	bob := Extension{ID: "bob", Number: "202", Name: "Bob", DepartmentID: "d1"}
	h.dir.AddExtension(alice)
	h.dir.AddExtension(bob)
	a1 := h.device(alice, "a1", fake.Behaviour{})
	h.device(bob, "b-app", fake.Behaviour{Unreachable: true, UnreachableAfter: 200 * time.Millisecond})

	a1.Dial("202")
	h.settle()
	if live := h.liveCalls(); len(live) != 1 || len(live[0].WakeDevices) != 0 {
		t.Fatalf("a registered app got a wake at once: %+v", live)
	}
	registered = false
	h.advance(time.Second)
	live := h.liveCalls()
	if len(live) != 1 || live[0].State != CallRinging || !slices.Equal(live[0].WakeDevices, []string{"b-app"}) {
		t.Fatalf("after the app left SIP = %+v, want ringing with a wake for b-app", live)
	}
}

func TestDecliningOnAWokenPhoneStopsOnlyThatPhone(t *testing.T) {
	h := newHarness(t, func(c *Config) {
		c.Wakeable = func(id string) bool { return id == "b-app" }
	})
	alice := Extension{ID: "alice", Number: "201", Name: "Alice", DepartmentID: "d1"}
	bob := Extension{ID: "bob", Number: "202", Name: "Bob", DepartmentID: "d1"}
	h.dir.AddExtension(alice)
	h.dir.AddExtension(bob)
	a1 := h.device(alice, "a1", fake.Behaviour{})
	bDesk := h.device(bob, "b-desk", fake.Behaviour{})
	bApp := h.device(bob, "b-app", fake.Behaviour{})
	bApp.SetOnline(false)

	a1.Dial("202")
	h.settle()
	live := h.liveCalls()
	if len(live) != 1 || !slices.Equal(live[0].WakeDevices, []string{"b-app"}) {
		t.Fatalf("wake devices = %+v", live)
	}
	ctx := t.Context()
	if err := h.eng.DeclineWakeOn(ctx, live[0].ID, "b-desk"); err == nil {
		t.Fatal("a device that was not woken declined")
	}
	if err := h.eng.DeclineWakeOn(ctx, live[0].ID, "b-app"); err != nil {
		t.Fatal(err)
	}
	h.settle()
	live = h.liveCalls()
	if len(live) != 1 || len(live[0].WakeDevices) != 0 || !slices.Equal(live[0].DeclinedWake, []string{"b-app"}) {
		t.Fatalf("after the phone declined: %+v", live)
	}
	if !bDesk.Ringing() {
		t.Fatal("the desk phone stopped ringing")
	}
	a1.HangUp()
	h.settle()

	// The woken phone is the only one that rings: declining it declines the call.
	bDesk.SetOnline(false)
	a1.Dial("202")
	h.settle()
	live = h.liveCalls()
	if len(live) != 1 || live[0].State != CallRinging {
		t.Fatalf("call to the phone alone: %+v", live)
	}
	if err := h.eng.DeclineWakeOn(ctx, live[0].ID, "b-app"); err != nil {
		t.Fatal(err)
	}
	h.settle()
	if live := h.liveCalls(); len(live) != 0 {
		t.Fatalf("the call rings on after the only phone declined: %+v", live)
	}
	if rec := h.call("c2"); rec.Outcome != OutcomeBusy {
		t.Fatalf("outcome %q, want %q", rec.Outcome, OutcomeBusy)
	}
}

// The person presses Answer on a woken phone near the end of the ring time:
// the phone starts, registers and answers the leg AnswerPending dialed a few
// seconds later. The call waits for it instead of giving up as unanswered
// when the ring time ends (#929), and gives up once that leg's own ring time
// ends without an answer.
func TestAnAnswerPressedOnAWokenPhoneOutlastsTheRingTime(t *testing.T) {
	h := newHarness(t, func(c *Config) {
		c.Wakeable = func(id string) bool { return id == "b-app" }
	})
	alice := Extension{ID: "alice", Number: "201", Name: "Alice", DepartmentID: "d1"}
	bob := Extension{ID: "bob", Number: "202", Name: "Bob", DepartmentID: "d1"}
	h.dir.AddExtension(alice)
	h.dir.AddExtension(bob)
	a1 := h.device(alice, "a1", fake.Behaviour{})
	bApp := h.device(bob, "b-app", fake.Behaviour{})
	bApp.SetOnline(false)

	for _, answers := range []bool{true, false} {
		a1.Dial("202")
		h.settle()
		live := h.liveCalls()
		if len(live) != 1 || !slices.Equal(live[0].WakeDevices, []string{"b-app"}) {
			t.Fatalf("wake devices = %+v", live)
		}
		id := live[0].ID

		// 28 of the 30 seconds pass before the woken phone asks to answer.
		h.advance(28 * time.Second)
		bApp.SetOnline(true)
		if _, err := h.eng.AnswerPending(t.Context(), AnswerPendingRequest{CallID: id, ExtensionID: "bob", DeviceID: "b-app"}); err != nil {
			t.Fatalf("AnswerPending: %v", err)
		}
		h.settle()
		h.advance(5 * time.Second)
		if live := h.liveCalls(); len(live) != 1 || live[0].ID != id || !bApp.Ringing() {
			t.Fatalf("the call gave up while the woken phone answered: live=%+v, ringing=%v", live, bApp.Ringing())
		}

		if answers {
			if !bApp.Answer() {
				t.Fatal("the woken phone could not answer")
			}
			h.settle()
			if !a1.TalksTo(bApp) || !bApp.TalksTo(a1) {
				t.Fatal("the woken phone does not talk to the caller")
			}
			bApp.HangUp()
			h.settle()
			if rec := h.call(id); rec.Outcome != OutcomeAnswered {
				t.Fatalf("outcome = %q, want %q", rec.Outcome, OutcomeAnswered)
			}
			bApp.SetOnline(false)
			continue
		}

		// The phone does not answer: its leg's own 30 seconds end the call.
		h.advance(30 * time.Second)
		if live := h.liveCalls(); len(live) != 0 {
			t.Fatalf("the call rings on after the woken phone's time: %+v", live)
		}
		if bApp.Ringing() || a1.Calls() != 0 {
			t.Fatal("a leg is left after the call gave up")
		}
		if rec := h.call(id); rec.Outcome != OutcomeNoAnswer {
			t.Fatalf("outcome = %q, want %q", rec.Outcome, OutcomeNoAnswer)
		}
	}
	h.assertClean()
}

// A second woken phone of the same person that presses Answer after the
// ring time ended is refused: the call waits only for the phone that
// pressed Answer in time, so two phones taking turns cannot keep it
// ringing without end.
func TestAnAnswerPressedAfterTheRingTimeDoesNotKeepTheCallRinging(t *testing.T) {
	h := newHarness(t, func(c *Config) {
		c.Wakeable = func(id string) bool { return id == "b-app" || id == "b-tablet" }
	})
	alice := Extension{ID: "alice", Number: "201", Name: "Alice", DepartmentID: "d1"}
	bob := Extension{ID: "bob", Number: "202", Name: "Bob", DepartmentID: "d1"}
	h.dir.AddExtension(alice)
	h.dir.AddExtension(bob)
	a1 := h.device(alice, "a1", fake.Behaviour{})
	bApp := h.device(bob, "b-app", fake.Behaviour{})
	bTablet := h.device(bob, "b-tablet", fake.Behaviour{})
	bApp.SetOnline(false)
	bTablet.SetOnline(false)

	a1.Dial("202")
	h.settle()
	live := h.liveCalls()
	if len(live) != 1 {
		t.Fatalf("live calls = %+v", live)
	}
	id := live[0].ID
	h.advance(28 * time.Second)
	bApp.SetOnline(true)
	bTablet.SetOnline(true)
	if _, err := h.eng.AnswerPending(t.Context(), AnswerPendingRequest{CallID: id, ExtensionID: "bob", DeviceID: "b-app"}); err != nil {
		t.Fatalf("AnswerPending: %v", err)
	}
	h.settle()

	// 55 s after the call started: the ring time is over, the call waits
	// for the phone's leg.
	h.advance(27 * time.Second)
	_, err := h.eng.AnswerPending(t.Context(), AnswerPendingRequest{CallID: id, ExtensionID: "bob", DeviceID: "b-tablet"})
	if !errors.Is(err, ErrCallNotRinging) {
		t.Fatalf("AnswerPending after the ring time: %v, want %v", err, ErrCallNotRinging)
	}
	h.settle()

	// 58 s: the first phone's leg ran out, nothing else holds the call.
	h.advance(3 * time.Second)
	if live := h.liveCalls(); len(live) != 0 {
		t.Fatalf("the call rings on: %+v", live)
	}
	if bApp.Ringing() || bTablet.Ringing() || a1.Calls() != 0 {
		t.Fatal("a leg is left after the call gave up")
	}
	if rec := h.call(id); rec.Outcome != OutcomeNoAnswer {
		t.Fatalf("outcome = %q, want %q", rec.Outcome, OutcomeNoAnswer)
	}
	h.assertClean()
}

// A status with push off leaves the sleeping app out of a call, whatever
// brings it, and the desk phone rings (EXT-14). The emergency service
// calling back within the hour wakes the app all the same, also over a
// restart; after the hour it does not.
func TestPushOffLeavesTheAppOutButNeverOfAnEmergencyCallBack(t *testing.T) {
	h := callBackHarness(t)
	h.restart(func() {
		h.cfg.Wakeable = func(id string) bool { return id == "b-app" }
		h.cfg.PushOff = func(id string) bool { return id == "bob" }
	})
	app := h.device(h.bob, "b-app", fake.Behaviour{})
	app.SetOnline(false)
	call := func(did string) (woken, callBack bool) {
		t.Helper()
		h.carrierA.CallIn(did, asterisk.Party{Number: "04066969123"}, nil)
		h.settle()
		if !h.b1.Ringing() {
			t.Fatalf("a call to %s does not ring Bob's desk phone", did)
		}
		live, err := h.eng.Calls(t.Context())
		if err != nil || len(live) != 1 {
			t.Fatalf("live calls %+v %v", live, err)
		}
		h.b1.HangUp()
		h.settle()
		return slices.Contains(live[0].WakeDevices, "b-app"), live[0].CallBack
	}
	if woken, back := call("03023125002"); woken || back {
		t.Errorf("before any emergency call: woken %v, call-back %v", woken, back)
	}
	emergencyCall(t, h)
	h.advance(10 * time.Minute)
	if woken, back := call("03023125002"); !woken || !back {
		t.Errorf("the emergency service calls back: woken %v, call-back %v", woken, back)
	}
	if woken, back := call("03023125003"); woken || back {
		t.Errorf("a call to a department without an emergency call: woken %v, call-back %v", woken, back)
	}
	h.advance(51 * time.Minute)
	if woken, _ := call("03023125002"); woken {
		t.Error("61 minutes after the emergency call the app is still woken")
	}
}
