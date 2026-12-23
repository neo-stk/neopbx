package recording

import (
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/queues"
)

func (h *harness) marks(id string) (never int, queues string) {
	h.t.Helper()
	if err := h.db.QueryRow(h.t.Context(), `SELECT no_transcript, queue_ids FROM recordings WHERE id = ?`, id).Scan(&never, &queues); err != nil {
		h.t.Fatal(err)
	}
	return never, queues
}

// The row of a recording says what decides about its transcript (#602):
// that the call is an emergency call, and the queues it went through.
func TestARecordingKnowsItsQueuesAndThatItIsAnEmergencyCall(t *testing.T) {
	t.Run("emergency", func(t *testing.T) {
		h := newEngineHarness(t, []Rule{serverRule(ModeAlways, func(r *Rule) { r.Direction = DirectionEmergency })}, withEmergency(t, &stopFailer{}))
		caller := h.phone(h.ext("1", "201", "10"), "a1", fake.Behaviour{})
		h.ast.AddPhone("trk-1", asterisk.Party{}, fake.Behaviour{AnswerAfter: time.Second, HangUpAfter: 5 * time.Second})
		caller.Dial(emergencyNumber)
		h.advance(40 * time.Second)
		rows := h.recordings()
		if len(rows) != 1 {
			t.Fatalf("%d recordings", len(rows))
		}
		if never, _ := h.marks(rows[0].ID); never != 1 {
			t.Error("the recording of an emergency call may get a transcript")
		}
	})
	t.Run("queue", func(t *testing.T) {
		h := newHarness(t, []Rule{serverRule(ModeAlways)})
		h.phone(h.ext("1", "201", "10"), "a1", fake.Behaviour{AnswerAfter: time.Second, HangUpAfter: 5 * time.Second})
		h.phone(h.ext("2", "202", "10"), "b1", fake.Behaviour{AnswerAfter: time.Second})
		if err := h.eng.Exec(t.Context(), func() {
			call, err := h.eng.Place(engine.CallRequest{ExtensionID: "2", Number: "201"}, nil)
			if err != nil {
				t.Errorf("place: %v", err)
				return
			}
			call.OpenSegmentFor(queues.SegmentCallback, engine.Ref{Kind: QueueKind, ID: "7"}, "2", "")
		}); err != nil {
			t.Fatal(err)
		}
		h.advance(40 * time.Second)
		rows := h.recordings()
		if len(rows) != 1 {
			t.Fatalf("%d recordings", len(rows))
		}
		if never, ids := h.marks(rows[0].ID); never != 0 || ids != `["7"]` {
			t.Errorf("no_transcript %d, queues %s", never, ids)
		}
	})
}
