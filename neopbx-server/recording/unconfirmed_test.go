package recording

import (
	"context"
	"fmt"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
)

// The orders in which Asterisk can carry out a start it did not confirm in time.
var lateStarts = []struct {
	name                string
	during, down, after bool // begins during the call, while no server runs, after the call
	restart             bool
}{
	{name: "it begins during the call", during: true},
	{name: "it never begins"},
	{name: "it is carried out after the call", after: true},
	{name: "the server restarts before it begins", restart: true, during: true},
	{name: "it begins while no server runs", restart: true, down: true},
	{name: "the server restarts and it never begins", restart: true},
}

// writes reports how many recordings Asterisk writes now.
func (h *harness) writes() (n int) {
	h.t.Helper()
	names, err := h.ast.StoredRecordings(h.t.Context())
	if err != nil {
		h.t.Fatal(err)
	}
	for _, name := range names {
		if live, _ := h.ast.LiveRecording(h.t.Context(), name); live {
			n++
		}
	}
	return n
}

// late runs the orders of lateStarts. The call or the room is up, and Asterisk
// has not confirmed its recording.
func (h *harness) late(order int, restarted func(), hangUp func()) {
	h.t.Helper()
	x := lateStarts[order]
	begin := func(want int) {
		h.t.Helper()
		if n := h.ast.BeginLate(); n != want {
			h.t.Fatalf("%d recordings began, want %d", n, want)
		}
	}
	if n := len(h.recordings()); n != 0 {
		h.t.Fatalf("%d recordings listed after a start nobody confirmed", n)
	}
	if x.restart {
		h.stop()
		<-h.done
		if x.down {
			begin(1)
			h.clk.Advance(3 * time.Second)
		}
		h.startWith(h.newService())
		restarted()
		h.settle()
	}
	h.advance(10 * time.Second)
	if x.during {
		begin(1)
		h.settle() // no time passes
	}
	if n := h.writes(); n != 0 {
		h.t.Errorf("Asterisk writes %d recordings", n)
	}
	h.svc.recover(h.t.Context())
	if n := len(h.recordings()); n != 0 {
		h.t.Errorf("%d recordings listed", n)
	}
	h.advance(10 * time.Second)
	hangUp()
	h.settle()
	if x.after {
		begin(0)
	}
	h.advance(20 * time.Second)
	if !h.svc.recover(h.t.Context()) {
		h.t.Error("the service is not done")
	}
	h.nothingLeft(x.name, 0)
	if left := h.ast.Globals(engine.AskedVar("")); len(left) != 0 && (x.during || !x.restart) {
		// One that never comes keeps its variable after a restart
		h.t.Errorf("%s: Asterisk keeps %v", x.name, left)
	}
	h.assertClean()
}

// Asterisk does not confirm in time that a call's recording began. The call says
// that it is not recorded, and whatever Asterisk does later, it is not (#2963).
func TestACallWhoseRecordingIsNotConfirmedIsNotRecorded(t *testing.T) {
	for i, x := range lateStarts {
		t.Run(x.name, func(t *testing.T) {
			h := newHarness(t, []Rule{serverRule(ModeAlways)}, func(s *Settings) { s.Stereo = false })
			h.ast.LateRecordings(1)
			a := h.callUp()
			h.advance(2 * time.Second)
			st, err := h.svc.CallState(t.Context(), h.eng.WithCall, "c1", "1")
			if err != nil || st.Recording {
				t.Fatalf("the call says it is recorded: %+v %v", st, err)
			}
			h.late(i, func() {}, func() { a.HangUp() })
			for _, s := range h.segments("c1", "recording") {
				if s.Result != "failed" || !s.EndedAt.Equal(s.StartedAt) {
					t.Errorf("the journal says %+v", s)
				}
			}
		})
	}
}

// The same for a conference, also when its recording leaves somebody out.
func TestARoomWhoseRecordingIsNotConfirmedIsNotRecorded(t *testing.T) {
	for _, leftOut := range []bool{false, true} {
		for i, x := range lateStarts {
			t.Run(fmt.Sprintf("%s, somebody left out %v", x.name, leftOut), func(t *testing.T) {
				rule := roomRule(ModeOnDemand, AnnounceNotice)
				w := newRoomWorld(t, rule)
				w.a.Dial("800")
				w.b.Dial("800")
				w.c.Dial("800")
				w.settle()
				if leftOut {
					if err := w.control(ActionStart); err != nil {
						t.Fatal(err)
					}
					w.missNotice(w.b)
					w.missNotice(w.b)
					if err := w.control(ActionStop); err != nil {
						t.Fatal(err)
					}
					w.advance(5 * time.Second)
					for _, r := range w.recordings() {
						if _, err := w.db.Exec(t.Context(), `DELETE FROM recordings WHERE id = ?`, r.ID); err != nil {
							t.Fatal(err)
						}
					}
				}
				w.ast.LateRecordings(1)
				if err := w.control(ActionStart); err != nil {
					t.Fatal(err)
				}
				w.advance(6 * time.Second)
				w.wantRecorded(false, "Asterisk does not confirm it")
				if leftOut {
					// Its own bridge is gone, so it cannot begin
					if n := w.ast.BeginLate(); n != 0 {
						t.Fatalf("%d recordings of a bridge that is gone", n)
					}
				}
				w.lateRoom(i, leftOut)
			})
		}
	}
}

func (w *roomWorld) lateRoom(order int, leftOut bool) {
	w.t.Helper()
	x := lateStarts[order]
	if leftOut && (x.during || x.down) {
		order = 1 // carried out already
		if x.restart {
			order = 5
		}
	}
	w.late(order, func() { w.svc.SetRooms(func() { w.eng.ConferencesChanged() }) }, func() {
		w.a.HangUp()
		w.b.HangUp()
		w.c.HangUp()
	})
}

// The recording of both sides that begins late is the one people were told of:
// it goes on, each side at its time. One that begins after the call's recording
// ended leaves nothing.
func TestASideThatBeginsLateIsRecordedWhileTheCallSaysSo(t *testing.T) {
	for _, ended := range []bool{false, true} {
		h := newHarness(t, []Rule{serverRule(ModeAlways)}, func(s *Settings) { s.Stereo = true })
		h.ast.LateRecordings(1)
		a := h.callUp()
		h.advance(5 * time.Second)
		if st, err := h.svc.CallState(t.Context(), h.eng.WithCall, "c1", "1"); err != nil || !st.Recording {
			t.Fatalf("%+v %v", st, err)
		}
		if ended {
			h.control(ActionStop)
			h.settle()
			if n := h.ast.BeginLate(); n != 0 {
				t.Errorf("%d recordings began after the stop", n)
			}
		} else if n := h.ast.BeginLate(); n != 1 {
			t.Fatalf("%d recordings began", n)
		}
		h.advance(5 * time.Second)
		a.HangUp()
		h.advance(10 * time.Second)
		h.nothingLeft("after the call", 1)
		info, pcm := h.file(h.recordings()[0])
		if left := h.ast.Globals(engine.AskedVar("")); len(left) != 0 {
			t.Errorf("Asterisk keeps %v", left)
		}
		if !ended {
			if info.Channels != 2 {
				t.Fatalf("%d channels", info.Channels)
			}
			second, quiet := info.Rate, 0
			for side := range 2 {
				var early []int16
				for i := side; i < 2*second; i += 2 {
					early = append(early, pcm[i])
				}
				if !loud(early) {
					quiet++
				}
			}
			if quiet != 1 {
				t.Errorf("%d sides are silent at the start, want the late one", quiet)
			}
		}
		h.assertClean()
	}
}

// One side never began, and the call ended while no server ran: the next server
// makes the file of the other one, and does not wait for a start that never comes.
func TestTheOtherSideIsKeptWhenOneNeverBegan(t *testing.T) {
	h := newHarness(t, []Rule{serverRule(ModeAlways)}, func(s *Settings) { s.Stereo = true })
	h.ast.LateRecordings(1)
	a := h.callUp()
	h.advance(5 * time.Second)
	h.stop()
	<-h.done
	a.HangUp()
	h.startWith(h.newService())
	h.advance(10 * time.Second)
	if !h.svc.recover(t.Context()) {
		t.Error("the service is not done")
	}
	h.nothingLeft("after the restart", 1)
}

// The snapshot of the call is from before its recording was given up. The next
// server does not record the call after all: people were told that it is not.
func TestTheNextServerKeepsToARecordingThatNeverRan(t *testing.T) {
	h := newHarness(t, []Rule{serverRule(ModeAlways)}, func(s *Settings) { s.Stereo = false })
	h.ast.LateRecordings(1)
	a := h.callUp()
	h.advance(2 * time.Second)
	old := h.snapshots()
	for name, v := range old {
		if !strings.Contains(v, `"auto_tried":true`) {
			t.Fatalf("the snapshot does not say it was tried: %s", v)
		}
		old[name] = strings.Replace(v, `"auto_tried":true`, `"auto_tried":false`, 1)
	}
	h.restartWith(old)
	h.advance(5 * time.Second)
	if st, err := h.svc.CallState(t.Context(), h.eng.WithCall, "c1", "1"); err != nil || st.Recording {
		t.Errorf("after the restart: %+v %v", st, err)
	}
	a.HangUp()
	h.advance(5 * time.Second)
	h.nothingLeft("after the call", 0)
}

// Asterisk restarted as well and forgot everything: the journal says that the
// recording never ran, and its audio goes.
func TestTheAudioOfARecordingThatNeverRanGoesByTheJournal(t *testing.T) {
	h := newHarness(t, nil)
	ctx := context.Background()
	at := h.svc.o.Now()
	for i, x := range []struct {
		ended time.Time
		want  int
	}{{at, 0}, {at.Add(time.Second), 1}} {
		id := newID()
		call := fmt.Sprintf("c%d", 80+i)
		if _, err := h.db.Exec(ctx, `INSERT INTO calls (id, department_id, direction, from_number, to_number, started_at) VALUES (?, 1, 'internal', '201', '202', ?)`,
			call, store.TimeValue(at)); err != nil {
			t.Fatal(err)
		}
		if _, err := h.db.Exec(ctx, `INSERT INTO call_segments (call_id, position, kind, started_at, ended_at, result, recording_id) VALUES (?, 0, 'recording', ?, ?, 'failed', ?)`,
			call, store.TimeValue(at), store.TimeValue(x.ended), id); err != nil {
			t.Fatal(err)
		}
		h.ast.Store(NamePrefix+id+"-m", 2*time.Second)
		if !h.svc.recover(ctx) {
			t.Error("not done")
		}
		h.nothingLeft(fmt.Sprintf("ended %v later", x.ended.Sub(at)), x.want)
	}
}

// closesLate is an Asterisk that has answered the stop of a recording and is
// still writing the end of its file.
type closesLate struct {
	*fake.Fake
	open atomic.Bool
}

func (c *closesLate) LiveRecording(ctx context.Context, name string) (bool, error) {
	live, err := c.Fake.LiveRecording(ctx, name)
	return live || c.open.Load(), err
}

// A recording's file is fetched once Asterisk has closed it, not when it says
// that the recording stopped: the end would be missing (#2951).
func TestAFileIsFetchedOnceItIsClosed(t *testing.T) {
	h := newHarness(t, []Rule{serverRule(ModeAlways)}, func(s *Settings) { s.Stereo = false })
	port := &closesLate{Fake: h.ast}
	h.svc.SetPort(port)
	a := h.callUp()
	h.advance(5 * time.Second)
	port.open.Store(true)
	a.HangUp()
	h.settle()
	h.advance(time.Minute) // a slow disk
	if r := h.recordings()[0]; r.State != StateProcessing {
		t.Errorf("%s while Asterisk still writes the file", r.State)
	}
	port.open.Store(false)
	h.settle()
	h.nothingLeft("once it is closed", 1)
}
