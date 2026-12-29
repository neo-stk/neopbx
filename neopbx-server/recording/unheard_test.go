package recording

import (
	"context"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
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

// Asterisk does not answer the question for seconds: a pause and a door's code
// are silent all the same.
func TestASilenceDoesNotWaitForTheQuestion(t *testing.T) {
	for _, stereo := range []bool{false, true} {
		for _, door := range []bool{false, true} {
			h := newEngineHarness(t, []Rule{serverRule(ModeAlways)}, func(c *engine.Config) { c.CommandTimeout = 50 * time.Millisecond },
				func(s *Settings) { s.Stereo = stereo })
			h.ast.LoseRecordingStarts(true)
			h.ast.Stall("get live recording", 8)
			a := h.callUp()
			h.advance(time.Second) // answered in this moment
			silent := func(on bool) {
				t.Helper()
				if !door {
					h.control(map[bool]string{true: ActionPause, false: ActionResume}[on])
				} else if err := h.eng.WithCall(t.Context(), "c1", func(c *engine.Call) error {
					c.Companion(CompanionName).(*recorder).SecretTones(c, on)
					return nil
				}); err != nil {
					t.Fatal(err)
				}
			}
			silent(true)
			h.advance(3 * time.Second)
			silent(false)
			h.advance(10 * time.Second)
			a.HangUp()
			h.advance(2 * time.Second)
			info, pcm := h.file(h.recordings()[0])
			// The file ends with the call, 13 s after the silence began
			length := time.Duration(len(pcm)/info.Channels) * time.Second / time.Duration(info.Rate)
			from := max(0, length-13*time.Second)
			for side := range info.Channels {
				if loud(part(info, pcm, side, from, length-10100*time.Millisecond)) {
					t.Errorf("stereo %v, door %v: side %d is heard while it has to be silent", stereo, door, side)
				}
				if !loud(part(info, pcm, side, length-5*time.Second, length)) {
					t.Errorf("stereo %v, door %v: side %d is silent after it", stereo, door, side)
				}
			}
			h.assertClean()
		}
	}
}

// slowRecord is an Asterisk that carries a request to record out late, and
// answers then.
type slowRecord struct {
	asterisk.Port
	h *harness
}

func (s *slowRecord) Record(ctx context.Context, req asterisk.RecordRequest) error {
	s.h.clk.Set(s.h.clk.Now().Add(3 * time.Second))
	return s.Port.Record(ctx, req)
}

// Asterisk begins only as it answers, after three seconds: the file of a recording
// somebody stops holds nothing from after the stop.
func TestASlowAnswerDoesNotMakeTheCutLate(t *testing.T) {
	s := &slowRecord{}
	h := newEngineHarness(t, []Rule{serverRule(ModeAlways)}, func(c *engine.Config) { s.Port = c.Asterisk; c.Asterisk = s }, func(s *Settings) { s.Stereo = false })
	s.h = h
	h.ast.LoseRecordingStarts(true)
	a := h.callUp()
	h.advance(10 * time.Second)
	began := start.Add(4 * time.Second)
	h.control(ActionStop)
	stop := h.clk.Now()
	h.advance(5 * time.Second)
	a.HangUp()
	h.advance(5 * time.Second)
	var limit int64
	if err := h.db.QueryRow(t.Context(), `SELECT limit_ms FROM recordings`).Scan(&limit); err != nil {
		t.Fatal(err)
	}
	if held := stop.Sub(began).Milliseconds(); limit > held+100 {
		t.Errorf("the file may be %d ms long, %d ms were recorded before the stop", limit, held)
	}
}

// counting counts the questions that wait for an answer at once.
type counting struct {
	*fake.Fake
	mu        sync.Mutex
	now, most int
}

func (c *counting) RecordingState(ctx context.Context, name string) (asterisk.RecordingState, error) {
	c.mu.Lock()
	c.now++
	c.most = max(c.most, c.now)
	c.mu.Unlock()
	time.Sleep(2 * time.Millisecond)
	defer func() { c.mu.Lock(); c.now--; c.mu.Unlock() }()
	return c.Fake.RecordingState(ctx, name)
}

// Many recordings whose start was not heard are not asked about all at once.
func TestTheQuestionsForManyRecordingsAreBounded(t *testing.T) {
	cnt := &counting{}
	h := newEngineHarness(t, []Rule{serverRule(ModeAlways)}, func(c *engine.Config) { cnt.Fake = c.Asterisk.(*fake.Fake); c.Recordings = cnt },
		func(s *Settings) { s.Stereo = false })
	h.ast.LoseRecordingStarts(true)
	const calls = 60
	for i := range calls {
		a, b := fmt.Sprint(1000+i), fmt.Sprint(2000+i)
		p := h.phone(h.ext("a"+a, a, "10"), "a"+a, fake.Behaviour{})
		h.phone(h.ext("b"+b, b, "10"), "b"+b, fake.Behaviour{AnswerAfter: 10 * time.Millisecond})
		p.Dial(b)
	}
	h.advance(100 * time.Millisecond)
	h.ast.Disconnect()
	h.ast.Reconnect()
	h.advance(5 * time.Second)
	if n := h.ast.Count("recording-state"); n < calls {
		t.Errorf("asked %d times for %d recordings", n, calls)
	}
	cnt.mu.Lock()
	defer cnt.mu.Unlock()
	if cnt.most > 16 {
		t.Errorf("%d questions at once", cnt.most)
	}
}

// A recording without a file whose entry the database does not take as failed
// is looked at again, not left as one that is still being made.
func TestAFailedRecordingIsMarkedOnceTheDatabaseTakesIt(t *testing.T) {
	h := newHarness(t, []Rule{serverRule(ModeAlways)}, func(s *Settings) { s.Stereo = false })
	h.ast.LoseRecordingStarts(true)
	h.ast.QueueRecordings(1)
	a := h.callUp()
	h.advance(time.Minute)
	if _, err := h.db.Exec(t.Context(), `CREATE TRIGGER no_failed BEFORE UPDATE OF state ON recordings WHEN NEW.state = 'failed' BEGIN SELECT RAISE(ABORT, 'no'); END`); err != nil {
		t.Fatal(err)
	}
	a.HangUp()
	h.settle()
	h.ast.BeginLate()
	h.advance(time.Minute)
	if r := h.recordings(); len(r) != 1 || r[0].State == StateFailed || h.svc.recovered || h.svc.recover(t.Context()) {
		t.Fatalf("done with it although it is not marked: %+v", r)
	}
	if _, err := h.db.Exec(t.Context(), `DROP TRIGGER no_failed`); err != nil {
		t.Fatal(err)
	}
	if !h.svc.recover(t.Context()) {
		t.Error("not done")
	}
	if r := h.recordings(); len(r) != 1 || r[0].State != StateFailed {
		t.Errorf("%+v", r)
	}
}
