package engine

import (
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
)

// checkedLines answers for the checks of refused lines: a line comes back when it
// is asked about, unless it is in away. Those in held wait for tell.
type checkedLines struct {
	h     *routingHarness
	mu    sync.Mutex
	asked []string
	away  map[string]bool
	held  map[string]chan bool
}

func (l *checkedLines) answers(ctx context.Context, endpoint string, _ bool) (bool, error) {
	l.mu.Lock()
	l.asked = append(l.asked, endpoint)
	up, held := !l.away[endpoint], l.held[endpoint]
	l.mu.Unlock()
	if held != nil {
		select {
		case up = <-held:
		case <-ctx.Done():
			return false, nil
		}
	}
	if up {
		l.comesBack(endpoint)
	}
	return up, nil
}

// comesBack is a line whose check Asterisk got an answer to. Its endpoint for
// locations has the same address.
func (l *checkedLines) comesBack(endpoint string) {
	l.h.ast.Phone(endpoint).SetOnline(true)
	if loc := l.h.ast.Phone(endpoint + LocationSuffix); loc != nil {
		loc.SetOnline(true)
	}
}

// hold keeps the next answers about lines back.
func (l *checkedLines) hold(endpoints ...string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.held = map[string]chan bool{}
	for _, e := range endpoints {
		l.held[e] = make(chan bool)
	}
}

// tell answers a check that is held, and waits until the engine has the answer.
func (l *checkedLines) tell(endpoint string, up bool) {
	l.h.t.Helper()
	l.mu.Lock()
	held := l.held[endpoint]
	l.mu.Unlock()
	held <- up
	for out := true; out; time.Sleep(time.Millisecond) {
		out = false
		if err := l.h.eng.Exec(l.h.t.Context(), func() {
			for _, c := range l.h.eng.calls {
				if o, ok := c.app.(*OutboundDial); ok {
					out = slices.ContainsFunc(o.refused, func(r *refusedHop) bool { return r.endpoint() == endpoint && r.answered.IsZero() })
				}
			}
		}); err != nil {
			l.h.t.Fatal(err)
		}
	}
	l.h.handled()
}

// waitAnswered waits until the engine knows that the provider of a line answered.
func waitAnswered(t *testing.T, h *routingHarness, endpoint string) {
	t.Helper()
	for end := time.Now().Add(5 * time.Second); ; time.Sleep(time.Millisecond) {
		up := false
		if err := h.eng.Exec(t.Context(), func() {
			for _, c := range h.eng.calls {
				if o, ok := c.app.(*OutboundDial); ok {
					up = slices.ContainsFunc(o.refused, func(r *refusedHop) bool { return r.endpoint() == endpoint && !r.answered.IsZero() })
				}
			}
		}); err != nil || up {
			return
		} else if time.Now().After(end) {
			t.Fatalf("%s did not answer its check", endpoint)
		}
	}
}

// staysAway has every later check of a line find it gone at once.
func (l *checkedLines) staysAway(endpoint string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.away[endpoint] = true
	delete(l.held, endpoint)
}

func (l *checkedLines) count() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return len(l.asked)
}

// waitAsked waits until n checks went out.
func (l *checkedLines) waitAsked(t *testing.T, n int) {
	t.Helper()
	for end := time.Now().Add(5 * time.Second); l.count() < n; time.Sleep(time.Millisecond) {
		if time.Now().After(end) {
			t.Fatalf("%d checks went out, want %d", l.count(), n)
		}
	}
}

// checkedHarness is a routing harness with a third line that rings on 112, whose
// lines out Asterisk refuses to dial from the start on, since their last check got
// no answer.
func checkedHarness(t *testing.T, out ...string) (*routingHarness, *fake.Phone, *checkedLines) {
	t.Helper()
	h, third := withLine3(t)
	l := &checkedLines{h: h, away: map[string]bool{}}
	h.stopEngine()
	h.cfg.LineAnswers = l.answers
	h.startEngine()
	for _, line := range out {
		h.ast.Phone(line).SetOnline(false)
	}
	return h, third, l
}

func onlyLines(h *routingHarness, ids ...string) {
	for id := range h.r.Trunks {
		if !slices.Contains(ids, id) {
			delete(h.r.Trunks, id)
		}
	}
}

// lineDials lists the lines Asterisk was asked to dial, in order.
func lineDials(h *routingHarness) string {
	var out []string
	for _, a := range h.ast.Actions() {
		if _, endpoint, ok := strings.Cut(a, "@trk-"); ok && strings.HasPrefix(a, "originate ") {
			out = append(out, endpoint)
		}
	}
	return strings.Join(out, " ")
}

func wantDials(t *testing.T, h *routingHarness, want string) {
	t.Helper()
	if got := lineDials(h); got != want {
		t.Fatalf("Asterisk was asked to dial the lines %q, want %q", got, want)
	}
}

func (h *routingHarness) overAndClean() {
	h.t.Helper()
	h.a1.HangUp()
	h.settle()
	h.advance(time.Minute)
	h.assertClean()
}

var (
	refuses = fake.Behaviour{FailCause: asterisk.CauseCongestion}
	rings   = fake.Behaviour{AnswerAfter: time.Hour}
	answers = fake.Behaviour{AnswerAfter: time.Second}
)

// Asterisk refuses to dial a line whose last check got no answer. An emergency
// call goes on to the next one at once, and when no other took it, every line that
// was refused is checked again; those whose provider answers now are dialled in
// the route's order (#3224).
func TestAnEmergencyCallTriesTheLinesAsteriskRefused(t *testing.T) {
	for _, tc := range []struct {
		name      string
		lines     string
		out, away string
		b         [3]fake.Behaviour
		checks    int
		dials     string
		on        string
	}{
		{"one line", "1", "1", "", [3]fake.Behaviour{answers}, 1, "1 1", "1"},
		{"another takes the call", "12", "1", "", [3]fake.Behaviour{answers, answers}, 0, "1 2", "2"},
		{"the first, and the second refuses", "12", "1", "", [3]fake.Behaviour{answers, refuses}, 1, "1 2 1", "1"},
		{"the second, and the first refuses", "12", "2", "", [3]fake.Behaviour{refuses, answers}, 1, "1 2 2", "2"},
		{"both", "12", "12", "", [3]fake.Behaviour{answers, answers}, 2, "1 2 1", "1"},
		{"both, and the first refuses", "12", "12", "", [3]fake.Behaviour{refuses, answers}, 2, "1 2 1 2", "2"},
		{"both, and one is gone", "12", "12", "1", [3]fake.Behaviour{answers, answers}, 2, "1 2 2", "2"},
		{"three, and the first two are gone", "123", "123", "12", [3]fake.Behaviour{answers, answers, answers}, 3, "1 2 3 3", "3"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var out []string
			for _, id := range tc.out {
				out = append(out, "trk-"+string(id))
			}
			h, _, l := checkedHarness(t, out...)
			onlyLines(h, strings.Split(tc.lines, "")...)
			for _, id := range tc.away {
				l.away["trk-"+string(id)] = true
			}
			for i, b := range tc.b {
				h.ast.Phone(fmt.Sprintf("trk-%d", i+1)).SetNumber("112", b)
			}
			h.a1.Dial("112")
			h.advance(2 * time.Second)
			wantDials(t, h, tc.dials)
			if !h.a1.TalksTo(h.ast.Phone("trk-"+tc.on)) || l.count() != tc.checks {
				t.Fatalf("a1 does not talk to line %s after %d checks, want %d: %+v", tc.on, l.count(), tc.checks, h.call("c1"))
			}
			h.a1.HangUp()
			h.settle()
			if rec := h.call("c1"); rec.TrunkID != tc.on || rec.Outcome != OutcomeAnswered {
				t.Errorf("record %+v", rec)
			}
			h.assertClean()
		})
	}
}

// A line's second server is a hop of its own: refused, it is checked and dialled,
// and its line's first server is not dialled again.
func TestAnEmergencyCallTriesALinesRefusedSecondServer(t *testing.T) {
	h, _, l := checkedHarness(t)
	onlyLines(h, "1", "2")
	line := h.r.Trunks["1"]
	line.Second = true
	h.r.Trunks["1"] = line
	second := h.ast.AddPhone("trk-1"+SecondServerSuffix, asterisk.Party{}, answers)
	second.SetOnline(false)
	h.carrierA.SetNumber("112", refuses)
	h.carrierB.SetNumber("112", refuses)
	h.a1.Dial("112")
	h.advance(2 * time.Second)
	wantDials(t, h, "1 1-2 2 1-2")
	if !h.a1.TalksTo(second) || !slices.Equal(l.asked, []string{"trk-1-2"}) {
		t.Errorf("a1 talks to the second server: %v, checked %v", h.a1.TalksTo(second), l.asked)
	}
	h.overAndClean()
}

// The call carries the caller's location again after the check, and goes out
// without it only where it would have before.
func TestARefusedLineGetsTheLocationAfterItsCheck(t *testing.T) {
	for name, tc := range map[string]struct {
		takes bool
		dials string
	}{
		"the provider takes it": {true, "1-loc 1 1-loc"},
		"it does not":           {false, "1-loc 1 1-loc 1"},
	} {
		t.Run(name, func(t *testing.T) {
			h, _, l := checkedHarness(t, "trk-1")
			onlyLines(h, "1")
			h.stopEngine()
			h.cfg.EmergencyLocation = func(string) string { return fifthAvenue }
			h.startEngine()
			line := h.r.Trunks["1"]
			line.SendsLocation = true
			h.r.Trunks["1"] = line
			on := h.ast.AddPhone("trk-1"+LocationSuffix, asterisk.Party{}, answers)
			on.SetOnline(false)
			if !tc.takes {
				on.SetNumber("112", refuses)
				on = h.carrierA
			}
			h.a1.Dial("112")
			h.advance(2 * time.Second)
			wantDials(t, h, tc.dials)
			if !h.a1.TalksTo(on) || !slices.Equal(l.asked, []string{"trk-1"}) {
				t.Errorf("connected %v, checked %v", h.a1.TalksTo(on), l.asked)
			}
			h.overAndClean()
		})
	}
}

// Line 1 only rings and is left, Asterisk refuses line 2. Its provider answers the
// check: line 2 rings for the ring time per line before the call goes back to both,
// and the last one rings long.
func TestAnEmergencyCallTriesARefusedLineBeforeItGoesBack(t *testing.T) {
	h, _, _ := checkedHarness(t, "trk-2")
	endsAtTwoMinutes(h)
	onlyLines(h, "1", "2")
	h.carrierA.SetNumber("112", rings)
	h.carrierB.SetNumber("112", rings)
	h.a1.Dial("112")
	for _, dials := range []string{"1 2 2", "1 2 2 1", "1 2 2 1 2"} {
		h.advance(DefaultEmergencyRing)
		wantDials(t, h, dials)
	}
	h.advance(2*time.Minute - time.Second)
	if h.carrierB.Calls() != 1 {
		t.Fatal("the last line was cut before the outbound ring time")
	}
	h.advance(time.Second)
	if rec := h.call("c1"); rec.Outcome != OutcomeNoAnswer {
		t.Errorf("record %+v", rec)
	}
	wantDials(t, h, "1 2 2 1 2")
	h.assertClean()
}

// The longest ring time per line is the outbound ring time: the call still goes on
// to the next line, and to a refused one, instead of ending with the first.
func TestAnEmergencyCallGoesOnAfterTheLongestRingTime(t *testing.T) {
	for _, out := range []string{"trk-1", "trk-2"} {
		t.Run(out, func(t *testing.T) {
			h, _, _ := checkedHarness(t, out)
			onlyLines(h, "1", "2")
			h.r.EmergencyRing = h.eng.cfg.OutboundRingTimeout
			on := h.ast.Phone(out)
			for _, line := range []*fake.Phone{h.carrierA, h.carrierB} {
				line.SetNumber("112", rings)
			}
			on.SetNumber("112", answers)
			h.a1.Dial("112")
			h.advance(h.eng.cfg.OutboundRingTimeout + 2*time.Second)
			if !h.a1.TalksTo(on) {
				t.Errorf("the call did not go on: %q, %+v", lineDials(h), h.call("c1"))
			}
			h.overAndClean()
		})
	}
}

// A line that rings is not hung up for one that is dead: at its ring time the
// refused ones are checked while it rings on. It rings as the last line when no
// provider answers, and gives way when one does.
func TestARingingLineIsKeptWhileTheRefusedOnesAreChecked(t *testing.T) {
	for _, up := range []bool{false, true} {
		t.Run(fmt.Sprintf("line 1 is back %v", up), func(t *testing.T) {
			h, _, l := checkedHarness(t, "trk-1")
			endsAtTwoMinutes(h)
			onlyLines(h, "1", "2")
			h.carrierB.SetNumber("112", rings)
			l.hold("trk-1")
			port := &oneLinePort{Port: h.ast, h: h, side: func(what string) { t.Errorf("dialled %s", what) }}
			h.stopEngine()
			h.cfg.Asterisk = port
			h.startEngine()
			h.a1.Dial("112")
			h.advance(DefaultEmergencyRing - time.Second)
			if port.limit < h.eng.cfg.OutboundRingTimeout+silentFor {
				t.Errorf("Asterisk ends line 2, which may be the last one, after %s", port.limit)
			}
			if l.count() != 0 {
				t.Fatal("line 1 was checked while the other had its ring time")
			}
			h.clk.Advance(time.Second)
			l.waitAsked(t, 1)
			h.handled()
			if h.carrierB.Calls() != 1 {
				t.Fatal("line 2 was hung up before the check was over")
			}
			if l.tell("trk-1", up); !up {
				l.staysAway("trk-1")
			}
			if up {
				h.advance(2 * time.Second)
				wantDials(t, h, "1 2 1")
				if !h.a1.TalksTo(h.carrierA) || h.carrierB.Calls() != 0 {
					t.Errorf("a1 talks to line 1: %v, line 2 has %d calls", h.a1.TalksTo(h.carrierA), h.carrierB.Calls())
				}
				h.overAndClean()
				return
			}
			h.advance(2*time.Minute - DefaultEmergencyRing - time.Second)
			if h.carrierB.Calls() != 1 {
				t.Fatal("the last line was cut before the outbound ring time")
			}
			h.advance(time.Second)
			wantDials(t, h, "1 2")
			if rec := h.call("c1"); rec.Outcome != OutcomeNoAnswer {
				t.Errorf("record %+v", rec)
			}
			h.assertClean()
		})
	}
}

// Both lines are checked at once. The second answers first: the first has a moment
// to come before it, but the call does not wait for a slow one. What the first
// answers while the second rings dials nothing beside it, and counts once the
// second failed.
func TestTheChecksOfRefusedLinesKeepTheOrderAndWaitForNoSlowOne(t *testing.T) {
	start := func(t *testing.T) (*routingHarness, *checkedLines) {
		h, _, l := checkedHarness(t, "trk-1", "trk-2")
		onlyLines(h, "1", "2")
		h.carrierA.SetNumber("112", answers)
		h.carrierB.SetNumber("112", rings)
		l.hold("trk-1", "trk-2")
		h.a1.Dial("112")
		l.waitAsked(t, 2)
		l.tell("trk-2", true)
		wantDials(t, h, "1 2")
		return h, l
	}
	t.Run("a moment later", func(t *testing.T) {
		h, l := start(t)
		l.tell("trk-1", true)
		h.advance(2 * time.Second)
		wantDials(t, h, "1 2 1")
		h.overAndClean()
	})
	t.Run("late", func(t *testing.T) {
		h, l := start(t)
		h.clk.Advance(lineOrderFor)
		h.handled()
		wantDials(t, h, "1 2 2")
		l.tell("trk-1", true)
		h.advance(2 * time.Second)
		wantDials(t, h, "1 2 2")
		h.carrierB.Refuse(asterisk.CauseCongestion)
		h.advance(2 * time.Second)
		wantDials(t, h, "1 2 2 1")
		if !h.a1.TalksTo(h.carrierA) {
			t.Error("a1 does not talk to line 1")
		}
		h.overAndClean()
	})
	// The line that rings turns out to be the last one
	t.Run("gone", func(t *testing.T) {
		h, l := start(t)
		h.clk.Advance(lineOrderFor)
		h.handled()
		l.tell("trk-1", false)
		l.staysAway("trk-1")
		h.advance(2*time.Minute - time.Second)
		if wantDials(t, h, "1 2 2"); h.carrierB.Calls() != 1 {
			t.Fatal("the last line was cut before the outbound ring time")
		}
		h.overAndClean()
	})
}

// The last line failed just before the end of its ring time, and another is checked:
// that end does not bring the line back that failed.
func TestTheRingTimeOfALineThatFailedEndsNoCheck(t *testing.T) {
	h, _, l := checkedHarness(t, "trk-1")
	onlyLines(h, "1", "2")
	h.carrierB.SetNumber("112", rings)
	l.hold("trk-1")
	h.a1.Dial("112")
	h.advance(DefaultEmergencyRing - time.Second)
	h.carrierB.Refuse(asterisk.CauseCongestion)
	l.waitAsked(t, 1)
	h.handled()
	h.clk.Advance(2 * time.Second)
	h.handled()
	l.tell("trk-1", false)
	h.settle()
	wantDials(t, h, "1 2")
	if rec := h.call("c1"); rec.Outcome != OutcomeTrunksFailed {
		t.Errorf("record %+v", rec)
	}
	h.overAndClean()
}

// Asterisk refuses the first line again after its provider answered: checked once
// more, it keeps its place before the second.
func TestALineRefusedAfterItsCheckKeepsItsPlace(t *testing.T) {
	h, _, l := checkedHarness(t, "trk-1", "trk-2")
	onlyLines(h, "1", "2")
	h.stopEngine()
	var mu sync.Mutex
	asked := 0
	h.cfg.LineAnswers = func(_ context.Context, endpoint string, _ bool) (bool, error) {
		mu.Lock()
		defer mu.Unlock()
		if endpoint == "trk-1" {
			if asked++; asked == 1 {
				return true, nil // and still refused
			}
		}
		l.comesBack(endpoint)
		return true, nil
	}
	h.startEngine()
	h.a1.Dial("112")
	h.advance(2 * time.Second)
	wantDials(t, h, "1 2 1 1")
	h.overAndClean()
}

// All checks share four seconds, also with a line whose dial is refused again.
func TestTheChecksOfRefusedLinesShareTheirTime(t *testing.T) {
	h, _, l := checkedHarness(t, "trk-1", "trk-2", "trk-3")
	l.hold("trk-1", "trk-2", "trk-3")
	h.a1.Dial("112")
	l.waitAsked(t, 3)
	began := time.Now()
	for h.call("c1").EndedAt.IsZero() && time.Since(began) < 5*lineCheckFor {
		time.Sleep(10 * time.Millisecond)
	}
	// One after the other they would take three times as long
	if took := time.Since(began); took < lineCheckFor-time.Second || took > 2*lineCheckFor {
		t.Errorf("the call ended after %s", took)
	}
	h.settle()
	if rec := h.call("c1"); rec.Outcome != OutcomeTrunksFailed {
		t.Errorf("record %+v", rec)
	}
	wantDials(t, h, "1 2 3")
	h.advance(time.Minute)
	h.assertClean()
}

// Where the check changes nothing the call ends as it did without one: the
// provider does not answer it, or Asterisk refuses the line again, which gets one
// more check. An ordinary call is not checked.
func TestACallThatNoCheckHelpsEndsAsBefore(t *testing.T) {
	for _, tc := range []struct {
		name, number string
		up           bool
		checks       int
		dials        string
	}{
		{"no answer", "112", false, 1, "1"},
		{"refused again", "112", true, 2, "1 1 1"},
		{"an ordinary call", "03023125999", true, 0, "1"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h, _, _ := checkedHarness(t, "trk-1")
			onlyLines(h, "1")
			checks := 0
			h.stopEngine()
			h.cfg.LineAnswers = func(context.Context, string, bool) (bool, error) { checks++; return tc.up, nil }
			h.startEngine()
			h.a1.Dial(tc.number)
			h.advance(time.Second)
			if rec := h.call("c1"); rec.Outcome != OutcomeTrunksFailed || checks != tc.checks {
				t.Errorf("%d checks, want %d; record %+v", checks, tc.checks, rec)
			}
			wantDials(t, h, tc.dials)
			h.advance(time.Minute)
			h.assertClean()
		})
	}
}

// The call is over, or somewhere else, before the check is: an answer that comes
// then dials nothing.
func TestACallThatLeftItsLinesCheckDialsNothing(t *testing.T) {
	for name, leave := range map[string]func(h *routingHarness){
		"the caller hangs up": func(h *routingHarness) { h.a1.HangUp() },
		"another application": func(h *routingHarness) {
			if err := h.eng.Exec(h.t.Context(), func() {
				for _, c := range h.eng.calls {
					c.Enter(NewRingExtension(h.bob, time.Minute))
				}
			}); err != nil {
				h.t.Fatal(err)
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			h, _, l := checkedHarness(t, "trk-1")
			onlyLines(h, "1")
			l.hold("trk-1")
			h.a1.Dial("112")
			l.waitAsked(t, 1)
			leave(h)
			h.handled()
			l.tell("trk-1", true)
			h.advance(5 * time.Second)
			wantDials(t, h, "1")
			h.overAndClean()
		})
	}
}

// Asterisk gives no answer to a dial: that line is dialled once it answers, before
// the refused one is checked, also while the connection is gone as a check ends.
func TestARefusedLineBesideAnAsteriskThatDoesNotAnswer(t *testing.T) {
	t.Run("to a dial", func(t *testing.T) {
		h, _, l := checkedHarness(t, "trk-2")
		onlyLines(h, "1", "2")
		h.stopEngine()
		h.cfg.CommandTimeout = 100 * time.Millisecond
		h.startEngine()
		h.ast.Stall("originate", 1) // of line 1
		h.a1.Dial("112")
		h.advance(2 * time.Second)
		wantDials(t, h, "2 1")
		if !h.a1.TalksTo(h.carrierA) || l.count() != 0 {
			t.Errorf("a1 talks to line 1: %v after %d checks", h.a1.TalksTo(h.carrierA), l.count())
		}
		h.overAndClean()
	})
	t.Run("as the check ends", func(t *testing.T) {
		h, _, l := checkedHarness(t, "trk-1")
		onlyLines(h, "1")
		l.hold("trk-1")
		h.a1.Dial("112")
		l.waitAsked(t, 1)
		h.ast.Disconnect()
		h.handled()
		l.tell("trk-1", true)
		h.clk.Advance(2 * time.Second)
		h.handled()
		h.ast.Reconnect()
		h.advance(5 * time.Second)
		if !h.a1.TalksTo(h.carrierA) || len(h.carrierA.Dials()) != 1 {
			t.Errorf("a1 talks to line 1: %v, dialled %q", h.a1.TalksTo(h.carrierA), lineDials(h))
		}
		h.overAndClean()
	})
}

// savedWith waits until the call's state in Asterisk has this in it.
func savedWith(t *testing.T, h *routingHarness, want string) {
	t.Helper()
	for end := time.Now().Add(5 * time.Second); ; time.Sleep(time.Millisecond) {
		h.handled()
		state := fmt.Sprint(snapshots(h))
		if strings.Contains(state, want) {
			return
		} else if time.Now().After(end) {
			t.Fatalf("the call was not saved with %s: %s", want, state)
		}
	}
}

const refusedLine1 = `{"line":"1","refused":true}`

// The server restarts before, during and after the check: the new one has the
// refused line, and dials it once.
func TestARefusedLineOutlastsARestart(t *testing.T) {
	connected := func(t *testing.T, h *routingHarness, dials string) {
		t.Helper()
		h.advance(5 * time.Second)
		wantDials(t, h, dials)
		if !h.a1.TalksTo(h.carrierA) {
			t.Errorf("a1 does not talk to line 1: %+v", h.call("c1"))
		}
		h.overAndClean()
	}
	t.Run("before it", func(t *testing.T) {
		h, _, _ := checkedHarness(t, "trk-1")
		onlyLines(h, "1", "2")
		h.carrierB.SetNumber("112", rings)
		h.a1.Dial("112")
		h.settle()
		savedWith(t, h, refusedLine1)
		h.restart(nil)
		h.carrierB.Refuse(asterisk.CauseCongestion)
		connected(t, h, "1 2 1")
	})
	t.Run("during it", func(t *testing.T) {
		h, _, l := checkedHarness(t, "trk-1")
		onlyLines(h, "1")
		l.hold("trk-1")
		h.a1.Dial("112")
		l.waitAsked(t, 1)
		savedWith(t, h, refusedLine1)
		h.stopEngine()
		l.hold()
		h.startEngine()
		h.ast.Disconnect()
		h.ast.Reconnect()
		connected(t, h, "1 1")
	})
	t.Run("during it, with a line that rings", func(t *testing.T) {
		h, _, l := checkedHarness(t, "trk-1")
		onlyLines(h, "1", "2")
		h.carrierB.SetNumber("112", rings)
		l.hold("trk-1")
		h.a1.Dial("112")
		h.advance(DefaultEmergencyRing - time.Second)
		h.clk.Advance(time.Second)
		l.waitAsked(t, 1)
		h.stopEngine()
		l.hold()
		h.startEngine()
		h.ast.Disconnect()
		h.ast.Reconnect()
		connected(t, h, "1 2 1")
	})
	// The new leg is not in the state the server left behind
	t.Run("after it", func(t *testing.T) {
		h, _, l := checkedHarness(t, "trk-1")
		onlyLines(h, "1", "2")
		h.carrierA.SetNumber("112", rings)
		h.carrierB.SetNumber("112", refuses)
		l.hold("trk-1")
		h.a1.Dial("112")
		l.waitAsked(t, 1)
		savedWith(t, h, refusedLine1)
		old := snapshots(h)
		l.tell("trk-1", true)
		h.settle()
		l.hold()
		h.restart(func() { putSnapshots(h, old) })
		h.advance(DefaultEmergencyRing + 5*time.Second)
		if h.carrierA.Calls() != 1 {
			t.Error("line 1 does not ring any more")
		}
		wantDials(t, h, "1 2 1")
		h.overAndClean()
	})
}

// The server restarts, and learns only later that a line rings which its last state
// does not name: it has the ring time per line, since another is still to be checked.
func TestALineLearnedLateLeavesTheCallToARefusedOne(t *testing.T) {
	h, third, _ := checkedHarness(t, "trk-1")
	h.carrierB.SetNumber("112", rings)
	h.a1.Dial("112")
	h.settle()
	savedWith(t, h, refusedLine1)
	old := snapshots(h)
	h.carrierB.Refuse(asterisk.CauseCongestion)
	h.advance(time.Second)
	h.restart(func() {
		putSnapshots(h, old)
		h.ast.FailChannelReads(lineChannel(h, "3"), 1)
	})
	h.advance(DefaultEmergencyRing - 5*time.Second)
	if wantDials(t, h, "1 2 3"); third.Calls() != 1 {
		t.Fatal("line 3 does not ring")
	}
	// Line 3 is still in the route too (rule 5)
	h.advance(10 * time.Second)
	wantDials(t, h, "1 2 3 3")
	h.advance(DefaultEmergencyRing)
	wantDials(t, h, "1 2 3 3 1")
	if !h.a1.TalksTo(h.carrierA) {
		t.Error("a1 does not talk to line 1")
	}
	h.overAndClean()
}

// A server of 1.2.1 has a refused line among those of the round, and one of any
// 1.2 reads ours as a line that was left. Both are gone back to, and checked where
// Asterisk refuses them again.
func TestARefusedLineInTheStateOfAnotherVersion(t *testing.T) {
	for name, edit := range map[string]func(dial map[string]any){
		"written by 1.2.1": func(d map[string]any) {
			delete(d, "left")
			d["again"] = []map[string]any{{"line": "1"}}
		},
		"read as 1.2 does": func(d map[string]any) { d["left"] = []map[string]any{{"line": "1"}} },
	} {
		t.Run(name, func(t *testing.T) {
			h, _, l := checkedHarness(t, "trk-1")
			onlyLines(h, "1")
			l.hold("trk-1")
			h.a1.Dial("112")
			l.waitAsked(t, 1)
			savedWith(t, h, refusedLine1)
			h.restart(func() {
				l.hold()
				editSnapshots(t, h, func(m map[string]any) { edit(m["dial"].(map[string]any)) })
			})
			h.advance(5 * time.Second)
			wantDials(t, h, "1 1 1")
			if !h.a1.TalksTo(h.carrierA) || l.count() != 2 {
				t.Errorf("a1 talks to line 1: %v after %d checks", h.a1.TalksTo(h.carrierA), l.count())
			}
			h.overAndClean()
		})
	}
}

// Asterisk stands still while a line is checked: nobody knows whether its provider
// answers, so it is checked anew once Asterisk goes on, and a line that rings
// meanwhile is kept. An Asterisk that never does ends the call.
func TestALineIsCheckedAnewWhenAsteriskStoodStill(t *testing.T) {
	start := func(t *testing.T, stands int, up bool, lines ...string) (*routingHarness, func() int) {
		h, _, l := checkedHarness(t, "trk-1")
		onlyLines(h, lines...)
		h.carrierB.SetNumber("112", rings)
		var checks atomic.Int64
		h.stopEngine()
		h.cfg.LineAnswers = func(ctx context.Context, _ string, _ bool) (bool, error) {
			n := checks.Add(1) - int64(stands)
			if n <= 0 {
				h.clk.Advance(lineCheckFor - time.Millisecond)
				return false, errNoAnswer
			}
			select {
			case <-ctx.Done():
				return false, nil // it had no time
			case <-time.After(10 * time.Millisecond):
			}
			if up && n == 2 { // refused once more after the first
				l.comesBack("trk-1")
			}
			return up, nil
		}
		h.startEngine()
		h.a1.Dial("112")
		h.settle()
		return h, func() int { return int(checks.Load()) }
	}
	t.Run("it goes on", func(t *testing.T) {
		h, checks := start(t, 3, true, "1")
		h.advance(2 * time.Second)
		if wantDials(t, h, "1 1 1"); !h.a1.TalksTo(h.carrierA) || checks() != 5 {
			t.Errorf("a1 talks to line 1: %v after %d checks", h.a1.TalksTo(h.carrierA), checks())
		}
		h.overAndClean()
	})
	t.Run("it never does", func(t *testing.T) {
		h, checks := start(t, 1000, true, "1")
		h.advance(time.Second)
		if rec := h.call("c1"); rec.Outcome != OutcomeTrunksFailed || checks() != lineStands+1 {
			t.Errorf("%d checks of 4 seconds, want them for %s; record %+v", checks(), silentFor, rec)
		}
		h.overAndClean()
	})
	t.Run("beside a line that rings", func(t *testing.T) {
		h, checks := start(t, 1, false, "1", "2")
		h.advance(DefaultEmergencyRing)
		h.advance(time.Second)
		if wantDials(t, h, "1 2"); h.carrierB.Calls() != 1 || checks() != 2 {
			t.Errorf("line 2 has %d calls after %d checks, want one after 2", h.carrierB.Calls(), checks())
		}
		h.overAndClean()
	})
}

// dialsLost is an Asterisk that gives no answer to the n-th dial of an endpoint.
type dialsLost struct {
	asterisk.Port
	mu   sync.Mutex
	lost map[string]int
}

func (p *dialsLost) Originate(ctx context.Context, req asterisk.OriginateRequest) (asterisk.Channel, error) {
	_, endpoint, _ := strings.Cut(req.Endpoint, "@")
	p.mu.Lock()
	p.lost[endpoint]--
	lost := p.lost[endpoint] == 0
	p.mu.Unlock()
	if lost {
		return asterisk.Channel{}, errNoAnswer
	}
	return p.Port.Originate(ctx, req)
}

func losesDials(h *routingHarness, lost map[string]int) {
	h.stopEngine()
	h.cfg.Asterisk = &dialsLost{Port: h.ast, lost: lost}
	h.startEngine()
}

// Asterisk gave no answer to the dial of line 1 early on, and gives none to that of
// line 2 after its check either: line 2, whose provider is there, has its time to
// be dialled again all the same.
func TestACheckedLineIsDialledAgainWhenAsteriskDidNotAnswer(t *testing.T) {
	h, _, _ := checkedHarness(t, "trk-2")
	onlyLines(h, "1", "2")
	losesDials(h, map[string]int{"trk-1": 1, "trk-2": 2})
	h.carrierA.SetNumber("112", refuses)
	h.carrierB.SetNumber("112", answers)
	h.a1.Dial("112")
	h.advance(5 * time.Second)
	if wantDials(t, h, "2 1 2"); !h.a1.TalksTo(h.carrierB) {
		t.Errorf("a1 does not talk to line 2: %+v", h.call("c1"))
	}
	h.overAndClean()
}

// refusedLocation is a line that takes the caller's location, whose dials Asterisk
// refuses until it is checked again.
func refusedLocation(t *testing.T, lines ...string) (*routingHarness, *checkedLines, *fake.Phone) {
	t.Helper()
	h, _, l := checkedHarness(t, "trk-1")
	onlyLines(h, lines...)
	h.stopEngine()
	h.cfg.EmergencyLocation = func(string) string { return fifthAvenue }
	h.startEngine()
	line := h.r.Trunks["1"]
	line.SendsLocation = true
	h.r.Trunks["1"] = line
	on := h.ast.AddPhone("trk-1"+LocationSuffix, asterisk.Party{}, answers)
	on.SetOnline(false)
	return h, l, on
}

// Asterisk refuses the dial with the location and gives no answer to the one
// without: the location is not lost for the dials after it.
func TestALineAsteriskDidNotDialKeepsTheLocation(t *testing.T) {
	h, _, on := refusedLocation(t, "1")
	losesDials(h, map[string]int{"trk-1": 1})
	h.a1.Dial("112")
	h.advance(5 * time.Second)
	if wantDials(t, h, "1-loc 1-loc 1 1-loc"); !h.a1.TalksTo(on) {
		t.Error("the call does not carry the location")
	}
	h.overAndClean()
}

// Another server took the application over, and the call may be with it: the
// answer to a check dials nothing until this one has the application back.
func TestAReplacedServerDialsNoCheckedLine(t *testing.T) {
	h, _, l := checkedHarness(t, "trk-1")
	onlyLines(h, "1")
	l.hold("trk-1")
	h.a1.Dial("112")
	l.waitAsked(t, 1)
	handle := func(ev asterisk.Event) {
		t.Helper()
		if err := h.eng.Exec(t.Context(), func() { h.eng.handle(ev) }); err != nil {
			t.Fatal(err)
		}
	}
	handle(asterisk.ApplicationReplaced{})
	l.tell("trk-1", true)
	h.advance(10 * time.Second)
	wantDials(t, h, "1")
	handle(asterisk.ConnectionRestored{})
	h.advance(3 * time.Second)
	if wantDials(t, h, "1 1"); !h.a1.TalksTo(h.carrierA) {
		t.Error("a1 does not talk to line 1 once the server has the application back")
	}
	h.overAndClean()
}

// The server stops while a line is checked, busy with something else: it does not
// write the call as ended, which the next one goes on with.
func TestAServerThatStopsDuringACheckEndsNoCall(t *testing.T) {
	h, _, l := checkedHarness(t, "trk-1")
	onlyLines(h, "1")
	l.hold("trk-1")
	h.a1.Dial("112")
	l.waitAsked(t, 1)
	savedWith(t, h, refusedLine1)
	if err := h.eng.Exec(t.Context(), func() {
		h.stop()
		for range 200 { // the check ends with the server
			h.eng.drain()
			time.Sleep(100 * time.Microsecond)
		}
	}); err != nil && !errors.Is(err, ErrStopped) {
		t.Fatal(err)
	}
	if rec := h.call("c1"); rec.Outcome != "" {
		t.Errorf("the call is written as over: %+v", rec)
	}
	l.hold()
	h.restart(nil)
	h.advance(2 * time.Second)
	if wantDials(t, h, "1 1"); !h.a1.TalksTo(h.carrierA) {
		t.Error("a1 does not talk to line 1 after the restart")
	}
	h.overAndClean()
}

// Line 2 answers its check just before the time of the checks is over, and
// Asterisk refuses it again: there is no second round of 4 seconds for it. It has
// one when that time ran out while line 1 rang. Line 3 took no part in it.
func TestALineRefusedAfterTheChecksHasTheirTimeOnly(t *testing.T) {
	for _, rang := range []bool{false, true} {
		t.Run(fmt.Sprintf("line 1 rang %v", rang), func(t *testing.T) {
			h, third, l := checkedHarness(t, "trk-1", "trk-2")
			third.SetNumber("112", refuses)
			h.carrierA.SetNumber("112", rings)
			tell, checks := make(chan bool), atomic.Int64{}
			h.stopEngine()
			h.cfg.LineAnswers = func(ctx context.Context, endpoint string, _ bool) (bool, error) {
				if endpoint == "trk-2" {
					if checks.Add(1) == 1 {
						return true, nil // and still refused
					}
					if ctx.Err() != nil {
						return false, nil // it had no time
					}
					l.comesBack(endpoint)
					return true, nil
				}
				if <-tell {
					l.comesBack(endpoint)
					return true, nil
				}
				return false, nil
			}
			h.startEngine()
			h.a1.Dial("112")
			if rang {
				tell <- true
				h.advance(DefaultEmergencyRing + 2*time.Second)
				if wantDials(t, h, "1 2 3 1 2 2"); !h.a1.TalksTo(h.carrierB) {
					t.Error("a1 does not talk to line 2")
				}
				h.overAndClean()
				return
			}
			waitAnswered(t, h, "trk-2")
			// In the loop, which would else act in the middle of the jump now and then: a
			// quarter of a second after the checks began the line has another one
			if err := h.eng.Exec(t.Context(), func() { h.clk.Advance(lineCheckFor) }); err != nil {
				t.Fatal(err)
			}
			h.handled()
			wantDials(t, h, "1 2 3 2")
			tell <- false
			h.settle()
			if rec := h.call("c1"); rec.Outcome != OutcomeTrunksFailed || checks.Load() != 1 {
				t.Errorf("line 2 was checked %d times; record %+v", checks.Load(), rec)
			}
			wantDials(t, h, "1 2 3 2")
			h.overAndClean()
		})
	}
}

// The server restarts as the only line rings after its check, which its last state
// does not say, and reads the line late: the line rings long, and is not dialled
// again. One that does not take the location gets the call without it.
func TestACheckedLineLearnedLateIsTheHop(t *testing.T) {
	for _, location := range []bool{false, true} {
		t.Run(fmt.Sprintf("location %v", location), func(t *testing.T) {
			h, l, on := refusedLocation(t, "1")
			want, line := "1-loc 1 1-loc", on
			if !location {
				h.r.Trunks["1"] = func(tr Trunk) Trunk { tr.SendsLocation = false; return tr }(h.r.Trunks["1"])
				want, line = "1 1", h.carrierA
			}
			line.SetNumber("112", rings)
			l.hold("trk-1")
			h.a1.Dial("112")
			l.waitAsked(t, 1)
			savedWith(t, h, `"line":"1","refused":true`)
			old := snapshots(h)
			l.tell("trk-1", true)
			h.settle()
			wantDials(t, h, want)
			l.hold()
			h.restart(func() {
				putSnapshots(h, old)
				h.ast.FailChannelReads(lineChannel(h, "1"), 1)
			})
			if location {
				h.advance(10 * time.Second)
				line.Refuse(asterisk.CauseRejected)
				h.advance(2 * time.Second)
				if wantDials(t, h, want+" 1"); !h.a1.TalksTo(h.carrierA) {
					t.Error("the call did not go out without the location")
				}
				h.overAndClean()
				return
			}
			h.advance(2*time.Minute - 5*time.Second)
			if wantDials(t, h, want); line.Calls() != 1 {
				t.Error("the only line was cut before the outbound ring time")
			}
			h.advance(10 * time.Second)
			if rec := h.call("c1"); rec.Outcome != OutcomeNoAnswer {
				t.Errorf("record %+v", rec)
			}
			wantDials(t, h, want)
			h.assertClean()
		})
	}
}

// Line 1 rings without the location its provider refused, as the server restarts and
// reads it late. The call comes back to it that way.
func TestACheckedLineLearnedLateStaysWithoutTheLocation(t *testing.T) {
	h, l, on := refusedLocation(t, "1", "2")
	h.carrierB.SetOnline(false)
	on.SetNumber("112", refuses)
	h.carrierA.SetNumber("112", rings)
	h.carrierB.SetNumber("112", rings)
	l.hold("trk-1", "trk-2")
	h.a1.Dial("112")
	l.waitAsked(t, 2)
	savedWith(t, h, refusedLine1)
	old := snapshots(h)
	l.tell("trk-1", true)
	h.handled()
	wantDials(t, h, "1-loc 1 2 1-loc 1")
	h.restart(func() {
		l.hold()
		putSnapshots(h, old)
		h.ast.FailChannelReads(lineChannel(h, "1"), 1)
	})
	h.advance(2*DefaultEmergencyRing + 2*time.Second)
	wantDials(t, h, "1-loc 1 2 1-loc 1 2 1")
	h.overAndClean()
}

// A line Asterisk refused turns out to ring beside the hop the state names: both
// keep ringing, and the hop's answer connects.
func TestARefusedLineLearnedLateBesideTheHopKeepsBoth(t *testing.T) {
	h, _, l := checkedHarness(t, "trk-1")
	onlyLines(h, "1", "2")
	h.carrierB.SetNumber("112", rings)
	h.a1.Dial("112")
	h.settle()
	savedWith(t, h, refusedLine1)
	h.restart(func() {
		l.comesBack("trk-1")
		h.carrierA.SetNumber("112", rings)
		strayLeg(t, h)
		h.ast.FailChannelReads("c1-9", 1)
	})
	h.advance(6 * time.Second)
	if h.carrierB.Calls() != 1 || lineChannel(h, "1") == "" {
		t.Fatal("not both lines ring")
	}
	h.carrierB.Answer()
	h.advance(time.Second)
	if !h.a1.TalksTo(h.carrierB) || lineChannel(h, "1") != "" {
		t.Errorf("a1 talks to line 2: %v, left in Asterisk: %v", h.a1.TalksTo(h.carrierB), h.ast.Leftovers())
	}
	h.overAndClean()
}

// Asterisk hangs line 3 up only after the time of the checks, and refuses line 1
// again, whose provider had answered: line 1 is checked once more, since another
// line had the call all that time.
func TestALineThatWaitedForAHangUpIsCheckedOnceMore(t *testing.T) {
	h, third, l := checkedHarness(t, "trk-1")
	onlyLines(h, "1", "3")
	third.SetNumber("112", rings)
	port := &heldReads{Port: h.ast}
	var checks atomic.Int64
	h.stopEngine()
	h.cfg.Asterisk = port
	h.cfg.LineAnswers = func(_ context.Context, endpoint string, _ bool) (bool, error) {
		if checks.Add(1) == 2 {
			l.comesBack(endpoint)
		}
		return true, nil
	}
	h.startEngine()
	h.a1.Dial("112")
	h.advance(DefaultEmergencyRing - time.Second)
	port.holdHangups(1, false)
	h.clk.Advance(time.Second)
	waitAnswered(t, h, "trk-1")
	h.clk.Advance(time.Millisecond)
	port.waitHangups(t, 1)
	h.clk.Advance(lineCheckFor)
	h.handled()
	port.hangUp()
	h.settle()
	h.advance(2 * time.Second)
	if wantDials(t, h, "1 3 1 1"); !h.a1.TalksTo(h.carrierA) {
		t.Error("a1 does not talk to line 1")
	}
	h.overAndClean()
}

// A line that failed its check stays in the call's state, also while another one is still
// checked: the next server checks it again (#3262).
func TestALineThatFailedItsCheckStaysInTheState(t *testing.T) {
	h, third, l := checkedHarness(t, "trk-1", "trk-2")
	third.SetNumber("112", rings)
	l.hold("trk-1", "trk-2")
	h.a1.Dial("112")
	h.advance(DefaultEmergencyRing - time.Second)
	h.clk.Advance(time.Second)
	l.waitAsked(t, 2)
	savedWith(t, h, refusedLine1)
	l.tell("trk-1", false)
	savedWith(t, h, `"left":[{"line":"2","refused":true},{"line":"1","no_location":true,"refused":true}]`)
	l.tell("trk-2", false)
	h.settle()
	wantDials(t, h, "1 2 3")
	h.overAndClean()
}

// While Asterisk hangs up a line at the end of its ring time, for a refused one
// whose provider is back, the answer about another changes nothing.
func TestAnAnswerDuringAHangUpAsksForNoSecondOne(t *testing.T) {
	h, third, l := checkedHarness(t, "trk-1", "trk-2")
	third.SetNumber("112", rings)
	port := &heldReads{Port: h.ast}
	h.stopEngine()
	h.cfg.Asterisk = port
	h.startEngine()
	l.hold("trk-1", "trk-2")
	h.a1.Dial("112")
	h.advance(DefaultEmergencyRing - time.Second)
	h.clk.Advance(time.Second)
	l.waitAsked(t, 2)
	port.holdHangups(5, false)
	l.tell("trk-1", true)
	h.clk.Advance(time.Millisecond)
	port.waitHangups(t, 1)
	l.tell("trk-2", true)
	h.clk.Advance(time.Millisecond)
	h.handled()
	time.Sleep(20 * time.Millisecond)
	h.handled()
	port.mu.Lock()
	hung := port.hung
	port.mu.Unlock()
	if hung != 1 {
		t.Errorf("Asterisk was asked %d times to hang line 3 up, want once", hung)
	}
	port.hangUp()
	h.advance(2 * time.Second)
	wantDials(t, h, "1 2 3 1")
	h.overAndClean()
}

// Line 3 rings at the end of its ring time, Asterisk refused line 1 and did not
// answer the dial of line 2: line 2 goes first, and no check holds it up.
func TestALineAsteriskDidNotDialGoesBeforeTheChecks(t *testing.T) {
	h, third, l := checkedHarness(t, "trk-1")
	h.r.EmergencyRing = 15 * time.Second
	third.SetNumber("112", rings)
	h.carrierB.SetNumber("112", answers)
	losesDials(h, map[string]int{"trk-2": 1})
	h.a1.Dial("112")
	h.advance(17 * time.Second)
	if wantDials(t, h, "1 3 2"); !h.a1.TalksTo(h.carrierB) || l.count() != 0 {
		t.Errorf("a1 talks to line 2: %v after %d checks", h.a1.TalksTo(h.carrierB), l.count())
	}
	h.overAndClean()
}

// Line 1 is dead, and line 2 says that it tries (100) and nothing more, maybe for
// the location: it does not ring on as the last line, but gets the call without the
// location.
func TestALineThatOnlyTriesIsNotKeptForADeadOne(t *testing.T) {
	h, l, _ := refusedLocation(t, "1", "2")
	l.away["trk-1"] = true
	first, second := h.r.Trunks["1"], h.r.Trunks["2"]
	first.SendsLocation, second.SendsLocation = false, true
	h.r.Trunks["1"], h.r.Trunks["2"] = first, second
	h.ast.AddPhone("trk-2"+LocationSuffix, asterisk.Party{}, fake.Behaviour{RespondAfter: time.Hour})
	h.carrierB.SetNumber("112", answers)
	h.a1.Dial("112")
	h.advance(DefaultEmergencyRing + 2*time.Second)
	if wantDials(t, h, "1 2-loc 2"); !h.a1.TalksTo(h.carrierB) {
		t.Error("the call did not go out without the location")
	}
	h.overAndClean()
}

// The hops refused before a restart keep their places before one refused after it.
func TestTheRefusedLinesKeepTheirOrderOverARestart(t *testing.T) {
	h, third, _ := checkedHarness(t, "trk-1", "trk-2")
	line := h.r.Trunks["3"]
	line.Second = true
	h.r.Trunks["3"] = line
	second := h.ast.AddPhone("trk-3"+SecondServerSuffix, asterisk.Party{}, answers)
	second.SetOnline(false)
	third.SetNumber("112", rings)
	h.carrierA.SetNumber("112", refuses)
	h.carrierB.SetNumber("112", answers)
	h.a1.Dial("112")
	h.settle()
	savedWith(t, h, refusedLine1)
	h.restart(nil)
	third.Refuse(asterisk.CauseCongestion)
	h.advance(2 * time.Second)
	if wantDials(t, h, "1 2 3 3-2 1 2"); !h.a1.TalksTo(h.carrierB) {
		t.Error("a1 does not talk to line 2")
	}
	h.overAndClean()
}

// oneLinePort sees every dial of a line: none may go out while another line of the
// call is up or rings.
type oneLinePort struct {
	asterisk.Port
	h     *routingHarness
	side  func(string)
	limit time.Duration // Asterisk's own, of the last dial
}

func (p *oneLinePort) Originate(ctx context.Context, req asterisk.OriginateRequest) (asterisk.Channel, error) {
	if strings.Contains(req.Endpoint, "trk-") {
		p.limit = req.Timeout
		for _, left := range p.h.ast.Leftovers() {
			if strings.Contains(left, "PJSIP/trk-") {
				p.side(req.Endpoint + " beside " + left)
			}
		}
	}
	return p.Port.Originate(ctx, req)
}

// Lines that ring, refuse, answer, say nothing for a while, are gone or only looked it, with a second server
// or the caller's location, checks that take their time, an Asterisk that stands
// still during one or does not answer a dial, a connection that drops, restarts and
// callers who hang up, by chance: no line is dialled beside another or for a call
// that is over, a line that would answer is always reached, no call ends before
// every line had its turn, and every call ends.
func TestAnEmergencyCallOverRandomLines(t *testing.T) {
	for seed := range uint64(150) {
		t.Run(fmt.Sprint(seed), func(t *testing.T) { emergencyCallByChance(t, seed) })
	}
}

func emergencyCallByChance(t *testing.T, seed uint64) {
	const (
		ringing = iota
		refusing
		answering
		gone
		back        // refused at first, answers the check
		backRings   // and then only rings
		backRefuses // and then refuses
		shaky       // refused once more after its check
		kinds
	)
	rng := rand.New(rand.NewPCG(seed, 3224))
	silence := rand.New(rand.NewPCG(seed, 3262)) // of its own: the calls stay as they were
	one := func(in int) bool { return rng.IntN(in) == 0 }
	h, _, l := checkedHarness(t)
	h.stopEngine()
	var mu sync.Mutex
	out, n := map[int]time.Time{}, 0 // the checks that are out, until when
	kind, slow, again := map[string]int{}, map[string]time.Duration{}, map[string]bool{}
	stands := map[string]bool{} // Asterisk stands still during the first check of the line
	h.cfg.CommandTimeout = 20 * time.Millisecond
	h.cfg.Asterisk = &oneLinePort{Port: h.ast, h: h, side: func(what string) { t.Errorf("dialled %s", what) }}
	h.cfg.EmergencyLocation = func(string) string { return fifthAvenue }
	onSecond := one(3)
	h.cfg.OnSecondServer = func(string) bool { return onSecond }
	h.cfg.LineAnswers = func(ctx context.Context, endpoint string, _ bool) (bool, error) {
		mu.Lock()
		k, wait, shook, stood := kind[endpoint], slow[endpoint], again[endpoint], stands[endpoint]
		if stood {
			wait, stands[endpoint] = lineCheckFor, false
		} else {
			again[endpoint] = true
		}
		n++
		id, until := n, h.clk.Now().Add(wait)
		out[id] = until
		mu.Unlock()
		for h.clk.Now().Before(until) && ctx.Err() == nil {
			time.Sleep(100 * time.Microsecond)
		}
		mu.Lock()
		delete(out, id)
		mu.Unlock()
		switch {
		case stood:
			return false, errNoAnswer
		case k == gone:
			return false, nil
		case k != shaky || shook:
			l.comesBack(endpoint)
		}
		return true, nil
	}
	h.startEngine()
	reachable, desc, silent := false, "", map[string]bool{}
	onlyLines(h, []string{"1", "2", "3"}[:1+rng.IntN(3)]...)
	for _, id := range []string{"1", "2", "3"} {
		tr, ok := h.r.Trunks[id]
		if !ok {
			continue
		}
		hops := []string{"trk-" + id}
		if tr.Second = one(3); tr.Second {
			hops = append(hops, "trk-"+id+SecondServerSuffix)
			h.ast.AddPhone(hops[1], asterisk.Party{}, answers)
		}
		tr.SendsLocation = one(3)
		tr.Address, tr.SecondAddress = "sip:203.0.113.10:5060", "sip:203.0.113.11:5060"
		h.r.Trunks[id] = tr
		for _, hop := range hops {
			k := rng.IntN(kinds)
			kind[hop], slow[hop], stands[hop] = k, time.Duration(rng.IntN(3))*time.Second/2, one(6)
			b := map[int]fake.Behaviour{ringing: rings, backRings: rings, refusing: refuses, backRefuses: refuses,
				answering: answers, back: answers, shaky: answers, gone: answers}[k]
			if silence.IntN(3) == 0 {
				// Its server says nothing at first, or never
				wait := time.Duration(silence.IntN(200)) * time.Second
				b, silent[hop] = backAfter(h, wait, b), true
				desc += fmt.Sprintf(" silent %s", wait)
			}
			h.ast.Phone(hop).SetNumber("112", b)
			h.ast.Phone(hop).SetOnline(k <= answering)
			reachable = reachable || !silent[hop] && (k == answering || k == back || k == shaky)
			desc += fmt.Sprintf(" %s:%d", hop, k)
			if tr.SendsLocation {
				if one(2) {
					b = refuses // it does not take the location
					desc += "!"
				}
				h.ast.AddPhone(hop+LocationSuffix, asterisk.Party{}, b).SetOnline(k <= answering)
				desc += "+loc"
			}
		}
	}
	if one(3) {
		h.ast.Stall("originate", 1)
		desc += " stall"
	}
	restartAt, dropAt, hangAt := -1, -1, -1
	if one(2) {
		restartAt = rng.IntN(120)
	}
	if one(4) {
		dropAt = rng.IntN(80)
	}
	if one(6) {
		hangAt = rng.IntN(120)
	}
	dropFor, unread := 1+rng.IntN(6), one(2)
	desc += fmt.Sprintf(" (restart at %d, unread %v, connection gone at %d for %d, hang-up at %d)", restartAt, unread, dropAt, dropFor, hangAt)
	// done waits for everything but the checks that take their time
	done := func() {
		for h.handled(); ; h.handled() {
			waits := int64(0)
			mu.Lock()
			for _, until := range out {
				if until.After(h.clk.Now()) {
					waits++
				}
			}
			mu.Unlock()
			if h.eng.stopsOut.Load() <= waits && h.eng.writesOut.Load() == 0 {
				return
			}
			time.Sleep(100 * time.Microsecond)
		}
	}
	h.a1.Dial("112")
	done()
	talks := func() bool {
		for hop := range kind {
			if loc := h.ast.Phone(hop + LocationSuffix); h.a1.TalksTo(h.ast.Phone(hop)) || loc != nil && h.a1.TalksTo(loc) {
				return true
			}
		}
		return false
	}
	over := func() bool { return len(h.liveCalls()) == 0 }
	hungUp, connected := false, true
	for half := 0; half < 2400 && (!connected || !talks() && !over()); half++ {
		if half == restartAt && connected {
			h.stopEngine()
			for _, id := range []string{"1", "2", "3"} {
				if ch := lineChannel(h, id); ch != "" && unread {
					h.ast.FailChannelReads(ch, 1)
				}
			}
			h.startEngine()
			h.ast.Disconnect()
			h.ast.Reconnect()
			done()
		}
		if half == dropAt {
			h.ast.Disconnect()
			connected = false
		} else if !connected && half >= dropAt+dropFor {
			h.ast.Reconnect()
			connected = true
		}
		if half == hangAt && connected {
			hungUp = true
			h.a1.HangUp()
			done()
			before := lineDials(h)
			h.clk.Advance(lineCheckFor) // the checks that are out
			done()
			h.advance(time.Minute)
			if now := lineDials(h); now != before {
				t.Errorf("%s: dialled after the caller hung up: %s, before %s", desc, now, before)
			}
			break
		}
		h.clk.Advance(time.Second / 2)
		done()
	}
	turns := func(hop string) int {
		n := len(h.ast.Phone(hop).Dials())
		if loc := h.ast.Phone(hop + LocationSuffix); loc != nil {
			n += len(loc.Dials())
		}
		return n
	}
	switch dials := strings.Fields(lineDials(h)); {
	case hungUp:
	case slices.ContainsFunc(dials, func(line string) bool {
		k := kind["trk-"+line]
		return restartAt < 0 && dropAt < 0 && !silent["trk-"+line] && (k == refusing || k == gone) && len(h.ast.Phone("trk-"+line).Dials()) > 1
	}):
		t.Errorf("%s: a line that failed was dialled again: %v", desc, dials)
	case reachable && !talks():
		t.Errorf("%s: the call reached no line: %v", desc, dials)
	case !reachable && !talks() && !over():
		t.Errorf("%s: the call never ends: %v", desc, dials)
	case !reachable && !talks():
		for hop, k := range kind {
			if k != gone && !silent[hop] && turns(hop) == 0 {
				t.Errorf("%s: the call ended and %s had no turn: %v", desc, hop, dials)
			}
		}
	}
	h.a1.HangUp()
	h.clk.Advance(lineCheckFor)
	done()
	h.advance(time.Minute)
	h.assertClean()
}

// Both servers of a line were refused and are checked, the first is dialled, and the
// server restarts with the call's state from before that. The new one has the second
// server among the refused hops only: it rings once in a round, not twice in a row.
func TestASecondServerIsNotDialledTwiceInARowAfterARestart(t *testing.T) {
	h, _, l := checkedHarness(t, "trk-1")
	onlyLines(h, "1")
	line := h.r.Trunks["1"]
	line.Second = true
	h.r.Trunks["1"] = line
	second := h.ast.AddPhone("trk-1"+SecondServerSuffix, asterisk.Party{}, rings)
	second.SetNumber("112", rings)
	second.SetOnline(false)
	h.carrierA.SetNumber("112", rings)
	l.hold("trk-1", "trk-1-2")
	h.a1.Dial("112")
	l.waitAsked(t, 2)
	savedWith(t, h, refusedLine1)
	old := snapshots(h)
	l.tell("trk-1", true)
	h.handled()
	h.restart(func() { l.hold(); putSnapshots(h, old) })
	h.advance(3*DefaultEmergencyRing + 5*time.Second)
	// Refused both, then each in turn
	if got := lineDials(h); !strings.HasPrefix(got, "1 1-2 1 1-2 1") || strings.Contains(got, "1-2 1-2") {
		t.Errorf("dialled %q, want the two servers in turn", got)
	}
	h.a1.HangUp()
	h.advance(time.Minute)
	h.assertClean()
}

// refusesInTurn is an Asterisk that refuses every odd dial of a line and gives no
// answer to every even one.
type refusesInTurn struct {
	asterisk.Port
	dials atomic.Int32
}

func (p *refusesInTurn) Originate(ctx context.Context, req asterisk.OriginateRequest) (asterisk.Channel, error) {
	if strings.HasSuffix(req.Endpoint, "@trk-1") && p.dials.Add(1)%2 == 0 {
		return asterisk.Channel{}, errNoAnswer
	}
	return p.Port.Originate(ctx, req)
}

// A line whose provider answers every check while Asterisk never dials it is given up
// in the end.
func TestALineAsteriskNeverDialsEndsTheCall(t *testing.T) {
	h, _, _ := checkedHarness(t, "trk-1")
	onlyLines(h, "1")
	h.stopEngine()
	port := &refusesInTurn{Port: h.ast}
	h.cfg.Asterisk = port
	h.cfg.LineAnswers = func(context.Context, string, bool) (bool, error) { return true, nil }
	h.startEngine()
	h.a1.Dial("112")
	h.handled()
	for before, still := int32(0), 0; len(h.liveCalls()) > 0; time.Sleep(time.Millisecond) {
		n := port.dials.Load()
		if n > 60 {
			t.Fatalf("the call goes on after %d dials", n)
		}
		// The time passes only when nothing else happens
		if still++; n != before {
			before, still = n, 0
		} else if still > 50 {
			h.clk.Advance(time.Second)
		}
		h.handled()
	}
	h.overAndClean()
}
