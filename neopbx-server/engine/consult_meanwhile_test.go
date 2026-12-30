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

// asking has Bob ask Carol during Alice's call, as far as phase says. Alice and Bob have a
// second device each.
func asking(t *testing.T, phase string) *threeUsers {
	t.Helper()
	carol := noAnswer()
	if phase == "talks" {
		carol = fake.Behaviour{AnswerAfter: 100 * time.Millisecond}
	}
	s := newThreeUsers(t, withCode("#"), carol)
	s.givesUpSoon()
	s.device(s.alice, "a2", noAnswer())
	s.device(s.bob, "b2", noAnswer())
	s.talking()
	s.press(s.b1, map[string]string{"dials": "#2", "rings": "#203#", "talks": "#203#"}[phase])
	s.advance(300 * time.Millisecond)
	s.apart(phase)
	return s
}

// givesUpSoon has the engine wait only a moment for an answer that does not come.
func (s *threeUsers) givesUpSoon() {
	s.t.Helper()
	s.stopEngine()
	s.cfg.CommandTimeout = 50 * time.Millisecond
	s.startEngine()
	s.settle()
}

// Nothing else changes a call while somebody asks a colleague: every request is refused, the
// caller stays apart, and the key back brings them back.
func TestNothingChangesACallDuringATransferWithTheCode(t *testing.T) {
	ctx := context.Background()
	requests := map[string]struct {
		do   func(s *threeUsers) error
		want error
	}{
		"hold":                    {func(s *threeUsers) error { return s.eng.Hold(ctx, "c1", "bob") }, ErrAddInProgress},
		"hold by the caller":      {func(s *threeUsers) error { return s.eng.Hold(ctx, "c1", "alice") }, ErrAddInProgress},
		"resume":                  {func(s *threeUsers) error { return s.eng.Resume(ctx, "c1", "bob") }, ErrAddInProgress},
		"transfer":                {func(s *threeUsers) error { return s.eng.Transfer(ctx, "c1", "bob", "203") }, ErrAddInProgress},
		"transfer by the caller":  {func(s *threeUsers) error { return s.eng.Transfer(ctx, "c1", "alice", "203") }, ErrAddInProgress},
		"add somebody":            {func(s *threeUsers) error { return s.eng.AddParty(ctx, "c1", "bob", "203") }, ErrAddInProgress},
		"stop adding":             {func(s *threeUsers) error { return s.eng.CancelAdd(ctx, "c1", "bob") }, ErrAddInProgress},
		"park":                    {func(s *threeUsers) error { _, err := s.eng.Park(ctx, "c1", "bob", "1"); return err }, ErrAddInProgress},
		"keys through the API":    {func(s *threeUsers) error { return s.eng.SendDTMF(ctx, "c1", "bob", "5") }, ErrAddInProgress},
		"open the door":           {func(s *threeUsers) error { _, err := s.eng.OpenDoor(ctx, "c1", "bob"); return err }, ErrAddInProgress},
		"take as a fax":           {func(s *threeUsers) error { return s.eng.TakeAsFax(ctx, "c1", "bob", box1) }, ErrAddInProgress},
		"connect two calls":       {func(s *threeUsers) error { return s.eng.JoinCalls(ctx, "c1", "c1", "bob") }, ErrAddInProgress},
		"merge two calls":         {func(s *threeUsers) error { return s.eng.Merge(ctx, "c1", "c1", "bob") }, ErrAddInProgress},
		"listen in":               {func(s *threeUsers) error { _, err := s.eng.Target(ctx, "c1", "bob", ""); return err }, ErrMonitorRefused},
		"listen in at the caller": {func(s *threeUsers) error { _, err := s.eng.Target(ctx, "c1", "alice", ""); return err }, ErrMonitorRefused},
		"move to another phone":   {func(s *threeUsers) error { return moveTo(s, "bob", "b2") }, ErrMoveHeld},
		"the caller moves":        {func(s *threeUsers) error { return moveTo(s, "alice", "a2") }, ErrNotMovable},
		"pick up the ringing of the other": {func(s *threeUsers) error {
			_, err := s.eng.PickUp(ctx, PickupRequest{ExtensionID: "alice", TargetID: "carol"})
			return err
		}, nil},
	}
	for _, phase := range []string{"dials", "rings", "talks"} {
		for name, r := range requests {
			t.Run(phase+"/"+name, func(t *testing.T) {
				s := asking(t, phase)
				err := r.do(s)
				if r.want != nil && !errors.Is(err, r.want) || err == nil {
					t.Fatalf("answered %v, want %v", err, r.want)
				}
				s.settle()
				s.apart("after it")
				if s.a1.ReceivedDTMF() != "" || s.ast.Phone("dev-b2").Ringing() || s.ast.Phone("dev-a2").Ringing() {
					t.Fatal("something reached the caller or another phone")
				}
				if phase == "dials" {
					s.advance(consultPause + consultTone + time.Second) // 2 is nobody's number
				} else {
					s.press(s.b1, "*")
				}
				if !s.a1.TalksTo(s.b1) {
					t.Fatalf("the caller is not back: %v", s.ast.Leftovers())
				}
				s.a1.HangUp()
				s.advance(consultTone + time.Second)
				s.assertClean()
			})
		}
	}
}

func moveTo(s *threeUsers, ext, device string) error {
	_, err := s.eng.MoveCall(context.Background(), MoveRequest{CallID: "c1", ExtensionID: ext, DeviceID: device})
	return err
}

// The phone's own transfer key is told no, from either side.
func TestATransferKeyDuringATransferWithTheCode(t *testing.T) {
	for _, phase := range []string{"dials", "rings", "talks"} {
		s := asking(t, phase)
		for _, p := range []*fake.Phone{s.a1, s.b1} {
			p.Transfer("203")
			s.settle()
			if got := p.TransferStates(); !slices.Equal(got, []asterisk.TransferState{asterisk.TransferDeclined}) {
				t.Errorf("%s: %s hears %v", phase, p.Endpoint(), got)
			}
		}
		s.apart(phase)
	}
}

// An answer of Asterisk's gets lost at any step: the caller is where the engine has them, and
// comes back.
func TestALostAnswerDuringATransferWithTheCode(t *testing.T) {
	const add = "add channel to bridge"
	for name, tc := range map[string]struct {
		phase string // "" for the code itself
		step  func(s *threeUsers)
		talks string // whom the caller talks to in the end
	}{
		"at the code":                       {step: func(s *threeUsers) { s.press(s.b1, "#") }, talks: "b1"},
		"at the key back":                   {phase: "talks", step: func(s *threeUsers) { s.press(s.b1, "*") }, talks: "b1"},
		"as the person hangs up":            {phase: "talks", step: func(s *threeUsers) { s.b1.HangUp() }, talks: "c1"},
		"as the person hands the call on":   {phase: "rings", step: func(s *threeUsers) { s.b1.HangUp(); s.advance(3 * time.Second); s.c1.Answer() }, talks: "c1"},
		"as the one who was asked hangs up": {phase: "talks", step: func(s *threeUsers) { s.c1.HangUp() }, talks: "b1"},
	} {
		for kind, lose := range map[string]func(*fake.Fake){
			"carried out":     func(f *fake.Fake) { f.LoseAnswers(add, 1) },
			"not carried out": func(f *fake.Fake) { f.Stall(add, 1) },
			"three times":     func(f *fake.Fake) { f.LoseAnswers(add, 1); f.Stall(add, 2) },
		} {
			t.Run(name+"/"+kind, func(t *testing.T) {
				var s *threeUsers
				if tc.phase == "" {
					s = newThreeUsers(t, withCode("#"), noAnswer())
					s.givesUpSoon()
					s.talking()
				} else {
					s = asking(t, tc.phase)
				}
				lose(s.ast)
				tc.step(s)
				s.advance(8 * time.Second)
				if to := s.ast.Phone("dev-" + tc.talks); !s.a1.TalksTo(to) {
					t.Fatalf("alice does not talk to %s, she hears %s: %v", tc.talks, s.a1.Hears(), s.ast.Leftovers())
				}
				s.a1.HangUp()
				s.advance(5 * time.Second)
				s.assertClean()
			})
		}
	}
}

// Asterisk never brings the caller back: the call ends, and nobody stays with the music.
func TestACallerWhoCannotComeBackIsNotLeftWithTheMusic(t *testing.T) {
	for name, back := range map[string]func(s *threeUsers){
		"the key back": func(s *threeUsers) { s.press(s.b1, "*") },
		"hanging up":   func(s *threeUsers) { s.b1.HangUp() },
		"a restart": func(s *threeUsers) {
			s.stopEngine()
			s.startEngine()
			s.ast.Disconnect()
			s.ast.Reconnect()
		},
	} {
		t.Run(name, func(t *testing.T) {
			s := asking(t, "talks")
			s.ast.Stall("add channel to bridge", 1000)
			back(s)
			for range 2 * returnTries {
				s.advance(2 * time.Second)
			}
			s.ast.Stall("add channel to bridge", -1000)
			s.advance(time.Minute)
			if s.a1.Calls() != 0 || s.b1.Calls() != 0 || s.c1.Calls() != 0 {
				t.Fatalf("alice has %d calls, bob %d, carol %d", s.a1.Calls(), s.b1.Calls(), s.c1.Calls())
			}
		})
	}
}

// The engine's look for a party that is out of its bridge leaves the caller where they wait.
func TestAReconnectLeavesTheCallerApart(t *testing.T) {
	s := asking(t, "talks")
	s.ast.Disconnect()
	s.ast.Reconnect()
	s.advance(2 * time.Minute)
	s.apart("after the reconnect")
	if !s.b1.TalksTo(s.c1) {
		t.Fatal("bob does not talk to carol any more")
	}
}

// The one who was asked is out of the bridge before the caller comes in.
func TestTheColleagueLeavesBeforeTheCallerComesBack(t *testing.T) {
	s := asking(t, "talks")
	from := len(s.ast.Actions())
	s.press(s.b1, "*")
	out, in := -1, -1
	for i, a := range s.ast.Actions()[from:] {
		if strings.HasPrefix(a, "bridge-remove") && out < 0 {
			out = i
		}
		if strings.HasPrefix(a, "bridge-add") && in < 0 {
			in = i
		}
	}
	if out < 0 || in < 0 || out > in {
		t.Fatalf("%v", s.ast.Actions()[from:])
	}
}

// keysPort notes the keys the engine sends, with their length.
type keysPort struct {
	asterisk.Port
	sent *[]asterisk.DTMF
}

func (p *keysPort) SendDTMF(ctx context.Context, id asterisk.ChannelID, d asterisk.DTMF) error {
	*p.sent = append(*p.sent, d)
	return p.Port.SendDTMF(ctx, id, d)
}

// A key that is sent on is as long as it was pressed.
func TestASentKeyKeepsItsLength(t *testing.T) {
	s := newThreeUsers(t, withCode("**9"), noAnswer())
	var sent []asterisk.DTMF
	s.stopEngine()
	s.cfg.Asterisk = &keysPort{Port: s.cfg.Asterisk, sent: &sent}
	s.startEngine()
	s.settle()
	s.talking()
	s.press(s.b1, "5*")
	s.advance(codePause)
	if len(sent) != 2 || sent[0] != (asterisk.DTMF{Digits: "5", Duration: 100 * time.Millisecond}) || sent[1].Digits != "*" || sent[1].Duration != 100*time.Millisecond {
		t.Errorf("sent %+v", sent)
	}
}

// What a colleague's menu needs reaches it, and a phone's hold leaves the call as it is.
func TestKeysAndHoldWhileThePersonTalksToTheColleague(t *testing.T) {
	s := asking(t, "talks")
	s.press(s.b1, "4#")
	if s.c1.ReceivedDTMF() != "4#" || s.a1.ReceivedDTMF() != "" {
		t.Errorf("carol got %q, alice %q", s.c1.ReceivedDTMF(), s.a1.ReceivedDTMF())
	}
	s.b1.Hold()
	s.settle()
	s.b1.Resume()
	s.settle()
	s.press(s.b1, "*")
	if !s.a1.TalksTo(s.b1) {
		t.Fatal("the caller is not back")
	}
	s.a1.HangUp()
	s.advance(time.Second)
	wantSegments(t, s.call("c1"), "ring:bob:answered", "talk:bob:held", "hold:bob:resumed", "talk:bob:answered")
}

// Calls and moments in which the code is nobody's: the key goes to the other side.
func TestWhereTheTransferCodeDoesNothing(t *testing.T) {
	ctx := context.Background()
	stays := func(t *testing.T, s *threeUsers, before func()) {
		t.Helper()
		before()
		s.settle()
		s.press(s.b1, "#")
		if c := s.eng.calls["c1"]; c.consult != nil {
			t.Error("the code began a transfer")
		}
	}
	begin := func(t *testing.T) *threeUsers {
		s := newThreeUsers(t, withCode("#"), noAnswer())
		s.device(s.bob, "b2", noAnswer())
		s.talking()
		return s
	}
	t.Run("the person's phone holds the call", func(t *testing.T) { s := begin(t); stays(t, s, func() { s.b1.Hold() }) })
	t.Run("the caller's phone holds it", func(t *testing.T) { s := begin(t); stays(t, s, func() { s.a1.Hold() }) })
	t.Run("the caller holds it through the API", func(t *testing.T) {
		s := begin(t)
		stays(t, s, func() {
			if err := s.eng.Hold(ctx, "c1", "alice"); err != nil {
				t.Fatal(err)
			}
		})
	})
	t.Run("somebody is being added", func(t *testing.T) {
		s := begin(t)
		stays(t, s, func() {
			if err := s.eng.AddParty(ctx, "c1", "alice", "203"); err != nil {
				t.Fatal(err)
			}
		})
	})
	t.Run("the call moves to another phone", func(t *testing.T) {
		s := begin(t)
		stays(t, s, func() {
			if err := moveTo(s, "bob", "b2"); err != nil {
				t.Fatal(err)
			}
		})
	})
	t.Run("a call of three", func(t *testing.T) {
		s := begin(t)
		stays(t, s, func() {
			if err := s.eng.AddParty(ctx, "c1", "alice", "203"); err != nil {
				t.Fatal(err)
			}
			s.settle()
			s.c1.Answer()
		})
		if s.a1.ReceivedDTMF() != "#" || s.c1.ReceivedDTMF() != "#" {
			t.Errorf("alice got %q, carol %q", s.a1.ReceivedDTMF(), s.c1.ReceivedDTMF())
		}
	})
}

// An emergency call and one to a help line that came to the person by a transfer.
func TestTheTransferCodeLeavesEmergencyAndHelpLinesAlone(t *testing.T) {
	for name, number := range map[string]string{"an emergency call": "112", "a help line": "116123"} {
		t.Run(name, func(t *testing.T) {
			h := newRoutingHarnessWith(t, func(c *Config) { c.Features = StaticFeatures{F: withCode("#")} })
			h.carrierA.SetNumber(number, answers)
			h.a1.Dial(number)
			h.advance(2 * time.Second)
			if !h.a1.TalksTo(h.carrierA) {
				t.Fatal("Alice does not talk to them")
			}
			h.a1.Transfer("202")
			h.settle()
			h.b1.Answer()
			h.advance(time.Second)
			if !h.b1.TalksTo(h.carrierA) {
				t.Fatal("Bob does not talk to them")
			}
			h.press(h.b1, "#")
			if c := h.eng.calls["c1"]; c.consult != nil || !h.b1.TalksTo(h.carrierA) {
				t.Error("the code took them away")
			}
			if number == "112" && h.eng.calls["c1"].parties[1].absorbed {
				t.Error("the keys of an emergency call stay out of the bridge")
			}
		})
	}
}

// A door station gets no key of anybody, also when it is the one who is asked.
func TestADoorStationThatIsAskedGetsNoKeys(t *testing.T) {
	w := newDoorWorld(t)
	w.stopEngine()
	w.cfg.Features = StaticFeatures{F: withCode("#")}
	w.startEngine()
	w.settle()
	w.a1.Dial("202")
	w.settle()
	w.b1.Answer()
	w.advance(time.Second)
	w.press(w.b1, "#211#")
	w.advance(2 * time.Second)
	if !w.b1.TalksTo(w.station) {
		t.Fatal("Bob does not talk to the door")
	}
	w.press(w.b1, "7391")
	if got := w.station.ReceivedDTMF(); got != "" {
		t.Errorf("the station got %q", got)
	}
}

// A number that turns out to be an emergency number only as it is dialled is not dialled
// either.
func TestAnEmergencyNumberIsRefusedAtTheDialToo(t *testing.T) {
	h, heard := callerAndBob(t, "#", nil)
	h.press(h.b1, "#9112")
	if got := heard.last().Media[0]; got != "tone:dial" {
		t.Fatalf("9112 is taken for an emergency number: they hear %s", got)
	}
	h.r.Outbound = []OutboundRule{{ID: "r1", TrunkIDs: []string{"1", "2"}, Prefix: "9", StripDigits: 1}}
	h.advance(consultPause)
	if got := heard.last().Media[0]; got != "tone:congestion" || lineDials(h) != "" || h.eng.calls["c1"].rec.Emergency {
		t.Errorf("they hear %s, dialled %q", got, lineDials(h))
	}
}

// Who listens to the call hears no more of it once the person asks somebody.
func TestListeningInEndsWithTheTransferCode(t *testing.T) {
	s := newThreeUsers(t, withCode("#"), noAnswer())
	s.talking()
	if tg, err := s.eng.Target(context.Background(), "c1", "bob", ""); err != nil || tg.CallID != "c1" {
		t.Fatalf("before the code: %v", err)
	}
	// Carol's phone listens
	s.c1.Dial("201")
	s.settle()
	if err := s.eng.WithCall(context.Background(), "c2", func(c *Call) error { c.SetMonitor(&Monitor{CallID: "c1"}); return nil }); err != nil {
		t.Fatal(err)
	}
	s.press(s.b1, "#")
	s.settle()
	if s.c1.Calls() != 0 {
		t.Error("whoever listened hears the call still")
	}
	if _, err := s.eng.Target(context.Background(), "c1", "bob", ""); !errors.Is(err, ErrMonitorRefused) {
		t.Errorf("during it: %v", err)
	}
	s.press(s.b1, "*")
	if _, err := s.eng.Target(context.Background(), "c1", "bob", ""); err != nil {
		t.Errorf("after it: %v", err)
	}
}

// The engine listens for a fax no more once a person has answered, so the detection takes no
// call away while they ask somebody.
func TestFaxDetectionIsOverBeforeTheTransferCode(t *testing.T) {
	h := newFaxHarness(t, listenDID)
	h.stopEngine()
	h.cfg.Features = StaticFeatures{F: withCode("#")}
	h.startEngine()
	h.settle()
	h.carrierA.CallIn("03023125001", asterisk.Party{Number: "03023125950"}, nil)
	h.settle()
	h.a1.Answer()
	h.advance(time.Second)
	h.press(h.a1, "#")
	if c := h.eng.calls["c1"]; c.consult == nil || c.listen == nil || c.listen.on {
		t.Errorf("a transfer %v, listening %+v", c.consult != nil, c.listen)
	}
}

// The digit for an outside line is that of the person's department, not of the one whose
// number was called.
func TestAnEmergencyNumberInThePersonsDepartment(t *testing.T) {
	for number, want := range map[string]string{"9112": "tone:congestion", "8112": "tone:dial"} {
		var heard plays
		h := callBackHarnessWith(t, func(c *Config) {
			c.Features = StaticFeatures{F: withCode("#")}
			c.Asterisk = &playsPort{Port: c.Asterisk, plays: &heard}
		})
		h.r.Outbound = []OutboundRule{{ID: "r1", DepartmentID: "d1", TrunkIDs: []string{"1"}, Prefix: "9", StripDigits: 1},
			{ID: "r2", DepartmentID: "d2", TrunkIDs: []string{"1"}, Prefix: "8", StripDigits: 1}}
		// A number of department d2 rings Bob of d1
		h.carrierA.CallIn("+493023125003", asterisk.Party{Number: "03023125999"}, nil)
		h.settle()
		h.b1.Answer()
		h.advance(time.Second)
		h.press(h.b1, "#"+number)
		if got := heard.last().Media[0]; got != want || lineDials(h) != "" {
			t.Errorf("%s: Bob hears %s, want %s; dialled %q", number, got, want, lineDials(h))
		}
	}
}

// The caller never left, or is back and only the answer got lost: Asterisk says so, and they
// are not moved once more.
func TestACallerWhoIsThereIsNotMovedAgain(t *testing.T) {
	for name, tc := range map[string]struct {
		way   func(s *threeUsers)
		moves int
	}{
		"the code did nothing": {func(s *threeUsers) { s.ast.Stall("add channel to bridge", 1); s.press(s.b1, "#") }, 0},
		"back without an answer": {func(s *threeUsers) {
			s.press(s.b1, "#")
			s.ast.LoseAnswers("add channel to bridge", 1)
			s.press(s.b1, "*")
		}, 1},
	} {
		s := newThreeUsers(t, withCode("#"), noAnswer())
		s.givesUpSoon()
		s.talking()
		alice := string(s.eng.calls["c1"].caller.Channel)
		from := len(s.ast.Actions())
		tc.way(s)
		s.advance(3 * time.Second)
		moved := 0
		for _, a := range s.ast.Actions()[from:] {
			if strings.HasPrefix(a, "bridge-add c1 "+alice) {
				moved++
			}
		}
		if moved != tc.moves || !s.a1.TalksTo(s.b1) {
			t.Errorf("%s: moved %d times, want %d; alice talks to bob: %v", name, moved, tc.moves, s.a1.TalksTo(s.b1))
		}
	}
}

// lostPort loses the answer to every move into a holding bridge, which Asterisk carries out,
// and then does not carry out the next moves back.
type lostPort struct {
	asterisk.Port
	fails int
}

func (p *lostPort) AddToBridge(ctx context.Context, bridge asterisk.BridgeID, ch asterisk.ChannelID, o asterisk.BridgeOptions) error {
	lost := &asterisk.Error{Op: "add channel to bridge", Kind: asterisk.ErrUnavailable, Err: context.DeadlineExceeded}
	if strings.Contains(string(bridge), "-hold") {
		p.fails = 3
		if err := p.Port.AddToBridge(ctx, bridge, ch, o); err != nil {
			return err
		}
		return lost
	}
	if p.fails > 0 {
		p.fails--
		return lost
	}
	return p.Port.AddToBridge(ctx, bridge, ch, o)
}

// Somebody hangs up while the engine still tries to bring the caller back. Whoever is left
// talks, rings again or is let go: nobody stays alone.
func TestSomebodyHangsUpWhileTheCallerIsOnTheWayBack(t *testing.T) {
	for name, tc := range map[string]struct {
		phase string // "" for the code itself
		way   func(s *threeUsers)
		gone  func(s *threeUsers) *fake.Phone
		want  string // whom alice talks to, "bob rings", or "over"
	}{
		"the caller, after the code":             {way: func(s *threeUsers) { s.press(s.b1, "#") }, gone: alicesPhone, want: "over"},
		"the person, after the code":             {way: func(s *threeUsers) { s.press(s.b1, "#") }, gone: bobsPhone, want: "bob rings"},
		"the caller, after the key back":         {phase: "talks", way: func(s *threeUsers) { s.press(s.b1, "*") }, gone: alicesPhone, want: "over"},
		"the person, after the key back":         {phase: "talks", way: func(s *threeUsers) { s.press(s.b1, "*") }, gone: bobsPhone, want: "bob rings"},
		"the caller, once the person is gone":    {phase: "talks", way: func(s *threeUsers) { s.b1.HangUp() }, gone: alicesPhone, want: "over"},
		"the colleague, once the person is gone": {phase: "talks", way: func(s *threeUsers) { s.b1.HangUp() }, gone: func(s *threeUsers) *fake.Phone { return s.c1 }, want: "bob rings"},
	} {
		t.Run(name, func(t *testing.T) {
			var s *threeUsers
			if tc.phase == "" {
				// The caller is in the holding bridge, and the engine is not told
				s = newThreeUsers(t, withCode("#"), noAnswer())
				s.stopEngine()
				s.cfg.Asterisk = &lostPort{Port: s.cfg.Asterisk}
				s.startEngine()
				s.settle()
				s.talking()
			} else {
				s = asking(t, tc.phase)
				s.ast.Stall("add channel to bridge", 3)
			}
			tc.way(s)
			s.settle()
			if c := s.eng.calls["c1"]; c == nil || c.consult == nil || c.consult.phase != consultReturns {
				t.Fatal("the caller is not on the way back")
			}
			tc.gone(s).HangUp()
			s.advance(6 * time.Second)
			switch tc.want {
			case "over":
				if s.b1.Calls() != 0 || s.c1.Calls() != 0 {
					t.Fatalf("bob has %d calls, carol %d", s.b1.Calls(), s.c1.Calls())
				}
			case "bob rings":
				// His phone answers after a second
				if !s.a1.TalksTo(s.b1) || s.c1.Calls() != 0 {
					t.Fatalf("alice does not talk to bob again, she hears %s; carol has %d calls", s.a1.Hears(), s.c1.Calls())
				}
				s.a1.HangUp()
			}
			s.advance(5 * time.Second)
			s.assertClean()
		})
	}
}

func alicesPhone(s *threeUsers) *fake.Phone { return s.a1 }
func bobsPhone(s *threeUsers) *fake.Phone   { return s.b1 }
