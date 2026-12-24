package recording

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
)

// nothingLeft checks that n recordings are listed, all with a file, and that
// Asterisk keeps no audio and no word of another one.
func (h *harness) nothingLeft(when string, n int) {
	h.t.Helper()
	rows := h.recordings()
	for _, r := range rows {
		if r.State != StateReady {
			h.t.Errorf("%s: recording %s is %s %s", when, r.ID, r.State, r.Error)
		}
	}
	if len(rows) != n {
		h.t.Errorf("%s: %d recordings, want %d", when, len(rows), n)
	}
	if left := h.ast.Stored(); len(left) != 0 {
		h.t.Errorf("%s: Asterisk keeps %v", when, left)
	}
	if left := h.ast.Globals(spanPrefix); len(left) != 0 {
		h.t.Errorf("%s: Asterisk keeps %v", when, left)
	}
}

// A conference's recording that is stopped before Asterisk began it leaves
// nothing: no failed entry, no audio, and nothing in the engine. The next one
// is a recording like any other (#2944).
func TestARoomsRecordingStoppedAtOnceLeavesNothing(t *testing.T) {
	for _, leftOut := range []bool{false, true} {
		rule := roomRule(ModeAlways, AnnounceNotice)
		rule.AllowControl = true
		w := newRoomWorld(t, rule)
		w.a.Dial("800")
		w.b.Dial("800")
		w.c.Dial("800")
		w.settle()
		if leftOut {
			w.missNotice(w.b)
			w.missNotice(w.b)
		}
		w.advance(5 * time.Second)
		if err := w.control(ActionStop); err != nil {
			t.Fatal(err)
		}
		w.settle()
		before := len(w.recordings())
		w.ast.DelayRecordingStarts(true)
		for range 2 {
			if err := w.control(ActionStart); err != nil {
				t.Fatal(err)
			}
			for i := 0; ; i++ { // until the notice is over
				if s, _ := w.state(); s.Recording {
					break
				}
				if i == 50 {
					t.Fatal("it is not recorded")
				}
				w.advance(200 * time.Millisecond)
			}
			if err := w.control(ActionStop); err != nil {
				t.Fatal(err)
			}
		}
		w.settle()
		w.nothingLeft("stopped at once", before)
		w.ast.DelayRecordingStarts(false)
		if err := w.control(ActionStart); err != nil {
			t.Fatal(err)
		}
		w.advance(10 * time.Second)
		w.a.HangUp()
		w.b.HangUp()
		w.c.HangUp()
		w.settle()
		w.nothingLeft("after the next one", before+1)
		w.assertClean()
	}
}

// The same for a call that ends as its recording begins.
func TestACallsRecordingThatHeldNothingLeavesNothing(t *testing.T) {
	h := newHarness(t, []Rule{serverRule(ModeAlways)}, func(s *Settings) { s.Stereo = false })
	h.ast.DelayRecordingStarts(true)
	a := h.phone(h.ext("1", "201", "1"), "a1", fake.Behaviour{})
	h.phone(h.ext("2", "202", "1"), "b1", fake.Behaviour{AnswerAfter: time.Second})
	a.Dial("202")
	h.advance(time.Second)
	if len(h.recordings()) != 1 {
		t.Fatal("the call is not recorded")
	}
	a.HangUp()
	h.settle()
	h.nothingLeft("after the call", 0)
	h.advance(5 * time.Second)
	h.assertClean()
}

// The server dies right after the stop: the next one removes the entry and the
// audio.
func TestTheNextServerRemovesARecordingThatHeldNothing(t *testing.T) {
	h := newHarness(t, nil)
	ctx := t.Context()
	for _, row := range []bool{true, false} {
		m := started{ID: newID(), CallID: "c9", At: h.svc.o.Now(), Reason: ReasonRule}
		m.Tracks = []string{NamePrefix + m.ID + "-m"}
		w := &ended{ID: m.ID, At: m.At, Empty: true, Result: "stopped"}
		h.ast.Store(m.Tracks[0], time.Second)
		b, err := json.Marshal(spanWord{Start: m, End: w})
		if err == nil {
			err = h.ast.SetGlobalVariable(ctx, spanPrefix+m.ID, string(b))
		}
		if err != nil {
			t.Fatal(err)
		}
		if row {
			if err := h.svc.insertRow(ctx, m); err != nil {
				t.Fatal(err)
			}
		}
	}
	if !h.svc.recover(ctx) {
		t.Error("it is not done")
	}
	h.nothingLeft("after the restart", 0)
}

// A recording Asterisk did not begin for longer than a moment has failed, and
// its entry says so.
func TestARecordingThatNeverBeganHasFailed(t *testing.T) {
	now := time.Now()
	for _, x := range []struct {
		began  time.Time
		lasted time.Duration
		result string
		want   bool
	}{{lasted: time.Second, result: "stopped", want: true}, {lasted: time.Second, result: "call_ended", want: true},
		{lasted: time.Second, result: "failed"}, {lasted: time.Minute, result: "stopped"}, {began: now, lasted: time.Second, result: "stopped"}} {
		if got := heldNothing(x.began, now, now.Add(x.lasted), x.result); got != x.want {
			t.Errorf("%+v: %v", x, got)
		}
	}
}

// Asterisk does not stop a conference's recording: its bridge goes all the same
// after a moment, and the engine keeps nothing of it.
func TestARecordingThatDoesNotStopEndsWithItsBridge(t *testing.T) {
	w := newRoomWorld(t, roomRule(ModeAlways, AnnounceNone))
	w.a.Dial("800")
	w.b.Dial("800")
	w.advance(5 * time.Second)
	w.stops.fail = func(string) bool { return true }
	w.a.HangUp()
	w.b.HangUp()
	w.settle()
	st, err := w.eng.Stats(t.Context())
	if err != nil || st == (engine.Stats{}) {
		t.Fatalf("nothing waits for the end: %+v %v", st, err)
	}
	w.advance(15 * time.Second)
	w.assertClean()
}

// Asterisk does not end a conference's recording, so its bridge stays a while
// after everybody left. The room opens again meanwhile, also after a restart of
// the server: whoever comes in then stays together when the old bridge goes.
func TestARoomOpensAgainWhileItsLastRecordingEnds(t *testing.T) {
	for _, restarted := range []bool{false, true} {
		w := newRoomWorld(t, roomRule(ModeAlways, AnnounceNone))
		w.a.Dial("800")
		w.b.Dial("800")
		w.advance(5 * time.Second)
		if restarted {
			w.restartRoom()
			w.wantRecorded(true, "after the restart")
		}
		w.stops.fail = func(string) bool { return true }
		w.a.HangUp()
		w.b.HangUp()
		w.settle()
		w.c.Dial("800")
		w.a.Dial("800")
		w.advance(2 * time.Second)
		if !w.a.TalksTo(w.c) {
			t.Fatalf("restarted %v: nobody can enter the room", restarted)
		}
		w.advance(15 * time.Second)
		if !w.a.TalksTo(w.c) {
			t.Fatalf("restarted %v: the room's new bridge went with the old one", restarted)
		}
		w.stops.fail = nil
		w.a.HangUp()
		w.c.HangUp()
		w.settle()
		w.assertClean()
	}
}

// keepsFiles is Asterisk with a recordings folder it cannot remove files from.
type keepsFiles struct {
	*fake.Fake
	keeps bool
}

func (k *keepsFiles) DeleteStoredRecording(ctx context.Context, name string) error {
	if k.keeps {
		return errors.New("permission denied")
	}
	return k.Fake.DeleteStoredRecording(ctx, name)
}

// The audio of a recording that held nothing cannot be removed. It is tried
// again, also by the next server, and never becomes a recording.
func TestAudioThatCannotBeRemovedBecomesNoRecording(t *testing.T) {
	for _, restarted := range []bool{false, true} {
		k := &keepsFiles{keeps: true}
		h := newEngineHarness(t, []Rule{serverRule(ModeAlways)}, func(cfg *engine.Config) { cfg.Recordings = k }, func(s *Settings) { s.Stereo = false })
		k.Fake = h.ast
		h.svc.SetPort(k)
		h.ast.DelayRecordingStarts(true)
		a := h.phone(h.ext("1", "201", "1"), "a1", fake.Behaviour{})
		h.phone(h.ext("2", "202", "1"), "b1", fake.Behaviour{AnswerAfter: time.Second})
		a.Dial("202")
		h.advance(time.Second)
		a.HangUp()
		h.settle()
		if len(h.ast.Stored()) == 0 {
			t.Fatal("Asterisk has no audio")
		}
		if restarted {
			svc := h.newService()
			svc.SetPort(k)
			if svc.recover(t.Context()) {
				t.Error("the next server is done though the audio is there")
			}
			if n := len(h.recordings()); n != 0 {
				t.Errorf("%d recordings after the restart", n)
			}
			k.keeps = false
			if !svc.recover(t.Context()) {
				t.Error("the next server is not done")
			}
		} else {
			k.keeps = false
			h.advance(time.Minute)
		}
		h.nothingLeft("once it can be removed", 0)
	}
}
