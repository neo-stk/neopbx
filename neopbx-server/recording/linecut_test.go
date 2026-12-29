package recording

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
)

// The line of a recorded emergency call goes for an old hang-up while no server runs,
// and the next server dials on. The recording of the talk ends there, as when the
// server sees it; the next talk is a recording of its own, never beside the first.
func TestARecordingEndsWithTheLineOfAnEmergencyCallThatWentDuringARestart(t *testing.T) {
	for _, stereo := range []bool{false, true} {
		h := newEngineHarness(t, []Rule{serverRule(ModeAlways, func(r *Rule) { r.Direction, r.Announcement = DirectionEmergency, AnnounceNotice })},
			waitConfig(t, &stopHolder2{}, nil), func(s *Settings) { s.Stereo = stereo })
		caller := h.phone(h.ext("1", "201", "10"), "a1", fake.Behaviour{})
		service := h.ast.AddPhone("trk-1", asterisk.Party{}, fake.Behaviour{AnswerAfter: time.Second})
		caller.Dial(emergencyNumber)
		h.advance(10 * time.Second)
		if rows := h.recordings(); len(rows) != 1 || rows[0].State != StateRecording {
			t.Fatalf("stereo %v: recordings of the first talk: %+v", stereo, rows)
		}
		notices := h.ast.Count("play")

		h.stop()
		<-h.done
		lineMayBeCut(t, h)
		service.HangUp()
		h.startWith(h.newService())
		if rows := h.recordings(); len(rows) != 1 || h.live(rows[0].ID, stereo) {
			t.Errorf("stereo %v: the first recording runs on beside the next: %+v", stereo, rows)
		}
		h.advance(20 * time.Second)
		if !caller.TalksTo(service) {
			t.Fatalf("stereo %v: the call did not go on: %v", stereo, h.ast.Leftovers())
		}
		if n := h.ast.Count("play") - notices; n != 1 {
			t.Errorf("stereo %v: the notice was played %d times to the next talk, want once", stereo, n)
		}
		caller.HangUp()
		h.advance(5 * time.Second)
		segs := h.segments("c1", "recording")
		if len(segs) != 2 || segs[0].Result != "parties_changed" || segs[1].Result != "call_ended" || segs[0].EndedAt.After(segs[1].StartedAt) {
			t.Errorf("stereo %v: journal segments %+v", stereo, segs)
		}
		for _, r := range h.recordings() {
			if r.State != StateReady {
				t.Errorf("stereo %v: a recording is not finished: %+v", stereo, r)
			}
		}
		h.assertClean()
	}
}

// lineMayBeCut has the saved state of a talk say that a hang-up of its line is out.
func lineMayBeCut(t *testing.T, h *harness) {
	t.Helper()
	for name, v := range h.snapshots() {
		var m map[string]any
		if err := json.Unmarshal([]byte(v), &m); err != nil {
			t.Fatal(err)
		}
		for _, l := range m["legs"].([]any) {
			if leg := l.(map[string]any); leg["role"] == string(engine.RoleCallee) {
				leg["hangup_at"] = h.clk.Now()
			}
		}
		m["dial"] = map[string]any{"emergency_dial": true, "reached": []string{"1"}, "number": emergencyNumber, "extension": "1", "device": "a1"}
		b, err := json.Marshal(m)
		if err != nil {
			t.Fatal(err)
		}
		if err := h.ast.SetGlobalVariable(context.Background(), name, string(b)); err != nil {
			t.Fatal(err)
		}
	}
}
