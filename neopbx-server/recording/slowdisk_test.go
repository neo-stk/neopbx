package recording

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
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
	step("the recording starts", rowWriteTimeout+3*time.Second)
	select {
	case <-stalled:
	default:
		t.Fatal("the recording's start wrote no row")
	}
	// The end does not wait for the write that still runs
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
