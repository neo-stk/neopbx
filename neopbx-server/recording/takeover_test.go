package recording

import (
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
)

// A recording that runs at a server restart goes on in its file: the new
// server neither plays the notice again nor starts a second recording, the
// journal keeps one segment, and the one file covers the call before and
// after the restart (#2016). Also past the 15 s after which the new
// service finishes recordings a stopped server left.
func TestARecordingRunsOnAcrossARestart(t *testing.T) {
	for _, stereo := range []bool{false, true} {
		h := newHarness(t, []Rule{serverRule(ModeAlways, func(r *Rule) { r.Announcement = AnnounceNotice })},
			func(s *Settings) { s.Stereo = stereo })
		a1 := h.phone(h.ext("1", "201", "10"), "a1", fake.Behaviour{})
		h.phone(h.ext("2", "202", "10"), "b1", fake.Behaviour{AnswerAfter: time.Second})
		a1.Dial("202")
		h.advance(10 * time.Second)
		if n := len(h.recordings()); n != 1 {
			t.Fatalf("stereo %v: %d recordings before the restart", stereo, n)
		}
		notices, records := h.ast.Count("play"), h.ast.Count("record npr-")

		h.restart()
		h.advance(30 * time.Second)
		// What a stopped server left is finished 15 s after the start; the
		// span taken over is not
		h.svc.recover(t.Context())
		if n := h.ast.Count("play"); n != notices {
			t.Errorf("stereo %v: %d more playbacks after the restart, want no second notice", stereo, n-notices)
		}
		if n := h.ast.Count("record npr-"); n != records {
			t.Errorf("stereo %v: %d more recordings started after the restart", stereo, n-records)
		}
		if rows := h.recordings(); len(rows) != 1 || rows[0].State != StateRecording {
			t.Fatalf("stereo %v: recordings during the call after the restart: %+v", stereo, rows)
		}
		a1.HangUp()
		h.advance(5 * time.Second)
		rows := h.recordings()
		if len(rows) != 1 || rows[0].State != StateReady || rows[0].Stereo != stereo {
			t.Fatalf("stereo %v: recordings %+v", stereo, rows)
		}
		// Notice 4 s, then 5 s before and 30 s after the restart
		if d := rows[0].DurationMS; d < 34000 {
			t.Errorf("stereo %v: the file lasts %d ms, want the whole call", stereo, d)
		}
		segs := h.segments("c1", "recording")
		if len(segs) != 1 || segs[0].RecordingID != rows[0].ID || segs[0].EndedAt.IsZero() || segs[0].Result != "call_ended" {
			t.Errorf("stereo %v: journal segments %+v", stereo, segs)
		}
		h.assertClean()
	}
}

// A recording paused at a restart stays paused, and resuming it after the
// restart goes on in the same file with the pause in its place (#2016).
func TestAPausedRecordingStaysPausedAcrossARestart(t *testing.T) {
	h := newHarness(t, []Rule{serverRule(ModeAlways)}, func(s *Settings) { s.Stereo = false })
	a1 := h.phone(h.ext("1", "201", "10"), "a1", fake.Behaviour{})
	h.phone(h.ext("2", "202", "10"), "b1", fake.Behaviour{AnswerAfter: time.Second})
	a1.Dial("202")
	h.advance(5 * time.Second)
	if _, err := h.svc.Control(t.Context(), h.eng.WithCall, "c1", ActionPause, "1", 0); err != nil {
		t.Fatal(err)
	}
	h.advance(5 * time.Second)

	h.restart()
	st, err := h.svc.CallState(t.Context(), h.eng.WithCall, "c1", "1")
	if err != nil || !st.Recording || !st.Paused {
		t.Fatalf("after the restart: %+v %v", st, err)
	}
	h.advance(5 * time.Second)
	if _, err := h.svc.Control(t.Context(), h.eng.WithCall, "c1", ActionResume, "1", 0); err != nil {
		t.Fatal(err)
	}
	h.advance(5 * time.Second)
	a1.HangUp()
	h.advance(5 * time.Second)
	rows := h.recordings()
	if len(rows) != 1 || rows[0].State != StateReady {
		t.Fatalf("recordings %+v", rows)
	}
	if p := rows[0].PausedMS; p < 9000 || p > 11000 {
		t.Errorf("paused %d ms, want the 10 s across the restart", p)
	}
	if segs := h.segments("c1", "recording_paused"); len(segs) != 1 || segs[0].EndedAt.IsZero() {
		t.Errorf("pause segments %+v", segs)
	}
	h.assertClean()
}

// A recording someone stopped before the restart is not started again by
// the rules after it (#2016).
func TestAStoppedRecordingStaysStoppedAcrossARestart(t *testing.T) {
	h := newHarness(t, []Rule{serverRule(ModeAlways)}, func(s *Settings) { s.Stereo = false })
	a1 := h.phone(h.ext("1", "201", "10"), "a1", fake.Behaviour{})
	h.phone(h.ext("2", "202", "10"), "b1", fake.Behaviour{AnswerAfter: time.Second})
	a1.Dial("202")
	h.advance(5 * time.Second)
	if _, err := h.svc.Control(t.Context(), h.eng.WithCall, "c1", ActionStop, "1", 0); err != nil {
		t.Fatal(err)
	}
	h.advance(5 * time.Second)
	records := h.ast.Count("record npr-")

	h.restart()
	h.advance(5 * time.Second)
	if n := h.ast.Count("record npr-"); n != records {
		t.Errorf("%d recordings started after the restart", n-records)
	}
	a1.HangUp()
	h.advance(5 * time.Second)
	if rows := h.recordings(); len(rows) != 1 {
		t.Errorf("recordings %+v", rows)
	}
	h.assertClean()
}
