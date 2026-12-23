package transcripts

import (
	"fmt"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
)

// The score a webhook or a lookup provider may get for a call (#2844): only
// of recordings in the departments it covers, never of an emergency call, a
// help line or a message of a call flow, and waiting only while one may
// still come.
func TestTheScoreOfACallForOthers(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		e := newEnv(t, db, nil)
		sales := e.department("Sales")
		quiet := e.department("Without scores")
		set := e.svc.Settings()
		set.TextGeneration, set.ScoreSentiment, set.SummaryDepartmentIDs = "fake-text", true, []string{"1", fmt.Sprint(sales)}
		e.svc.Apply(set)
		long := store.TimeValue(time.Now().Add(-time.Hour))
		scored := func(id string, score int) {
			e.exec(`UPDATE recordings SET transcript_state = 'done' WHERE id = ?`, id)
			e.exec(`INSERT INTO speech_results (recording_id, sentiment_state, sentiment_score, transcribed_at, created_at, updated_at) VALUES (?, 'done', ?, ?, ?, ?)`,
				id, score, long, long, long)
		}
		for _, tc := range []struct {
			name    string
			dept    int64
			set     func(id string)
			score   int
			waiting bool
		}{
			{"scored", 1, func(id string) { scored(id, 4) }, 4, false},
			{"in a department it does not cover", sales, func(id string) { scored(id, 4) }, 0, false},
			{"an emergency call", 1, func(id string) { scored(id, 2); e.exec(`UPDATE calls SET emergency = 1 WHERE id = ?`, "call-"+id) }, 0, false},
			{"a help line", 1, func(id string) { scored(id, 2); e.exec(`UPDATE calls SET help_line = 1 WHERE id = ?`, "call-"+id) }, 0, false},
			{"someone objected", 1, func(id string) { scored(id, 2); e.segment("call-"+id, 1, "recording", "", "", "", "objected", "") }, 0, false},
			{"a message of a call flow", 1, func(id string) {
				scored(id, 2)
				e.exec(`UPDATE recordings SET reason = 'call_flow_message' WHERE id = ?`, id)
			}, 0, false},
			{"the transcript waits", 1, func(id string) { e.exec(`UPDATE recordings SET transcript_state = 'pending' WHERE id = ?`, id) }, 0, true},
			{"the score waits", 1, func(id string) {
				scored(id, 1)
				e.exec(`UPDATE speech_results SET sentiment_state = 'pending', sentiment_score = NULL`)
			}, 0, true},
			{"the recording is not ready", 1, func(id string) { e.exec(`UPDATE recordings SET state = 'processing' WHERE id = ?`, id) }, 0, true},
			{"just over, nothing queued yet", 1, func(string) {}, 0, true},
			{"over long ago without a transcript", 1, func(id string) { e.exec(`UPDATE recordings SET ended_at = ? WHERE id = ?`, long, id) }, 0, false},
			{"a department without scores", quiet, func(string) {}, 0, false},
			{"the longest of two", 1, func(id string) {
				scored(id, 5)
				short := e.recording(1)
				e.exec(`UPDATE recordings SET call_id = ?, duration_ms = 10 WHERE id = ?`, "call-"+id, short)
				scored(short, 1)
			}, 5, false},
		} {
			t.Run(tc.name, func(t *testing.T) {
				id := e.recording(tc.dept)
				e.journal(id, 0, 0, 0)
				e.exec(`UPDATE calls SET ended_at = started_at WHERE id = ?`, "call-"+id)
				tc.set(id)
				covers := func(d int64) bool { return d == 1 || d == quiet }
				score, dept, waiting, err := e.svc.CallScore(e.ctx, "call-"+id, covers)
				if err != nil || score != tc.score || waiting != tc.waiting || (dept == 1) != (tc.score > 0) {
					t.Fatalf("score %d of department %d, waiting %v, %v; want %d, %v", score, dept, waiting, err, tc.score, tc.waiting)
				}
				e.exec(`DELETE FROM speech_results`)
			})
		}
		if score, _, waiting, err := e.svc.CallScore(e.ctx, "no-recording", func(int64) bool { return true }); score != 0 || waiting || err != nil {
			t.Errorf("a call without a recording: %d %v %v", score, waiting, err)
		}
	})
}
