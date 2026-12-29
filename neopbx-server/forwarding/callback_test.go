package forwarding_test

import (
	"errors"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/forwarding"
)

// A call that may be the emergency service calling back rings Alice's desk
// phone and wakes her app whatever her status or her exceptions say, and
// takes her no-answer rule after the ring time. The same call an hour
// later, and a colleague's call, follow the status as ever.
func TestAnEmergencyCallBackRingsEveryDeviceWhateverTheStatusSays(t *testing.T) {
	bob := to("extension", "bob")
	for name, set := range map[string]func(*forwarding.State){
		"do not disturb": func(st *forwarding.State) {
			st.Status = forwarding.DND
			profile(st, forwarding.DND, func(p *forwarding.Profile) { p.Forward.NoAnswer.External = bob })
		},
		"a status that rings no device": func(st *forwarding.State) {
			st.Status = forwarding.Custom1
			profile(st, forwarding.Custom1, func(p *forwarding.Profile) {
				p.RingDevices, p.Push = false, false
				p.Forward.NoAnswer.External = bob
			})
		},
		"an exception for every caller": func(st *forwarding.State) {
			st.Exceptions = []forwarding.Exception{{ID: 1, Destination: *bob}}
			profile(st, forwarding.Available, func(p *forwarding.Profile) { p.Forward.NoAnswer.External = bob })
		},
	} {
		t.Run(name, func(t *testing.T) {
			h := newHarness(t)
			app := h.device(h.alice, "a-app", fake.Behaviour{})
			app.SetOnline(false)
			h.wakeable["a-app"] = true
			h.state("alice", set)
			callIn := func() {
				h.carrier.CallIn("03023125001", asterisk.Party{Number: "04066969123"}, nil)
				h.settle()
			}
			woken := func() int {
				t.Helper()
				live, err := h.eng.Calls(t.Context())
				if err != nil || len(live) != 1 {
					t.Fatalf("live %+v %v", live, err)
				}
				return len(live[0].WakeDevices)
			}
			// Without an emergency call the status decides
			callIn()
			if h.a1.Ringing() || woken() != 0 || !h.b1.Ringing() {
				t.Fatalf("before any emergency call: alice rings %v, bob %v", h.a1.Ringing(), h.b1.Ringing())
			}
			h.b1.HangUp()
			h.settle()

			h.carrier.SetNumber("112", fake.Behaviour{AnswerAfter: time.Second})
			h.d1.Dial("112")
			h.advance(5 * time.Second)
			h.d1.HangUp()
			h.advance(10 * time.Minute)

			callIn()
			if !h.a1.Ringing() || woken() != 1 || h.b1.Ringing() {
				t.Fatalf("the call-back: alice rings %v, %d woken, bob rings %v", h.a1.Ringing(), woken(), h.b1.Ringing())
			}
			h.advance(29 * time.Second)
			if !h.a1.Ringing() {
				t.Error("alice's phone stopped before her ring time")
			}
			h.advance(2 * time.Second)
			if h.a1.Ringing() || !h.b1.Ringing() {
				t.Errorf("after the ring time: alice rings %v, bob %v, want the no-answer rule", h.a1.Ringing(), h.b1.Ringing())
			}
			h.b1.HangUp()
			h.settle()

			// None of her devices can ring: a status that rings none takes
			// its no-answer rule, any other the rule for that (none here)
			h.a1.SetOnline(false)
			h.wakeable["a-app"] = false
			callIn()
			if name != "an exception for every caller" && !h.b1.Ringing() {
				t.Error("with no device to ring the call-back did not take the no-answer rule")
			}
			h.b1.HangUp()
			h.carrier.HangUp()
			h.settle()
			h.a1.SetOnline(true)
			h.wakeable["a-app"] = true

			h.advance(51 * time.Minute)
			callIn()
			if h.a1.Ringing() || !h.b1.Ringing() {
				t.Errorf("61 minutes later: alice rings %v, bob %v", h.a1.Ringing(), h.b1.Ringing())
			}
			h.b1.HangUp()
			h.assertClean()
		})
	}
}

// Within the hour a colleague's call still follows do not disturb: only an
// outside call may be the emergency service.
func TestWithinTheHourAColleagueStillMeetsDoNotDisturb(t *testing.T) {
	h := newHarness(t)
	h.state("alice", func(st *forwarding.State) { st.Status = forwarding.DND })
	h.carrier.SetNumber("112", fake.Behaviour{AnswerAfter: time.Second})
	h.d1.Dial("112")
	h.advance(5 * time.Second)
	h.d1.HangUp()
	h.advance(time.Minute)
	h.c1.Dial("201")
	h.settle()
	if h.a1.Ringing() {
		t.Error("a colleague rings through do not disturb")
	}
	h.c1.HangUp()
	h.assertClean()
}

// Alice is on a call and her status takes no second one: the call-back
// rings her phone all the same.
func TestAnEmergencyCallBackIsCallWaitingWhateverTheStatusSays(t *testing.T) {
	h := newHarness(t)
	h.state("alice", func(st *forwarding.State) {
		profile(st, forwarding.Available, func(p *forwarding.Profile) { p.AcceptMultipleCalls = false })
	})
	h.device(h.alice, "a2", fake.Behaviour{})
	h.carrier.SetNumber("112", fake.Behaviour{AnswerAfter: time.Second})
	h.d1.Dial("112")
	h.advance(5 * time.Second)
	h.d1.HangUp()
	h.settle()
	h.a1.Dial("202")
	h.settle()
	h.b1.Answer()
	h.settle()
	h.carrier.CallIn("03023125001", asterisk.Party{Number: "04066969123"}, nil)
	h.settle()
	live, _ := h.eng.Calls(t.Context())
	rings := false
	for _, c := range live {
		rings = rings || c.Direction == engine.DirectionInbound && len(c.Ringing) > 0
	}
	if !rings {
		t.Errorf("the call-back does not ring Alice during a call: %+v", live)
	}
	h.carrier.HangUp()
	h.settle()
	h.b1.HangUp()
	h.settle()
	h.assertClean()
}

// Alice is in do not disturb and somebody adds her to a call. To a call
// that may be the emergency service calling back she is rung like for a
// call straight to her, desk phone and app; to the same call before the
// emergency call, and to a colleague's call within the hour, she is not.
func TestAPersonAddedToAnEmergencyCallBackRingsWhateverTheStatusSays(t *testing.T) {
	h := newHarness(t)
	h.device(h.alice, "a-app", fake.Behaviour{}).SetOnline(false)
	h.wakeable["a-app"] = true
	h.state("alice", func(st *forwarding.State) { st.Status = forwarding.DND })
	h.routing.DIDs["+493023125000"] = engine.DID{Number: "+493023125000", TrunkID: "1", DepartmentID: "d1",
		Destination: engine.Ref{Kind: engine.DestinationExtension, ID: "bob"}}
	n := 0
	add := func(begin func(), want bool, when string) {
		t.Helper()
		n++
		begin()
		h.settle()
		h.b1.Answer()
		h.settle()
		id := fmt.Sprintf("c%d", n)
		err := h.eng.AddParty(t.Context(), id, "bob", "201")
		h.settle()
		live, _ := h.eng.Calls(t.Context())
		woken := len(live) == 1 && len(live[0].WakeDevices) == 1
		if (err == nil) != want || h.a1.Ringing() != want || woken != want || !want && !errors.Is(err, engine.ErrPartyAway) {
			t.Errorf("%s: %v, alice's desk phone rings %v, app woken %v, want %v", when, err, h.a1.Ringing(), woken, want)
		}
		h.b1.HangUp()
		h.carrier.HangUp()
		h.c1.HangUp()
		h.settle()
	}
	fromOutside := func() { h.carrier.CallIn("03023125000", asterisk.Party{Number: "04066969123"}, nil) }
	add(fromOutside, false, "before any emergency call")
	h.carrier.SetNumber("112", fake.Behaviour{AnswerAfter: time.Second})
	n++
	h.d1.Dial("112")
	h.advance(5 * time.Second)
	h.d1.HangUp()
	h.advance(time.Minute)
	add(fromOutside, true, "the call-back")
	add(func() { h.c1.Dial("202") }, false, "a colleague's call within the hour")
	h.assertClean()
}

// Bob adds Carol to the call-back and the outside caller hangs up. Bob and
// Carol go on with an ordinary call: Alice, in do not disturb, is not rung
// to join it, while the caller was on it she was.
func TestACallBackWhoseCallerLeftRingsNobodyInDoNotDisturb(t *testing.T) {
	h := newHarness(t)
	h.state("alice", func(st *forwarding.State) { st.Status = forwarding.DND })
	h.routing.DIDs["+493023125000"] = engine.DID{Number: "+493023125000", TrunkID: "1", DepartmentID: "d1",
		Destination: engine.Ref{Kind: engine.DestinationExtension, ID: "bob"}}
	h.carrier.SetNumber("112", fake.Behaviour{AnswerAfter: time.Second})
	h.d1.Dial("112")
	h.advance(5 * time.Second)
	h.d1.HangUp()
	h.advance(time.Minute)
	h.carrier.CallIn("03023125000", asterisk.Party{Number: "04066969123"}, nil)
	h.settle()
	h.b1.Answer()
	h.settle()
	if err := h.eng.AddParty(t.Context(), "c2", "bob", "203"); err != nil {
		t.Fatal(err)
	}
	h.settle()
	h.c1.Answer()
	h.settle()
	h.carrier.HangUp()
	h.settle()
	if h.b1.Calls() != 1 || h.c1.Calls() != 1 {
		t.Fatal("Bob and Carol did not go on")
	}
	if err := h.eng.AddParty(t.Context(), "c2", "bob", "201"); !errors.Is(err, engine.ErrPartyAway) || h.a1.Ringing() {
		t.Errorf("adding Alice to an ordinary call: %v, her phone rings %v", err, h.a1.Ringing())
	}
	h.b1.HangUp()
	h.c1.HangUp()
	h.settle()
	h.assertClean()
}

// Alice is on the emergency call itself. A call to her, from outside or
// from a colleague, takes her busy rule and rings none of her devices, also when her status takes a
// second call, so answering it cannot put the emergency call on hold; and
// nobody can add her to one. Bob, in do not disturb, still rings.
func TestAPersonOnTheEmergencyCallIsNotRungByAnOutsideCall(t *testing.T) {
	for name, second := range map[string]bool{"a status that takes a second call": true, "a status that takes none": false} {
		t.Run(name, func(t *testing.T) {
			h := newHarness(t)
			a2 := h.device(h.alice, "a2", fake.Behaviour{})
			h.device(h.alice, "a-app", fake.Behaviour{}).SetOnline(false)
			h.wakeable["a-app"] = true
			h.state("alice", func(st *forwarding.State) {
				profile(st, forwarding.Available, func(p *forwarding.Profile) {
					p.AcceptMultipleCalls = second
					p.Forward.Busy.External = to("extension", "bob")
				})
			})
			h.state("bob", func(st *forwarding.State) { st.Status = forwarding.DND })
			h.routing.DIDs["+493023125000"] = engine.DID{Number: "+493023125000", TrunkID: "1", DepartmentID: "d1",
				Destination: engine.Ref{Kind: engine.DestinationExtension, ID: "carol"}}
			h.carrier.SetNumber("112", fake.Behaviour{AnswerAfter: time.Second})
			h.a1.Dial("112")
			h.advance(5 * time.Second)

			h.carrier.CallIn("03023125001", asterisk.Party{Number: "04066969123"}, nil)
			h.settle()
			live, err := h.eng.Calls(t.Context())
			if err != nil || len(live) != 2 {
				t.Fatalf("live %+v %v", live, err)
			}
			if h.a1.Ringing() || a2.Ringing() || len(live[1].WakeDevices) != 0 {
				t.Errorf("alice is on the emergency call: her phone rings %v, her other phone %v, woken %v", h.a1.Ringing(), a2.Ringing(), live[1].WakeDevices)
			}
			if !h.b1.Ringing() {
				t.Error("bob, in do not disturb, does not ring for the call-back")
			}
			h.b1.HangUp()
			h.settle()

			h.carrier.CallIn("03023125000", asterisk.Party{Number: "04066969123"}, nil)
			h.settle()
			h.c1.Answer()
			h.settle()
			if err := h.eng.AddParty(t.Context(), "c3", "carol", "201"); !errors.Is(err, engine.ErrPartyAway) {
				t.Errorf("adding alice, who is on the emergency call: %v, want %v", err, engine.ErrPartyAway)
			}
			h.c1.HangUp()
			h.settle()

			// Nor does a colleague's call ring her
			h.c1.Dial("201")
			h.settle()
			if h.a1.Ringing() || a2.Ringing() {
				t.Errorf("a colleague's call rings alice's phones: %v and %v", h.a1.Ringing(), a2.Ringing())
			}
			h.c1.HangUp()
			h.settle()

			// The control room calls back two seconds after she hung up
			h.a1.HangUp()
			h.advance(2 * time.Second)
			h.carrier.CallIn("03023125001", asterisk.Party{Number: "04066969123"}, nil)
			h.settle()
			if !h.a1.Ringing() || !a2.Ringing() {
				t.Errorf("after the emergency call: alice's phones ring %v and %v", h.a1.Ringing(), a2.Ringing())
			}
			h.a1.HangUp()
			a2.HangUp()
			h.carrier.HangUp()
			h.settle()
			h.assertClean()
		})
	}
}

// Alice gets another extension while she is on an emergency call (#2838):
// calls to it take her busy rule too, also a call-back, and nobody adds her
// to one. Whoever has her old extension is not rung either, since the
// emergency call is on its phone. After it both ring again, for the
// call-back as well.
func TestAnEmergencyCallKeepsThePersonsNextExtensionBusy(t *testing.T) {
	h := newHarness(t)
	h.routing.DIDs["+493023125000"] = engine.DID{Number: "+493023125000", TrunkID: "1", DepartmentID: "d1",
		Destination: engine.Ref{Kind: engine.DestinationExtension, ID: "bob"}}
	h.carrier.SetNumber("112", fake.Behaviour{AnswerAfter: time.Second})
	h.a1.Dial("112")
	h.advance(5 * time.Second)
	now := h.clk.Now()
	alice, bob := h.alice, h.bob
	alice.HandedAt, bob.HandedAt = now, now
	alice.Person = engine.Person{{ExtensionID: "alice", Since: now}}
	bob.Person = engine.Person{{ExtensionID: "alice", Until: now}, {ExtensionID: "bob", Since: now}}
	h.dir.AddExtension(alice)
	h.dir.AddExtension(bob)
	h.advance(time.Second)

	call := func(number string) {
		h.carrier.CallIn(number, asterisk.Party{Number: "04066969123"}, nil)
		h.settle()
	}
	call("03023125000")
	h.c1.Dial("202")
	h.settle()
	call("03023125001")
	if h.a1.Ringing() || h.b1.Ringing() {
		t.Fatalf("during the emergency call: the old phone rings %v, the new one %v", h.a1.Ringing(), h.b1.Ringing())
	}
	h.c1.HangUp()
	h.a1.HangUp()
	h.advance(2 * time.Second)
	call("03023125000")
	call("03023125001")
	if !h.a1.Ringing() || !h.b1.Ringing() {
		t.Errorf("after it, for the call-back: the old phone rings %v, the new one %v", h.a1.Ringing(), h.b1.Ringing())
	}
	h.carrier.HangUp()
	h.a1.HangUp()
	h.b1.HangUp()
	h.settle()
}

// The call back rings the person who made the emergency call at the extension
// they have now, through every status, and whoever has the old one declines
// for themselves alone (#2858).
func TestAnEmergencyCallBackRingsThePersonAtTheirNewExtension(t *testing.T) {
	h := newHarness(t)
	h.hasNow = map[string][]string{"alice": {"bob"}}
	app := h.device(h.bob, "b-app", fake.Behaviour{})
	app.SetOnline(false)
	h.wakeable["b-app"] = true
	for _, id := range []string{"alice", "bob"} {
		h.state(id, func(st *forwarding.State) { st.Status = forwarding.DND })
	}
	h.carrier.SetNumber("112", fake.Behaviour{AnswerAfter: time.Second})
	h.a1.Dial("112")
	h.advance(5 * time.Second)
	h.a1.HangUp()
	h.advance(10 * time.Minute)
	h.carrier.CallIn("03023125001", asterisk.Party{Number: "04066969123"}, nil)
	h.settle()
	live, err := h.eng.Calls(t.Context())
	if err != nil || len(live) != 1 {
		t.Fatalf("live %+v %v", live, err)
	}
	if !h.a1.Ringing() || !h.b1.Ringing() || len(live[0].WakeDevices) != 1 {
		t.Fatalf("the old extension rings %v, the new one %v, %d apps woken", h.a1.Ringing(), h.b1.Ringing(), len(live[0].WakeDevices))
	}
	h.a1.HangUp()
	h.settle()
	if !h.b1.Ringing() {
		t.Fatal("the decline at the old extension took the call back from the person")
	}
	h.b1.HangUp()
	h.settle()
	if live, err := h.eng.Calls(t.Context()); err != nil || len(live) != 0 {
		t.Fatalf("both declined and the call goes on: %+v %v", live, err)
	}
	h.carrier.HangUp()
	h.assertClean()
}

// The call back is for the person who made the first call, whatever whoever
// has their extension now does: Carol is on an emergency call of her own and
// is left alone, and Alice's old and new devices ring (#2882). When nobody of
// Alice's takes it, Carol's busy rule follows, as it does for every other
// call to her and for the call back once Alice is on an emergency call too.
func TestAnEmergencyCallBackPassesTheNewHolderWhoIsOnAnEmergencyCall(t *testing.T) {
	h := newHarness(t)
	h.hasNow = map[string][]string{"alice": {"bob"}}
	a2 := h.device(h.alice, "a2", fake.Behaviour{})
	h.state("alice", func(st *forwarding.State) {
		st.MobileNumber = "+4915228817386"
		st.Exceptions = []forwarding.Exception{{ID: 1, Destination: *to("extension", "carol")}}
		profile(st, forwarding.Available, func(p *forwarding.Profile) { p.RingMobile = true; p.Forward.Busy.External = to("extension", "carol") })
	})
	h.carrier.SetNumber("112", fake.Behaviour{AnswerAfter: time.Second})
	h.a1.Dial("112")
	h.advance(5 * time.Second)
	h.a1.HangUp()
	h.settle()
	h.dir.RemoveDevice("a1")
	x := h.alice
	x.Name, x.HandedAt = "Carol", h.clk.Now()
	h.dir.AddExtension(x)
	h.advance(time.Minute)
	a2.Dial("112")
	h.advance(5 * time.Second)
	dials := len(h.carrier.Dials())

	callIn := func() {
		h.carrier.CallIn("03023125001", asterisk.Party{Number: "04066969123"}, nil)
		h.settle()
	}
	callIn()
	if !h.a1.Ringing() || !h.b1.Ringing() || a2.Ringing() || h.c1.Ringing() || len(h.carrier.Dials()) != dials {
		t.Fatalf("rings: the old device %v, the new one %v, the new holder %v, their exception %v, %d outside calls",
			h.a1.Ringing(), h.b1.Ringing(), a2.Ringing(), h.c1.Ringing(), len(h.carrier.Dials())-dials)
	}
	for i := 0; i < 120 && !h.c1.Ringing(); i++ {
		h.advance(time.Second)
	}
	if h.a1.Ringing() || h.b1.Ringing() || a2.Ringing() || !h.c1.Ringing() {
		t.Fatalf("after the ring time: the old device %v, the new one %v, the new holder %v, their busy rule %v",
			h.a1.Ringing(), h.b1.Ringing(), a2.Ringing(), h.c1.Ringing())
	}
	h.c1.HangUp()
	h.settle()
	h.b1.Dial("112")
	h.a1.Dial("112")
	h.advance(5 * time.Second)
	callIn()
	if h.a1.Ringing() || h.b1.Ringing() || a2.Ringing() || !h.c1.Ringing() {
		t.Fatalf("everybody is on an emergency call: the old device rings %v, the new one %v, the new holder %v, their busy rule %v",
			h.a1.Ringing(), h.b1.Ringing(), a2.Ringing(), h.c1.Ringing())
	}
}

// The server restarts while the call back rings: the person still sees which
// extension it came in for, and whoever has that one now still speaks for
// themselves alone and sends the call nowhere (#2900).
func TestAnEmergencyCallBackThatRingsAtARestartStaysThePersons(t *testing.T) {
	h := newHarness(t)
	h.hasNow = map[string][]string{"alice": {"bob"}}
	h.carrier.SetNumber("112", fake.Behaviour{AnswerAfter: time.Second})
	h.a1.Dial("112")
	h.advance(5 * time.Second)
	h.a1.HangUp()
	h.advance(10 * time.Minute)
	h.carrier.CallIn("03023125001", asterisk.Party{Number: "04066969123"}, nil)
	h.advance(2 * time.Second)
	if !h.a1.Ringing() || !h.b1.Ringing() {
		t.Fatalf("the old extension rings %v, the new one %v", h.a1.Ringing(), h.b1.Ringing())
	}

	h.restart()
	own, err := h.eng.OwnCalls(t.Context(), engine.Person{{ExtensionID: "bob"}})
	if err != nil || len(own) != 1 || own[0].CalledFor != "201" {
		t.Fatalf("after the restart the person's calls are %+v %v, want one for 201", own, err)
	}
	err = h.eng.DivertTo(t.Context(), own[0].Call.ID, engine.Destination{Kind: engine.DestinationExtension, ID: "carol"}, "alice")
	if h.settle(); !errors.Is(err, engine.ErrTransferRefused) || !h.b1.Ringing() || h.c1.Ringing() {
		t.Fatalf("the old extension sent the call on: %v, the person rings %v, the target %v", err, h.b1.Ringing(), h.c1.Ringing())
	}
	h.a1.HangUp()
	h.settle()
	if !h.b1.Ringing() {
		t.Fatal("the decline at the old extension took the call back from the person")
	}
	h.b1.Answer()
	h.settle()
	if !h.carrier.TalksTo(h.b1) {
		t.Error("the person does not talk to the caller")
	}
	h.carrier.HangUp()
	h.assertClean()
}

// A sleeping app the emergency service may be calling back on is named beside
// the others that are woken, and the INVITE it gets once it answers has the mark
// of a call back. A colleague's call within the hour has neither.
func TestAWokenAppsCallBackIsMarked(t *testing.T) {
	h := newHarness(t)
	app := h.device(h.alice, "a-app", fake.Behaviour{})
	app.SetOnline(false)
	h.wakeable["a-app"] = true
	h.carrier.SetNumber("112", fake.Behaviour{AnswerAfter: time.Second})
	h.a1.Dial("112")
	h.advance(5 * time.Second)
	h.a1.HangUp()
	h.advance(10 * time.Minute)
	for _, tc := range []struct {
		name string
		call func()
		mark string
		back []string
	}{
		{"a colleague's call", func() { h.b1.Dial("201") }, "", nil},
		{"the call back", func() { h.carrier.CallIn("03023125001", asterisk.Party{Number: "04066969123"}, nil) }, engine.CallBackRings, []string{"a-app"}},
	} {
		app.SetOnline(false)
		tc.call()
		h.settle()
		live, err := h.eng.Calls(t.Context())
		if err != nil || len(live) != 1 || !slices.Equal(live[0].WakeDevices, []string{"a-app"}) || !slices.Equal(live[0].CallsBackDevices, tc.back) {
			t.Fatalf("%s: live %+v, %v", tc.name, live, err)
		}
		app.SetOnline(true)
		if _, err := h.eng.AnswerPending(t.Context(), engine.AnswerPendingRequest{CallID: live[0].ID, ExtensionID: "alice", DeviceID: "a-app"}); err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		h.settle()
		if got := app.Variables()["PJSIP_HEADER(add,"+engine.CallBackHeader+")"]; !app.Ringing() || got != tc.mark {
			t.Errorf("%s: the app rings %v, marked %q, want %q", tc.name, app.Ringing(), got, tc.mark)
		}
		h.b1.HangUp()
		h.carrier.HangUp()
		h.settle()
	}
}
