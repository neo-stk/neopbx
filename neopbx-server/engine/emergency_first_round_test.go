package engine

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
)

// backAfter is a provider whose server says nothing until so long after the test began,
// and then does with the call what b says.
func backAfter(h *routingHarness, d time.Duration, b fake.Behaviour) fake.Behaviour {
	from := h.clk.Now().Add(d)
	b.Hears = func(at time.Time) bool { return !at.Before(from) }
	return b
}

const never = 24 * time.Hour

// backAt has the check of a line answered from so long after now on.
func (l *checkedLines) backAt(endpoint string, d time.Duration) {
	from := l.h.clk.Now().Add(d)
	before := l.h.cfg.LineAnswers
	l.h.stopEngine()
	l.h.cfg.LineAnswers = func(ctx context.Context, at string, _ bool) (bool, error) {
		if at == endpoint {
			up := !l.h.clk.Now().Before(from)
			if up {
				l.comesBack(endpoint)
			}
			return up, nil
		}
		return before(ctx, at, false)
	}
	l.h.startEngine()
	l.h.settle()
}

// An emergency call leaves a server that sends nothing back after four seconds, eight over
// TCP and TLS, while the route has another hop. Once it was everywhere, each silent line
// has its turn with the whole ring time.
func TestAnEmergencyCallLeavesASilentServerAfterSeconds(t *testing.T) {
	for name, wait := range map[string]time.Duration{"UDP": serverSilence, "TCP": connectSilence} {
		t.Run(name, func(t *testing.T) {
			h, _, l := checkedHarness(t)
			onlyLines(h, "1", "2")
			l.away["trk-1"], l.away["trk-2"] = true, true
			if name == "TCP" {
				connects("1")(h.r)
				connects("2")(h.r)
			}
			h.carrierA.SetNumber("112", backAfter(h, never, answers))
			h.carrierB.SetNumber("112", backAfter(h, never, answers))
			h.a1.Dial("112")
			at := time.Duration(0)
			for _, turn := range []struct {
				after time.Duration
				dials string
			}{{wait, "1"}, {wait, "1 2"}, {DefaultEmergencyRing, "1 2 1"}, {DefaultEmergencyRing, "1 2 1 2"}, {0, "1 2 1 2 1"}} {
				h.settle()
				wantDials(t, h, turn.dials)
				if turn.after > 0 {
					h.advance(turn.after - 100*time.Millisecond)
					if got := lineDials(h); got != turn.dials {
						t.Fatalf("after %s the lines %q were dialled, want %q", at+turn.after, got, turn.dials)
					}
					h.advance(100 * time.Millisecond)
				}
				at += turn.after
			}
			h.overAndClean()
		})
	}
}

// Who said anything keeps the call for the whole ring time, and so does the only line.
func TestAnEmergencyCallStaysWithAServerThatSaidAnything(t *testing.T) {
	for name, tc := range map[string]struct {
		lines []string
		first func(h *routingHarness) fake.Behaviour
	}{
		"100 Trying":    {[]string{"1", "2"}, func(*routingHarness) fake.Behaviour { return fake.Behaviour{RespondAfter: 20 * time.Second} }},
		"183, no sound": {[]string{"1", "2"}, func(*routingHarness) fake.Behaviour { return fake.Behaviour{Progress: true, NoSound: true} }},
		"the only line": {[]string{"1"}, func(h *routingHarness) fake.Behaviour { return backAfter(h, never, answers) }},
	} {
		t.Run(name, func(t *testing.T) {
			h, _, _ := checkedHarness(t)
			onlyLines(h, tc.lines...)
			h.carrierA.SetNumber("112", tc.first(h))
			h.carrierB.SetNumber("112", answers)
			h.a1.Dial("112")
			h.advance(DefaultEmergencyRing - time.Second)
			wantDials(t, h, "1")
			h.advance(3 * time.Second)
			if len(tc.lines) > 1 {
				wantTalk(t, h, h.carrierB, "after the ring time")
			}
			h.overAndClean()
		})
	}
}

// A line whose provider says nothing, not to a check either, is not given up as long as the
// call goes on: it has its turn once it is back, also when another line rings as the last one.
func TestASilentLineIsReachedWhenItIsBackWhileAnotherRings(t *testing.T) {
	for name, back := range map[string]time.Duration{"soon": 45 * time.Second, "late": 100 * time.Second} {
		t.Run(name, func(t *testing.T) {
			h, _, l := checkedHarness(t)
			onlyLines(h, "1", "2")
			l.backAt("trk-1", back)
			h.carrierA.SetNumber("112", backAfter(h, back, answers))
			h.carrierB.SetNumber("112", rings)
			h.a1.Dial("112")
			h.settle()
			h.advance(serverSilence + time.Second)
			h.ast.Phone("trk-1").SetOnline(false) // Asterisk's own check found it gone
			h.advance(back - serverSilence - 2*time.Second)
			if h.a1.TalksTo(h.carrierA) {
				t.Fatal("line 1 has the call before it is back")
			}
			h.advance(DefaultEmergencyRing + restAgain + 5*time.Second)
			wantTalk(t, h, h.carrierA, "once line 1 is back")
			h.overAndClean()
		})
	}
}

// Asterisk refuses the only line, and its check gets no answer in time. As a last resort
// the call goes to the line's address, once: a provider that is only slow takes it.
func TestALineIsDialledByItsAddressInTheEnd(t *testing.T) {
	for name, takes := range map[string]bool{"its provider is slow": true, "its provider is gone": false} {
		t.Run(name, func(t *testing.T) {
			h, _, l := checkedHarness(t, "trk-1")
			onlyLines(h, "1")
			line := h.r.Trunks["1"]
			line.Address = "sip:203.0.113.10:5070;transport=tcp"
			h.r.Trunks["1"] = line
			l.away["trk-1"] = true
			h.carrierA.SetNumber("112", backAfter(h, map[bool]time.Duration{true: 6 * time.Second, false: never}[takes], answers))
			h.a1.Dial("112")
			h.advance(lineCheckFor + connectSilence + 2*time.Second)
			var by []string
			for _, a := range h.ast.Actions() {
				if strings.Contains(a, "trk-1/sip:") {
					by = append(by, a[strings.LastIndex(a, " ")+1:])
				}
			}
			if len(by) != 1 || by[0] != "PJSIP/trk-1/sip:112@203.0.113.10:5070;transport=tcp" {
				t.Fatalf("dialled by address: %q", by)
			}
			if h.a1.TalksTo(h.carrierA) != takes {
				t.Errorf("a1 talks to line 1: %v, want %v", !takes, takes)
			}
			h.overAndClean()
		})
	}
}

// The server restarts during the short first round: the next one gives the silent line its
// turn, whether the next line was dialled already or the hang-up is just out.
func TestTheSilentLineHasItsTurnAfterARestart(t *testing.T) {
	for name, tc := range map[string]struct {
		behind bool // the saved state is that of before the silent line was left
	}{"the state is saved": {}, "the state is behind": {behind: true}} {
		t.Run(name, func(t *testing.T) {
			h, _, _ := checkedHarness(t)
			onlyLines(h, "1", "2")
			h.carrierA.SetNumber("112", backAfter(h, 20*time.Second, answers))
			h.carrierB.SetNumber("112", rings)
			h.a1.Dial("112")
			h.settle()
			old := snapshots(h)
			h.advance(serverSilence + time.Second)
			wantDials(t, h, "1 2")
			h.restart(func() {
				if tc.behind {
					putSnapshots(h, old)
				}
			})
			h.advance(14 * time.Second)
			h.carrierB.Refuse(asterisk.CauseCongestion)
			h.advance(20 * time.Second)
			wantTalk(t, h, h.carrierA, "after the restart")
			h.overAndClean()
		})
	}
}

// Asterisk calls a line available for up to a minute after its provider went silent. A line
// that rings is not left for it: the call goes there only once the provider answers anew.
func TestALineThatRingsIsNotLeftForOneThatIsGone(t *testing.T) {
	h, _, _ := checkedHarness(t)
	onlyLines(h, "1", "2")
	h.stopEngine()
	h.cfg.LineAnswers = func(_ context.Context, _ string, anew bool) (bool, error) { return !anew, nil }
	h.startEngine()
	h.settle()
	h.carrierA.SetNumber("112", backAfter(h, never, answers))
	h.carrierB.SetNumber("112", rings)
	h.a1.Dial("112")
	// Each once, line 1 with its whole time, both again, and then line 2 as the last one
	h.advance(serverSilence + 4*DefaultEmergencyRing)
	dials := lineDials(h)
	if h.carrierB.Calls() != 1 {
		t.Fatalf("line 2 does not ring, dialled %q", dials)
	}
	h.advance(80 * time.Second)
	if wantDials(t, h, dials); h.carrierB.Calls() != 1 {
		t.Error("line 2 was hung up for a line that is gone")
	}
	h.overAndClean()
}

// A line Asterisk refused in the short first round has its turn among the silent ones, in
// the route's order: not only once the last of them had its whole ring time.
func TestALineThatWasRefusedHasItsTurnAmongTheSilentOnes(t *testing.T) {
	h, third, l := checkedHarness(t, "trk-2")
	l.away["trk-1"], l.away["trk-2"], l.away["trk-3"] = true, true, true
	h.carrierA.SetNumber("112", backAfter(h, never, answers))
	h.carrierB.SetNumber("112", answers)
	third.SetNumber("112", backAfter(h, never, answers))
	h.a1.Dial("112")
	h.advance(2*serverSilence + time.Second)
	wantDials(t, h, "1 2 3 1")
	h.ast.Phone("trk-2").SetOnline(true) // Asterisk's own check found it
	h.advance(DefaultEmergencyRing)
	wantDials(t, h, "1 2 3 1 2")
	h.advance(2 * time.Second)
	wantTalk(t, h, h.carrierB, "at its turn")
	h.overAndClean()
}

// Asterisk refuses a silent line at its turn after the short first round, since its own check
// found it gone meanwhile. Without that round the call would have been out there by then, so
// the line is checked for as long as it would have rung, and has the call once it is back.
func TestALineRefusedForComingLaterIsCheckedForItsWholeTime(t *testing.T) {
	h, _, l := checkedHarness(t)
	onlyLines(h, "1", "2")
	l.away["trk-1"] = true
	l.backAt("trk-2", 40*time.Second)
	h.carrierA.SetNumber("112", backAfter(h, 14*time.Second, refuses))
	h.carrierB.SetNumber("112", backAfter(h, 40*time.Second, answers))
	h.a1.Dial("112")
	h.settle()
	h.advance(12 * time.Second)
	wantDials(t, h, "1 2 1")
	lineGoes(h, "trk-2")
	h.advance(8 * time.Second)
	wantDials(t, h, "1 2 1 2")
	h.advance(23 * time.Second)
	wantDials(t, h, "1 2 1 2 2")
	wantTalk(t, h, h.carrierB, "once line 2 is back")
	h.overAndClean()
}

// lineGoes is Asterisk's own check of a line that gets no answer: it refuses the line then.
func lineGoes(h *routingHarness, endpoint string) {
	h.ast.Phone(endpoint).SetOnline(false)
	h.ast.Tell(asterisk.ContactStatusChange{Endpoint: asterisk.Endpoint{Tech: "PJSIP", Resource: endpoint},
		Contact: asterisk.Contact{URI: "sip:" + endpoint + "@203.0.113.10:5060", AOR: endpoint, Status: asterisk.ContactUnreachable}})
}

// Both lines are gone, their checks fail, and the call goes to their addresses. One is back
// by the time the other had its try: before the call ends each is checked once more.
func TestALineThatCameBackIsFoundBeforeTheCallEnds(t *testing.T) {
	for name, back := range map[string]time.Duration{"it is back": lineCheckFor + connectSilence + 4*time.Second, "it is not": never} {
		t.Run(name, func(t *testing.T) {
			h, _, l := checkedHarness(t, "trk-1", "trk-2")
			onlyLines(h, "1", "2")
			for id, address := range map[string]string{"1": "sip:203.0.113.10:5060", "2": "sip:203.0.113.11:5060"} {
				line := h.r.Trunks[id]
				line.Address = address
				h.r.Trunks[id] = line
			}
			l.away["trk-2"] = true
			l.backAt("trk-1", back)
			h.carrierA.SetNumber("112", backAfter(h, back, answers))
			h.carrierB.SetNumber("112", backAfter(h, never, answers))
			h.a1.Dial("112")
			h.settle()
			h.advance(lineCheckFor + 2*connectSilence + 2*time.Second)
			if back == never {
				h.advance(lineCheckFor + 15*time.Second)
				if h.a1.Calls() != 0 {
					t.Errorf("the call goes on, dialled %q", lineDials(h))
				}
				h.assertClean()
				return
			}
			h.advance(lineCheckFor)
			wantTalk(t, h, h.carrierA, "before the call ends")
			h.overAndClean()
		})
	}
}
