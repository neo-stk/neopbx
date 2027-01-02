package engine

import (
	"context"
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/astconf"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
)

// The tests of #2581: the longest internal or incoming call leaves an
// incoming outside call alone that may be the emergency service calling
// back.

// callBackHarness has a longest internal or incoming call of two minutes,
// an emergency line and number of department d1 (line 2, a DID of d1) and
// a DID of department d2 that rings Bob.
func callBackHarness(t *testing.T) *routingHarness { return callBackHarnessWith(t, nil) }

func callBackHarnessWith(t *testing.T, cfg func(*Config)) *routingHarness {
	t.Helper()
	h := newRoutingHarnessWith(t, cfg, func(r *Routing) {
		r.Guard = &testGuard{internal: 2 * time.Minute}
		r.DepartmentEmergency = map[string]EmergencyRoute{"d1": {TrunkID: "2", CallerID: "+494066969002"}}
		r.DIDs["+493023125003"] = DID{Number: "+493023125003", TrunkID: "1", DepartmentID: "d2", Destination: Ref{Kind: DestinationExtension, ID: "bob"}}
	})
	return h
}

// emergencyCall has Alice call 112 for a minute.
func emergencyCall(t *testing.T, h *routingHarness) {
	t.Helper()
	h.a1.Dial("112")
	h.advance(time.Minute)
	if h.a1.Calls() != 1 {
		t.Fatal("the emergency call did not go through")
	}
	h.a1.HangUp()
	h.settle()
}

// callIn has an outside caller call did, Bob answer and talk for three
// minutes; it reports whether the call is still up then.
func callIn(t *testing.T, h *routingHarness, did string) bool {
	t.Helper()
	h.carrierA.CallIn(did, asterisk.Party{Number: "04066969123"}, nil)
	h.settle()
	if !h.b1.Ringing() {
		t.Fatalf("a call to %s does not ring Bob", did)
	}
	h.b1.Answer()
	h.advance(3 * time.Minute)
	up := h.b1.Calls() == 1
	if up {
		h.b1.HangUp()
		h.settle()
	}
	return up
}

// internalCallUp has Alice call Bob for three minutes; it reports whether
// the call is still up then.
func internalCallUp(t *testing.T, h *routingHarness) bool {
	t.Helper()
	h.a1.Dial("202")
	h.settle()
	h.b1.Answer()
	h.advance(3 * time.Minute)
	up := h.b1.Calls() == 1
	if up {
		h.b1.HangUp()
		h.settle()
	}
	return up
}

func TestACallBackToTheDepartmentOfAnEmergencyCallHasNoLongestDuration(t *testing.T) {
	h := callBackHarness(t)
	emergencyCall(t, h)
	h.advance(10 * time.Minute)
	if !callIn(t, h, "03023125002") {
		t.Error("an incoming call to the department 10 minutes after its emergency call ended at the limit")
	}
	if callIn(t, h, "03023125003") {
		t.Error("an incoming call to a department without an emergency call has no limit")
	}
	if internalCallUp(t, h) {
		t.Error("an internal call of the department has no limit")
	}
	// 61 minutes after the emergency call (10 + 3 x 3 + 42) the limit
	// applies again.
	h.advance(42 * time.Minute)
	if callIn(t, h, "03023125002") {
		t.Error("an incoming call 61 minutes after the emergency call has no limit")
	}
}

// An emergency call that showed the server's emergency number may be
// called back at any department.
func TestACallBackAfterAnEmergencyCallWithTheServersNumberHasNoLongestDuration(t *testing.T) {
	h := callBackHarness(t)
	h.r.DepartmentEmergency = nil
	emergencyCall(t, h)
	h.advance(10 * time.Minute)
	if !callIn(t, h, "03023125003") {
		t.Error("an incoming call to another department after an emergency call with the server's number ended at the limit")
	}
	if internalCallUp(t, h) {
		t.Error("an internal call has no limit")
	}
}

func TestACallBackKeepsItsExemptionOverARestart(t *testing.T) {
	h := callBackHarness(t)
	emergencyCall(t, h)
	h.advance(10 * time.Minute)
	h.restart(nil)
	if !callIn(t, h, "03023125002") {
		t.Error("after a restart an incoming call to the department of the emergency call ended at the limit")
	}
	if callIn(t, h, "03023125003") {
		t.Error("after a restart an incoming call to another department has no limit")
	}
}

// A call-back stays exempt when it is transferred after the window.
func TestACallBackStaysExemptWhenTransferredAfterTheWindow(t *testing.T) {
	h := callBackHarness(t)
	emergencyCall(t, h)
	h.advance(58 * time.Minute)
	h.carrierA.CallIn("03023125002", asterisk.Party{Number: "04066969123"}, nil)
	h.settle()
	h.b1.Answer()
	h.advance(3 * time.Minute)
	if !h.b1.Transfer("201") {
		t.Fatal("Bob could not transfer the call")
	}
	h.settle()
	h.a1.Answer()
	h.advance(3 * time.Minute)
	if h.a1.Calls() != 1 {
		t.Fatal("the call-back ended at the limit after its transfer past the window")
	}
}

// A call-back that comes in within the window stays one however long it
// waits: Bob answers it after the hour and it has no longest duration, and
// handed on it still wakes a phone app whose status has push off.
func TestACallBackThatCameInWithinTheWindowStaysOneAfterIt(t *testing.T) {
	h := callBackHarness(t)
	h.restart(func() {
		h.cfg.Wakeable = func(id string) bool { return id == "a-app" }
		h.cfg.PushOff = func(id string) bool { return id == "alice" }
	})
	h.device(h.alice, "a-app", fake.Behaviour{}).SetOnline(false)
	emergencyCall(t, h)
	h.advance(59*time.Minute + 50*time.Second)
	h.carrierA.CallIn("03023125002", asterisk.Party{Number: "04066969123"}, nil)
	h.advance(20 * time.Second)
	if !h.b1.Answer() {
		t.Fatal("the call-back no longer rings Bob")
	}
	h.advance(3 * time.Minute)
	if h.b1.Calls() != 1 {
		t.Fatal("a call-back answered after the window ended at the limit")
	}
	if !h.b1.Transfer("201") {
		t.Fatal("Bob could not transfer the call")
	}
	h.settle()
	live, err := h.eng.Calls(t.Context())
	if err != nil || len(live) != 1 || !slices.Contains(live[0].WakeDevices, "a-app") {
		t.Errorf("handed on after the window the call-back does not wake Alice's app: %+v %v", live, err)
	}
}

// Bob takes a call-back while he talks to Alice and joins it into that
// call. The emergency service may be on it now: the longest internal call
// no longer ends it, and handed on past the window, over a restart, it is
// still one.
func TestACallBackJoinedIntoAnotherCallStaysOne(t *testing.T) {
	h := callBackHarness(t)
	emergencyCall(t, h)
	h.b1.Dial("201")
	h.settle()
	h.a1.Answer()
	h.settle()
	h.carrierA.CallIn("03023125002", asterisk.Party{Number: "04066969123"}, nil)
	h.settle()
	h.b1.Answer()
	h.settle()
	if err := h.eng.JoinCalls(t.Context(), "c2", "c3", "bob"); err != nil {
		t.Fatal(err)
	}
	h.advance(61 * time.Minute)
	if h.a1.Calls() != 1 || h.carrierA.Calls() != 1 {
		t.Fatal("the longest internal call ended a call the emergency service may be on")
	}
	h.restart(nil)
	if !h.a1.Transfer("202") {
		t.Fatal("Alice could not transfer the call")
	}
	h.settle()
	live, err := h.eng.Calls(t.Context())
	if err != nil || len(live) != 1 || !live[0].CallBack || !h.b1.Ringing() {
		t.Errorf("handed on after the window it is no call-back any more: %+v %v", live, err)
	}
}

// The person's own live calls say which of them may be the emergency
// service calling back, so their apps let them hand it to a colleague in do
// not disturb; a colleague's call does not.
func TestOwnCallsSayWhichMayBeACallBack(t *testing.T) {
	h := callBackHarness(t)
	call := func(extension string) OwnCall {
		t.Helper()
		calls, err := h.eng.OwnCalls(t.Context(), Person{{ExtensionID: extension}})
		if err != nil || len(calls) != 1 {
			t.Fatalf("the calls of %s: %+v %v", extension, calls, err)
		}
		return calls[0]
	}
	may := func() bool { t.Helper(); return call("bob").Call.CallBack }
	fromOutside := func() {
		h.carrierA.CallIn("03023125002", asterisk.Party{Number: "04066969123"}, nil)
		h.settle()
		h.b1.Answer()
		h.settle()
	}
	fromOutside()
	if may() {
		t.Error("before any emergency call an outside call may be a call-back")
	}
	h.b1.HangUp()
	h.settle()
	emergencyCall(t, h)
	fromOutside()
	if !may() {
		t.Error("after the emergency call an outside call to its department is no possible call-back")
	}
	if call("bob").Kept {
		t.Error("it is kept for Bob's session, whose device made no emergency call")
	}
	h.b1.HangUp()
	h.settle()
	h.a1.Dial("112")
	h.settle()
	if !call("alice").Kept {
		t.Error("Alice's emergency call does not outlive her session")
	}
	h.a1.HangUp()
	h.settle()
	h.a1.Dial("202")
	h.settle()
	h.b1.Answer()
	h.settle()
	if may() {
		t.Error("a colleague's call may be a call-back")
	}
}

// The emergency service calling back is not refused when the line's call limit
// or the department's limit on it is full, nor when the line takes no ordinary
// incoming calls. Once the hour is over those limits hold again.
func TestACallBackIsNotRefusedByCallLimitsOrInboundOff(t *testing.T) {
	t.Run("trunk call limit", func(t *testing.T) {
		h := callBackHarness(t)
		tr := h.r.Trunks["1"]
		tr.CallLimit = 1
		h.r.Trunks["1"] = tr
		// Bob's call already takes the line's only place
		h.r.Outbound = []OutboundRule{{ID: "r1", TrunkIDs: []string{"1"}}}
		h.carrierA.SetNumber("04066969999", answers)
		h.b1.Dial("04066969999")
		h.advance(2 * time.Second)
		emergencyCall(t, h)
		h.carrierA.CallIn("03023125001", asterisk.Party{Number: "04066969123"}, nil)
		h.settle()
		if !h.a1.Ringing() {
			t.Fatal("a call-back was refused when the line's call limit was full")
		}
		h.a1.Answer()
		h.advance(3 * time.Minute)
		if h.a1.Calls() != 1 {
			t.Fatal("the call-back did not stay up")
		}
		h.a1.HangUp()
		h.settle()
		// Once the hour is over the limit holds again
		h.advance(EmergencyCallBackWindow + time.Minute)
		h.carrierA.CallIn("03023125001", asterisk.Party{Number: "04066969123"}, nil)
		h.settle()
		if h.a1.Ringing() {
			t.Fatal("an ordinary incoming call after the window ignored the line's call limit")
		}
		h.b1.HangUp()
		h.settle()
	})

	t.Run("department call limit", func(t *testing.T) {
		h := callBackHarness(t)
		tr := h.r.Trunks["1"]
		tr.Departments = map[string]int{"d1": 1}
		h.r.Trunks["1"] = tr
		h.r.Outbound = []OutboundRule{{ID: "r1", TrunkIDs: []string{"1"}}}
		h.carrierA.SetNumber("04066969999", answers)
		h.b1.Dial("04066969999")
		h.advance(2 * time.Second)
		emergencyCall(t, h)
		h.carrierA.CallIn("03023125001", asterisk.Party{Number: "04066969123"}, nil)
		h.settle()
		if !h.a1.Ringing() {
			t.Fatal("a call-back was refused when the department's call limit on the line was full")
		}
		h.a1.Answer()
		h.advance(3 * time.Minute)
		if h.a1.Calls() != 1 {
			t.Fatal("the call-back did not stay up")
		}
		h.a1.HangUp()
		h.settle()
		h.advance(EmergencyCallBackWindow + time.Minute)
		h.carrierA.CallIn("03023125001", asterisk.Party{Number: "04066969123"}, nil)
		h.settle()
		if h.a1.Ringing() {
			t.Fatal("an ordinary incoming call after the window ignored the department's call limit")
		}
		h.b1.HangUp()
		h.settle()
	})

	t.Run("inbound off", func(t *testing.T) {
		h := callBackHarness(t)
		tr := h.r.Trunks["1"]
		tr.Inbound = false
		h.r.Trunks["1"] = tr
		emergencyCall(t, h)
		h.carrierA.CallIn("03023125001", asterisk.Party{Number: "04066969123"}, nil)
		h.settle()
		if !h.a1.Ringing() {
			t.Fatal("a call-back was refused on a line with incoming calls off")
		}
		h.a1.Answer()
		h.settle()
		h.a1.HangUp()
		h.settle()
		// Once the hour is over the line refuses ordinary incoming calls again
		h.advance(EmergencyCallBackWindow + time.Minute)
		h.carrierA.CallIn("03023125001", asterisk.Party{Number: "04066969123"}, nil)
		h.settle()
		if h.a1.Ringing() {
			t.Fatal("an ordinary incoming call after the window was not refused while inbound is off")
		}
	})

	t.Run("switched off", func(t *testing.T) {
		h := callBackHarness(t)
		emergencyCall(t, h)
		tr := h.r.Trunks["1"]
		tr.Enabled = false
		h.r.Trunks["1"] = tr
		h.carrierA.CallIn("03023125001", asterisk.Party{Number: "04066969123"}, nil)
		h.settle()
		if h.a1.Ringing() {
			t.Fatal("a line that is switched off took a call")
		}
	})
}

// An emergency call whose number nobody knows, as one the failsafe placed,
// keeps the limits of outside calls away for the window. It rings nobody
// differently: MayBeCallBack goes by the number a call showed.
func TestAnEmergencyCallWithoutAKnownNumberOpensTheWindowForLimitsOnly(t *testing.T) {
	for name, tc := range map[string]func(t *testing.T, h *routingHarness){
		"its record names no number": func(t *testing.T, h *routingHarness) {
			if err := h.journal.Save(t.Context(), CallRecord{ID: "before", Emergency: true, DepartmentID: "d1",
				StartedAt: h.clk.Now().Add(-6 * time.Minute), EndedAt: h.clk.Now().Add(-5 * time.Minute)}); err != nil {
				t.Fatal(err)
			}
			h.restart(nil)
		},
		"the failsafe placed it while no server ran": func(t *testing.T, h *routingHarness) {
			h.restart(func() {
				_ = h.ast.SetGlobalVariable(t.Context(), astconf.FailsafeEmergencyVar, strconv.FormatInt(h.clk.Now().Add(-5*time.Minute).Unix(), 10))
			})
		},
		"and Asterisk started again since": func(t *testing.T, h *routingHarness) {
			h.restart(func() {
				h.cfg.FailsafeEmergencyAt = func(context.Context) (time.Time, error) { return h.clk.Now().Add(-5 * time.Minute), nil }
			})
		},
		"the engine handed it to the failsafe": func(t *testing.T, h *routingHarness) {
			dir := h.cfg.Directory
			h.restart(func() { h.cfg.Directory = downDirectory{h.dir} })
			h.a1.Dial("112")
			h.settle()
			h.a1.HangUp()
			h.restart(func() { h.cfg.Directory = dir })
			h.advance(5 * time.Minute)
		},
	} {
		t.Run(name, func(t *testing.T) {
			h := callBackHarness(t)
			window := func() (limits, rings bool) {
				t.Helper()
				if err := h.eng.Exec(t.Context(), func() { limits, rings = h.eng.inCallBackWindow(), h.eng.mayCallBack("", "d1", "d2") }); err != nil {
					t.Fatal(err)
				}
				return limits, rings
			}
			if limits, _ := window(); limits {
				t.Fatal("the window is open before any emergency call")
			}
			tc(t, h)
			if limits, rings := window(); !limits || rings {
				t.Errorf("for the limits %v, for ringing %v", limits, rings)
			}
			h.advance(56 * time.Minute)
			if limits, _ := window(); limits {
				t.Error("the window is open after the hour")
			}
		})
	}
}
