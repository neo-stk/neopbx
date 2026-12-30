package engine

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
)

func withCode(code string) Features {
	f := defaults()
	f.TransferCode = code
	return f
}

// press has a phone press keys, a tenth of a second apart.
func (h *harness) press(p *fake.Phone, keys string) {
	h.t.Helper()
	for _, k := range keys {
		p.SendDTMF(string(k))
		h.advance(100 * time.Millisecond)
	}
}

// plays are what the engine played, in order.
type plays struct {
	mu   sync.Mutex
	list []asterisk.PlayRequest
}

func (p *plays) last() asterisk.PlayRequest {
	p.mu.Lock()
	defer p.mu.Unlock()
	if len(p.list) == 0 {
		return asterisk.PlayRequest{Media: []string{"nothing"}}
	}
	return p.list[len(p.list)-1]
}

type playsPort struct {
	asterisk.Port
	plays *plays
}

func (p *playsPort) Play(ctx context.Context, req asterisk.PlayRequest) error {
	p.plays.mu.Lock()
	p.plays.list = append(p.plays.list, req)
	p.plays.mu.Unlock()
	return p.Port.Play(ctx, req)
}

func (s *threeUsers) apart(what string) {
	s.t.Helper()
	if s.a1.TalksTo(s.b1) || s.a1.TalksTo(s.c1) {
		s.t.Fatalf("%s: the caller is not apart from the others", what)
	}
}

// The person who was called presses the code, dials, talks to a colleague and hangs up.
func TestATransferWithTheCode(t *testing.T) {
	s := newThreeUsers(t, withCode("#"), fake.Behaviour{AnswerAfter: time.Second})
	s.talking()
	s.press(s.b1, "#")
	s.apart("after the code")
	s.press(s.b1, "203#")
	s.advance(2 * time.Second)
	s.apart("while the two talk")
	if !s.b1.TalksTo(s.c1) {
		t.Fatal("bob does not talk to carol")
	}
	if got := s.c1.ShownCaller(); got.Number != "202" {
		t.Errorf("carol sees %+v while bob asks, want bob", got)
	}
	s.b1.HangUp()
	s.advance(time.Second)
	if !s.a1.TalksTo(s.c1) {
		t.Fatalf("alice does not talk to carol: %v", s.ast.Leftovers())
	}
	if got := s.a1.ReceivedDTMF() + s.c1.ReceivedDTMF(); got != "" {
		t.Errorf("the others heard the keys %q", got)
	}
	if got := s.c1.ConnectedLine(); got != `"Alice Example" <201>` {
		t.Errorf("carol sees %s after the transfer", got)
	}
	s.a1.HangUp()
	s.advance(time.Second)
	rec := s.call("c1")
	wantSegments(t, rec, "ring:bob:answered", "talk:bob:held", "hold:bob:transferred", "talk:carol:answered")
	if rec.Outcome != OutcomeAnswered || s.legResult(rec, "b1").Result != LegTransferred {
		t.Errorf("record %+v", rec)
	}
	s.assertClean()
}

// Everything that brings the caller back to the person.
func TestTheCallerComesBackFromATransferWithTheCode(t *testing.T) {
	for name, tc := range map[string]struct {
		carol fake.Behaviour
		keys  string
		after func(s *threeUsers)
		wait  time.Duration
	}{
		"the key back at once":            {keys: "#*"},
		"no number":                       {keys: "#", wait: consultFirst},
		"the key back while it rings":     {keys: "#203#*"},
		"nobody answers":                  {keys: "#203#", wait: 25 * time.Second},
		"busy":                            {keys: "#203#", carol: fake.Behaviour{FailCause: asterisk.CauseBusy}, wait: 3 * time.Second},
		"a number nobody has":             {keys: "#299#", wait: 3 * time.Second},
		"their own number":                {keys: "#202#", wait: 3 * time.Second},
		"the caller's number":             {keys: "#201#", wait: 3 * time.Second},
		"the key back while the two talk": {keys: "#203#", carol: fake.Behaviour{AnswerAfter: time.Second}, wait: 2 * time.Second, after: func(s *threeUsers) { s.press(s.b1, "*") }},
		"the colleague hangs up":          {keys: "#203#", carol: fake.Behaviour{AnswerAfter: time.Second}, wait: 2 * time.Second, after: func(s *threeUsers) { s.c1.HangUp() }},
	} {
		t.Run(name, func(t *testing.T) {
			s := newThreeUsers(t, withCode("#"), tc.carol)
			s.talking()
			s.press(s.b1, tc.keys)
			s.advance(tc.wait)
			if tc.after != nil {
				s.apart("before")
				tc.after(s)
			}
			s.advance(time.Second)
			if !s.a1.TalksTo(s.b1) || s.c1.Ringing() {
				t.Fatalf("alice and bob do not talk again, carol rings %v: %v", s.c1.Ringing(), s.ast.Leftovers())
			}
			// It goes a second time
			s.press(s.b1, "#")
			s.apart("the second time")
			s.a1.HangUp()
			s.advance(consultTone + time.Second)
			s.assertClean()
		})
	}
}

// Hanging up while it rings hands the call on without asking; when nobody takes it, the
// person rings again.
func TestHangingUpWhileItRingsHandsTheCallOn(t *testing.T) {
	for name, answers := range map[string]bool{"answered": true, "nobody answers": false} {
		t.Run(name, func(t *testing.T) {
			s := newThreeUsers(t, withCode("#"), noAnswer())
			s.talking()
			s.press(s.b1, "#203#")
			if !s.c1.Ringing() {
				t.Fatal("carol does not ring")
			}
			s.b1.HangUp()
			s.advance(time.Second)
			if !s.c1.Ringing() {
				t.Fatalf("carol does not ring for alice: %v", s.ast.Leftovers())
			}
			other := s.c1
			if answers {
				s.c1.Answer()
			} else {
				s.advance(25 * time.Second)
				other = s.b1
			}
			s.advance(2 * time.Second)
			if !s.a1.TalksTo(other) {
				t.Fatalf("alice does not talk to %s", other.Endpoint())
			}
			s.a1.HangUp()
			s.advance(time.Second)
			s.assertClean()
		})
	}
}

// The caller hangs up meanwhile: the others hear a tone, and the call ends.
func TestTheCallerGivesUpDuringATransferWithTheCode(t *testing.T) {
	for name, keys := range map[string]string{"while the person dials": "#20", "while it rings": "#203#", "while the two talk": "#203#"} {
		t.Run(name, func(t *testing.T) {
			carol := noAnswer()
			if name == "while the two talk" {
				carol = fake.Behaviour{AnswerAfter: 100 * time.Millisecond}
			}
			s := newThreeUsers(t, withCode("#"), carol)
			var heard plays
			s.stopEngine()
			s.cfg.Asterisk = &playsPort{Port: s.cfg.Asterisk, plays: &heard}
			s.startEngine()
			s.settle()
			s.talking()
			s.press(s.b1, keys)
			s.advance(300 * time.Millisecond)
			s.a1.HangUp()
			s.settle()
			if last := heard.last(); last.Media[0] != "tone:busy" || last.Bridge == "" || s.b1.Calls() != 1 {
				t.Errorf("the others hear %+v, bob has %d calls", last, s.b1.Calls())
			}
			s.advance(consultTone + time.Second)
			s.assertClean()
		})
	}
}

// Keys that are not the code reach the other side, all of them and in order.
func TestKeysBesideTheTransferCodeAreSentOn(t *testing.T) {
	for _, tc := range []struct{ code, keys, want string }{
		{"#", "1*90", "1*90"},
		{"*2", "12*", "12*"},
		{"*2", "**15", "**15"},
		{"**7", "***4*", "***4*"},
	} {
		s := newThreeUsers(t, withCode(tc.code), noAnswer())
		s.talking()
		s.press(s.b1, tc.keys)
		s.advance(codePause + 100*time.Millisecond)
		if got := s.a1.ReceivedDTMF(); got != tc.want || !s.a1.TalksTo(s.b1) {
			t.Errorf("code %s, keys %s: alice got %q, want %q", tc.code, tc.keys, got, tc.want)
		}
		s.a1.HangUp()
		s.advance(time.Second)
		s.assertClean()
	}
	s := newThreeUsers(t, withCode("**7"), noAnswer())
	s.talking()
	s.press(s.b1, "***7")
	if s.apart("the code after one more star"); s.a1.ReceivedDTMF() != "*" {
		t.Errorf("alice got %q, want the first star", s.a1.ReceivedDTMF())
	}
}

// Only who was called has the code, and without one no key leaves the bridge.
func TestWhoHasTheTransferCode(t *testing.T) {
	s := newThreeUsers(t, withCode("#"), noAnswer())
	s.talking()
	s.press(s.a1, "#1")
	if !s.a1.TalksTo(s.b1) || s.b1.ReceivedDTMF() != "#1" {
		t.Errorf("the caller's keys: bob got %q", s.b1.ReceivedDTMF())
	}
	for code, want := range map[string]bool{"": false, "#": true} {
		s := newThreeUsers(t, withCode(code), noAnswer())
		s.talking()
		for _, l := range s.eng.calls["c1"].legs {
			if got := l.absorbed; got != (want && l.Device.ID == "b1") {
				t.Errorf("code %q: the keys of %s stay out of the bridge: %v", code, l.Device.ID, got)
			}
		}
	}
}

// A server that takes the call over brings the caller back.
func TestARestartDuringATransferWithTheCode(t *testing.T) {
	for name, keys := range map[string]string{"while the person dials": "#20", "while it rings": "#203#", "while the two talk": "#203#"} {
		t.Run(name, func(t *testing.T) {
			carol := noAnswer()
			if name == "while the two talk" {
				carol = fake.Behaviour{AnswerAfter: 100 * time.Millisecond}
			}
			s := newThreeUsers(t, withCode("#"), carol)
			s.talking()
			s.press(s.b1, keys)
			s.advance(300 * time.Millisecond)
			s.apart("before")
			s.stopEngine()
			s.startEngine()
			s.ast.Disconnect()
			s.ast.Reconnect()
			s.advance(2 * time.Second)
			if !s.a1.TalksTo(s.b1) || s.c1.Calls() != 0 {
				t.Fatalf("alice and bob do not talk, carol has %d calls: %v", s.c1.Calls(), s.ast.Leftovers())
			}
			// The keys are the server's still
			s.press(s.b1, "7#")
			if s.apart("the second time"); s.a1.ReceivedDTMF() != "7" {
				t.Errorf("alice got the keys %q", s.a1.ReceivedDTMF())
			}
			s.a1.HangUp()
			s.advance(consultTone + time.Second)
			s.assertClean()
		})
	}
}

// Nobody else changes the call meanwhile.
func TestNobodyControlsACallDuringATransferWithTheCode(t *testing.T) {
	s := newThreeUsers(t, withCode("#"), noAnswer())
	s.talking()
	s.press(s.b1, "#203#")
	ctx := context.Background()
	for name, do := range map[string]func() error{
		"hold":     func() error { return s.eng.Hold(ctx, "c1", "bob") },
		"transfer": func() error { return s.eng.Transfer(ctx, "c1", "bob", "203") },
		"add":      func() error { return s.eng.AddParty(ctx, "c1", "bob", "203") },
	} {
		if err := do(); err != ErrAddInProgress {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// callerAndBob has an outside caller talk to Bob, whose server has the code #.
func callerAndBob(t *testing.T, code string, cfg func(*Config)) (*routingHarness, *plays) {
	t.Helper()
	var heard plays
	h := newRoutingHarnessWith(t, func(c *Config) {
		c.Features = StaticFeatures{F: withCode(code)}
		c.Asterisk = &playsPort{Port: c.Asterisk, plays: &heard}
		if cfg != nil {
			cfg(c)
		}
	})
	h.carrierA.CallIn("+493023125002", asterisk.Party{Number: "03023125999"}, nil)
	h.settle()
	h.b1.Answer()
	h.advance(time.Second)
	if !h.b1.TalksTo(h.carrierA) {
		t.Fatal("Bob does not talk to the caller")
	}
	return h, &heard
}

// An emergency number is not dialled there, and the person hears it with the last digit.
func TestAnEmergencyNumberIsNoTransferWithTheCode(t *testing.T) {
	for _, number := range []string{"112", "110", "0112", "+49112"} {
		if strings.HasPrefix(number, "+") {
			continue // no key has a plus
		}
		h, heard := callerAndBob(t, "#", nil)
		h.press(h.b1, "#"+number[:len(number)-1])
		if got := heard.last(); got.Media[0] != "tone:dial" {
			t.Fatalf("%s: before the last digit they hear %v", number, got.Media)
		}
		h.b1.SendDTMF(number[len(number)-1:])
		h.settle()
		if got := heard.last(); got.Media[0] != "tone:congestion" || got.Channel == "" {
			t.Errorf("%s: with the last digit they hear %v", number, got.Media)
		}
		h.advance(consultTone + 100*time.Millisecond)
		if !h.b1.TalksTo(h.carrierA) || lineDials(h) != "" {
			t.Errorf("%s: the caller is not back, dialled %q", number, lineDials(h))
		}
	}
}

// An outside caller goes on to an outside number: it counts for the person who called it.
func TestATransferWithTheCodeToAnOutsideNumber(t *testing.T) {
	h, _ := callerAndBob(t, "#", nil)
	h.press(h.b1, "#00493023125100#")
	h.advance(2 * time.Second)
	if lineDials(h) != "1" || h.b1.TalksTo(h.carrierB) {
		t.Fatalf("dialled %q", lineDials(h))
	}
	h.b1.HangUp()
	h.advance(time.Second)
	c := h.eng.calls["c1"]
	if y := c.parties[1]; y.outside == nil || y.outside.For != "bob" || y.outside.Number != "+493023125100" || h.b1.Calls() != 0 || h.carrierA.Calls() != 2 {
		t.Errorf("counts for %+v, Bob has %d calls, the line %d", y.outside, h.b1.Calls(), h.carrierA.Calls())
	}
}

// A queue, a menu and the like ring nobody for a talk: hanging up hands the call on.
func TestAQueueIsHandedTheCallWithoutATalk(t *testing.T) {
	for name, hangsUp := range map[string]bool{"hanging up": true, "the key back": false} {
		t.Run(name, func(t *testing.T) {
			var got []string
			dests := NewDestinations(30 * time.Second)
			dests.Register("probe", ResolverFunc(func(c *Call, ref Ref) (Application, error) { return probeApp{&got}, nil }))
			h, heard := callerAndBob(t, "#", func(c *Config) { c.Directory, c.Destinations = probeDir{c.Directory}, dests })
			h.press(h.b1, "#800#")
			if heard.last().Media[0] != "tone:ring" || len(got) != 0 {
				t.Fatalf("they hear %v, the queue has %v", heard.last().Media, got)
			}
			if !hangsUp {
				h.press(h.b1, "*")
				if !h.b1.TalksTo(h.carrierA) {
					t.Fatal("the caller is not back")
				}
				return
			}
			h.b1.HangUp()
			h.settle()
			if len(got) != 1 {
				t.Errorf("the queue has %v", got)
			}
		})
	}
}

// A recording is silent from the code until the caller is back or connected.
func TestARecordingIsSilentDuringATransferWithTheCode(t *testing.T) {
	for name, end := range map[string]string{"the key back": "*", "hanging up": ""} {
		q := &quiet{}
		s := newThreeUsers(t, withCode("#"), fake.Behaviour{AnswerAfter: 100 * time.Millisecond})
		s.stopEngine()
		s.cfg.Companions = func(*Call) []Companion { return []Companion{q} }
		s.startEngine()
		s.settle()
		s.talking()
		s.press(s.b1, "#203#")
		s.advance(time.Second)
		if len(q.sending) != 1 || !q.sending[0] {
			t.Fatalf("%s: silent %v while the two talk", name, q.sending)
		}
		if end == "" {
			s.b1.HangUp()
			s.advance(time.Second)
		}
		s.press(s.b1, end)
		if len(q.sending) != 2 || q.sending[1] {
			t.Errorf("%s: silent %v at the end", name, q.sending)
		}
	}
}

// refusing is a recording that lets nobody else join.
type refusing struct{ quiet }

func (*refusing) BeforePartyChange(*Call, PartyChange) bool { return false }

// A recording that cannot end keeps the caller from the colleague: the person rings again.
func TestARefusedTransferWithTheCodeRingsThePerson(t *testing.T) {
	s := newThreeUsers(t, withCode("#"), fake.Behaviour{AnswerAfter: 100 * time.Millisecond})
	s.stopEngine()
	s.cfg.Companions = func(*Call) []Companion { return []Companion{&refusing{}} }
	s.startEngine()
	s.settle()
	s.talking()
	s.press(s.b1, "#203#")
	s.advance(time.Second)
	s.b1.HangUp()
	s.settle()
	if s.a1.TalksTo(s.c1) || !s.b1.Ringing() || s.c1.Calls() != 0 {
		t.Fatalf("alice talks to carol %v, bob rings %v, carol has %d calls", s.a1.TalksTo(s.c1), s.b1.Ringing(), s.c1.Calls())
	}
}

// Calls in which nobody has the code: what the person presses reaches the other side, and a
// door station gets nothing, as always.
func TestCallsWithoutTheTransferCode(t *testing.T) {
	t.Run("the emergency service calls back", func(t *testing.T) {
		h := callBackHarnessWith(t, func(c *Config) { c.Features = StaticFeatures{F: withCode("#")} })
		h.a1.Dial("112")
		h.advance(time.Minute)
		h.a1.HangUp()
		h.settle()
		h.carrierB.CallIn("+494066969002", asterisk.Party{Number: "112"}, nil)
		h.settle()
		h.b1.Answer()
		h.advance(time.Second)
		if !h.b1.TalksTo(h.carrierB) {
			t.Fatal("Bob does not talk to the emergency service")
		}
		h.press(h.b1, "#")
		if !h.b1.TalksTo(h.carrierB) || h.eng.calls["c2"].caller.absorbed || h.eng.calls["c2"].consult != nil {
			t.Error("the code took a call back of the emergency service away")
		}
	})
	t.Run("a door station", func(t *testing.T) {
		w := newDoorWorld(t)
		w.stopEngine()
		w.cfg.Features = StaticFeatures{F: withCode("#")}
		w.startEngine()
		w.settle()
		w.station.Dial("201")
		w.settle()
		w.a1.Answer()
		w.advance(time.Second)
		w.press(w.a1, "#5")
		if !w.a1.TalksTo(w.station) || len(w.openings) != 1 || strings.Contains(w.station.ReceivedDTMF(), "5") {
			t.Errorf("openings %v, the station got %q", w.openings, w.station.ReceivedDTMF())
		}
	})
}
