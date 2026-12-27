package engine

import (
	"context"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
)

// checkedHarness is a routing harness whose lines out Asterisk refuses to dial
// from the start on, since their last check got no answer. check answers for the
// check of a line while the call waits; checks counts them.
func checkedHarness(t *testing.T, check func(line *fake.Phone) bool, out ...string) (h *routingHarness, checks *atomic.Int32) {
	t.Helper()
	checks = &atomic.Int32{}
	h = newRoutingHarnessWith(t, func(c *Config) {
		c.LineAnswers = func(_ context.Context, endpoint string) bool {
			checks.Add(1)
			return check(h.ast.Phone(endpoint))
		}
	})
	for _, line := range out {
		h.ast.Phone(line).SetOnline(false)
	}
	return h, checks
}

func comesBack(line *fake.Phone) bool { line.SetOnline(true); return true }

func staysAway(*fake.Phone) bool { return false }

// The last line of an emergency call is checked again when Asterisk refuses to
// dial it because its last check got no answer, and dialled once its provider
// answers (#3224). While another line is left the call goes on to that one at once,
// as before.
func TestAnEmergencyCallChecksItsLastLineAgain(t *testing.T) {
	for _, tc := range []struct {
		name   string
		out    []string
		one    bool
		a      fake.Behaviour
		checks int32
		trunk  string
	}{
		{"one line", []string{"trk-1"}, true, fake.Behaviour{AnswerAfter: time.Second}, 1, "1"},
		{"the first of two", []string{"trk-1"}, false, fake.Behaviour{}, 0, "2"},
		{"the second of two", []string{"trk-2"}, false, fake.Behaviour{FailCause: asterisk.CauseCongestion}, 1, "2"},
		{"both", []string{"trk-1", "trk-2"}, false, fake.Behaviour{}, 1, "2"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h, checks := checkedHarness(t, comesBack, tc.out...)
			if tc.one {
				delete(h.r.Trunks, "2")
			}
			h.carrierA.SetNumber("112", tc.a)
			h.a1.Dial("112")
			h.advance(2 * time.Second)
			line := h.carrierA
			if tc.trunk == "2" {
				line = h.carrierB
			}
			if !h.a1.TalksTo(line) || len(line.Dials()) != 1 || checks.Load() != tc.checks {
				t.Fatalf("a1 talks to line %s: %v, %d dials there, %d checks, want %d: %+v",
					tc.trunk, h.a1.TalksTo(line), len(line.Dials()), checks.Load(), tc.checks, h.call("c1"))
			}
			h.a1.HangUp()
			h.settle()
			if rec := h.call("c1"); rec.TrunkID != tc.trunk || rec.Outcome != OutcomeAnswered {
				t.Errorf("record %+v", rec)
			}
			h.assertClean()
		})
	}
}

// A line's second server is a hop of its own: as the last one it is the one that
// is checked.
func TestAnEmergencyCallChecksALinesSecondServerAgain(t *testing.T) {
	h, checks := checkedHarness(t, comesBack)
	line := h.r.Trunks["1"]
	line.Second = true
	h.r.Trunks = map[string]Trunk{"1": line}
	second := h.ast.AddPhone("trk-1"+SecondServerSuffix, asterisk.Party{}, fake.Behaviour{AnswerAfter: time.Second})
	second.SetOnline(false)
	h.carrierA.SetNumber("112", fake.Behaviour{FailCause: asterisk.CauseCongestion})
	h.a1.Dial("112")
	h.advance(2 * time.Second)
	if !h.a1.TalksTo(second) || checks.Load() != 1 || len(h.carrierA.Dials()) != 1 {
		t.Errorf("a1 talks to the second server: %v, %d checks, %d dials to the first", h.a1.TalksTo(second), checks.Load(), len(h.carrierA.Dials()))
	}
	h.a1.HangUp()
	h.assertClean()
}

// A line that rang and was left is there to go back to: it does not wait for the
// check of another one. Line 1 rings, line 2 rings, and in the next round Asterisk
// refuses line 2.
func TestAnEmergencyCallGoesBackToALineBeforeItChecksAnother(t *testing.T) {
	h, checks := checkedHarness(t, staysAway)
	h.carrierA.SetNumber("112", fake.Behaviour{})
	h.carrierB.SetNumber("112", fake.Behaviour{})
	h.a1.Dial("112")
	h.advance(2*DefaultEmergencyRing + time.Second)
	h.carrierB.SetOnline(false)
	h.advance(DefaultEmergencyRing + time.Second)
	if a, b := len(h.carrierA.Dials()), len(h.carrierB.Dials()); a != 3 || b != 1 || checks.Load() != 0 {
		t.Errorf("line 1 has %d dials and line 2 %d after %d checks, want 3, 1 and none", a, b, checks.Load())
	}
	h.a1.HangUp()
	h.advance(time.Minute)
	h.assertClean()
}

// Where the check changes nothing the call ends as it did without one: the
// provider does not answer it, or Asterisk refuses the line again, which gets one
// more check. An ordinary call is not checked.
func TestACallThatNoCheckHelpsEndsAsBefore(t *testing.T) {
	for _, tc := range []struct {
		name, number string
		check        func(*fake.Phone) bool
		checks       int32
	}{
		{"no answer", "112", staysAway, 1},
		{"refused again", "112", func(*fake.Phone) bool { return true }, 2},
		{"an ordinary call", "03023125999", comesBack, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h, checks := checkedHarness(t, tc.check, "trk-1")
			delete(h.r.Trunks, "2")
			h.a1.Dial(tc.number)
			h.advance(time.Second)
			if rec := h.call("c1"); rec.Outcome != OutcomeTrunksFailed || checks.Load() != tc.checks || len(h.carrierA.Dials()) != 0 {
				t.Errorf("%d checks, want %d; %d dials; record %+v", checks.Load(), tc.checks, len(h.carrierA.Dials()), rec)
			}
			h.assertClean()
		})
	}
}

// The caller hangs up during the check: an answer that comes then dials nothing.
func TestACallThatEndsDuringItsLinesCheckDialsNothing(t *testing.T) {
	asked, answer := make(chan struct{}), make(chan struct{})
	h, checks := checkedHarness(t, func(line *fake.Phone) bool {
		close(asked)
		<-answer
		return comesBack(line)
	}, "trk-1")
	delete(h.r.Trunks, "2")
	h.a1.Dial("112")
	<-asked
	h.a1.HangUp()
	// The engine knows of the hang-up before the check is answered
	for end := time.Now().Add(10 * time.Second); h.call("c1").EndedAt.IsZero(); time.Sleep(time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("the call did not end")
		}
	}
	close(answer)
	h.advance(5 * time.Second)
	if rec := h.call("c1"); rec.Outcome != OutcomeCancelled || checks.Load() != 1 || len(h.carrierA.Dials()) != 0 {
		t.Errorf("%d checks, %d dials, record %+v", checks.Load(), len(h.carrierA.Dials()), rec)
	}
	h.assertClean()
}

// The server restarts during the check: the new one goes on with the line.
func TestACheckOfTheLastLineOutlastsARestart(t *testing.T) {
	asked, answer := make(chan struct{}), make(chan struct{})
	var first sync.Once
	h, checks := checkedHarness(t, func(line *fake.Phone) (up bool) {
		first.Do(func() {
			close(asked)
			<-answer
			up = true // to nobody any more
		})
		return up || comesBack(line)
	}, "trk-1")
	delete(h.r.Trunks, "2")
	h.a1.Dial("112")
	<-asked
	// Asterisk has the call's state, with the line to go back to
	for end := time.Now().Add(10 * time.Second); ; time.Sleep(time.Millisecond) {
		if _, err := h.eng.Stats(t.Context()); err != nil {
			t.Fatal(err)
		}
		state, _ := h.ast.GlobalVariable(t.Context(), SnapshotVar(h.call("c1").Legs[0].Channel))
		if strings.Contains(state, `"again":`) {
			break
		} else if time.Now().After(end) {
			t.Fatalf("the call was not saved: %q", state)
		}
	}
	h.restart(func() { close(answer) })
	h.advance(5 * time.Second)
	if !h.a1.TalksTo(h.carrierA) || checks.Load() != 2 || len(h.carrierA.Dials()) != 1 {
		t.Errorf("a1 talks to line 1: %v, %d checks, %d dials: %+v", h.a1.TalksTo(h.carrierA), checks.Load(), len(h.carrierA.Dials()), h.call("c1"))
	}
	h.a1.HangUp()
	h.assertClean()
}
