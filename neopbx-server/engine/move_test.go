package engine

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
)

// twoDevices is alice with one desk phone and bob with two devices.
type twoDevices struct {
	*harness
	alice, bob Extension
	a1, b1, b2 *fake.Phone
}

func newTwoDevices(t *testing.T) *twoDevices {
	t.Helper()
	h := newHarness(t)
	s := &twoDevices{harness: h}
	s.alice = h.user("alice", "201", "Alice Example")
	s.bob = h.user("bob", "202", "Bob Example")
	s.a1 = h.device(s.alice, "a1", fake.Behaviour{})
	s.b1 = h.device(s.bob, "b1", fake.Behaviour{})
	s.b2 = h.device(s.bob, "b2", fake.Behaviour{})
	return s
}

// talkingOn has alice call bob and bob answer on b1.
func (s *twoDevices) talkingOn() {
	s.t.Helper()
	s.a1.Dial("202")
	s.settle()
	if !s.b1.Ringing() || !s.b2.Ringing() {
		s.t.Fatal("bob's devices do not both ring")
	}
	s.b1.Answer()
	s.settle()
	if !s.a1.TalksTo(s.b1) {
		s.t.Fatal("alice and bob do not talk")
	}
}

func (s *twoDevices) move(req MoveRequest) (MoveState, error) {
	s.t.Helper()
	if req.CallID == "" {
		req.CallID = "c1"
	}
	st, err := s.eng.MoveCall(context.Background(), req)
	s.settle()
	return st, err
}

func (s *twoDevices) moves() []MoveState {
	var out []MoveState
	for _, ev := range s.sink.Events() {
		if ev.Type == LiveCallMove {
			out = append(out, *ev.Move)
		}
	}
	return out
}

func TestACallMovesToAnotherDeviceOfThePerson(t *testing.T) {
	s := newTwoDevices(t)
	s.talkingOn()
	s.advance(10 * time.Second)
	st, err := s.move(MoveRequest{ExtensionID: "bob", DeviceID: "b2"})
	if err != nil || st.State != MoveRinging || st.FromDeviceID != "b1" || st.ToDeviceID != "b2" {
		t.Fatalf("move %+v %v", st, err)
	}
	// b2 rings and shows the other party; alice and b1 talk on.
	if !s.b2.Ringing() || s.b2.ShownCaller().Number != "201" || s.b2.ShownCaller().Name != "Alice Example" {
		t.Fatalf("b2 rings %v and shows %+v", s.b2.Ringing(), s.b2.ShownCaller())
	}
	if _, take := s.b2.Variables()["PJSIP_HEADER(add,"+TakeHeader+")"]; take {
		t.Error("a move from the device in the call carries the take mark")
	}
	if !s.a1.TalksTo(s.b1) || s.a1.Hears() == "moh" {
		t.Fatal("the call does not go on while the new device rings")
	}
	s.advance(2 * time.Second)
	s.b2.Answer()
	s.settle()
	if !s.a1.TalksTo(s.b2) {
		t.Fatal("alice does not talk to b2")
	}
	if s.b1.Calls() != 0 {
		t.Fatal("b1 still has the call")
	}
	if got := s.moves(); len(got) != 2 || got[1].State != MoveDone || got[1].ToDeviceID != "b2" {
		t.Fatalf("move events %v", got)
	}
	calls := s.liveCalls()
	if len(calls) != 1 || len(calls[0].Parties) != 2 || calls[0].Parties[1].DeviceID != "b2" {
		t.Fatalf("live call %+v", calls)
	}
	s.advance(5 * time.Second)
	s.b2.HangUp()
	s.settle()
	rec := s.call("c1")
	if rec.Outcome != OutcomeAnswered || rec.EndedBy != EndedByCallee || rec.AnsweredBy.DeviceID != "b1" {
		t.Fatalf("record %+v", rec)
	}
	wantSegments(t, rec, "ring:bob:answered", "talk:bob:moved", "move:bob:moved", "talk:bob:answered")
	mv := rec.Segments[2]
	if mv.DeviceID != "b2" || mv.Detail != "b1" || !mv.StartedAt.Equal(start.Add(12*time.Second)) {
		t.Errorf("move segment %+v", mv)
	}
	if l := legOf(t, rec, "c1-1"); l.Result != LegMoved {
		t.Errorf("b1's leg %+v", l)
	}
	if l := legOf(t, rec, "c1-3"); l.Result != LegAnswered || l.Role != RoleMove || l.DeviceID != "b2" {
		t.Errorf("b2's move leg %+v", l)
	}
	if got := rec.TalkDuration(); got != 17*time.Second {
		t.Errorf("talk %v, want the whole call once", got)
	}
	s.assertClean()
}

// The caller moves too: the new device takes the caller's place, and the
// call ends as ended by the caller when it hangs up there.
func TestTheCallerMovesItsCall(t *testing.T) {
	s := newTwoDevices(t)
	s.b1.Dial("201")
	s.settle()
	s.a1.Answer()
	s.settle()
	if _, err := s.move(MoveRequest{ExtensionID: "bob", DeviceID: "b2"}); err != nil {
		t.Fatal(err)
	}
	s.b2.Answer()
	s.settle()
	if !s.a1.TalksTo(s.b2) || s.b1.Calls() != 0 {
		t.Fatal("the call did not move")
	}
	s.b2.HangUp()
	s.settle()
	if rec := s.call("c1"); rec.EndedBy != EndedByCaller || rec.Outcome != OutcomeAnswered {
		t.Fatalf("record %+v", rec)
	}
	s.assertClean()
}

// Every device that rings learns the call's id from the INVITE, so an app
// pairs the SIP call with its push wake and the API's call by id (#761, #902).
func TestEveryDeviceLegCarriesTheCallID(t *testing.T) {
	s := newTwoDevices(t)
	header := "PJSIP_HEADER(add," + CallHeader + ")"
	s.a1.Dial("202")
	s.settle()
	for _, d := range []*fake.Phone{s.b1, s.b2} {
		if got := d.Variables()[header]; got != "c1" {
			t.Fatalf("a device of bob rang with call id %q", got)
		}
	}
	s.b1.Answer()
	s.settle()
	if _, err := s.move(MoveRequest{ExtensionID: "bob", DeviceID: "b2"}); err != nil {
		t.Fatal(err)
	}
	if got := s.b2.Variables()[header]; got != "c1" {
		t.Fatalf("the moved call rang b2 with call id %q", got)
	}
}

// Take: the device that asks rings with the take mark, which the web
// caller answers by itself.
func TestTakeMarksTheDial(t *testing.T) {
	s := newTwoDevices(t)
	s.talkingOn()
	if _, err := s.move(MoveRequest{ExtensionID: "bob", DeviceID: "b2", Take: true}); err != nil {
		t.Fatal(err)
	}
	if got := s.b2.Variables()["PJSIP_HEADER(add,"+TakeHeader+")"]; got != "c1" {
		t.Fatalf("take mark %q", got)
	}
	s.b2.Answer()
	s.settle()
	if !s.a1.TalksTo(s.b2) {
		t.Fatal("the take did not happen")
	}
	if got := s.moves(); !got[0].Take || !got[1].Take {
		t.Errorf("move events %v", got)
	}
	s.a1.HangUp()
	s.assertClean()
}

// A move that is not answered, or declined, leaves the call where it was
// and says why.
func TestAFailedMoveLeavesTheCall(t *testing.T) {
	for _, c := range []struct {
		name   string
		act    func(s *twoDevices)
		reason string
	}{
		{"no answer", func(s *twoDevices) { s.advance(30 * time.Second) }, MoveNoAnswer},
		{"declined", func(s *twoDevices) { s.b2.HangUp(); s.settle() }, MoveDeclined},
		{"busy", func(s *twoDevices) { s.b2.SetBehaviour(fake.Behaviour{Busy: true}) }, MoveBusy},
	} {
		t.Run(c.name, func(t *testing.T) {
			s := newTwoDevices(t)
			s.talkingOn()
			if c.reason == MoveBusy {
				c.act(s)
			}
			if _, err := s.move(MoveRequest{ExtensionID: "bob", DeviceID: "b2"}); err != nil {
				t.Fatal(err)
			}
			if c.reason != MoveBusy {
				c.act(s)
			}
			s.settle()
			if !s.a1.TalksTo(s.b1) || s.b2.Calls() != 0 {
				t.Fatal("the call did not stay on b1")
			}
			got := s.moves()
			if last := got[len(got)-1]; last.State != MoveFailed || last.Reason != c.reason {
				t.Fatalf("move events %v", got)
			}
			if oc, _ := s.eng.OwnCalls(context.Background(), Person{{ExtensionID: "bob"}}); len(oc) != 1 || oc[0].DeviceID != "b1" || !oc[0].Movable || oc[0].Move != nil {
				t.Fatalf("own calls %+v", oc)
			}
			// A second try works.
			if _, err := s.move(MoveRequest{ExtensionID: "bob", DeviceID: "b2"}); c.reason != MoveBusy && err != nil {
				t.Fatalf("second move: %v", err)
			}
			s.a1.HangUp()
			s.settle()
			rec := s.call("c1")
			wantSegments(t, rec, "ring:bob:answered", "talk:bob:answered")
			s.assertClean()
		})
	}
}

// The call ends while the new device rings: it stops ringing.
func TestAMoveEndsWithTheCall(t *testing.T) {
	s := newTwoDevices(t)
	s.talkingOn()
	if _, err := s.move(MoveRequest{ExtensionID: "bob", DeviceID: "b2"}); err != nil {
		t.Fatal(err)
	}
	s.b1.HangUp()
	s.settle()
	if s.b2.Calls() != 0 || s.a1.Calls() != 0 {
		t.Fatal("something still rings or talks")
	}
	got := s.moves()
	if last := got[len(got)-1]; last.State != MoveFailed || last.Reason != MoveCallEnded {
		t.Fatalf("move events %v", got)
	}
	s.assertClean()
}

// Only a party's own extension moves its part; a ringing call, a device
// of someone else and a second move at once are refused.
func TestWhatCannotMove(t *testing.T) {
	s := newTwoDevices(t)
	s.a1.Dial("202")
	s.settle()
	if _, err := s.move(MoveRequest{ExtensionID: "bob", DeviceID: "b2"}); !errors.Is(err, ErrNotAnswered) {
		t.Fatalf("a ringing call: %v", err)
	}
	s.b1.Answer()
	s.settle()
	carol := s.user("carol", "203", "Carol")
	s.device(carol, "c9", fake.Behaviour{})
	for _, c := range []struct {
		req  MoveRequest
		want error
	}{
		{MoveRequest{ExtensionID: "carol", DeviceID: "c9"}, ErrNotParty},
		{MoveRequest{ExtensionID: "bob", DeviceID: "b1"}, ErrMoveSameDevice},
		{MoveRequest{ExtensionID: "bob", DeviceID: "c9"}, ErrDeviceNotMine},
		{MoveRequest{ExtensionID: "bob"}, ErrDeviceNotMine},
		{MoveRequest{CallID: "c9", ExtensionID: "bob", DeviceID: "b2"}, ErrCallNotFound},
	} {
		if _, err := s.move(c.req); !errors.Is(err, c.want) {
			t.Errorf("%+v: %v, want %v", c.req, err, c.want)
		}
	}
	if err := s.eng.Hold(context.Background(), "c1", "bob"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.move(MoveRequest{ExtensionID: "bob", DeviceID: "b2"}); !errors.Is(err, ErrMoveHeld) {
		t.Errorf("held from b1 through the API: %v", err)
	}
	if err := s.eng.Resume(context.Background(), "c1", "bob"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.move(MoveRequest{ExtensionID: "bob", DeviceID: "b2"}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.move(MoveRequest{ExtensionID: "bob", DeviceID: "b2"}); !errors.Is(err, ErrMoveInProgress) {
		t.Errorf("a second move at once: %v", err)
	}
	s.a1.HangUp()
	s.assertClean()
}

// The person held the call on the old phone: on the new device it is
// off hold, and the other party no longer hears music.
func TestAHeldCallMovesOffHold(t *testing.T) {
	s := newTwoDevices(t)
	s.talkingOn()
	s.b1.Hold()
	s.settle()
	if s.a1.Hears() != "moh" {
		t.Fatalf("alice hears %q while bob holds", s.a1.Hears())
	}
	if _, err := s.move(MoveRequest{ExtensionID: "bob", DeviceID: "b2"}); err != nil {
		t.Fatal(err)
	}
	s.b2.Answer()
	s.settle()
	if !s.a1.TalksTo(s.b2) || s.a1.Hears() == "moh" {
		t.Fatalf("alice hears %q after the move", s.a1.Hears())
	}
	s.a1.HangUp()
	s.assertClean()
}

// Declining on one device declines for all of them: the others stop as
// answered elsewhere, so they show no missed call.
func TestDecliningOnOneDeviceDeclinesOnAll(t *testing.T) {
	s := newTwoDevices(t)
	s.a1.Dial("202")
	s.settle()
	s.advance(3 * time.Second)
	s.b1.HangUp()
	s.settle()
	if s.b2.Ringing() || s.a1.Calls() != 0 {
		t.Fatal("b2 still rings or alice still waits")
	}
	if !s.ast.Did("hangup c1-2 answered_elsewhere") {
		t.Errorf("b2 did not stop as answered elsewhere: %v", s.ast.Actions())
	}
	rec := s.call("c1")
	if rec.Outcome != OutcomeBusy {
		t.Errorf("outcome %s", rec.Outcome)
	}
	if l := legOf(t, rec, "c1-1"); l.Result != LegRejected {
		t.Errorf("b1 %+v", l)
	}
	if l := legOf(t, rec, "c1-2"); l.Result != LegDeclinedElsewhere {
		t.Errorf("b2 %+v", l)
	}
	s.assertClean()
}

// Answering on one device stops the others as answered elsewhere.
func TestAnsweringOnOneDeviceStopsTheOthersAsAnsweredElsewhere(t *testing.T) {
	s := newTwoDevices(t)
	s.talkingOn()
	if !s.ast.Did("hangup c1-2 answered_elsewhere") {
		t.Errorf("b2 did not stop as answered elsewhere: %v", s.ast.Actions())
	}
	if l := legOf(t, s.call("c1"), "c1-2"); l.Result != LegAnsweredElsewhere {
		t.Errorf("b2 %+v", l)
	}
	s.a1.HangUp()
	s.assertClean()
}

// OwnCalls says where a person's calls are.
func TestOwnCallsNameTheDevice(t *testing.T) {
	s := newTwoDevices(t)
	s.a1.Dial("202")
	s.settle()
	oc, err := s.eng.OwnCalls(context.Background(), Person{{ExtensionID: "bob"}})
	if err != nil || len(oc) != 1 || oc[0].DeviceID != "" || len(oc[0].RingingDeviceIDs) != 2 || oc[0].Movable {
		t.Fatalf("while ringing %+v %v", oc, err)
	}
	if oc, _ := s.eng.OwnCalls(context.Background(), Person{{ExtensionID: "alice"}}); len(oc) != 1 || oc[0].DeviceID != "a1" || oc[0].Movable {
		t.Fatalf("the caller's own ringing call %+v", oc)
	}
	s.b1.Answer()
	s.settle()
	oc, _ = s.eng.OwnCalls(context.Background(), Person{{ExtensionID: "bob"}})
	if len(oc) != 1 || oc[0].DeviceID != "b1" || !oc[0].Movable || oc[0].Call.ID != "c1" {
		t.Fatalf("talking %+v", oc)
	}
	if _, err := s.move(MoveRequest{ExtensionID: "bob", DeviceID: "b2"}); err != nil {
		t.Fatal(err)
	}
	oc, _ = s.eng.OwnCalls(context.Background(), Person{{ExtensionID: "bob"}})
	if len(oc) != 1 || oc[0].Movable || oc[0].Move == nil || oc[0].Move.ToDeviceID != "b2" {
		t.Fatalf("moving %+v", oc)
	}
	if oc, _ := s.eng.OwnCalls(context.Background(), Person{{ExtensionID: "carol"}}); len(oc) != 0 {
		t.Fatalf("someone else's %+v", oc)
	}
	s.a1.HangUp()
	s.assertClean()
}

// A device's own call carries the Call-ID of the INVITE it sent, so the
// phone app finds its call among the person's (#761); the calls the server
// rang name themselves in X-NeoPBX-Call and carry none.
func TestOwnCallsCarryTheCallIDOfTheDevicesInvite(t *testing.T) {
	s := newTwoDevices(t)
	ch := s.a1.Dial("202")
	s.settle()
	want := fake.SIPCallID(ch)
	if oc, _ := s.eng.OwnCalls(context.Background(), Person{{ExtensionID: "alice"}}); len(oc) != 1 || oc[0].SIPCallID != want {
		t.Fatalf("the caller's ringing call %+v, want %q", oc, want)
	}
	if oc, _ := s.eng.OwnCalls(context.Background(), Person{{ExtensionID: "bob"}}); len(oc) != 1 || oc[0].SIPCallID != "" {
		t.Fatalf("the call that rings %+v", oc)
	}
	s.b1.Answer()
	s.settle()
	if oc, _ := s.eng.OwnCalls(context.Background(), Person{{ExtensionID: "alice"}}); len(oc) != 1 || oc[0].DeviceID != "a1" || oc[0].SIPCallID != want {
		t.Fatalf("the caller's call when answered %+v", oc)
	}
	if oc, _ := s.eng.OwnCalls(context.Background(), Person{{ExtensionID: "bob"}}); len(oc) != 1 || oc[0].DeviceID != "b1" || oc[0].SIPCallID != "" {
		t.Fatalf("the answered call %+v", oc)
	}
	s.a1.HangUp()
	s.assertClean()
}

// While an emergency call rings, the caller's own call says that it is one,
// with the Call-ID of its INVITE: the phone app then never ends it, also when
// it did not know the number as one, as with an outside line before it (#3167).
func TestOwnCallsSayWhichRingingCallIsAnEmergencyCall(t *testing.T) {
	for _, number := range []string{"112", "0112"} {
		h := newRoutingHarness(t)
		h.carrierA.SetNumber("112", fake.Behaviour{AnswerAfter: time.Minute})
		ch := h.a1.Dial(number)
		h.settle()
		h.advance(time.Second)
		oc, err := h.eng.OwnCalls(context.Background(), Person{{ExtensionID: "alice"}})
		if err != nil || len(oc) != 1 || oc[0].Call.State != CallRinging {
			t.Fatalf("%s: the caller's calls %+v, %v", number, oc, err)
		}
		if !oc[0].Call.Emergency || oc[0].SIPCallID != fake.SIPCallID(ch) {
			t.Errorf("%s: emergency %v, Call-ID %q, want %q", number, oc[0].Call.Emergency, oc[0].SIPCallID, fake.SIPCallID(ch))
		}
		h.a1.HangUp()
		h.assertClean()
	}
}

// A call from outside moves from a desk phone to another device, and an
// outside call moves to the person's mobile through their outbound rules;
// an emergency number is refused.
func TestTrunkCallsMove(t *testing.T) {
	h := newRoutingHarness(t)
	h.carrierA.CallIn("03023125001", asterisk.Party{Number: "04066969123", Name: "Hamburg"}, nil)
	h.settle()
	h.a1.Answer()
	h.settle()
	if !h.a1.TalksTo(h.carrierA) {
		t.Fatal("the inbound call is not up")
	}
	if _, err := h.eng.MoveCall(context.Background(), MoveRequest{CallID: "c1", ExtensionID: "alice", DeviceID: "a2"}); err != nil {
		t.Fatal(err)
	}
	h.settle()
	if got := h.a2.ShownCaller(); got.Number != "04066969123" {
		t.Errorf("a2 shows %+v", got)
	}
	h.a2.Answer()
	h.settle()
	if !h.a2.TalksTo(h.carrierA) || h.a1.Calls() != 0 {
		t.Fatal("the inbound call did not move")
	}
	// Now to the mobile, through carrier A.
	for _, bad := range []string{"+49112"} {
		_, err := h.eng.MoveCall(context.Background(), MoveRequest{CallID: "c1", ExtensionID: "alice", Number: bad})
		var refused *MoveRefused
		if !errors.As(err, &refused) || refused.Reason != "emergency" {
			t.Errorf("move to %s: %v", bad, err)
		}
	}
	h.carrierA.SetNumber("+4917604069099", fake.Behaviour{})
	if _, err := h.eng.MoveCall(context.Background(), MoveRequest{CallID: "c1", ExtensionID: "alice", Number: "+4917604069099"}); err != nil {
		t.Fatal(err)
	}
	h.settle()
	dials := h.carrierA.Dials()
	if len(dials) != 1 || dials[0].Number != "+4917604069099" {
		t.Fatalf("dials %+v", dials)
	}
	// The call holds two legs on carrier A now, the caller's and the
	// mobile's, and each takes a channel there (#1236).
	if st, _ := h.eng.TrunkStates(context.Background()); st["1"].Calls != 2 {
		t.Errorf("the call counts %d times on its trunk, want 2", st["1"].Calls)
	}
	h.carrierA.Answer()
	h.settle()
	if h.a2.Calls() != 0 {
		t.Fatal("a2 still has the call")
	}
	if st, _ := h.eng.TrunkStates(context.Background()); st["1"].Calls != 2 {
		t.Errorf("after the move the call counts %d times on its trunk, want 2", st["1"].Calls)
	}
	rec := h.call("c1")
	if n := len(rec.Segments); rec.Segments[n-2].Kind != SegmentMove || rec.Segments[n-2].TrunkID != "1" {
		t.Errorf("segments %+v", rec.Segments)
	}
	h.carrierA.HangUp()
	h.settle()
	h.assertClean()
}

// The mobile must press 1 when the person asked for it; a mailbox that
// answers does not take the call.
func TestTheMobileConfirmsTheMove(t *testing.T) {
	h := newRoutingHarness(t)
	h.a1.Dial("202")
	h.settle()
	h.b1.Answer()
	h.settle()
	h.carrierA.SetNumber("+4917604069099", fake.Behaviour{AnswerAfter: time.Second})
	if _, err := h.eng.MoveCall(context.Background(), MoveRequest{CallID: "c1", ExtensionID: "alice", Number: "+4917604069099", Confirm: true}); err != nil {
		t.Fatal(err)
	}
	h.advance(time.Second)
	if h.a1.Calls() != 1 || !h.a1.TalksTo(h.b1) {
		t.Fatal("the call moved before the mobile pressed 1")
	}
	h.advance(confirmTimeout)
	if h.a1.Calls() != 1 || !h.a1.TalksTo(h.b1) {
		t.Fatal("the call did not stay after no 1")
	}
	// Again, and press 1.
	if _, err := h.eng.MoveCall(context.Background(), MoveRequest{CallID: "c1", ExtensionID: "alice", Number: "+4917604069099", Confirm: true}); err != nil {
		t.Fatal(err)
	}
	h.advance(time.Second)
	h.carrierA.SendDTMF("1")
	h.settle()
	if h.a1.Calls() != 0 || !h.b1.TalksTo(h.carrierA) {
		t.Fatal("the call did not move after 1")
	}
	h.b1.HangUp()
	h.settle()
	h.assertClean()
}

// A participant of a conference room moves to another device and stays
// in the room, muted as before.
func TestAConferenceParticipantMoves(t *testing.T) {
	w := newConfWorld(t, openRoom(), [2]string{}, false)
	a2 := w.device(w.alice, "a2", fake.Behaviour{})
	w.a1.Dial("800")
	w.settle()
	w.b1.Dial("800")
	w.settle()
	w.a1.SendDTMF("1") // alice mutes herself
	w.settle()
	if _, err := w.eng.MoveCall(context.Background(), MoveRequest{CallID: "c1", ExtensionID: "alice", DeviceID: "a2"}); err != nil {
		t.Fatal(err)
	}
	w.settle()
	if got := a2.ShownCaller(); got.Name != "Weekly call" {
		t.Errorf("a2 shows %+v", got)
	}
	a2.Answer()
	w.settle()
	if w.a1.Calls() != 0 {
		t.Fatal("a1 still in the room")
	}
	if a2.Muted() != asterisk.DirectionIn {
		t.Errorf("a2 muted %q, want in", a2.Muted())
	}
	s := w.room("r1")
	if m, ok := member(s, "201"); !ok || m.Party.DeviceID != "a2" || !m.Muted || len(s.Members) != 2 {
		t.Fatalf("room %+v", s)
	}
	w.a1.SendDTMF("1")
	a2.SendDTMF("1") // unmute on the new device
	w.settle()
	if a2.Muted() != "" {
		t.Errorf("a2 still muted")
	}
	a2.HangUp()
	w.b1.HangUp()
	w.settle()
	rec := w.call("c1")
	wantSegments(t, rec, "conference_room:alice:moved", "move:alice:moved", "conference_room:alice:left")
	w.assertClean()
}
