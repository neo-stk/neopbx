package recording

import (
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/engine"
)

// part is what one side of a file holds between two moments.
func part(info wavInfo, pcm []int16, side int, from, to time.Duration) []int16 {
	var out []int16
	at := func(d time.Duration) int { return int(d.Seconds() * float64(info.Rate)) }
	for i := at(from); i < at(to) && i*info.Channels+side < len(pcm); i++ {
		out = append(out, pcm[i*info.Channels+side])
	}
	return out
}

// Asterisk records and nobody hears that it began. The call was told that it is
// recorded: the audio is kept, and a pause silences it (#2983).
func TestARecordingWhoseStartWasNotHeardIsKept(t *testing.T) {
	for _, stereo := range []bool{false, true} {
		h := newHarness(t, []Rule{serverRule(ModeAlways)}, func(s *Settings) { s.Stereo = stereo })
		h.ast.LoseRecordingStarts(true)
		a := h.callUp()
		h.advance(6 * time.Second) // answered after one
		h.control(ActionPause)
		h.advance(6 * time.Second)
		h.control(ActionResume)
		h.advance(6 * time.Second)
		a.HangUp()
		h.advance(time.Second)
		h.nothingLeft("after the call", 1)
		info, pcm := h.file(h.recordings()[0])
		if d := h.recordings()[0].DurationMS; d < 16500 || d > 17500 {
			t.Errorf("stereo %v: %d ms of 17 s", stereo, d)
		}
		for side := range info.Channels {
			for _, x := range []struct {
				from, to time.Duration
				loud     bool
			}{{0, 4 * time.Second, true}, {6 * time.Second, 10 * time.Second, false}, {12 * time.Second, 16 * time.Second, true}} {
				if loud(part(info, pcm, side, x.from, x.to)) != x.loud {
					t.Errorf("stereo %v: side %d is loud %v from %v to %v", stereo, side, !x.loud, x.from, x.to)
				}
			}
		}
		h.assertClean()
	}
}

// The pause comes before the server asked by itself, and before a door's code
// goes out: it asks at once.
func TestAPauseSilencesARecordingWhoseStartWasNotHeard(t *testing.T) {
	h := newHarness(t, []Rule{serverRule(ModeAlways)}, func(s *Settings) { s.Stereo = false })
	h.ast.LoseRecordingStarts(true)
	a := h.callUp()
	h.advance(time.Second) // answered in this moment
	if n := h.ast.Count("record npr-"); n != 1 {
		t.Fatalf("%d recordings", n)
	}
	if n := h.ast.Count("recording-state"); n != 0 {
		t.Fatalf("asked %d times already", n)
	}
	h.control(ActionPause)
	h.settle() // no time passes
	if n := h.ast.Count("mute-recording npr-"); n != 1 {
		t.Errorf("muted %d times", n)
	}
	h.advance(10 * time.Second)
	a.HangUp()
	h.advance(time.Second)
	info, pcm := h.file(h.recordings()[0])
	if loud(part(info, pcm, 0, 0, 10*time.Second)) {
		t.Error("the pause is heard")
	}
	h.assertClean()
}

// Asterisk said yes to the recording and it never ran: nothing is taken for
// recorded. One that begins when the call is over leaves nothing.
func TestARecordingThatNeverRanIsNotTakenForOneNotHeard(t *testing.T) {
	h := newHarness(t, []Rule{serverRule(ModeAlways)}, func(s *Settings) { s.Stereo = false })
	h.ast.LoseRecordingStarts(true)
	h.ast.QueueRecordings(1)
	a := h.callUp()
	h.advance(time.Minute)
	if n := h.ast.Count("recording-state"); n < 5 {
		t.Errorf("asked %d times", n)
	}
	a.HangUp()
	h.settle()
	if n := h.ast.BeginLate(); n != 0 {
		t.Errorf("%d recordings began after the call", n)
	}
	h.advance(time.Minute)
	if r := h.recordings(); len(r) != 1 || r[0].State != StateFailed || r[0].Error != "no_audio" {
		t.Errorf("%+v", r)
	}
	if left := h.ast.Stored(); len(left) != 0 {
		t.Errorf("Asterisk keeps %v", left)
	}
	h.assertClean()
}

// It waits in Asterisk and begins later: it is kept from then on, and nothing
// after the stop is in it.
func TestAQueuedRecordingWhoseStartWasNotHeardIsKeptFromItsBeginning(t *testing.T) {
	h := newHarness(t, []Rule{serverRule(ModeAlways)}, func(s *Settings) { s.Stereo = false })
	h.ast.LoseRecordingStarts(true)
	h.ast.QueueRecordings(1)
	a := h.callUp()
	h.advance(11 * time.Second)
	if n := h.ast.BeginLate(); n != 1 {
		t.Fatalf("%d recordings began", n)
	}
	h.advance(10 * time.Second)
	h.control(ActionStop)
	h.settle()
	h.advance(10 * time.Second)
	a.HangUp()
	h.advance(time.Second)
	h.nothingLeft("after the call", 1)
	if d := h.recordings()[0].DurationMS; d < 7500 || d > 10000 {
		t.Errorf("%d ms, want the 10 s before the stop, less what is not sure", d)
	}
	h.assertClean()
}

// People were told that the call is not recorded, and nobody hears that it
// begins after all: nothing of it is kept, whatever Asterisk says of its state.
func TestAGivenUpRecordingWhoseStartWasNotHeardIsNotKept(t *testing.T) {
	h := newHarness(t, []Rule{serverRule(ModeAlways)}, func(s *Settings) { s.Stereo = false })
	h.ast.LoseRecordingStarts(true)
	h.ast.LateRecordings(1)
	a := h.callUp()
	h.advance(2 * time.Second)
	if st, err := h.svc.CallState(t.Context(), h.eng.WithCall, "c1", "1"); err != nil || st.Recording {
		t.Fatalf("%+v %v", st, err)
	}
	if n := h.ast.BeginLate(); n != 1 {
		t.Fatalf("%d recordings began", n)
	}
	h.advance(time.Minute)
	if n := h.writes(); n != 0 {
		t.Errorf("Asterisk writes %d recordings", n)
	}
	if st, err := h.svc.CallState(t.Context(), h.eng.WithCall, "c1", "1"); err != nil || st.Recording {
		t.Errorf("%+v %v", st, err)
	}
	a.HangUp()
	h.advance(time.Minute)
	h.nothingLeft("after the call", 0)
	if n := h.ast.Count("recording-state"); n != 0 {
		t.Errorf("asked %d times for a recording that was given up", n)
	}
	h.assertClean()
}

// The same for a conference.
func TestARoomsRecordingWhoseStartWasNotHeardIsKept(t *testing.T) {
	w := newRoomWorld(t, roomRule(ModeOnDemand, AnnounceNotice))
	w.ast.LoseRecordingStarts(true)
	w.a.Dial("800")
	w.b.Dial("800")
	w.advance(2 * time.Second)
	if err := w.control(ActionStart); err != nil {
		t.Fatal(err)
	}
	w.advance(15 * time.Second)
	w.wantRecorded(true, "after the notice")
	if err := w.control(ActionStop); err != nil {
		t.Fatal(err)
	}
	w.advance(5 * time.Second)
	w.nothingLeft("after the stop", 1)
	if d := w.recordings()[0].DurationMS; d < 9000 {
		t.Errorf("%d ms", d)
	}
}

// A side nobody knows to have begun is paused as the server restarts, and begins
// after it: it is silent.
func TestASideThatBeginsLateAfterARestartIsPaused(t *testing.T) {
	h := newHarness(t, []Rule{serverRule(ModeAlways)}, func(s *Settings) { s.Stereo = true })
	h.ast.LateRecordings(1)
	a := h.callUp()
	h.advance(5 * time.Second)
	h.control(ActionPause)
	h.advance(5 * time.Second)
	h.restart()
	if n := h.ast.BeginLate(); n != 1 {
		t.Fatalf("%d recordings began", n)
	}
	h.advance(5 * time.Second)
	a.HangUp()
	h.advance(5 * time.Second)
	h.nothingLeft("after the call", 1)
	info, pcm := h.file(h.recordings()[0])
	for side := range info.Channels {
		if loud(part(info, pcm, side, 5*time.Second, 14*time.Second)) {
			t.Errorf("side %d of %d is heard in the pause", side, info.Channels)
		}
	}
	if left := h.ast.Globals(engine.AskedVar("")); len(left) != 0 {
		t.Errorf("Asterisk keeps %v", left)
	}
}
