package engine

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
)

func emergencyDevices(t *testing.T, h *routingHarness) map[string]EmergencyDevice {
	t.Helper()
	out, err := h.eng.EmergencyDevices(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// A device taken away during its emergency call stays for the call and for
// the hour the emergency service may call back in: the call back rings it,
// it can call an emergency number again, and nothing else (#2840).
func TestADeviceTakenAwayDuringItsEmergencyCallIsStillCalledBack(t *testing.T) {
	h := callBackHarness(t)
	h.r.DIDs["+493023125002"] = DID{Number: "+493023125002", TrunkID: "1", DepartmentID: "d1", Destination: Ref{Kind: DestinationExtension, ID: "alice"}}
	if got := emergencyDevices(t, h); len(got) != 0 {
		t.Fatalf("before any emergency call: %+v", got)
	}
	h.a1.Dial("112")
	h.advance(time.Minute)
	h.dir.RemoveDevice("a1")
	if got := emergencyDevices(t, h); !got["a1"].OnCall {
		t.Fatalf("during the call: %+v", got)
	}
	if h.a1.Calls() != 1 {
		t.Fatal("the emergency call ended with its device")
	}
	h.a1.HangUp()
	h.advance(10 * time.Minute)
	if got, ok := emergencyDevices(t, h)["a1"]; !ok || got.OnCall {
		t.Fatalf("after the call: %+v, %v", got, ok)
	}

	h.carrierA.CallIn("03023125002", asterisk.Party{Number: "04066969123"}, nil)
	h.settle()
	if !h.a1.Ringing() {
		t.Fatal("the call back does not ring the phone that called")
	}
	h.a1.Answer()
	h.advance(55 * time.Minute)
	if got := emergencyDevices(t, h); !got["a1"].OnCall || h.a1.Calls() != 1 {
		t.Fatalf("on the call back, past the hour: %+v, %d calls", got, h.a1.Calls())
	}
	h.a1.HangUp()
	h.settle()
	if got := emergencyDevices(t, h); len(got) != 0 {
		t.Fatalf("an hour after the emergency call: %+v", got)
	}
}

func TestADeviceKeptForACallBackCallsNothingButEmergencyNumbers(t *testing.T) {
	h := callBackHarness(t)
	emergencyCall(t, h)
	h.dir.RemoveDevice("a1")
	h.a1.Dial("202")
	h.settle()
	if h.b1.Ringing() {
		t.Fatal("a device that was taken away calls a colleague")
	}
	h.a1.HangUp()
	h.advance(time.Minute)
	h.carrierB.SetNumber("112", fake.Behaviour{})
	h.a1.Dial("112")
	h.advance(5 * time.Second)
	if h.a1.Calls() != 1 {
		t.Fatal("it cannot call 112 again")
	}
	h.a1.HangUp()
	h.settle()
	// An ordinary outside call an hour later does not ring it any more
	h.advance(EmergencyCallBackWindow + time.Second)
	h.a1.Dial("112")
	h.settle()
	if h.a1.Calls() != 0 {
		t.Error("it still calls after the hour")
	}
}

// Another person's phone is not rung for the call back only because the
// emergency call came from it: it is still in the directory (a hot desk).
func TestOnlyADeviceThatWasTakenAwayJoinsTheCallBack(t *testing.T) {
	h := callBackHarness(t)
	h.r.DIDs["+493023125002"] = DID{Number: "+493023125002", TrunkID: "1", DepartmentID: "d1", Destination: Ref{Kind: DestinationExtension, ID: "alice"}}
	emergencyCall(t, h)
	h.dir.AddDevice(Device{ID: "a1", ExtensionID: "bob"})
	h.carrierA.CallIn("03023125002", asterisk.Party{Number: "04066969123"}, nil)
	h.settle()
	if h.a1.Ringing() {
		t.Error("the call back rings a phone that is Bob's now")
	}
}

// keptHarness is Alice's phone taken away after its emergency call, with her
// outside number.
func keptHarness(t *testing.T) *routingHarness {
	t.Helper()
	h := callBackHarness(t)
	h.r.DIDs["+493023125002"] = DID{Number: "+493023125002", TrunkID: "1", DepartmentID: "d1", Destination: Ref{Kind: DestinationExtension, ID: "alice"}}
	emergencyCall(t, h)
	h.dir.RemoveDevice("a1")
	return h
}

func (h *routingHarness) callBackAnswered() {
	h.t.Helper()
	h.carrierA.CallIn("03023125002", asterisk.Party{Number: "04066969123"}, nil)
	h.settle()
	if !h.a1.Answer() {
		h.t.Fatal("the call back does not ring the phone that called")
	}
	h.advance(5 * time.Second)
}

// A device that was taken away hands no call on, neither the call back nor
// the emergency call it was on when it went.
func TestADeviceKeptForACallBackTransfersNothing(t *testing.T) {
	for _, target := range []string{"202", "03023125099"} {
		t.Run("the call back to "+target, func(t *testing.T) {
			h := keptHarness(t)
			h.carrierA.SetNumber(target, fake.Behaviour{})
			h.callBackAnswered()
			h.a1.Transfer(target)
			h.advance(3 * time.Second)
			if h.a1.Calls() != 1 || h.b1.Ringing() {
				t.Error("it handed the call on")
			}
		})
		t.Run("the emergency call to "+target, func(t *testing.T) {
			h := callBackHarness(t)
			h.carrierA.SetNumber(target, fake.Behaviour{})
			h.a1.Dial("112")
			h.advance(time.Minute)
			h.dir.RemoveDevice("a1")
			h.a1.Transfer(target)
			h.advance(3 * time.Second)
			if h.a1.Calls() != 1 || h.b1.Ringing() {
				t.Error("it handed the call on")
			}
		})
	}
}

// Once the extension is somebody else's, the calls of the device that was
// taken away are not theirs: they cannot end or take them, and go on
// getting their own calls.
func TestTheNewHolderHasNoPartInTheCallsOfADeviceThatWasTakenAway(t *testing.T) {
	h := keptHarness(t)
	h.advance(time.Minute)
	x := h.alice
	x.Name, x.HandedAt = "Carol", h.clk.Now()
	h.dir.AddExtension(x)
	carol := Person{{ExtensionID: "alice", Since: x.HandedAt}}
	h.advance(time.Minute)
	theirs := func(what string) {
		t.Helper()
		calls, err := h.eng.OwnCalls(context.Background(), carol)
		if err != nil || len(calls) != 0 {
			t.Errorf("%s is the new holder's: %+v, %v", what, calls, err)
		}
		snaps, err := h.eng.Calls(context.Background())
		if err != nil || len(snaps) != 1 {
			t.Fatalf("%d calls, %v", len(snaps), err)
		}
		if snaps[0].PresentAs(carol) != "" || snaps[0].PartOf(carol) != "" {
			t.Errorf("the new holder may end %s", what)
		}
		if snaps[0].From.Name == "Carol" {
			t.Errorf("%s carries the new holder's name", what)
		}
	}
	h.a1.Dial("112")
	h.advance(5 * time.Second)
	if h.a1.Calls() != 1 {
		t.Fatal("it cannot call 112 again")
	}
	if d := h.carrierB.Dials(); len(d) != 2 || d[0].CallerID != d[1].CallerID {
		t.Errorf("the second emergency call takes another line or number: %+v", d)
	}
	theirs("the second emergency call")
	h.a1.HangUp()
	h.settle()
	// Its second emergency call leaves it the device it was
	h.callBackAnswered()
	theirs("the call back")
}

// Whom the emergency service reaches when it calls back at the number of a
// person whose extension changed hands since (#2858): the devices of whoever
// has the extension, the device that called when it was taken away, and every
// device the person has now at another extension.
func TestTheCallBackRingsWhatThePersonHasNow(t *testing.T) {
	for _, tc := range []struct {
		name string
		// kept: the device that called was taken away and is still
		// registered; has: the extensions the person has now
		kept bool
		has  []string
		a1   bool
		n1   bool
	}{
		{"another extension, the old device kept", true, []string{"alice2"}, true, true},
		{"another extension, the old device gone", false, []string{"alice2"}, false, true},
		{"no extension, the old device kept", true, nil, true, false},
		{"no extension, the old device gone", false, nil, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h, n1 := movedHarness(t, tc.has)
			if !tc.kept {
				h.a1.SetOnline(false)
			}
			h.carrierA.CallIn("03023125002", asterisk.Party{Number: "04066969123"}, nil)
			h.settle()
			if h.a1.Ringing() != tc.a1 || n1.Ringing() != tc.n1 || !h.a2.Ringing() || h.b1.Ringing() {
				t.Fatalf("rings: old device %v (want %v), new device %v (want %v), the new holder's %v (want true), a colleague's %v (want false)",
					h.a1.Ringing(), tc.a1, n1.Ringing(), tc.n1, h.a2.Ringing(), h.b1.Ringing())
			}
			if !tc.n1 {
				return
			}
			// The new holder's decline speaks for them alone
			h.a2.HangUp()
			h.settle()
			if !n1.Ringing() || h.a1.Ringing() != tc.a1 {
				t.Fatal("the new holder's decline took the call back from the person who called")
			}
			n1.Answer()
			h.advance(5 * time.Second)
			if n1.Calls() != 1 || h.a1.Ringing() {
				t.Error("the person could not take the call back")
			}
		})
	}
}

// The INVITE says that a call may be the emergency service calling back the
// person of the device it rings: on every device of the extension that called and
// on the ones the person has now, not on a colleague's, nor on any without an
// emergency call or for a colleague's call. A device at a blocked address rings
// for that mark alone (#3205). On the device that called it also says that the
// call outlives the session.
func TestTheInviteOfACallBackSaysSo(t *testing.T) {
	marked := func(p *fake.Phone) string {
		return p.Variables()["PJSIP_HEADER(add,"+CallBackHeader+")"]
	}
	h := callBackHarness(t)
	h.r.DIDs["+493023125002"] = DID{Number: "+493023125002", TrunkID: "1", DepartmentID: "d1", Destination: Ref{Kind: DestinationExtension, ID: "alice"}}
	phone := h.device(h.alice, "a9", fake.Behaviour{})
	in := func(did string) {
		t.Helper()
		h.carrierA.CallIn(did, asterisk.Party{Number: "04066969123"}, nil)
		h.settle()
	}
	in("03023125002")
	if !phone.Ringing() || marked(phone) != "" {
		t.Fatalf("before any emergency call: rings %v, marked %q", phone.Ringing(), marked(phone))
	}
	h.carrierA.HangUp()
	h.settle()
	emergencyCall(t, h)
	h.b1.Dial("201")
	h.settle()
	if !phone.Ringing() || marked(phone) != "" {
		t.Errorf("a colleague calls: rings %v, marked %q", phone.Ringing(), marked(phone))
	}
	h.b1.HangUp()
	h.settle()
	in("03023125002")
	if !phone.Ringing() || marked(phone) != CallBackRings || marked(h.a1) != CallBackStays {
		t.Errorf("the call back: rings %v, marked %q, on the phone that called %q", phone.Ringing(), marked(phone), marked(h.a1))
	}
	h.carrierA.HangUp()
	h.settle()
	h.r.DIDs["+493023125002"] = DID{Number: "+493023125002", TrunkID: "1", DepartmentID: "d1", Destination: Ref{Kind: DestinationExtension, ID: "bob"}}
	in("03023125002")
	if !h.b1.Ringing() || marked(h.b1) != "" {
		t.Errorf("a call to a colleague: rings %v, marked %q", h.b1.Ringing(), marked(h.b1))
	}
	h.carrierA.HangUp()
	h.advance(EmergencyCallBackWindow + time.Minute)
	h.r.DIDs["+493023125002"] = DID{Number: "+493023125002", TrunkID: "1", DepartmentID: "d1", Destination: Ref{Kind: DestinationExtension, ID: "alice"}}
	in("03023125002")
	if !phone.Ringing() || marked(phone) != "" {
		t.Errorf("after the hour: rings %v, marked %q", phone.Ringing(), marked(phone))
	}

	moved, now := movedHarness(t, []string{"alice2"})
	moved.carrierA.CallIn("03023125002", asterisk.Party{Number: "04066969123"}, nil)
	moved.settle()
	if !now.Ringing() || marked(now) != CallBackRings {
		t.Errorf("the person's new device: rings %v, marked %q", now.Ringing(), marked(now))
	}
}

// Whoever has the old extension now ends or sends away their own part of the
// call back and never the person's, and a device that was taken away sends no
// call on (#2858).
func TestNobodyTakesTheCallBackFromThePersonWhoCalled(t *testing.T) {
	for name, tc := range map[string]struct {
		forward string // the phone that answers with a redirect
		act     func(t *testing.T, h *routingHarness, c CallSnapshot)
	}{
		"hang up": {"", func(t *testing.T, h *routingHarness, c CallSnapshot) {
			holder := Person{{ExtensionID: "alice", Since: h.clk.Now().Add(-time.Minute)}}
			if at := c.PresentAs(holder); at != "" {
				t.Errorf("the new holder ends the whole call as %s", at)
			}
			if err := h.eng.HangUpRinging(t.Context(), c.ID, c.RingsForAs(holder), As(holder)); err != nil {
				t.Fatal(err)
			}
			h.settle()
			if h.a2.Ringing() {
				t.Error("the new holder's own phone rings on")
			}
		}},
		"send elsewhere": {"", func(t *testing.T, h *routingHarness, c CallSnapshot) {
			if err := h.eng.DivertTo(t.Context(), c.ID, Destination{Kind: DestinationExtension, ID: "bob", Extension: h.bob}, "alice"); !errors.Is(err, ErrTransferRefused) {
				t.Errorf("sent away: %v, want %v", err, ErrTransferRefused)
			}
		}},
		"the new holder's forward key":     {"a2", nil},
		"the forward key of the old phone": {"a1", nil},
	} {
		t.Run(name, func(t *testing.T) {
			h, n1 := movedHarness(t, []string{"alice2"})
			for id, phone := range map[string]*fake.Phone{"a1": h.a1, "a2": h.a2} {
				if id == tc.forward {
					phone.SetBehaviour(fake.Behaviour{Redirect: "202"})
				}
			}
			h.carrierA.CallIn("03023125002", asterisk.Party{Number: "04066969123"}, nil)
			h.settle()
			live, err := h.eng.Calls(t.Context())
			if err != nil || len(live) != 1 {
				t.Fatalf("live %+v, %v", live, err)
			}
			if tc.act != nil {
				tc.act(t, h, live[0])
			}
			h.settle()
			if !n1.Ringing() || h.b1.Ringing() {
				t.Errorf("the person's phone rings %v, a colleague's %v", n1.Ringing(), h.b1.Ringing())
			}
		})
	}
}

// The extension the emergency call came from was deleted or switched off since:
// its number still reaches the person, on the device they called from and at
// their new extension, and then goes where it leads now (#2870).
func TestTheCallBackReachesThePersonWhenTheirExtensionIsGone(t *testing.T) {
	for name, tc := range map[string]struct {
		did, line Ref
	}{
		"switched off":                   {did: Ref{Kind: DestinationExtension, ID: "alice"}},
		"deleted":                        {},
		"deleted, on a line with a desk": {line: Ref{Kind: DestinationExtension, ID: "bob"}},
	} {
		t.Run(name, func(t *testing.T) {
			h, n1 := movedHarness(t, []string{"alice2"})
			h.dir.RemoveExtension("alice")
			h.dir.RemoveDevice("a2")
			// The number the emergency call showed
			h.r.DIDs["+494066969002"] = DID{Number: "+494066969002", TrunkID: "2", DepartmentID: "d1", Destination: tc.did}
			line := h.r.Trunks["2"]
			line.Default = tc.line
			h.r.Trunks["2"] = line
			back := func() {
				h.carrierB.CallIn("+494066969002", asterisk.Party{Number: "04066969123"}, nil)
				h.settle()
			}
			back()
			if !h.a1.Ringing() || !n1.Ringing() || h.b1.Ringing() {
				t.Fatalf("rings: old device %v, new one %v (want both), the line's desk %v", h.a1.Ringing(), n1.Ringing(), h.b1.Ringing())
			}
			desk := false
			for range 12 {
				h.advance(10 * time.Second)
				desk = desk || h.b1.Ringing()
			}
			if h.a1.Ringing() || n1.Ringing() || h.b1.Ringing() {
				t.Error("the call rings without end")
			}
			if desk != (tc.line.ID != "") {
				t.Errorf("the line's desk rang: %v", desk)
			}
			h.carrierB.HangUp()
			h.settle()

			// The device calls for help again, and after the hour the number
			// is as any other
			h.a1.Dial("112")
			h.advance(5 * time.Second)
			if h.a1.Calls() != 1 {
				t.Error("the device could not call the emergency service again")
			}
			h.a1.HangUp()
			h.advance(EmergencyCallBackWindow + time.Second)
			back()
			if h.a1.Ringing() || n1.Ringing() {
				t.Error("the number still follows the person after the hour")
			}
		})
	}
}

// A device that was only removed hands no call back on either.
func TestARemovedDeviceSendsNoCallBackOn(t *testing.T) {
	h := callBackHarness(t)
	h.r.DIDs["+493023125002"] = DID{Number: "+493023125002", TrunkID: "1", DepartmentID: "d1", Destination: Ref{Kind: DestinationExtension, ID: "alice"}}
	emergencyCall(t, h)
	h.dir.RemoveDevice("a1")
	h.a1.SetBehaviour(fake.Behaviour{Redirect: "202"})
	h.a2.SetOnline(false)
	h.carrierA.CallIn("03023125002", asterisk.Party{Number: "04066969123"}, nil)
	h.settle()
	if h.b1.Ringing() {
		t.Error("the removed device sent the call back on to a colleague")
	}
}

// An ordinary call to the old extension does not follow the person, neither
// one that comes when the hour is over.
func TestOnlyTheCallBackFollowsThePersonToTheirNewExtension(t *testing.T) {
	h, n1 := movedHarness(t, []string{"alice2"})
	h.b1.Dial("201")
	h.settle()
	if n1.Ringing() || !h.a2.Ringing() {
		t.Error("a colleague's call to the old extension follows the person")
	}
	h.b1.HangUp()
	h.advance(EmergencyCallBackWindow + time.Second)
	h.carrierA.CallIn("03023125002", asterisk.Party{Number: "04066969123"}, nil)
	h.settle()
	if n1.Ringing() || h.a1.Ringing() || !h.a2.Ringing() {
		t.Error("an outside call after the hour follows the person")
	}
}

// movedHarness is Alice after her emergency call from a1: a1 was taken away,
// her extension is Carol's, who has a2, and she has the extensions has now.
func movedHarness(t *testing.T, has []string) (*routingHarness, *fake.Phone) {
	return movedHarnessWith(t, has, func(*Config) {})
}

func movedHarnessWith(t *testing.T, has []string, cfg func(*Config)) (*routingHarness, *fake.Phone) {
	t.Helper()
	var began time.Time
	h := callBackHarnessWith(t, func(c *Config) {
		cfg(c)
		c.HasNow = func(extensionID string, at time.Time) []string {
			if extensionID == "alice" && at.Equal(began) {
				return has
			}
			return nil
		}
	})
	h.r.DIDs["+493023125002"] = DID{Number: "+493023125002", TrunkID: "1", DepartmentID: "d1", Destination: Ref{Kind: DestinationExtension, ID: "alice"}}
	began = h.clk.Now()
	emergencyCall(t, h)
	h.dir.RemoveDevice("a1")
	x := h.alice
	x.Name, x.HandedAt = "Carol", h.clk.Now()
	h.dir.AddExtension(x)
	other := Extension{ID: "alice2", Number: "203", Name: "Alice", DepartmentID: "d1"}
	h.dir.AddExtension(other)
	n1 := h.device(other, "n1", fake.Behaviour{})
	h.advance(time.Minute)
	return h, n1
}

// The app of a device that was taken away is woken for the call back. It takes
// the call on that device, or on the one it has at the person's new extension,
// and nobody else takes it for them (#2858).
func TestAWokenAppTakesTheCallBackOnItsOldOrItsNewDevice(t *testing.T) {
	for name, tc := range map[string]struct {
		req  func(h *routingHarness) AnswerPendingRequest
		want error
		n1   bool
	}{
		"its old device": {func(*routingHarness) AnswerPendingRequest { return AnswerPendingRequest{DeviceID: "a1", Kept: true} }, nil, false},
		"its new device": {func(h *routingHarness) AnswerPendingRequest {
			return AnswerPendingRequest{DeviceID: "n1", ExtensionID: "alice2", Person: Person{{ExtensionID: "alice", Until: h.clk.Now()}, {ExtensionID: "alice2"}}}
		}, nil, true},
		"a colleague": {func(*routingHarness) AnswerPendingRequest {
			return AnswerPendingRequest{DeviceID: "b1", ExtensionID: "bob", Person: Person{{ExtensionID: "bob"}}}
		}, ErrNotParty, false},
		"a device that was not taken away": {func(*routingHarness) AnswerPendingRequest { return AnswerPendingRequest{DeviceID: "a2", Kept: true} }, ErrNotParty, false},
	} {
		t.Run(name, func(t *testing.T) {
			h, n1 := movedHarnessWith(t, nil, func(c *Config) { c.Wakeable = func(id string) bool { return id == "a1" } })
			h.a1.SetOnline(false)
			h.carrierA.CallIn("03023125002", asterisk.Party{Number: "04066969123"}, nil)
			h.settle()
			live, err := h.eng.Calls(t.Context())
			if err != nil || len(live) != 1 || len(live[0].WakeDevices) != 1 || live[0].WakeDevices[0] != "a1" {
				t.Fatalf("live %+v, %v; want a1 woken", live, err)
			}
			h.a1.SetOnline(true)
			req := tc.req(h)
			req.CallID = live[0].ID
			if _, err := h.eng.AnswerPending(t.Context(), req); !errors.Is(err, tc.want) {
				t.Fatalf("answer: %v, want %v", err, tc.want)
			}
			if tc.want != nil {
				return
			}
			h.settle()
			phone := h.a1
			if tc.n1 {
				phone = n1
			}
			if !phone.Answer() {
				t.Fatal("its device does not ring")
			}
			h.advance(5 * time.Second)
			if phone.Calls() != 1 || h.a2.Ringing() {
				t.Error("it did not get the call")
			}
		})
	}
}

// A woken app that answers once the ring time is over comes too late, as any
// other does, while the call waits only for a phone that answered in time.
func TestAWokenAppOfARemovedDeviceComesTooLateAfterTheRingTime(t *testing.T) {
	h, _ := movedHarnessWith(t, nil, func(c *Config) { c.Wakeable = func(id string) bool { return id == "a1" || id == "a2" } })
	h.a1.SetOnline(false)
	h.a2.SetOnline(false)
	h.carrierA.CallIn("03023125002", asterisk.Party{Number: "04066969123"}, nil)
	h.settle()
	live, err := h.eng.Calls(t.Context())
	if err != nil || len(live) != 1 || len(live[0].WakeDevices) != 2 {
		t.Fatalf("live %+v, %v; want both apps woken", live, err)
	}
	h.advance(25 * time.Second)
	h.a1.SetOnline(true)
	h.a2.SetOnline(true)
	if _, err := h.eng.AnswerPending(t.Context(), AnswerPendingRequest{CallID: live[0].ID, DeviceID: "a2", ExtensionID: "alice", Timeout: 20 * time.Second}); err != nil {
		t.Fatal(err)
	}
	h.advance(10 * time.Second)
	if !h.a2.Ringing() {
		t.Fatal("the phone that answered in time does not ring on")
	}
	if _, err := h.eng.AnswerPending(t.Context(), AnswerPendingRequest{CallID: live[0].ID, DeviceID: "a1", Kept: true}); !errors.Is(err, ErrCallNotRinging) {
		t.Errorf("a late answer: %v, want %v", err, ErrCallNotRinging)
	}
}

// The person at their new extension sees that the call back came in for the
// one they had: on their phone with the caller, in their own calls by its
// number. The phones of whoever has it now, and the one that called, show the
// caller alone (#2881).
func TestTheCallBackSaysWhichExtensionItCameInFor(t *testing.T) {
	names := newSlowNames("Clara Fernhill")
	h, n1 := movedHarnessWith(t, []string{"alice2"}, func(c *Config) {
		c.CallerNames, c.CallerNameTimeout = names, time.Minute
		c.CalledForText = func(number string) string { return "For " + number }
	})
	h.dir.AddDevice(Device{ID: "w1", ExtensionID: "alice2", NamesLine: true})
	web := h.ast.AddPhone("dev-w1", asterisk.Party{}, fake.Behaviour{})
	h.carrierA.CallIn("03023125002", asterisk.Party{Number: "04066969123"}, nil)
	h.settle()
	for phone, want := range map[*fake.Phone]string{n1: "For 201", web: "", h.a1: "", h.a2: ""} {
		if got := phone.ShownCaller(); got.Name != want || got.Number != "04066969123" {
			t.Errorf("%s shows %+v, want %q", phone.Endpoint(), got, want)
		}
	}
	calledFor := func(extension string) string {
		t.Helper()
		own, err := h.eng.OwnCalls(t.Context(), Person{{ExtensionID: extension}})
		if err != nil || len(own) != 1 {
			t.Fatalf("own calls %+v %v", own, err)
		}
		return own[0].CalledFor
	}
	if calledFor("alice2") != "201" || calledFor("alice") != "" {
		t.Errorf("the call came in for %q, and for %q at the new holder", calledFor("alice2"), calledFor("alice"))
	}
	close(names.release)
	// The phones get it one after the other
	waitFor(h, "the name", func() bool { return h.a2.ConnectedLine() != "" && n1.ConnectedLine() != "" })
	if got := n1.ConnectedLine(); got != `"For 201: Clara Fernhill" <04066969123>` {
		t.Errorf("n1 shows %q", got)
	}
	h.carrierA.HangUp()
	h.settle()
}

// The emergency service may call a device back for an hour after its call, also
// while a colleague's later emergency call still has the department wait for
// one. A call that began within the hour stays a call back as long as it lasts.
func TestADeviceIsCalledBackWithinItsOwnHourAlone(t *testing.T) {
	h := callBackHarness(t)
	h.r.DIDs["+493023125002"] = DID{Number: "+493023125002", TrunkID: "1", DepartmentID: "d1", Destination: Ref{Kind: DestinationExtension, ID: "alice"}}
	desk := h.device(h.alice, "a9", fake.Behaviour{})
	ctx := t.Context()
	callIn := func(mark string) {
		t.Helper()
		h.carrierA.CallIn("03023125002", asterisk.Party{Number: "04066969123"}, nil)
		h.settle()
		if got := h.a1.Variables()["PJSIP_HEADER(add,"+CallBackHeader+")"]; !h.a1.Ringing() || got != mark {
			t.Fatalf("the phone that called rings %v, marked %q, want %q", h.a1.Ringing(), got, mark)
		}
		h.a1.Answer()
		h.settle()
	}
	kept := func(want bool, when string) {
		t.Helper()
		own, err := h.eng.OwnCalls(ctx, Person{{ExtensionID: "alice"}})
		if err != nil || len(own) != 1 || own[0].Kept != want {
			t.Errorf("%s: %+v, %v, want kept %v", when, own, err, want)
		}
		devices, err := h.eng.EmergencyDevices(ctx)
		if err != nil || devices["a1"].OnCall != want {
			t.Errorf("%s: the device is on an emergency call %v, %v, want %v", when, devices["a1"].OnCall, err, want)
		}
		if n, err := h.eng.EndOtherCalls(ctx, "a1", nil); err != nil || (n == 0) != want {
			t.Errorf("%s: ended %d calls, %v, want kept %v", when, n, err, want)
		}
		h.settle()
	}
	emergencyCall(t, h)
	h.advance(50 * time.Minute)
	callIn(CallBackStays)
	h.b1.Dial("112")
	h.advance(time.Minute)
	h.b1.HangUp()
	h.advance(15 * time.Minute)
	kept(true, "the call back past the hour")
	h.a1.HangUp()
	h.carrierA.HangUp()
	h.settle()
	callIn("")
	if got := desk.Variables()["PJSIP_HEADER(add,"+CallBackHeader+")"]; got != "" {
		t.Errorf("another phone of hers is marked %q", got)
	}
	kept(false, "a call after her hour")
}
