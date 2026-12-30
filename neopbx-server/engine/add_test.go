package engine

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
)

func (s *threeUsers) adding() *AddState {
	s.t.Helper()
	live := s.liveCalls()
	if len(live) != 1 {
		s.t.Fatalf("live calls %+v", live)
	}
	return live[0].Adding
}

// Bob adds carol to his call with alice: the two go on talking while
// carol's phone rings and shows bob, and all three talk once she answers.
func TestAddPartyMakesACallOfThree(t *testing.T) {
	s := newThreeUsers(t, defaults(), fake.Behaviour{AnswerAfter: 5 * time.Second})
	s.talking()
	ctx := context.Background()
	if err := s.eng.AddParty(ctx, "c1", "bob", "203"); err != nil {
		t.Fatal(err)
	}
	s.settle()
	if !s.c1.Ringing() || !s.a1.TalksTo(s.b1) || s.a1.Hears() == "moh" {
		t.Fatalf("carol rings %v, alice and bob talk %v", s.c1.Ringing(), s.a1.TalksTo(s.b1))
	}
	if got := s.c1.ShownCaller(); got.Number != "202" {
		t.Errorf("carol's phone shows %+v, want bob", got)
	}
	if a := s.adding(); a == nil || a.State != AddRinging || a.Party.ExtensionID != "carol" {
		t.Errorf("adding %+v", a)
	}
	if live := s.liveCalls()[0]; len(live.RingsFor()) != 1 || live.RingsFor()[0] != "carol" {
		t.Errorf("the call rings for %v", live.RingsFor())
	}
	if err := s.eng.AddParty(ctx, "c1", "alice", "203"); !errors.Is(err, ErrAddInProgress) {
		t.Errorf("a second party while one rings: %v", err)
	}
	s.advance(5 * time.Second)
	if !s.a1.TalksTo(s.b1) || !s.a1.TalksTo(s.c1) || !s.b1.TalksTo(s.c1) {
		t.Fatal("not all three talk")
	}
	if a := s.adding(); a != nil {
		t.Errorf("still adding %+v", a)
	}
	if err := s.eng.AddParty(ctx, "c1", "bob", "203"); !errors.Is(err, ErrNotTwoParties) {
		t.Errorf("a fourth party: %v", err)
	}
	s.advance(5 * time.Second)
	s.a1.HangUp()
	s.settle()
	if !s.b1.TalksTo(s.c1) {
		t.Fatal("bob and carol stopped talking when alice left")
	}
	s.c1.HangUp()
	s.settle()
	wantSegments(t, s.call("c1"), "ring:bob:answered", "talk:bob:merged", "conference::left", "talk:carol:answered")
	s.assertClean()
}

// Bob moves the call to his other phone while carol's still rings: she
// joins him there, and the call of three is his to leave.
func TestAnAddedPartyFollowsAMove(t *testing.T) {
	s := newThreeUsers(t, defaults(), fake.Behaviour{AnswerAfter: 5 * time.Second})
	b2 := s.device(s.bob, "b2", fake.Behaviour{AnswerAfter: time.Second})
	b2.SetOnline(false)
	s.talking()
	b2.SetOnline(true)
	ctx := context.Background()
	if err := s.eng.AddParty(ctx, "c1", "bob", "203"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.eng.MoveCall(ctx, MoveRequest{CallID: "c1", ExtensionID: "bob", DeviceID: "b2"}); err != nil {
		t.Fatal(err)
	}
	s.advance(time.Second)
	if !s.a1.TalksTo(b2) || s.b1.Calls() != 0 || !s.c1.Ringing() {
		t.Fatalf("after the move: a-b2 %v, b1 has %d calls, carol rings %v", s.a1.TalksTo(b2), s.b1.Calls(), s.c1.Ringing())
	}
	s.advance(5 * time.Second)
	if !s.c1.TalksTo(b2) || !s.c1.TalksTo(s.a1) {
		t.Fatal("carol did not join")
	}
	if err := s.eng.WithCall(ctx, "c1", func(c *Call) error { c.Attach(refuseParties{}); return nil }); err != nil {
		t.Fatal(err)
	}
	b2.HangUp()
	s.settle()
	if s.a1.Calls() != 0 || s.c1.Calls() != 0 {
		t.Error("alice and carol stay connected although a recording refuses it")
	}
	s.assertClean()
}

// A call bob holds through the API goes on for all three when carol joins.
func TestAddPartyTakesTheCallOffHold(t *testing.T) {
	s := newThreeUsers(t, defaults(), fake.Behaviour{AnswerAfter: time.Second})
	s.talking()
	ctx := context.Background()
	if err := s.eng.Hold(ctx, "c1", "bob"); err != nil {
		t.Fatal(err)
	}
	if err := s.eng.AddParty(ctx, "c1", "alice", "203"); !errors.Is(err, ErrHeldByOther) {
		t.Errorf("the held party adds someone: %v", err)
	}
	if err := s.eng.AddParty(ctx, "c1", "bob", "203"); err != nil {
		t.Fatal(err)
	}
	s.settle()
	if s.a1.Hears() != "moh" {
		t.Errorf("alice hears %q while bob holds and carol rings", s.a1.Hears())
	}
	s.advance(time.Second)
	if !s.a1.TalksTo(s.b1) || !s.a1.TalksTo(s.c1) || s.a1.Hears() == "moh" || s.liveCalls()[0].Held {
		t.Fatal("the call is still held")
	}
	s.a1.HangUp()
	s.b1.HangUp()
	s.settle()
	s.assertClean()
}

// Whatever keeps carol from joining leaves the call of two as it was, and
// the live call says why for a moment.
func TestAPartyWhoDoesNotJoinLeavesTheCall(t *testing.T) {
	for _, tc := range []struct {
		name, reason string
		carol        fake.Behaviour
		do           func(s *threeUsers)
	}{
		{"no answer", AddNoAnswer, noAnswer(), func(s *threeUsers) { s.advance(DefaultFeatures().TransferRingTimeout) }},
		{"busy", AddBusy, fake.Behaviour{Busy: true}, func(s *threeUsers) { s.advance(time.Second) }},
		{"declined", AddDeclined, noAnswer(), func(s *threeUsers) {
			if err := s.eng.HangUpRinging(context.Background(), "c1", "carol"); err != nil {
				s.t.Fatal(err)
			}
			s.settle()
		}},
		{"cancelled", "", noAnswer(), func(s *threeUsers) {
			if err := s.eng.CancelAdd(context.Background(), "c1", "bob"); err != nil {
				s.t.Fatal(err)
			}
			s.settle()
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := newThreeUsers(t, defaults(), tc.carol)
			s.talking()
			ctx := context.Background()
			if err := s.eng.AddParty(ctx, "c1", "bob", "203"); err != nil {
				t.Fatal(err)
			}
			tc.do(s)
			if s.c1.Ringing() || !s.a1.TalksTo(s.b1) {
				t.Fatalf("carol rings %v, alice and bob talk %v", s.c1.Ringing(), s.a1.TalksTo(s.b1))
			}
			a := s.adding()
			if tc.reason == "" && a != nil || tc.reason != "" && (a == nil || a.State != AddFailed || a.Reason != tc.reason) {
				t.Errorf("the live call says %+v, want %q", a, tc.reason)
			}
			s.advance(addFailedShown)
			if a := s.adding(); a != nil {
				t.Errorf("the live call still says %+v", a)
			}
			if err := s.eng.CancelAdd(ctx, "c1", "bob"); !errors.Is(err, ErrNotAdding) {
				t.Errorf("cancel with nobody ringing: %v", err)
			}
			s.a1.HangUp()
			s.settle()
			wantSegments(t, s.call("c1"), "ring:bob:answered", "talk:bob:answered")
			s.assertClean()
		})
	}
}

// The call goes elsewhere or ends while carol rings: her phone stops.
func TestACallThatMovesOnStopsTheAddedParty(t *testing.T) {
	for name, do := range map[string]func(s *threeUsers){
		"hang up":  func(s *threeUsers) { s.a1.HangUp() },
		"transfer": func(s *threeUsers) { _ = s.eng.Transfer(context.Background(), "c1", "bob", "204") },
	} {
		t.Run(name, func(t *testing.T) {
			s := newThreeUsers(t, defaults(), noAnswer())
			dave := s.user("dave", "204", "Dave Example")
			d1 := s.device(dave, "d1", fake.Behaviour{AnswerAfter: time.Second})
			s.talking()
			if err := s.eng.AddParty(context.Background(), "c1", "bob", "203"); err != nil {
				t.Fatal(err)
			}
			s.settle()
			do(s)
			s.settle()
			if s.c1.Ringing() {
				t.Fatal("carol's phone still rings")
			}
			if name == "transfer" {
				s.advance(time.Second)
				if !s.a1.TalksTo(d1) {
					t.Fatal("alice does not talk to dave")
				}
				s.a1.HangUp()
				s.settle()
			}
			s.assertClean()
		})
	}
}

func TestWhoCannotBeAdded(t *testing.T) {
	s := newThreeUsers(t, defaults(), noAnswer())
	s.talking()
	ctx := context.Background()
	for number, want := range map[string]error{"201": ErrNotAddable, "202": ErrNotAddable, "999": ErrTransferRefused} {
		if err := s.eng.AddParty(ctx, "c1", "bob", number); !errors.Is(err, want) {
			t.Errorf("adding %s: %v, want %v", number, err, want)
		}
	}
	s.c1.SetOnline(false)
	if err := s.eng.AddParty(ctx, "c1", "bob", "203"); !errors.Is(err, ErrPartyAway) {
		t.Errorf("adding carol with her phone off: %v", err)
	}
	if err := s.eng.AddParty(ctx, "c1", "carol", "203"); !errors.Is(err, ErrNotParty) {
		t.Errorf("carol adds herself: %v", err)
	}
	if !s.a1.TalksTo(s.b1) || s.adding() != nil {
		t.Error("a refused party changed the call")
	}
	s.a1.HangUp()
	s.settle()
	s.assertClean()
}

// A sleeping phone app is woken for the call it is to join and answers it
// by id; its person may decline on it instead.
func TestAddPartyWakesASleepingPhone(t *testing.T) {
	for _, declines := range []bool{false, true} {
		h := newHarness(t, func(c *Config) { c.Wakeable = func(id string) bool { return id == "c1" } })
		s := &threeUsers{harness: h}
		s.a1 = h.device(h.user("alice", "201", "Alice Example"), "a1", fake.Behaviour{})
		s.b1 = h.device(h.user("bob", "202", "Bob Example"), "b1", fake.Behaviour{AnswerAfter: time.Second})
		s.c1 = h.device(h.user("carol", "203", "Carol Example"), "c1", fake.Behaviour{AnswerAfter: time.Second})
		s.c1.SetOnline(false)
		s.talking()
		ctx := context.Background()
		if err := s.eng.AddParty(ctx, "c1", "bob", "203"); err != nil {
			t.Fatal(err)
		}
		s.settle()
		live := s.liveCalls()[0]
		if len(live.WakeDevices) != 1 || live.WakeCaller.Number != "202" {
			t.Fatalf("woken %v for %+v", live.WakeDevices, live.WakeCaller)
		}
		if declines {
			if err := s.eng.DeclineWakeOn(ctx, "c1", "c1"); err != nil {
				t.Fatal(err)
			}
			s.settle()
			if a := s.adding(); a == nil || a.Reason != AddDeclined || len(s.liveCalls()[0].WakeDevices) != 0 {
				t.Errorf("after the decline %+v", a)
			}
		} else {
			s.c1.SetOnline(true)
			if _, err := s.eng.AnswerPending(ctx, AnswerPendingRequest{CallID: "c1", ExtensionID: "carol", DeviceID: "c1"}); err != nil {
				t.Fatal(err)
			}
			s.advance(time.Second)
			if !s.c1.TalksTo(s.a1) || len(s.liveCalls()[0].WakeDevices) != 0 {
				t.Error("the woken phone did not join")
			}
		}
		s.a1.HangUp()
		s.b1.HangUp()
		s.settle()
		s.assertClean()
	}
}

// Carol is added to the call: her desk phone rings, or only her sleeping app
// is woken. A browser her push opened, which nothing rang, takes her place
// in the call by its id (#2677).
func TestAnAddedPersonAnswersOnABrowserItsPushOpened(t *testing.T) {
	for name, deskOn := range map[string]bool{"her desk phone rings": true, "only her app is woken": false} {
		t.Run(name, func(t *testing.T) {
			h := newHarness(t, func(c *Config) { c.Wakeable = func(id string) bool { return id == "c-app" } })
			s := &threeUsers{harness: h}
			s.a1 = h.device(h.user("alice", "201", "Alice Example"), "a1", fake.Behaviour{})
			s.b1 = h.device(h.user("bob", "202", "Bob Example"), "b1", fake.Behaviour{AnswerAfter: time.Second})
			carol := h.user("carol", "203", "Carol Example")
			desk := h.device(carol, "c1", fake.Behaviour{})
			desk.SetOnline(deskOn)
			h.device(carol, "c-app", fake.Behaviour{}).SetOnline(false)
			web := h.device(carol, "c-web", fake.Behaviour{AnswerAfter: time.Second})
			web.SetOnline(false)
			s.talking()
			ctx := context.Background()
			if err := s.eng.AddParty(ctx, "c1", "bob", "203"); err != nil {
				t.Fatal(err)
			}
			s.settle()
			web.SetOnline(true)
			if _, err := s.eng.AnswerPending(ctx, AnswerPendingRequest{CallID: "c1", ExtensionID: "carol", DeviceID: "c-web"}); err != nil {
				t.Fatal(err)
			}
			s.advance(2 * time.Second)
			if !web.TalksTo(s.a1) || desk.Ringing() {
				t.Errorf("the browser talks %v, the desk phone rings %v", web.TalksTo(s.a1), desk.Ringing())
			}
			s.a1.HangUp()
			s.b1.HangUp()
			web.HangUp()
			s.settle()
			s.assertClean()
		})
	}
}

// A device that declined takes the call no more, while another device of
// the same person still can: a call straight to them and one they are added
// to (#2677).
func TestADeviceThatDeclinedCannotTakeTheCall(t *testing.T) {
	for _, added := range []bool{false, true} {
		h := newHarness(t, func(c *Config) { c.Wakeable = func(id string) bool { return id == "c-app" } })
		s := &threeUsers{harness: h}
		s.a1 = h.device(h.user("alice", "201", "Alice Example"), "a1", fake.Behaviour{})
		s.b1 = h.device(h.user("bob", "202", "Bob Example"), "b1", fake.Behaviour{AnswerAfter: time.Second})
		carol := h.user("carol", "203", "Carol Example")
		h.device(carol, "c1", fake.Behaviour{})
		app := h.device(carol, "c-app", fake.Behaviour{AnswerAfter: time.Second})
		app.SetOnline(false)
		web := h.device(carol, "c-web", fake.Behaviour{AnswerAfter: time.Second})
		web.SetOnline(false)
		ctx := context.Background()
		if added {
			s.talking()
			if err := s.eng.AddParty(ctx, "c1", "bob", "203"); err != nil {
				t.Fatal(err)
			}
		} else {
			s.a1.Dial("203")
		}
		s.settle()
		if err := s.eng.DeclineWakeOn(ctx, "c1", "c-app"); err != nil {
			t.Fatal(err)
		}
		s.settle()
		app.SetOnline(true)
		web.SetOnline(true)
		take := func(device string) error {
			_, err := s.eng.AnswerPending(ctx, AnswerPendingRequest{CallID: "c1", ExtensionID: "carol", DeviceID: device})
			return err
		}
		if err := take("c-app"); !errors.Is(err, ErrNotParty) {
			t.Errorf("added %v: the phone that declined takes the call: %v", added, err)
		}
		if err := take("c-web"); err != nil {
			t.Errorf("added %v: the browser does not take the call: %v", added, err)
		}
		s.advance(2 * time.Second)
		s.a1.HangUp()
		s.b1.HangUp()
		web.HangUp()
		s.settle()
		s.assertClean()
	}
}

// An outside party goes out with bob's rights: the next trunk takes over a
// failed one, the call guard counts the call's own outside leg, and a call
// that nobody joined is no outside call afterwards.
func TestAddPartyFromOutside(t *testing.T) {
	g := &testGuard{maxCalls: 1, max: time.Hour}
	h := newRoutingHarness(t, func(r *Routing) { r.Guard = g })
	h.b1.SetBehaviour(fake.Behaviour{AnswerAfter: time.Second})
	h.carrierA.SetNumber("+493023125099", fake.Behaviour{FailCause: 34})
	h.carrierB.SetNumber("03023125099", fake.Behaviour{AnswerAfter: time.Second})
	h.carrierA.SetNumber("+493023125098", fake.Behaviour{Busy: true})
	h.a1.Dial("202")
	h.advance(time.Second)
	ctx := context.Background()
	if err := h.eng.AddParty(ctx, "c1", "bob", "03023125098"); err != nil {
		t.Fatal(err)
	}
	h.settle()
	if a := h.liveCalls()[0].Adding; a == nil || a.Reason != AddBusy {
		t.Errorf("a busy number: %+v", a)
	}
	if rec := h.call("c1"); rec.OutsideFor != "" || rec.OutsideNumber != "" {
		t.Errorf("the call counts as an outside call of %q to %q", rec.OutsideFor, rec.OutsideNumber)
	}
	if err := h.eng.AddParty(ctx, "c1", "bob", "03023125099"); err != nil {
		t.Fatal(err)
	}
	h.advance(time.Second)
	if !h.a1.TalksTo(h.b1) || !h.a1.TalksTo(h.carrierB) || !h.b1.TalksTo(h.carrierB) {
		t.Fatal("not all three talk")
	}
	if rec := h.call("c1"); rec.OutsideFor != "" || !slices.Equal(legsFor(rec), []string{"bob"}) || rec.Legs[len(rec.Legs)-1].OutsideNumber != "+493023125099" {
		t.Errorf("the call counts for %q, its legs for %v: %+v", rec.OutsideFor, legsFor(rec), rec.Legs)
	}
	// Bob's longest outside call ends it for all
	h.advance(time.Hour)
	if n := len(h.liveCalls()); n != 0 {
		t.Errorf("%d calls after the longest outside call", n)
	}
	h.assertClean()

	// Bob talks outside already and may have one outside call at a time
	h.b1.Dial("03023125097")
	h.advance(time.Second)
	if err := h.eng.AddParty(ctx, "c2", "bob", "03023125099"); !errors.Is(err, ErrTransferRefused) {
		t.Errorf("a second outside party: %v", err)
	}
	if err := h.eng.AddParty(ctx, "c2", "bob", "03023125097"); !errors.Is(err, ErrTransferRefused) {
		t.Errorf("the same number a second time: %v", err)
	}
	if rec := h.call("c2"); rec.OutsideNumber != "+493023125097" {
		t.Errorf("the refusal changed the record: %+v", rec)
	}
	h.b1.HangUp()
	h.settle()
	h.assertClean()
}

// Nobody but the people on an emergency call changes it, and nobody is
// added to one; an emergency number is not added to a call either.
func TestAnEmergencyCallBelongsToItsParties(t *testing.T) {
	h := newRoutingHarness(t)
	h.b1.SetBehaviour(fake.Behaviour{AnswerAfter: time.Second})
	h.carrierA.SetNumber("112", fake.Behaviour{AnswerAfter: time.Second})
	ctx := context.Background()
	h.a1.Dial("202")
	h.advance(time.Second)
	if err := h.eng.AddParty(ctx, "c1", "alice", "112"); !errors.Is(err, ErrAddEmergency) {
		t.Errorf("adding an emergency number: %v", err)
	}
	if len(h.carrierA.Dials()) != 0 {
		t.Fatal("the emergency number was dialled")
	}
	h.a1.Hold()
	h.a1.Dial("112")
	h.advance(time.Second)
	for name, do := range map[string]func(opts ...ControlOption) error{
		"hold":     func(o ...ControlOption) error { return h.eng.Hold(ctx, "c2", "alice", o...) },
		"resume":   func(o ...ControlOption) error { return h.eng.Resume(ctx, "c2", "alice", o...) },
		"transfer": func(o ...ControlOption) error { return h.eng.Transfer(ctx, "c2", "alice", "202", o...) },
		"join":     func(o ...ControlOption) error { return h.eng.JoinCalls(ctx, "c1", "c2", "alice", o...) },
		"merge":    func(o ...ControlOption) error { return h.eng.Merge(ctx, "c1", "c2", "alice", o...) },
		"merge it": func(o ...ControlOption) error { return h.eng.Merge(ctx, "c2", "c1", "alice", o...) },
		"park":     func(o ...ControlOption) error { _, err := h.eng.Park(ctx, "c2", "alice", "", o...); return err },
		"dtmf":     func(o ...ControlOption) error { return h.eng.SendDTMF(ctx, "c2", "alice", "1", o...) },
		"end":      func(o ...ControlOption) error { return h.eng.HangUp(ctx, "c2", o...) },
	} {
		if err := do(ForAnother()); !errors.Is(err, ErrEmergencyCall) {
			t.Errorf("%s for alice by someone else: %v", name, err)
		}
	}
	if err := h.eng.AddParty(ctx, "c2", "alice", "202"); !errors.Is(err, ErrEmergencyCall) {
		t.Errorf("adding to an emergency call: %v", err)
	}
	if !h.a1.TalksTo(h.carrierA) {
		t.Fatal("alice lost the emergency call")
	}
	// Alice herself still merges it
	if err := h.eng.Merge(ctx, "c2", "c1", "alice"); err != nil {
		t.Errorf("alice merges her own calls: %v", err)
	}
	h.settle()
	if !h.b1.TalksTo(h.carrierA) {
		t.Error("bob is not in the call")
	}
	// and ends it
	if err := h.eng.HangUp(ctx, "c2"); err != nil {
		t.Errorf("alice ends the emergency call: %v", err)
	}
	h.settle()
	h.assertClean()
}

// Whoever brings a colleague into their call with the emergency service may
// leave: the two others stay connected, whichever call was joined to which,
// and the call goes on as an emergency call.
func TestTheEmergencyServiceStaysWithTheColleagueWhenTheCallerLeaves(t *testing.T) {
	for _, order := range [][2]string{{"c2", "c1"}, {"c1", "c2"}} {
		t.Run(order[0]+" with "+order[1], func(t *testing.T) {
			h := newRoutingHarness(t)
			h.b1.SetBehaviour(fake.Behaviour{AnswerAfter: time.Second})
			h.carrierA.SetNumber("112", fake.Behaviour{AnswerAfter: time.Second})
			h.a1.Dial("202")
			h.advance(2 * time.Second)
			h.a1.Hold()
			h.a1.Dial("112")
			h.advance(2 * time.Second)
			if err := h.eng.Merge(t.Context(), order[0], order[1], "alice"); err != nil {
				t.Fatal(err)
			}
			if order[0] == "c1" {
				// Her phone held that one, and takes it back as the web caller does
				h.a1.Resume()
			}
			h.settle()
			if !h.a1.TalksTo(h.carrierA) || !h.a1.TalksTo(h.b1) || !h.b1.TalksTo(h.carrierA) {
				t.Fatal("the three are not in one call")
			}
			h.a1.HangUp()
			h.advance(time.Minute)
			if !h.b1.TalksTo(h.carrierA) || h.b1.Calls() != 1 || h.carrierA.Calls() != 1 {
				t.Fatalf("after alice left: bob talks to the service %v, calls %d and %d", h.b1.TalksTo(h.carrierA), h.b1.Calls(), h.carrierA.Calls())
			}
			if calls, err := h.eng.Calls(t.Context()); err != nil || len(calls) != 1 || !calls[0].Emergency {
				t.Errorf("the call that is left: %+v %v", calls, err)
			}
			h.b1.HangUp()
			h.settle()
			h.assertClean()
		})
	}
}

// Carol acts for bob and may not listen in on his call: she cannot put
// herself on it, by her extension, her mobile or direct number however it is written,
// or a call of her own she merges with it. Others she adds (#2671).
func TestWhoMayNotListenInCannotJoinAColleaguesCall(t *testing.T) {
	ctx := context.Background()
	s := newThreeUsers(t, defaults(), fake.Behaviour{AnswerAfter: time.Second})
	s.talking()
	carol := []ControlOption{ForAnother(), NotListening("carol", "")}
	if err := s.eng.AddParty(ctx, "c1", "bob", "203", carol...); !errors.Is(err, ErrMayNotListen) {
		t.Errorf("carol adds herself: %v", err)
	}
	s.b1.Hold()
	s.c1.Dial("202")
	s.advance(2 * time.Second)
	for _, calls := range [][2]string{{"c1", "c2"}, {"c2", "c1"}} {
		if err := s.eng.Merge(ctx, calls[0], calls[1], "bob", carol...); !errors.Is(err, ErrMayNotListen) {
			t.Errorf("carol merges %s with %s: %v", calls[0], calls[1], err)
		}
	}
	if s.c1.TalksTo(s.a1) {
		t.Error("carol is on alice's call")
	}
	if err := s.eng.Merge(ctx, "c1", "c2", "bob"); err != nil {
		t.Errorf("bob merges them himself: %v", err)
	}
	s.a1.HangUp()
	s.b1.HangUp()
	s.settle()
	s.assertClean()

	h := newRoutingHarness(t, func(r *Routing) {
		r.DIDs["+493023125003"] = DID{Number: "+493023125003", TrunkID: "1", Destination: Ref{Kind: DestinationExtension, ID: "carol"}}
	})
	h.b1.SetBehaviour(fake.Behaviour{AnswerAfter: time.Second})
	h.a1.Dial("202")
	h.advance(time.Second)
	if err := h.eng.AddParty(ctx, "c1", "bob", "030 23125003", ForAnother(), NotListening("carol", "")); !errors.Is(err, ErrMayNotListen) {
		t.Errorf("carol adds her direct number: %v", err)
	}
	mobile := []ControlOption{ForAnother(), NotListening("carol", "030 23125-099")}
	if err := h.eng.AddParty(ctx, "c1", "bob", "+493023125099", mobile...); !errors.Is(err, ErrMayNotListen) || len(h.carrierA.Dials()) != 0 {
		t.Errorf("carol adds her mobile: %v", err)
	}
	if err := h.eng.AddParty(ctx, "c1", "bob", "03023125098", mobile...); err != nil {
		t.Errorf("carol adds someone else: %v", err)
	}
	h.a1.HangUp()
	h.settle()
	h.assertClean()
}

// Whoever may act for bob puts nobody on his call to a help line, and
// themselves neither (decision P86). Ending it stays possible.
func TestNobodyIsPutOnACallToAHelpLineBySomeoneElse(t *testing.T) {
	s := newHelpLineHarness(t, "DE")
	s.carrier.SetNumber("116123", fake.Behaviour{AnswerAfter: time.Second})
	ctx := context.Background()
	s.a1.Dial("202")
	s.advance(time.Second)
	s.b1.Hold()
	s.b1.Dial("116123")
	s.advance(2 * time.Second)
	for name, do := range map[string]func(opts ...ControlOption) error{
		"add":      func(o ...ControlOption) error { return s.eng.AddParty(ctx, "c2", "bob", "201", o...) },
		"transfer": func(o ...ControlOption) error { return s.eng.Transfer(ctx, "c2", "bob", "201", o...) },
		"join":     func(o ...ControlOption) error { return s.eng.JoinCalls(ctx, "c1", "c2", "bob", o...) },
		"merge":    func(o ...ControlOption) error { return s.eng.Merge(ctx, "c1", "c2", "bob", o...) },
		"park":     func(o ...ControlOption) error { _, err := s.eng.Park(ctx, "c2", "bob", "", o...); return err },
	} {
		if err := do(ForAnother()); !errors.Is(err, ErrNotPossibleForThisCall) {
			t.Errorf("%s for bob by someone else: %v", name, err)
		}
	}
	if !s.b1.TalksTo(s.carrier) {
		t.Fatal("bob lost the help line")
	}
	if err := s.eng.HangUp(ctx, "c2", ForAnother()); err != nil {
		t.Errorf("ending it: %v", err)
	}
	s.a1.HangUp()
	s.settle()
	s.assertClean()
}

// A recording that refuses the change keeps the call a call of two.
func TestAPartyARecordingRefusesDoesNotJoin(t *testing.T) {
	s := newThreeUsers(t, defaults(), fake.Behaviour{AnswerAfter: time.Second})
	s.talking()
	ctx := context.Background()
	if err := s.eng.WithCall(ctx, "c1", func(c *Call) error { c.Attach(refuseParties{}); return nil }); err != nil {
		t.Fatal(err)
	}
	if err := s.eng.AddParty(ctx, "c1", "bob", "203"); err != nil {
		t.Fatal(err)
	}
	s.advance(time.Second)
	if s.c1.TalksTo(s.a1) || s.c1.Calls() != 0 || !s.a1.TalksTo(s.b1) {
		t.Fatalf("carol joined, or alice and bob lost each other")
	}
	if a := s.adding(); a == nil || a.Reason != AddError {
		t.Errorf("the live call says %+v", a)
	}
	s.a1.HangUp()
	s.settle()
	s.assertClean()
}
