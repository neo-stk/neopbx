package engine

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
)

// pageGoes has the page of bob's device b1 go with its calls.
func (s *twoDevices) pageGoes() int {
	s.t.Helper()
	n, err := s.eng.HoldLost(context.Background(), "b1")
	if err != nil {
		s.t.Fatal(err)
	}
	s.settle()
	return n
}

// music reports whether somebody in a bridge hears music now.
func (h *harness) music() bool {
	on := false
	for _, a := range h.ast.Actions() {
		if strings.HasPrefix(a, "bridge-moh ") {
			on = true
		}
		if strings.HasPrefix(a, "bridge-stop-moh ") {
			on = false
		}
	}
	return on
}

func back(call string) MoveRequest {
	return MoveRequest{CallID: call, ExtensionID: "bob", DeviceID: "b1", Take: true, Back: true}
}

// A call whose page was loaded anew waits on hold, and goes on with the page that
// comes back to it: the same call, on the same device.
func TestACallComesBackToThePageThatWasLoadedAnew(t *testing.T) {
	s := newTwoDevices(t)
	s.talkingOn()
	if n := s.pageGoes(); n != 1 || !s.music() {
		t.Fatalf("%d calls wait, music %v", n, s.music())
	}
	if s.pageGoes() != 0 {
		t.Error("it waits a second time")
	}
	if _, err := s.move(MoveRequest{ExtensionID: "bob", DeviceID: "b1", Take: true}); !errors.Is(err, ErrMoveSameDevice) {
		t.Errorf("without saying that the page went: %v", err)
	}
	st, err := s.move(back("c1"))
	if err != nil || st.State != MoveRinging || st.FromDeviceID != "b1" || st.ToDeviceID != "b1" {
		t.Fatalf("%+v, %v", st, err)
	}
	if !s.b1.Ringing() || s.b2.Ringing() {
		t.Fatal("not only the device itself rings")
	}
	s.b1.Answer()
	s.settle()
	if s.music() || !s.a1.TalksTo(s.b1) || s.b1.Calls() != 1 {
		t.Errorf("music %v, they talk %v, %d calls on the device", s.music(), s.a1.TalksTo(s.b1), s.b1.Calls())
	}
	s.advance(2 * comeBackFor)
	if !s.a1.TalksTo(s.b1) {
		t.Error("the call ended although its person is back")
	}
	s.b1.HangUp()
	s.settle()
	if rec := s.call("c1"); rec.Outcome != OutcomeAnswered {
		t.Errorf("record %+v", rec)
	}
	s.assertClean()
}

// A page whose going the server did not hear of, as with Firefox, takes its call
// back too. The others hear music only when it takes longer than a moment.
func TestAQuickPageIsBackWithoutMusic(t *testing.T) {
	for wait, want := range map[time.Duration]bool{time.Second: false, 3 * time.Second: true} {
		s := newTwoDevices(t)
		s.talkingOn()
		if _, err := s.move(back("c1")); err != nil {
			t.Fatal(err)
		}
		s.advance(wait)
		if s.music() != want {
			t.Errorf("after %v music is %v", wait, s.music())
		}
		s.b1.Answer()
		s.settle()
		if s.music() || !s.a1.TalksTo(s.b1) {
			t.Errorf("after %v: music %v, they talk %v", wait, s.music(), s.a1.TalksTo(s.b1))
		}
	}
}

// Whoever had the other side on hold as their page went comes back too, also when
// the server did not hear of its going. The hold ends with that.
func TestACallThePersonHeldComesBack(t *testing.T) {
	holds := map[string]func(s *twoDevices) error{
		"in the page": func(s *twoDevices) error { s.b1.Hold(); return nil },
		"through the server": func(s *twoDevices) error {
			return s.eng.Hold(t.Context(), "c1", "bob")
		},
	}
	for how, hold := range holds {
		for _, heard := range []bool{true, false} {
			s := newTwoDevices(t)
			s.talkingOn()
			if err := hold(s); err != nil {
				t.Fatal(err)
			}
			s.settle()
			if h := s.a1.Hears(); h != "moh" {
				t.Fatalf("%s: alice hears %q", how, h)
			}
			if heard {
				s.pageGoes()
			}
			if _, err := s.move(back("c1")); err != nil {
				t.Errorf("%s, heard %v: %v", how, heard, err)
				continue
			}
			s.b1.Answer()
			s.settle()
			if !s.a1.TalksTo(s.b1) || s.a1.Hears() == "moh" {
				t.Errorf("%s, heard %v: they talk %v, alice hears %q", how, heard, s.a1.TalksTo(s.b1), s.a1.Hears())
			}
			s.b1.HangUp()
			s.settle()
			s.assertClean()
		}
	}
}

// Nobody stays connected to a page that does not come back.
func TestACallEndsWhenNobodyComesBack(t *testing.T) {
	t.Run("nobody asks", func(t *testing.T) {
		s := newTwoDevices(t)
		s.talkingOn()
		s.pageGoes()
		s.advance(comeBackFor - time.Second)
		if s.a1.Calls() != 1 {
			t.Fatal("it ended too soon")
		}
		s.advance(2 * time.Second)
		if s.a1.Calls() != 0 {
			t.Error("alice is still on hold")
		}
		s.assertClean()
	})
	t.Run("nobody answers", func(t *testing.T) {
		s := newTwoDevices(t)
		s.talkingOn()
		if _, err := s.move(back("c1")); err != nil {
			t.Fatal(err)
		}
		s.advance(comeBackRing + time.Second)
		if s.a1.Calls() != 0 {
			t.Error("alice is still on hold")
		}
		s.assertClean()
	})
}

// A page that cannot answer at once, as without a microphone, may ask again. The
// call waits for it on hold, and not longer than for any other page.
func TestAPageThatCouldNotAnswerAsksAgain(t *testing.T) {
	for _, heard := range []bool{true, false} {
		for _, again := range []bool{true, false} {
			s := newTwoDevices(t)
			s.talkingOn()
			if heard {
				s.pageGoes()
			}
			if _, err := s.move(back("c1")); err != nil {
				t.Fatal(err)
			}
			if !s.b1.Refuse(asterisk.CauseNoAnswer) {
				t.Fatal("the page does not ring")
			}
			s.settle()
			if s.a1.Calls() != 1 || !s.music() {
				t.Fatalf("heard %v: %d calls, music %v", heard, s.a1.Calls(), s.music())
			}
			if !again {
				s.advance(comeBackFor + time.Second)
				if s.a1.Calls() != 0 {
					t.Errorf("heard %v: alice is still on hold", heard)
				}
				s.assertClean()
				continue
			}
			s.advance(comeBackFor / 2)
			if _, err := s.move(back("c1")); err != nil {
				t.Fatal(err)
			}
			s.b1.Answer()
			s.settle()
			s.advance(2 * comeBackFor)
			if s.music() || !s.a1.TalksTo(s.b1) {
				t.Errorf("heard %v: music %v, they talk %v", heard, s.music(), s.a1.TalksTo(s.b1))
			}
		}
	}
}

// A person who declines the call that comes back ends it.
func TestACallThatIsDeclinedAsItComesBackEnds(t *testing.T) {
	s := newTwoDevices(t)
	s.talkingOn()
	s.pageGoes()
	if _, err := s.move(back("c1")); err != nil {
		t.Fatal(err)
	}
	s.b1.Refuse(asterisk.CauseRejected)
	s.settle()
	if s.a1.Calls() != 0 {
		t.Error("alice is still on hold")
	}
	s.assertClean()
}

// A page that is loaded anew while it takes its call back asks once more.
func TestAPageLoadedTwiceGetsItsCallBack(t *testing.T) {
	s := newTwoDevices(t)
	s.talkingOn()
	s.pageGoes()
	for range 2 {
		if _, err := s.move(back("c1")); err != nil {
			t.Fatal(err)
		}
	}
	s.b1.Answer()
	s.settle()
	if !s.a1.TalksTo(s.b1) || s.b1.Calls() != 1 {
		t.Errorf("they talk %v, %d calls on the device", s.a1.TalksTo(s.b1), s.b1.Calls())
	}
}

// Nothing is left of a call that ends while it waits for its page.
func TestTheOtherSideHangsUpWhileACallWaits(t *testing.T) {
	for _, asked := range []bool{false, true} {
		s := newTwoDevices(t)
		s.talkingOn()
		s.pageGoes()
		if asked {
			if _, err := s.move(back("c1")); err != nil {
				t.Fatal(err)
			}
		}
		s.a1.HangUp()
		s.settle()
		s.assertClean()
	}
}

// A call that waits for its page can still be taken on another device.
func TestALostCallMovesToAnotherDevice(t *testing.T) {
	s := newTwoDevices(t)
	s.talkingOn()
	s.pageGoes()
	if _, err := s.move(MoveRequest{ExtensionID: "bob", DeviceID: "b2", Take: true}); err != nil {
		t.Fatal(err)
	}
	s.b2.Answer()
	s.settle()
	if s.music() || !s.a1.TalksTo(s.b2) {
		t.Errorf("music %v, they talk %v", s.music(), s.a1.TalksTo(s.b2))
	}
}

// The lost leg may end while the page answers: the call waits for the new one.
func TestTheLostLegMayGoWhileThePageAnswers(t *testing.T) {
	s := newTwoDevices(t)
	s.talkingOn()
	lost := ""
	for _, a := range s.ast.Actions() {
		if f := strings.Fields(a); f[0] == "originate" && f[2] == "PJSIP/dev-b1" {
			lost = f[1]
		}
	}
	if _, err := s.move(back("c1")); err != nil {
		t.Fatal(err)
	}
	if !s.ast.RequestHangup(asterisk.ChannelID(lost), asterisk.CauseNormal) {
		t.Fatalf("no channel %q", lost)
	}
	s.settle()
	if s.a1.Calls() != 1 {
		t.Fatal("the call ended with the lost leg")
	}
	s.b1.Answer()
	s.settle()
	if !s.a1.TalksTo(s.b1) {
		t.Error("they do not talk")
	}
}

// An emergency call is never on hold and never ended for a page that went, and
// comes back like any other.
func TestAnEmergencyCallComesBack(t *testing.T) {
	h := newRoutingHarness(t)
	h.carrierA.SetNumber("112", fake.Behaviour{AnswerAfter: time.Second})
	ctx := context.Background()
	h.a1.Dial("112")
	h.advance(2 * time.Second)
	if !h.a1.TalksTo(h.carrierA) {
		t.Fatal("no emergency call")
	}
	if n, err := h.eng.HoldLost(ctx, "a1"); n != 0 || err != nil {
		t.Fatalf("%d calls wait, %v", n, err)
	}
	h.advance(2 * comeBackFor)
	stays := func(when string) {
		t.Helper()
		if h.carrierA.Calls() != 1 || h.music() {
			t.Fatalf("%s: the emergency service has %d calls, music %v", when, h.carrierA.Calls(), h.music())
		}
	}
	stays("nobody asks")
	ask := func() {
		t.Helper()
		if _, err := h.eng.MoveCall(ctx, MoveRequest{CallID: "c1", ExtensionID: "alice", DeviceID: "a1", Take: true, Back: true}); err != nil {
			t.Fatal(err)
		}
		h.settle()
	}
	ask()
	h.advance(comeBackRing + time.Second)
	stays("nobody answers the first time")
	ask()
	h.a1.Answer()
	h.settle()
	stays("back")
	if !h.a1.TalksTo(h.carrierA) || h.a1.Calls() != 1 {
		t.Errorf("they talk %v, %d calls on the device", h.a1.TalksTo(h.carrierA), h.a1.Calls())
	}
	leg := ""
	for _, a := range h.ast.Actions() {
		if f := strings.Fields(a); f[0] == "originate" && f[2] == "PJSIP/dev-a1" {
			leg = f[1]
		}
	}
	if !slices.Contains(h.ast.Actions(), "set "+leg+" "+EmergencyVar+"=c1:"+string(RoleMove)) {
		t.Errorf("the new leg %s has no mark of an emergency call: %v", leg, slices.DeleteFunc(slices.Clone(h.ast.Actions()), func(a string) bool { return !strings.Contains(a, EmergencyVar+"=") }))
	}
	h.advance(2 * comeBackFor)
	stays("later")

	// The next server finds it
	h.stopEngine()
	h.startEngine()
	h.ast.Disconnect()
	h.ast.Reconnect()
	h.settle()
	h.advance(5 * time.Second)
	if live := h.liveCalls(); len(live) != 1 || !live[0].Emergency || !h.a1.TalksTo(h.carrierA) {
		t.Errorf("after a restart: %+v, they talk %v", live, h.a1.TalksTo(h.carrierA))
	}
}

// A call that may be the emergency service calling back waits without music and
// for as long as it takes, too.
func TestACallBackOfTheEmergencyServiceComesBack(t *testing.T) {
	h := callBackHarness(t)
	emergencyCall(t, h)
	h.carrierA.CallIn("03023125002", asterisk.Party{Number: "04066969123"}, nil)
	h.settle()
	h.b1.Answer()
	h.settle()
	if !h.carrierA.TalksTo(h.b1) {
		t.Fatal("no call back")
	}
	if n, err := h.eng.HoldLost(t.Context(), "b1"); n != 0 || err != nil {
		t.Fatalf("%d calls wait, %v", n, err)
	}
	live := h.liveCalls()
	if len(live) != 1 {
		t.Fatalf("%d calls", len(live))
	}
	for range 2 {
		h.advance(2 * comeBackFor)
		if h.carrierA.Calls() != 1 || h.music() {
			t.Fatalf("the caller has %d calls, music %v", h.carrierA.Calls(), h.music())
		}
		if _, err := h.eng.MoveCall(t.Context(), back(live[0].ID)); err != nil {
			t.Fatal(err)
		}
		h.settle()
	}
	h.b1.Answer()
	h.settle()
	if !h.carrierA.TalksTo(h.b1) || h.b1.Calls() != 1 {
		t.Errorf("they talk %v, %d calls on the device", h.carrierA.TalksTo(h.b1), h.b1.Calls())
	}
}
