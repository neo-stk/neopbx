package engine

import (
	"reflect"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
)

// Phones such as baresip, Linphone and most desk phones name the target of
// an attended transfer in Refer-To as well as in Replaces, and Asterisk
// then reports the number as the transfer's destination. Replaces decides:
// the two calls are joined, whatever form the number has, and nobody rings
// a second time.
func TestAttendedTransferWhoseReferToNamesTheTarget(t *testing.T) {
	for _, dest := range []string{
		"203",           // the consultation call's To
		"+493023125203", // E.164
		"0203",          // with a prefix for an outside line
		"201",           // another number altogether: Replaces still decides
	} {
		t.Run(dest, func(t *testing.T) {
			s := newThreeUsers(t, defaults(), noAnswer())
			s.consulting()
			s.advance(5 * time.Second)
			if !s.b1.ReferReplacing(fake.Replaces{Destination: dest}) {
				t.Fatal("no calls to transfer")
			}
			s.settle()
			if got := s.b1.TransferStates(); !reflect.DeepEqual(got, []asterisk.TransferState{asterisk.TransferAnswered}) {
				t.Errorf("bob's phone was told %v", got)
			}
			s.advance(replacedLegGrace)
			if s.b1.Calls() != 0 {
				t.Errorf("bob still has %d calls", s.b1.Calls())
			}
			if !s.a1.TalksTo(s.c1) || s.a1.Hears() == "moh" {
				t.Fatalf("alice and carol do not talk: alice hears %s", s.a1.Hears())
			}
			if s.c1.Calls() != 1 || s.c1.Ringing() || s.a1.Calls() != 1 {
				t.Errorf("carol has %d calls (ringing %v), alice %d: someone rang twice", s.c1.Calls(), s.c1.Ringing(), s.a1.Calls())
			}
			if live := s.liveCalls(); len(live) != 1 || live[0].ID != "c1" {
				t.Errorf("live calls %+v", live)
			}
			s.advance(10 * time.Second)
			s.a1.HangUp()
			s.settle()
			wantSegments(t, s.call("c1"), "ring:bob:answered", "talk:bob:held", "hold:bob:transferred", "talk:carol:answered")
			if consult := s.call("c2"); consult.Outcome != OutcomeAnswered || legOf(t, consult, "c2-1").Result != LegTransferred {
				t.Errorf("consultation call %+v", consult)
			}
			s.assertClean()
		})
	}
}

// A REFER whose Replaces the engine cannot join is refused. It is not
// carried out as a blind transfer to the number in Refer-To: the phone
// keeps both its calls and nobody rings.
func TestAReplacesTheEngineCannotJoinIsRefused(t *testing.T) {
	cases := []struct {
		name string
		// replaces returns what bob's REFER names once the calls are set
		// up.
		replaces func(s *threeUsers) fake.Replaces
	}{
		{"a dialog Asterisk does not know", func(*threeUsers) fake.Replaces {
			return fake.Replaces{Destination: "203", Unknown: true}
		}},
		{"a call of another extension", func(s *threeUsers) fake.Replaces {
			// Carol's own leg of the consultation call.
			return fake.Replaces{Destination: "203", Channel: s.call("c2").Legs[1].Channel}
		}},
		{"a call of another company", func(s *threeUsers) fake.Replaces {
			// Dave of another department calls erin; bob names dave's
			// leg.
			dave := s.user("dave", "204", "Dave Example")
			dave.DepartmentID = "d2"
			s.dir.AddExtension(dave)
			erin := s.user("erin", "205", "Erin Example")
			erin.DepartmentID = "d2"
			s.dir.AddExtension(erin)
			d1 := s.device(dave, "d1", fake.Behaviour{})
			s.device(erin, "e1", fake.Behaviour{AnswerAfter: time.Second})
			d1.Dial("205")
			s.advance(time.Second)
			return fake.Replaces{Destination: "205", Channel: s.call("c3").Legs[0].Channel}
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s := newThreeUsers(t, defaults(), noAnswer())
			s.consulting()
			r := tc.replaces(s)
			before := len(s.liveCalls())
			if !s.b1.ReferReplacing(r) {
				t.Fatal("no calls to transfer")
			}
			s.settle()
			if got := s.b1.TransferStates(); !reflect.DeepEqual(got, []asterisk.TransferState{asterisk.TransferDeclined}) {
				t.Errorf("bob's phone was told %v", got)
			}
			if s.b1.Calls() != 2 || !s.b1.TalksTo(s.c1) || s.a1.Hears() != "moh" {
				t.Errorf("bob has %d calls, talks to carol %v; alice hears %s", s.b1.Calls(), s.b1.TalksTo(s.c1), s.a1.Hears())
			}
			if s.c1.Calls() != 1 || s.c1.Ringing() {
				t.Errorf("carol has %d calls, ringing %v", s.c1.Calls(), s.c1.Ringing())
			}
			if live := s.liveCalls(); len(live) != before {
				t.Errorf("%d live calls, want the %d there were: %+v", len(live), before, live)
			}
			for _, c := range s.liveCalls() {
				if len(c.Ringing) != 0 || c.State != CallTalking {
					t.Errorf("call %s is %s, ringing %v", c.ID, c.State, c.Ringing)
				}
			}
			s.a1.HangUp()
			s.c1.HangUp()
			for _, c := range s.liveCalls() {
				if c.ID == "c3" {
					s.ast.Phone(EndpointPrefix + "d1").HangUp()
				}
			}
			s.settle()
			s.assertClean()
		})
	}
}

// Replaces may name a consultation call that still rings (an early
// dialog). The first call then goes to the number it rings, as when the
// two are joined through the API: the ringing call ends first, so the
// target rings once.
func TestAttendedTransferToACallThatStillRings(t *testing.T) {
	for _, dest := range []string{"", "203"} {
		t.Run("refer-to "+dest, func(t *testing.T) {
			s := newThreeUsers(t, defaults(), noAnswer())
			s.talking()
			s.b1.Hold()
			s.b1.Dial("203")
			s.settle()
			if !s.c1.Ringing() {
				t.Fatal("carol does not ring")
			}
			if !s.b1.ReferReplacing(fake.Replaces{Destination: dest}) {
				t.Fatal("no calls to transfer")
			}
			s.settle()
			if got := s.b1.TransferStates(); !reflect.DeepEqual(got, []asterisk.TransferState{asterisk.TransferAnswered}) {
				t.Errorf("bob's phone was told %v", got)
			}
			s.advance(replacedLegGrace)
			if s.b1.Calls() != 0 {
				t.Errorf("bob still has %d calls", s.b1.Calls())
			}
			if s.c1.Calls() != 1 || !s.c1.Ringing() || s.c1.ShownCaller().Number != "201" || s.a1.Hears() != "moh" {
				t.Fatalf("carol has %d calls, rings %v showing %+v; alice hears %s",
					s.c1.Calls(), s.c1.Ringing(), s.c1.ShownCaller(), s.a1.Hears())
			}
			s.c1.Answer()
			s.settle()
			if !s.a1.TalksTo(s.c1) {
				t.Fatal("alice and carol do not talk")
			}
			if rec := s.call("c2"); rec.Outcome != OutcomeCancelled || rec.Legs[0].Result != LegTransferred {
				t.Errorf("the ringing call %+v", rec)
			}
			s.a1.HangUp()
			s.settle()
			wantSegments(t, s.call("c1"), "ring:bob:answered", "talk:bob:held", "hold:bob:transferred", "ring:carol:answered", "talk:carol:answered")
			s.assertClean()
		})
	}
}

// A transfer to a ringing consultation call follows the transferring
// extension's rights, and a refused one keeps both calls: the consultation
// call goes on ringing.
func TestAttendedTransferToARingingCallTheExtensionMayNoLongerReach(t *testing.T) {
	for _, dest := range []string{"", "03023125099"} {
		t.Run("refer-to "+dest, func(t *testing.T) {
			h := newRoutingHarness(t)
			h.carrierA.SetNumber("+493023125099", fake.Behaviour{})
			h.b1.SetBehaviour(fake.Behaviour{AnswerAfter: time.Second})
			h.a1.Dial("202")
			h.advance(time.Second)
			if !h.a1.TalksTo(h.b1) {
				t.Fatal("alice and bob do not talk")
			}
			h.b1.Hold()
			h.b1.Dial("03023125099")
			h.settle()
			if dials := h.carrierA.Dials(); len(dials) != 1 {
				t.Fatalf("dials %+v", dials)
			}
			barred := h.bob
			barred.OutboundCalls = OutboundInternal
			h.dir.AddExtension(barred)
			if !h.b1.ReferReplacing(fake.Replaces{Destination: dest}) {
				t.Fatal("no calls to transfer")
			}
			h.settle()
			if got := h.b1.TransferStates(); !reflect.DeepEqual(got, []asterisk.TransferState{asterisk.TransferDeclined}) {
				t.Errorf("bob's phone was told %v", got)
			}
			if h.b1.Calls() != 2 {
				t.Errorf("bob has %d calls, want both", h.b1.Calls())
			}
			live := h.liveCalls()
			if len(live) != 2 || live[1].ID != "c2" || live[1].State != CallRinging {
				t.Fatalf("live calls %+v", live)
			}
			if dials := h.carrierA.Dials(); len(dials) != 1 {
				t.Errorf("the outside number was dialled again: %+v", dials)
			}
			h.a1.HangUp()
			h.b1.HangUp()
			h.settle()
			if rec := h.call("c2"); rec.Outcome == OutcomeAnswered || legOf(t, rec, rec.Legs[0].Channel).Result == LegTransferred {
				t.Errorf("consultation call %+v", rec)
			}
			h.assertClean()
		})
	}
}
