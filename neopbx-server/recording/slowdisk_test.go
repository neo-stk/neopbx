package recording

import (
	"context"
	"fmt"
	"maps"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
)

// A database whose disk answers nothing for a while, which no context ends,
// does not hold the engine: the call the recording belongs to and every
// other go on, and the row is there once the disk answers (#2803).
func TestCallsGoOnWhileTheDatabaseStalls(t *testing.T) {
	h := newEngineHarness(t, []Rule{agentRecorded()}, nil, func(set *Settings) { set.Stereo = false })
	caller := h.phone(h.ext("1", "201", "10"), "a1", fake.Behaviour{})
	agent := h.phone(h.ext("2", "202", "10"), "b1", fake.Behaviour{})
	caller.Dial("202")
	h.settle()

	stalled, release := make(chan struct{}, 10), make(chan struct{})
	restore := h.db.SetQueryHook(func(_ context.Context, query string) {
		if strings.HasPrefix(query, "INSERT INTO recordings ") {
			stalled <- struct{}{}
			<-release
		}
	})
	defer restore()
	agent.Answer()
	step := func(what string, atMost time.Duration) {
		t.Helper()
		ctx, cancel := context.WithTimeout(t.Context(), atMost)
		defer cancel()
		if err := h.eng.Sync(ctx); err != nil {
			close(release)
			t.Fatalf("%s: the engine stands with the database: %v", what, err)
		}
	}
	step("the recording starts", rowWriteTimeout/2)
	select {
	case <-stalled:
	case <-time.After(5 * time.Second):
		t.Fatal("the recording's start wrote no row")
	}
	caller.HangUp()
	step("the recording ends", rowWriteTimeout/2)

	close(release)
	h.advance(10 * time.Second)
	rows := h.recordings()
	if len(rows) != 1 || rows[0].EndedAt == nil {
		t.Fatalf("after the disk answers again: %+v", rows)
	}
	var parties int
	if err := h.db.QueryRow(t.Context(), `SELECT COUNT(*) FROM recording_parties WHERE recording_id = ?`, rows[0].ID).Scan(&parties); err != nil || parties != 2 {
		t.Errorf("%d parties in the row, want 2 (%v)", parties, err)
	}
	h.assertClean()
}

// The database takes nothing from before the recording began until the server
// died: the next one still ends the file where somebody stopped it, and records
// on for new parties once they heard the notice, whatever the snapshot says.
func TestAnEndHoldsWithoutARow(t *testing.T) {
	for _, c := range []struct {
		name string
		end  func(h *harness)
		rows int
	}{
		{"a stop", func(h *harness) {
			if err := h.eng.WithCall(h.t.Context(), "c1", func(c *engine.Call) error {
				return c.Companion(CompanionName).(*recorder).control(c, ActionStop, "1", 0)
			}); err != nil {
				h.t.Fatal(err)
			}
		}, 1},
		{"new parties", func(h *harness) {
			if err := h.eng.WithCall(h.t.Context(), "c1", func(c *engine.Call) error {
				// As Changed does while Asterisk has not answered the stop
				r := c.Companion(CompanionName).(*recorder)
				r.endSpan(c, "parties_changed")
				r.restart = &restartAfterStop{}
				c.SnapshotChanged()
				return nil
			}); err != nil {
				h.t.Fatal(err)
			}
		}, 2},
	} {
		for _, old := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s, older snapshot %v", c.name, old), func(t *testing.T) {
				j, port := &standing{}, &dying{}
				h := newEngineHarness(t, []Rule{serverRule(ModeAlways)}, func(cfg *engine.Config) {
					j.MemoryJournal, cfg.Journal = cfg.Journal.(*engine.MemoryJournal), j
					port.install(cfg)
				}, func(s *Settings) { s.Stereo = false })
				accept := h.rejectRows()
				j.still = true
				a1 := h.callUp()
				h.advance(5 * time.Second) // recorded for four
				snapshots := h.snapshots()
				port.dead.Store(true)
				port.silent.Store(true)
				c.end(h)
				if !old {
					// It goes to Asterisk beside the step
					for before := snapshots; maps.Equal(before, snapshots); time.Sleep(time.Millisecond) {
						snapshots = h.snapshots()
					}
				}
				h.clk.Advance(3 * time.Second)
				port.dead.Store(false)
				h.stop()
				<-h.done
				port.silent.Store(false)
				accept()
				j.still = false
				h.restartWith(snapshots)
				h.advance(20 * time.Second)
				a1.HangUp()
				h.advance(5 * time.Second)
				if !h.svc.recover(t.Context()) {
					t.Fatal("not done")
				}
				rows := h.recordings()
				if len(rows) != c.rows {
					t.Fatalf("%d recordings, want %d: %+v", len(rows), c.rows, rows)
				}
				first := rows[len(rows)-1]
				if first.State != StateReady || first.Reason != ReasonRule || first.DurationMS != 4000 {
					t.Errorf("the first is %s, reason %s, %d ms; want the four seconds before its end", first.State, first.Reason, first.DurationMS)
				}
				for _, r := range rows {
					if v, _ := h.ast.GlobalVariable(t.Context(), spanPrefix+r.ID); v != "" {
						t.Errorf("Asterisk still keeps %s", v)
					}
				}
				h.assertClean()
			})
		}
	}
}

// Asterisk does not take the word of a recording: then its entry and its end
// are in the database before the call goes on.
func TestTheDatabaseKeepsWhatAsteriskDoesNotTake(t *testing.T) {
	port := &prompted{refusesSpans: true, play: func(string) {}}
	h := newEngineHarness(t, []Rule{serverRule(ModeAlways)}, func(cfg *engine.Config) {
		port.Port, cfg.Asterisk = cfg.Asterisk, port
	}, func(s *Settings) { s.Stereo = false })
	a1 := h.callUp()
	h.advance(5 * time.Second)
	if err := h.eng.WithCall(t.Context(), "c1", func(c *engine.Call) error {
		c.Companion(CompanionName).(*recorder).stopNow(c)
		if rows := h.recordings(); len(rows) != 1 || rows[0].EndedAt == nil {
			t.Errorf("in the step that stops it: %+v", rows)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	a1.HangUp()
	h.advance(5 * time.Second)
	if rows := h.recordings(); len(rows) != 1 || rows[0].State != StateReady {
		t.Errorf("rows %+v", rows)
	}
	h.assertClean()
}
