package recording

import (
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/numbering"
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

// So does the row of a call that may be the emergency service calling back:
// an outside caller within the hour after an emergency call.
func TestARecordingKnowsThatItMayBeACallBack(t *testing.T) {
	const did = "+493023125000"
	for _, tc := range []struct {
		name  string
		since time.Duration // since the emergency call, 0 for none
		never int
	}{{"an ordinary call", 0, 0}, {"within the hour", 10 * time.Minute, 1}, {"after the hour", 2 * time.Hour, 0}} {
		t.Run(tc.name, func(t *testing.T) {
			routed := withEmergency(t, &stopFailer{})
			h := newEngineHarness(t, []Rule{serverRule(ModeAlways)}, func(c *engine.Config) {
				routed(c)
				r := c.Routing.(engine.StaticRouting).R
				r.DIDs = map[string]engine.DID{did: {Number: did, TrunkID: "1", DepartmentID: "10", Destination: engine.Ref{Kind: engine.DestinationExtension, ID: "1"}}}
				if tc.since > 0 {
					_ = c.Journal.Save(t.Context(), engine.CallRecord{ID: "e1", Emergency: true, DepartmentID: "10", TrunkID: "1", CallerIDPresented: did,
						StartedAt: start.Add(-tc.since - time.Minute), EndedAt: start.Add(-tc.since)})
				}
			})
			h.phone(h.ext("1", "201", "10"), "a1", fake.Behaviour{AnswerAfter: time.Second, HangUpAfter: 5 * time.Second})
			h.ast.AddPhone("trk-1", asterisk.Party{}, fake.Behaviour{}).CallIn("03023125000", asterisk.Party{Number: "03023125017"}, nil)
			h.advance(40 * time.Second)
			rows := h.recordings()
			if len(rows) != 1 {
				t.Fatalf("%d recordings", len(rows))
			}
			if never, _ := h.marks(rows[0].ID); never != tc.never {
				t.Errorf("no_transcript %d, want %d", never, tc.never)
			}
		})
	}
}

// A conference the possible call back was in keeps the mark after they left,
// also when the server restarts before the recording ends,
// and so does a message they leave in a call flow.
func TestARoomAndAMessageKeepThatACallMayBeACallBack(t *testing.T) {
	for _, tc := range []struct{ back, restart bool }{{false, false}, {true, false}, {false, true}, {true, true}} {
		back := tc.back
		w := newRoomWorldWith(t, func(c *engine.Config) {
			withLine(t)(c)
			r := c.Routing.(engine.StaticRouting).R
			trunk := r.Trunks["1"]
			trunk.Inbound, trunk.Numbers, trunk.InboundFormat, trunk.InboundSource = true, []string{"+493023125002"}, numbering.FormatNational, "request_uri"
			r.Trunks["1"] = trunk
			r.DIDs = map[string]engine.DID{"+493023125002": {Number: "+493023125002", TrunkID: "1", DepartmentID: "1",
				Destination: engine.Ref{Kind: engine.DestinationConferenceRoom, ID: "1"}}}
			if back {
				_ = c.Journal.Save(t.Context(), engine.CallRecord{ID: "e1", Emergency: true, DepartmentID: "1", TrunkID: "1", CallerIDPresented: "+493023125002",
					StartedAt: start.Add(-11 * time.Minute), EndedAt: start.Add(-10 * time.Minute)})
			}
		}, roomRule(ModeAlways, AnnounceNone))
		line := w.ast.AddPhone("trk-1", asterisk.Party{}, fake.Behaviour{})
		w.a.Dial("800")
		w.b.Dial("800")
		w.advance(5 * time.Second)
		line.CallIn("03023125002", asterisk.Party{Number: "03023125017"}, nil)
		w.advance(5 * time.Second)
		if _, n := w.state(); n != 3 {
			t.Fatalf("%d people in the room", n)
		}
		line.HangUp()
		w.advance(5 * time.Second)
		if tc.restart {
			// The next server never sees the caller in the room
			w.restartRoom()
			w.advance(5 * time.Second)
		}
		w.a.HangUp()
		w.b.HangUp()
		w.advance(10 * time.Second)
		rows := w.recordings()
		if len(rows) == 0 {
			t.Fatal("no recording")
		}
		marked := 0
		for _, r := range rows {
			never, _ := w.marks(r.ID)
			marked += never
		}
		if (marked > 0) != back {
			t.Errorf("a call back %v, a restart %v: %d of %d recordings are marked", back, tc.restart, marked, len(rows))
		}
		st, _ := Message{ID: "00112233445566ab", NoTranscript: back}.span()
		if st.NoTranscript != back {
			t.Errorf("the message has %v, want %v", st.NoTranscript, back)
		}
	}
}
