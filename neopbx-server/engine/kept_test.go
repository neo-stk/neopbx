package engine

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
)

// unreachable has Asterisk's check of a phone fail while its app is away.
func (s *twoUsers) unreachable(p *fake.Phone, device string) {
	p.SetOnline(false)
	s.ast.Tell(asterisk.ContactStatusChange{Endpoint: asterisk.Endpoint{Tech: "PJSIP", Resource: EndpointPrefix + device},
		Contact: asterisk.Contact{URI: "sip:" + EndpointPrefix + device + "@203.0.113.10:5060", Status: asterisk.ContactUnreachable}})
	s.settle()
}

func (s *twoUsers) keep(t *testing.T, kept map[string]time.Duration) {
	t.Helper()
	if err := s.eng.KeepDevices(context.Background(), kept); err != nil {
		t.Fatal(err)
	}
}

// A call to an app whose connection the SIP keeper holds over the server's
// restart waits for the app, also when Asterisk's check fell into that time and
// it refuses to dial the app (#3247).
func TestACallWaitsForAnAppThatIsNotBackFromTheRestart(t *testing.T) {
	s := newTwoUsers(t, fake.Behaviour{}, fake.Behaviour{})
	s.b2.SetOnline(false)
	s.unreachable(s.b1, "b1")
	s.keep(t, map[string]time.Duration{"b1": 28 * time.Second})
	s.a1.Dial("202")
	s.advance(10 * time.Second)
	if n := originates(s.harness, s.b1); n != 0 || s.a1.Hears() != "ringback" {
		t.Fatalf("%d dials, the caller hears %q", n, s.a1.Hears())
	}
	if startMove(t, s.harness, "b1") {
		t.Error("an app that is not back may move")
	}
	s.eng.DeviceBack("b1")
	s.eng.DeviceChecked("b1")
	s.settle()
	if n := originates(s.harness, s.b1); n != 0 {
		t.Fatal("the app was dialled before Asterisk reached it")
	}
	s.b1.SetOnline(true)
	s.settle()
	if !s.b1.Ringing() {
		t.Fatalf("the app does not ring once it is back: %v", s.ast.Actions())
	}
	s.b1.Answer()
	s.settle()
	if !s.a1.TalksTo(s.b1) {
		t.Fatal("the caller does not talk to the app")
	}
	s.a1.HangUp()
	s.settle()
	if !startMove(t, s.harness, "b1") {
		t.Error("an app that is back may not move")
	}
	s.advance(MoveWait)
	s.assertClean()
}

// An app that does not come back ends the call as an app that is not there,
// without a dial Asterisk would refuse: when the keeper gives it up, and five
// seconds after its socket came back without an answer to Asterisk.
func TestAnAppThatDoesNotComeBackEndsTheWait(t *testing.T) {
	for _, back := range []bool{false, true} {
		s := newTwoUsers(t, fake.Behaviour{}, fake.Behaviour{})
		s.b2.SetOnline(false)
		s.unreachable(s.b1, "b1")
		s.keep(t, map[string]time.Duration{"b1": 20 * time.Second})
		wait := 20 * time.Second
		if back {
			s.eng.DeviceBack("b1")
			s.eng.DeviceChecked("b1")
			wait = MoveWait
		}
		s.a1.Dial("202")
		s.advance(wait - time.Millisecond)
		if len(s.liveCalls()) != 1 {
			t.Fatalf("back %v: the call ended before the wait did", back)
		}
		s.advance(time.Millisecond)
		if rec := s.call("c1"); rec.Outcome != OutcomeUnavailable {
			t.Errorf("back %v: outcome %q", back, rec.Outcome)
		}
		s.a1.Dial("202")
		s.settle()
		if rec := s.call("c2"); rec.Outcome != OutcomeUnavailable {
			t.Errorf("back %v: the next call's outcome is %q at once", back, rec.Outcome)
		}
		if n := originates(s.harness, s.b1); n != 0 {
			t.Errorf("back %v: %d dials to an app out of reach", back, n)
		}
		s.assertClean()
	}
}

// The wait is part of the ring time: the caller's no-answer rule comes when it
// would have come.
func TestTheWaitForAnAppIsPartOfTheRingTime(t *testing.T) {
	s := newTwoUsers(t, fake.Behaviour{}, fake.Behaviour{})
	s.b2.SetOnline(false)
	s.unreachable(s.b1, "b1")
	s.keep(t, map[string]time.Duration{"b1": time.Minute})
	s.a1.Dial("202")
	s.advance(30 * time.Second)
	if rec := s.call("c1"); rec.Outcome != OutcomeNoAnswer {
		t.Errorf("outcome %q after the ring time", rec.Outcome)
	}
	s.b1.SetOnline(true)
	s.settle()
	if s.b1.Ringing() {
		t.Error("the app rings for a call that is over")
	}
	s.advance(30 * time.Second)
	s.assertClean()
}

// Whoever answers on another device ends the wait.
func TestAnAnswerElsewhereEndsTheWaitForAnApp(t *testing.T) {
	s := newTwoUsers(t, fake.Behaviour{}, fake.Behaviour{AnswerAfter: time.Second})
	s.unreachable(s.b1, "b1")
	s.keep(t, map[string]time.Duration{"b1": 20 * time.Second})
	s.a1.Dial("202")
	s.advance(time.Second)
	if !s.a1.TalksTo(s.b2) {
		t.Fatal("the caller does not talk to the phone that answered")
	}
	s.eng.DeviceChecked("b1")
	s.b1.SetOnline(true)
	s.settle()
	if s.b1.Ringing() {
		t.Error("the app rings for an answered call")
	}
	s.a1.HangUp()
	s.settle()
	s.assertClean()
}

// Right after the connect the server doesn't know yet whom Asterisk reaches: a
// call to a kept app waits for the list, one Asterisk calls reachable is dialled.
func TestACallBeforeTheListOfContactsWaitsForIt(t *testing.T) {
	h := newHarness(t, func(c *Config) { c.ListsContacts = true })
	s := &twoUsers{harness: h, alice: h.user("alice", "201", "Alice"), bob: h.user("bob", "202", "Bob")}
	s.a1 = h.device(s.alice, "a1", fake.Behaviour{})
	s.b1 = h.device(s.bob, "b1", fake.Behaviour{Unqualified: true})
	s.b2 = h.device(s.bob, "b2", fake.Behaviour{})
	h.settle()
	h.ast.Disconnect()
	h.ast.Reconnect()
	s.keep(t, map[string]time.Duration{"b1": 20 * time.Second, "b2": 20 * time.Second})
	s.a1.Dial("202")
	s.settle()
	if n := originates(h, s.b1); n != 0 || !s.b2.Ringing() {
		t.Fatalf("%d dials to the app, the one that is online rings: %v", n, s.b2.Ringing())
	}
	h.ast.Tell(asterisk.ContactsListed{Contacts: []asterisk.ListedContact{{Resource: "dev-b1", Key: "1", Status: asterisk.ContactNonQualified}}})
	h.settle()
	if !s.b1.Ringing() {
		t.Error("the app does not ring after the list came")
	}
	s.a1.HangUp()
	s.advance(20 * time.Second)
	s.assertClean()
}

// Asterisk does not list its contacts after a connect: a call to a kept app
// waits for the app all the same, one from before and a new one (#3377). A
// device that is online rings at once, and the wait ends with the ring time.
func TestACallWaitsForAnAppWithoutAListOfContacts(t *testing.T) {
	key := asterisk.ContactKey("sip:dev-b1@203.0.113.10:5060")
	unreached := asterisk.ContactsListed{Contacts: []asterisk.ListedContact{{Resource: "dev-b1", Key: key, Status: asterisk.ContactUnreachable}}}
	failed := asterisk.ContactsListed{Failed: true}
	start := func(t *testing.T, b2 bool) *twoUsers {
		h := newHarness(t, func(c *Config) { c.ListsContacts = true })
		s := &twoUsers{harness: h, alice: h.user("alice", "201", "Alice"), bob: h.user("bob", "202", "Bob")}
		s.a1, s.b1, s.b2 = h.device(s.alice, "a1", fake.Behaviour{}), h.device(s.bob, "b1", fake.Behaviour{}), h.device(s.bob, "b2", fake.Behaviour{})
		s.b2.SetOnline(b2)
		h.ast.Tell(unreached)
		s.unreachable(s.b1, "b1")
		s.keep(t, map[string]time.Duration{"b1": 28 * time.Second})
		return s
	}
	lose := func(s *twoUsers) {
		s.ast.Disconnect()
		s.settle()
		s.ast.Reconnect()
		s.advance(5 * time.Second)
		s.ast.Tell(failed)
		s.settle()
	}
	waits := func(t *testing.T, s *twoUsers) {
		t.Helper()
		if n, live := originates(s.harness, s.b1), s.liveCalls(); n != 0 || len(live) != 1 || live[0].State != CallRinging {
			t.Fatalf("%d dials to the app, live calls %+v", n, live)
		}
	}
	comesBack := func(t *testing.T, s *twoUsers) {
		t.Helper()
		s.advance(2 * time.Second)
		s.eng.DeviceBack("b1")
		s.eng.DeviceChecked("b1")
		s.settle()
		waits(t, s)
		s.b1.SetOnline(true)
		s.settle()
		if !s.b1.Ringing() {
			t.Fatalf("the app does not ring once it is back: %v", s.ast.Actions())
		}
		s.b1.Answer()
		s.settle()
		if !s.a1.TalksTo(s.b1) {
			t.Fatal("the caller does not talk to the app")
		}
		s.a1.HangUp()
		s.advance(30 * time.Second)
		s.assertClean()
	}
	t.Run("a call from before", func(t *testing.T) {
		s := start(t, false)
		s.a1.Dial("202")
		s.settle()
		lose(s)
		waits(t, s)
		comesBack(t, s)
	})
	t.Run("a new call", func(t *testing.T) {
		s := start(t, false)
		lose(s)
		s.a1.Dial("202")
		s.settle()
		waits(t, s)
		comesBack(t, s)
	})
	t.Run("the app is online by then", func(t *testing.T) {
		s := start(t, false)
		s.a1.Dial("202")
		s.settle()
		s.ast.Disconnect()
		s.settle()
		s.b1.SetOnline(true)
		s.ast.Reconnect()
		s.advance(5 * time.Second)
		s.ast.Tell(asterisk.ContactsListed{Failed: true, Contacts: []asterisk.ListedContact{{Resource: "dev-b1", Status: asterisk.ContactReachable}}})
		s.settle()
		if !s.b1.Ringing() {
			t.Error("the app does not ring although Asterisk calls it online")
		}
		s.a1.HangUp()
		s.advance(30 * time.Second)
		s.assertClean()
	})
	t.Run("the connection goes once more", func(t *testing.T) {
		s := start(t, false)
		s.a1.Dial("202")
		s.settle()
		lose(s)
		s.advance(2 * time.Second)
		s.ast.Disconnect()
		s.settle()
		s.ast.Reconnect()
		s.settle()
		waits(t, s) // for the list
		s.advance(5 * time.Second)
		s.ast.Tell(failed)
		s.settle()
		waits(t, s)
		comesBack(t, s)
	})
	t.Run("the list comes later", func(t *testing.T) {
		s := start(t, false)
		s.a1.Dial("202")
		s.settle()
		lose(s)
		s.ast.Tell(asterisk.ContactsListed{Contacts: []asterisk.ListedContact{{Resource: "dev-b1", Key: key, Status: asterisk.ContactNonQualified}}})
		s.settle()
		if originates(s.harness, s.b1) != 1 {
			t.Error("the app is not dialled although the list has it as not checked yet")
		}
		s.a1.HangUp()
		s.advance(30 * time.Second)
		s.assertClean()
	})
	t.Run("another device", func(t *testing.T) {
		s := start(t, true)
		lose(s)
		s.a1.Dial("202")
		s.settle()
		waits(t, s)
		if !s.b2.Ringing() {
			t.Error("the desk phone does not ring at once")
		}
		if err := s.eng.inLoop(context.Background(), func() error {
			c, dev := s.eng.calls["c1"], Device{ID: "b1", ExtensionID: s.bob.ID, Name: "b1"}
			if endpointState(c, dev); !c.Dialable(dev) {
				t.Error("a group would leave the app out")
			}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
		s.b2.Answer()
		s.settle()
		if !s.a1.TalksTo(s.b2) {
			t.Error("the caller does not talk to the desk phone")
		}
		s.a1.HangUp()
		s.advance(30 * time.Second)
		s.assertClean()
	})
	t.Run("the app stays away", func(t *testing.T) {
		s := start(t, false)
		lose(s)
		began := s.clk.Now()
		s.a1.Dial("202")
		s.settle()
		for s.call("c1").EndedAt.IsZero() && s.clk.Now().Sub(began) < time.Minute {
			s.advance(time.Second)
		}
		if took := s.clk.Now().Sub(began); took > 28*time.Second || s.call("c1").Outcome != OutcomeUnavailable {
			t.Errorf("the call ends after %v as %q", took, s.call("c1").Outcome)
		}
		if n := originates(s.harness, s.b1); n != 0 {
			t.Errorf("Asterisk was asked %d times to dial the app, which it refuses", n)
		}
		s.advance(30 * time.Second)
		s.assertClean()
	})
	t.Run("an emergency call", func(t *testing.T) {
		s := start(t, true)
		lose(s)
		s.a1.Dial("202")
		s.settle()
		err := s.eng.inLoop(context.Background(), func() error {
			c, dev := s.eng.calls["c1"], Device{ID: "b1", ExtensionID: s.bob.ID, Name: "b1"}
			c.becomeEmergency()
			endpointState(c, dev)
			if c.Dialable(dev) {
				t.Error("an emergency call would wait for the app")
			}
			_, err := c.Dial(dev, 30*time.Second)
			return err
		})
		if !errors.Is(err, ErrNotRegistered) {
			t.Errorf("the emergency call's dial ends with %v", err)
		}
		s.a1.HangUp()
		s.advance(30 * time.Second)
		s.assertClean()
	})
}

// An emergency call's dial never waits.
func TestAnEmergencyCallDoesNotWaitForAnApp(t *testing.T) {
	s := newTwoUsers(t, fake.Behaviour{}, fake.Behaviour{})
	carol := s.user("carol", "203", "Carol Example")
	c1 := s.device(carol, "c1", fake.Behaviour{})
	s.unreachable(c1, "c1")
	s.keep(t, map[string]time.Duration{"c1": 20 * time.Second})
	s.a1.Dial("202")
	s.settle()
	err := s.eng.inLoop(context.Background(), func() error {
		c, dev := s.eng.calls["c1"], Device{ID: "c1", ExtensionID: carol.ID, Name: "c1"}
		if !c.Dialable(dev) {
			t.Error("a group would leave the app out")
		}
		c.becomeEmergency()
		endpointState(c, dev)
		_, err := c.Dial(dev, 30*time.Second)
		return err
	})
	if !errors.Is(err, ErrNotRegistered) {
		t.Errorf("the emergency call's dial ends with %v", err)
	}
	s.a1.HangUp()
	s.advance(20 * time.Second)
	s.assertClean()
}

// A phone app that can be woken gets its push while the call waits: in the
// background it doesn't come back by itself.
func TestAPhoneAppIsWokenWhileTheCallWaits(t *testing.T) {
	h := newHarness(t, func(c *Config) { c.Wakeable = func(id string) bool { return id == "b1" } })
	s := &twoUsers{harness: h, alice: h.user("alice", "201", "Alice"), bob: h.user("bob", "202", "Bob")}
	s.a1 = h.device(s.alice, "a1", fake.Behaviour{})
	s.b1 = h.device(s.bob, "b1", fake.Behaviour{})
	s.unreachable(s.b1, "b1")
	s.keep(t, map[string]time.Duration{"b1": 20 * time.Second})
	s.a1.Dial("202")
	s.settle()
	if live := s.liveCalls(); len(live) != 1 || !slices.Equal(live[0].WakeDevices, []string{"b1"}) {
		t.Errorf("live calls %+v", live)
	}
	s.a1.HangUp()
	s.advance(20 * time.Second)
	s.assertClean()
}

// The server restarts again while a call waits for the only device: the caller
// goes to the destination once more and the call waits on (#3247).
func TestACallThatWaitsForAnAppGoesOnAfterAnotherRestart(t *testing.T) {
	unreached := asterisk.ContactsListed{Contacts: []asterisk.ListedContact{
		{Resource: "dev-b1", Key: asterisk.ContactKey("sip:dev-b1@203.0.113.10:5060"), Status: asterisk.ContactUnreachable}}}
	for _, back := range []bool{true, false} {
		h := newHarness(t, func(c *Config) { c.ListsContacts = true })
		s := &twoUsers{harness: h, alice: h.user("alice", "201", "Alice"), bob: h.user("bob", "202", "Bob")}
		s.a1, s.b1 = h.device(s.alice, "a1", fake.Behaviour{}), h.device(s.bob, "b1", fake.Behaviour{})
		h.ast.Tell(unreached)
		s.unreachable(s.b1, "b1")
		s.keep(t, map[string]time.Duration{"b1": 28 * time.Second})
		s.a1.Dial("202")
		s.advance(2 * time.Second)
		s.stopEngine()
		s.startEngine()
		s.ast.Disconnect()
		s.keep(t, map[string]time.Duration{"b1": 20 * time.Second})
		s.ast.Reconnect()
		h.ast.Tell(unreached)
		s.settle()
		s.advance(5 * time.Second)
		if live := s.liveCalls(); len(live) != 1 || live[0].State != CallRinging || s.a1.Calls() != 1 {
			t.Fatalf("back %v: live calls %+v, the caller has %d", back, live, s.a1.Calls())
		}
		want := OutcomeUnavailable
		if back {
			want = OutcomeAnswered
			s.eng.DeviceBack("b1")
			s.eng.DeviceChecked("b1")
			s.b1.SetOnline(true)
			s.settle()
			if !s.b1.Ringing() {
				t.Fatalf("the app does not ring: %v", s.ast.Actions())
			}
			s.b1.Answer()
			s.settle()
			if !s.a1.TalksTo(s.b1) {
				t.Fatal("the caller does not talk to the app")
			}
			s.a1.HangUp()
		}
		s.advance(20 * time.Second)
		if rec := s.call("c1"); rec.Outcome != want || rec.EndedAt.IsZero() {
			t.Errorf("back %v: record %+v", back, rec)
		}
		s.assertClean()
	}
}

// restartWaiting restarts the engine while a call waits for b1's app, with b2 on
// the line or not. route is the engine's, nil for its own, and change comes before
// the new start.
func restartWaiting(t *testing.T, b2 bool, route Route, change func(*harness)) *twoUsers {
	t.Helper()
	list := func(h *harness) {
		h.ast.Tell(asterisk.ContactsListed{Contacts: []asterisk.ListedContact{
			{Resource: "dev-b1", Key: asterisk.ContactKey("sip:dev-b1@203.0.113.10:5060"), Status: asterisk.ContactUnreachable}}})
	}
	h := newHarness(t, func(c *Config) { c.ListsContacts, c.Route = true, route })
	s := &twoUsers{harness: h, alice: h.user("alice", "201", "Alice"), bob: h.user("bob", "202", "Bob")}
	s.a1, s.b1, s.b2 = h.device(s.alice, "a1", fake.Behaviour{}), h.device(s.bob, "b1", fake.Behaviour{}), h.device(s.bob, "b2", fake.Behaviour{})
	s.b2.SetOnline(b2)
	list(h)
	s.unreachable(s.b1, "b1")
	s.keep(t, map[string]time.Duration{"b1": 28 * time.Second})
	s.a1.Dial("202")
	s.advance(2 * time.Second)
	s.stopEngine()
	change(h)
	s.startEngine()
	s.ast.Disconnect()
	s.keep(t, map[string]time.Duration{"b1": 20 * time.Second})
	s.ast.Reconnect()
	list(h)
	s.settle()
	s.advance(5 * time.Second)
	return s
}

// Beside a desk phone that rings on, the app that waited rings once it is back,
// for what is left of the ring time.
func TestAnAppBesideARingingPhoneRingsAfterAnotherRestart(t *testing.T) {
	s := restartWaiting(t, true, nil, func(*harness) {})
	if !s.b2.Ringing() {
		t.Fatal("the desk phone stopped ringing")
	}
	s.eng.DeviceBack("b1")
	s.eng.DeviceChecked("b1")
	s.b1.SetOnline(true)
	s.settle()
	if !s.b1.Ringing() {
		t.Fatalf("the app does not ring once it is back: %v", s.ast.Actions())
	}
	s.advance(23*time.Second - time.Millisecond)
	if !s.b1.Ringing() || !s.b2.Ringing() {
		t.Error("the ring time ended early")
	}
	s.advance(time.Millisecond)
	if rec := s.call("c1"); rec.Outcome != OutcomeNoAnswer || s.b1.Ringing() || s.b2.Ringing() {
		t.Errorf("after the ring time: outcome %q", rec.Outcome)
	}
	s.advance(20 * time.Second)
	s.assertClean()
}

// Somebody who declined while the server was down is not rung again: only a call
// that waited for an app goes on without a leg.
func TestADeclineWhileTheServerIsDownRingsNobodyAgain(t *testing.T) {
	s := newTwoUsers(t, fake.Behaviour{}, fake.Behaviour{})
	s.b2.SetOnline(false)
	s.settle()
	s.a1.Dial("202")
	s.settle()
	s.stopEngine()
	s.b1.HangUp()
	s.startEngine()
	s.ast.Disconnect()
	s.ast.Reconnect()
	s.settle()
	s.advance(5 * time.Second)
	if s.b1.Ringing() {
		t.Error("the phone rings again after the decline")
	}
	s.a1.HangUp()
	s.advance(time.Minute)
}

// When whose devices rang is gone after the restart, nobody is there: the call is
// not sent to its first destination once more.
func TestAWaitingCallWhoseExtensionIsGoneEndsAsUnavailable(t *testing.T) {
	menu := &enteredApp{}
	s := restartWaiting(t, true, func(_ *Call, dest Destination) Application {
		return statusRinger{NewRingExtension(dest.Extension, 30*time.Second)}
	}, func(h *harness) {
		h.cfg.Route = func(*Call, Destination) Application { return menu }
	})
	if rec := s.call("c1"); rec.Outcome != OutcomeUnavailable || menu.entered || s.b2.Ringing() {
		t.Errorf("outcome %q, the first destination was entered: %v, the desk phone rings: %v", rec.Outcome, menu.entered, s.b2.Ringing())
	}
	s.advance(20 * time.Second)
	s.assertClean()
}

// statusRinger stands in for another package's ringer (package forwarding), whose
// destination a new start resolves again.
type statusRinger struct{ *RingExtension }

// enteredApp is an application that rings nobody.
type enteredApp struct{ entered bool }

func (a *enteredApp) Name() string                      { return "menu" }
func (a *enteredApp) Enter(*Call)                       { a.entered = true }
func (a *enteredApp) Event(*Call, *Leg, asterisk.Event) {}
func (a *enteredApp) Timer(*Call, string)               {}
func (a *enteredApp) Leave(*Call)                       {}

// The link to Asterisk breaks while a call waits: the leg has no channel to ask
// about, and the call waits on.
func TestACallWaitsForAnAppOverALostConnection(t *testing.T) {
	h := newHarness(t, func(c *Config) { c.ListsContacts = true })
	s := &twoUsers{harness: h, alice: h.user("alice", "201", "Alice"), bob: h.user("bob", "202", "Bob")}
	s.a1, s.b1 = h.device(s.alice, "a1", fake.Behaviour{}), h.device(s.bob, "b1", fake.Behaviour{})
	unreached := asterisk.ContactsListed{Contacts: []asterisk.ListedContact{
		{Resource: "dev-b1", Key: asterisk.ContactKey("sip:dev-b1@203.0.113.10:5060"), Status: asterisk.ContactUnreachable}}}
	h.ast.Tell(unreached)
	s.unreachable(s.b1, "b1")
	s.keep(t, map[string]time.Duration{"b1": 20 * time.Second})
	s.a1.Dial("202")
	s.settle()
	s.ast.Disconnect()
	s.settle()
	s.ast.Reconnect()
	h.ast.Tell(unreached)
	s.advance(10 * time.Second)
	if live := s.liveCalls(); len(live) != 1 {
		t.Fatal("the call ended with the connection")
	}
	s.eng.DeviceChecked("b1")
	s.settle()
	if n := originates(s.harness, s.b1); n != 0 {
		t.Fatal("the app was dialled before Asterisk reached it")
	}
	s.b1.SetOnline(true)
	s.settle()
	if !s.b1.Ringing() {
		t.Fatal("the app does not ring once it is back")
	}
	s.a1.HangUp()
	s.advance(20 * time.Second)
	s.assertClean()
}

// Who hung up leaves the app free at once.
func TestACallThatEndedDoesNotKeepAnAppInACall(t *testing.T) {
	s := newTwoUsers(t, fake.Behaviour{}, fake.Behaviour{})
	s.unreachable(s.b1, "b1")
	s.keep(t, map[string]time.Duration{"b1": 20 * time.Second})
	s.a1.Dial("202")
	s.settle()
	inCall := func() bool {
		in, err := s.eng.DeviceInCall(context.Background(), "b1")
		if err != nil {
			t.Fatal(err)
		}
		return in
	}
	if !inCall() {
		t.Error("a waiting call does not count")
	}
	s.a1.HangUp()
	s.settle()
	if inCall() {
		t.Error("a call that ended counts")
	}
	s.advance(20 * time.Second)
	s.assertClean()
}

// An app that was back before the server asked the keeper is waited for as well,
// for five seconds from Asterisk's check; one Asterisk reaches needs no wait.
func TestAnAppThatIsBackBeforeTheKeeperWasAskedIsWaitedFor(t *testing.T) {
	s := newTwoUsers(t, fake.Behaviour{}, fake.Behaviour{})
	s.b2.SetOnline(false)
	s.unreachable(s.b1, "b1")
	s.eng.DeviceBack("b1")
	s.eng.DeviceBack("a1")
	s.settle()
	s.advance(4 * time.Second)
	s.eng.DeviceChecked("b1")
	s.a1.Dial("202")
	s.advance(4 * time.Second)
	if len(s.liveCalls()) != 1 {
		t.Fatal("the call did not wait")
	}
	s.b1.SetOnline(true)
	s.settle()
	if !s.b1.Ringing() {
		t.Fatal("the app does not ring")
	}
	s.a1.HangUp()
	s.settle()
	if !startMove(t, s.harness, "a1") {
		t.Error("an app Asterisk reaches is held as one that is not back")
	}
	s.advance(MoveWait)
	s.assertClean()
}

// The ring time still begins when a moving device's dial goes out, also when the
// wait for an app ended before.
func TestAnAppsWaitLeavesTheRingTimeOfAMovingDevice(t *testing.T) {
	s := newTwoUsers(t, fake.Behaviour{}, fake.Behaviour{})
	s.unreachable(s.b1, "b1")
	s.keep(t, map[string]time.Duration{"b1": time.Second})
	if !startMove(t, s.harness, "b2") {
		t.Fatal("an idle device may not move")
	}
	s.a1.Dial("202")
	s.advance(4 * time.Second)
	if err := s.eng.DeviceMoved(context.Background(), "b2"); err != nil {
		t.Fatal(err)
	}
	s.advance(30*time.Second - time.Millisecond)
	if !s.b2.Ringing() {
		t.Fatal("the ring time began with the app's end")
	}
	s.advance(time.Millisecond)
	if s.b2.Ringing() {
		t.Error("the device rings past its ring time")
	}
	s.assertClean()
}
