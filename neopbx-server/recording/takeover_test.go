package recording

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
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

// When the new server's engine reaches Asterisk only after the recording
// service's clean-up of left spans ran (Asterisk was away longer than its
// 15 s), the clean-up leaves the recording Asterisk still writes alone:
// the new engine takes it over and the one file covers the whole call
// (#2016).
func TestTheCleanUpLeavesARecordingAsteriskStillWrites(t *testing.T) {
	h := newHarness(t, []Rule{serverRule(ModeAlways)}, func(s *Settings) { s.Stereo = false })
	a1 := h.phone(h.ext("1", "201", "10"), "a1", fake.Behaviour{})
	h.phone(h.ext("2", "202", "10"), "b1", fake.Behaviour{AnswerAfter: time.Second})
	a1.Dial("202")
	h.advance(5 * time.Second)
	id := h.segments("c1", "recording")[0].RecordingID

	h.stop()
	<-h.done
	svc := h.newService()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { svc.Run(ctx); close(done) }()
	time.Sleep(100 * time.Millisecond) // the loop takes its start time
	// The engine does not reach Asterisk for 20 s; the service's loop
	// runs its clean-up meanwhile
	h.clk.Set(h.clk.Now().Add(20 * time.Second))
	for range 20 {
		svc.Changed()
		time.Sleep(25 * time.Millisecond)
	}
	cancel()
	<-done
	if r, err := Get(context.Background(), h.db, id); err != nil || r.State != StateRecording {
		t.Fatalf("the clean-up took the running recording: %+v %v", r, err)
	}

	h.startWith(svc)
	h.advance(10 * time.Second)
	a1.HangUp()
	h.advance(5 * time.Second)
	rows := h.recordings()
	if len(rows) != 1 || rows[0].State != StateReady || rows[0].DurationMS < 33000 {
		t.Fatalf("recordings %+v, want one of the whole call", rows)
	}
	h.assertClean()
}

// A recording keeps the retention of the rule that started it, also when
// the rule changes during the call and the server restarts (#2016).
func TestARecordingKeepsItsRetentionAcrossARestart(t *testing.T) {
	h := newHarness(t, []Rule{serverRule(ModeAlways, func(r *Rule) { r.RetentionDays = 30 })}, func(s *Settings) { s.Stereo = false })
	a1 := h.phone(h.ext("1", "201", "10"), "a1", fake.Behaviour{})
	h.phone(h.ext("2", "202", "10"), "b1", fake.Behaviour{AnswerAfter: time.Second})
	a1.Dial("202")
	h.advance(5 * time.Second)
	rules := []Rule{serverRule(ModeAlways, func(r *Rule) { r.RetentionDays = 90 })}
	h.svc.rulesV.Store(&rules)
	// The end of a hold makes the recorder look at the rules again, and
	// the next hold saves the call
	for range 2 {
		if err := h.eng.Hold(t.Context(), "c1", "1"); err != nil {
			t.Fatal(err)
		}
		h.advance(time.Second)
		if err := h.eng.Resume(t.Context(), "c1", "1"); err != nil {
			t.Fatal(err)
		}
		h.advance(time.Second)
	}

	h.restart()
	h.advance(5 * time.Second)
	a1.HangUp()
	h.advance(5 * time.Second)
	rows := h.recordings()
	if len(rows) != 1 || rows[0].State != StateReady || rows[0].KeepUntil == nil {
		t.Fatalf("recordings %+v", rows)
	}
	if days := rows[0].KeepUntil.Time.Sub(rows[0].StartedAt.Time).Hours() / 24; days != 30 {
		t.Errorf("kept for %v days, want the 30 of the rule that started it", days)
	}
	h.assertClean()
}

// A caller's no to recording holds across a restart, whether the call
// rang or talked at the restart: a rule that records always does not
// record it, and nobody can start it on demand (#2016).
func TestACallersNoHoldsAcrossARestart(t *testing.T) {
	for _, state := range []string{"ringing", "talking"} {
		t.Run(state, func(t *testing.T) {
			h := newHarness(t, []Rule{serverRule(ModeAlways)}, func(s *Settings) { s.Stereo = false })
			a1 := h.phone(h.ext("1", "201", "10"), "a1", fake.Behaviour{})
			answer := 20 * time.Second
			if state == "talking" {
				answer = 2 * time.Second
			}
			h.phone(h.ext("2", "202", "10"), "b1", fake.Behaviour{AnswerAfter: answer})
			a1.Dial("202")
			h.settle()
			if err := h.eng.WithCall(t.Context(), "c1", func(c *engine.Call) error {
				c.SetValue(engine.ValueRecording, "no")
				return nil
			}); err != nil {
				t.Fatal(err)
			}
			// The no is in the call's snapshot at once
			h.settle()
			app, _ := h.ast.Application(t.Context())
			kept := false
			for _, id := range app.Channels {
				if v, _ := h.ast.GlobalVariable(t.Context(), engine.SnapshotVar(id)); strings.Contains(v, `"recording":"no"`) {
					kept = true
				}
			}
			if !kept {
				t.Fatal("the caller's no is not in the call's snapshot")
			}
			h.advance(5 * time.Second)

			h.restart()
			h.advance(20 * time.Second)
			if !a1.TalksTo(h.ast.Phone(engine.EndpointPrefix + "b1")) {
				t.Fatalf("the call does not talk after the restart: %v", h.ast.Leftovers())
			}
			if _, err := h.svc.Control(t.Context(), h.eng.WithCall, "c1", ActionStart, "2", 0); err != ErrNotAllowed {
				t.Errorf("a start on demand answered %v, want not allowed", err)
			}
			if h.ast.Did("record npr-") || len(h.recordings()) != 0 {
				t.Errorf("the call was recorded although the caller said no: %v", h.recordings())
			}
			a1.HangUp()
			h.advance(5 * time.Second)
			h.assertClean()
		})
	}
}

// A track whose RecordingStarted had not reached the server before a
// restart starts when it was asked for, and a paused span mutes it, as
// RecordingStarted would have (#2140): the file covers the whole call
// with the pause in its place.
func TestATrackWithoutItsStartAtARestartIsReadBack(t *testing.T) {
	h := newHarness(t, []Rule{serverRule(ModeAlways)}, func(s *Settings) { s.Stereo = false })
	a1 := h.phone(h.ext("1", "201", "10"), "a1", fake.Behaviour{})
	h.phone(h.ext("2", "202", "10"), "b1", fake.Behaviour{AnswerAfter: time.Second})
	a1.Dial("202")
	h.advance(5 * time.Second)
	if _, err := h.svc.Control(t.Context(), h.eng.WithCall, "c1", ActionPause, "1", 0); err != nil {
		t.Fatal(err)
	}
	h.advance(5 * time.Second)
	// The old server never heard of the start, so it never muted the track
	var track string
	if err := h.eng.WithCall(t.Context(), "c1", func(c *engine.Call) error {
		r := c.Companion(CompanionName).(*recorder)
		for _, tr := range r.span.tracks {
			tr.started, track = time.Time{}, tr.name
		}
		c.SnapshotChanged()
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := h.ast.UnmuteRecording(t.Context(), track); err != nil {
		t.Fatal(err)
	}
	h.advance(time.Second) // the snapshot reaches Asterisk
	mutes := h.ast.Count("mute-recording " + track)

	h.restart()
	if n := h.ast.Count("mute-recording " + track); n != mutes+1 {
		t.Errorf("the paused span muted the track %d times after the restart, want once", n-mutes)
	}
	h.advance(4 * time.Second)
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
	if d := rows[0].DurationMS; d < 19000 {
		t.Errorf("the file lasts %d ms, want the whole call", d)
	}
	if p := rows[0].PausedMS; p < 9000 || p > 11000 {
		t.Errorf("paused %d ms, want the 10 s across the restart", p)
	}
	h.assertClean()
}
