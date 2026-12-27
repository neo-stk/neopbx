package engine

import (
	"context"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
)

// linesUp counts the calls on lines in Asterisk.
func linesUp(h *routingHarness) int {
	h.t.Helper()
	n, ctx := 0, context.Background()
	app, err := h.ast.Application(ctx)
	if err != nil {
		h.t.Fatal(err)
	}
	for _, id := range app.Channels {
		if ch, err := h.ast.Channel(ctx, id); err == nil && trunkOfEndpoint(ch.Endpoint()) != "" {
			n++
		}
	}
	return n
}

// The server stops as an emergency call goes on from a line, before the saved state
// says so. The one that starts next goes back to that line once the others failed,
// as without the restart, and no two lines ring at once (#3246).
func TestAnEmergencyCallGoesBackToTheLineItsStateStillNames(t *testing.T) {
	hour := fake.Behaviour{AnswerAfter: time.Hour}
	twoLines := func(t *testing.T) *routingHarness { return newRoutingHarness(t) }
	// lateMark has Asterisk not tell whose leg rings until the server asks again
	lateMark := func(h *routingHarness) {
		for _, line := range []string{"1", "2"} {
			if id := lineChannel(h, line); id != "" {
				h.ast.FailVariableReads(id, 3)
			}
		}
	}
	for _, c := range []struct {
		name   string
		lines  func(t *testing.T) *routingHarness
		state  time.Duration // when the last state was written
		stop   time.Duration // when the server stops
		during func(h *routingHarness)
		before string // the hops dialled until then
		after  string // all of them, once each that rings has failed
	}{
		{"the next line rings", twoLines, 29 * time.Second, 31 * time.Second, nil, "1 2", "1 2 1"},
		// A line learned late stays the last resort (rule 5)
		{"the next line rings, read late", twoLines, 29 * time.Second, 31 * time.Second, lateMark, "1 2", "1 2 2 1"},
		{"nothing is dialled yet", twoLines, 29 * time.Second, 29 * time.Second, func(h *routingHarness) {
			h.clk.Advance(2 * time.Second)
			_ = h.ast.Hangup(context.Background(), lineChannel(h, "1"), asterisk.CauseNoAnswer)
		}, "1", "1 2 1"},
		{"the line's second server rings", func(t *testing.T) *routingHarness {
			h, second := newSecondHarness(t, nil)
			second.SetNumber("112", hour)
			return h
		}, 29 * time.Second, 31 * time.Second, nil, "1 1-2", "1 1-2 2 1"},
		{"the line after the second server rings", func(t *testing.T) *routingHarness {
			h, second := newSecondHarness(t, nil)
			second.SetNumber("112", hour)
			return h
		}, 29 * time.Second, 61 * time.Second, nil, "1 1-2 2", "1 1-2 2 1 1-2"},
		{"the line after the second server rings, in the second round", func(t *testing.T) *routingHarness {
			h, second := newSecondHarness(t, nil)
			second.SetNumber("112", hour)
			return h
		}, 89 * time.Second, 91 * time.Second, nil, "1 1-2 2 1", "1 1-2 2 1 1-2 2"},
		{"the line swallowed the location", func(t *testing.T) *routingHarness {
			h, loc := locationHarness(t)
			loc.SetNumber("112", fake.Behaviour{RespondAfter: time.Hour})
			return h
		}, 29 * time.Second, 31 * time.Second, nil, "1-loc 2", "1-loc 2 1"},
		{"the first line rings again", twoLines, 59 * time.Second, 61 * time.Second, nil, "1 2 1", "1 2 1 2"},
		{"the first line rings again, read late", twoLines, 59 * time.Second, 61 * time.Second, lateMark, "1 2 1", "1 2 1 2"},
		{"a line Asterisk had refused rings", func(t *testing.T) *routingHarness {
			h, _, l := checkedHarness(t, "trk-1")
			onlyLines(h, "1", "2")
			h.clk.AfterFunc(10*time.Second, func() { l.comesBack("trk-1") })
			return h
		}, 29 * time.Second, 31 * time.Second, nil, "1 2 1", "1 2 1 2"},
	} {
		t.Run(c.name, func(t *testing.T) {
			h := c.lines(t)
			h.carrierA.SetNumber("112", hour)
			h.carrierB.SetNumber("112", hour)
			h.a1.Dial("112")
			h.advance(c.state)
			old := snapshots(h)
			h.advance(c.stop - c.state)
			wantDials(t, h, c.before)
			h.restart(func() {
				putSnapshots(h, old)
				if c.during != nil {
					c.during(h)
				}
			})
			for range 8 {
				h.advance(recheckEvery)
				if n := linesUp(h); n > 1 || n == 0 && len(h.liveCalls()) > 0 {
					t.Fatalf("%d lines ring at once: %v", n, h.ast.Leftovers())
				}
				for _, end := range []string{"trk-1", "trk-1" + LocationSuffix, "trk-1" + SecondServerSuffix, "trk-2"} {
					if p := h.ast.Phone(end); p != nil && p.Calls() > 0 {
						p.HangUp()
					}
				}
			}
			wantDials(t, h, c.after)
			if len(h.liveCalls()) != 0 {
				t.Errorf("the call goes on although every line failed: %v", h.ast.Leftovers())
			}
			h.overAndClean()
		})
	}
}

// Asterisk ends a line whose ring time is over although this server has not asked
// for it yet: one that stopped had. The call comes back to it.
func TestALineThatGoesAfterItsRingTimeCountsAsLeft(t *testing.T) {
	h, _, port := ringsUntilTheEnd(t, 5*time.Second, 2, false)
	line := lineChannel(h, "1")
	h.toTheEnd(port, 1, false)
	if err := h.ast.Hangup(context.Background(), line, asterisk.CauseNoAnswer); err != nil {
		t.Fatal(err)
	}
	h.handled()
	port.goOn()
	h.settle()
	wantDials(t, h, "1 2")
	h.carrierB.HangUp()
	h.advance(time.Second)
	wantDials(t, h, "1 2 1")
	h.overAndClean()
}

// A line refused the location, and the server stopped as it had dialled the line
// without it. The one that starts next reads that leg late and does not send the
// location there again in the next round.
func TestALocationALineRefusedIsNotSentThereAgainAfterARestart(t *testing.T) {
	h, loc := locationHarness(t)
	loc.SetNumber("112", fake.Behaviour{RespondAfter: 2 * time.Second, FailCause: asterisk.CauseRejected})
	h.carrierA.SetNumber("112", fake.Behaviour{AnswerAfter: time.Hour})
	h.carrierB.SetNumber("112", fake.Behaviour{AnswerAfter: time.Hour})
	h.a1.Dial("112")
	h.advance(time.Second)
	old := snapshots(h)
	h.advance(2 * time.Second)
	wantDials(t, h, "1-loc 1")
	h.restart(func() {
		putSnapshots(h, old)
		h.ast.FailVariableReads(lineChannel(h, "1"), 3)
	})
	h.advance(2*DefaultEmergencyRing + 5*time.Second)
	wantDials(t, h, "1-loc 1 2 1")
	h.overAndClean()
}
