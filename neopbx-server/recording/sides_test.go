package recording

import (
	"context"
	"io"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
)

// The entry says which side of a stereo recording is missing, from when and
// until when (#2984).
func TestAStereoRecordingSaysWhichSideIsMissing(t *testing.T) {
	stereo := func(t *testing.T) *harness {
		return newHarness(t, []Rule{serverRule(ModeAlways)}, func(s *Settings) { s.Stereo = true })
	}
	only := func(t *testing.T, h *harness) MissingSide {
		t.Helper()
		rows := h.recordings()
		if len(rows) != 1 || rows[0].State != StateReady || len(rows[0].MissingSides) != 1 {
			t.Fatalf("%+v", rows)
		}
		return rows[0].MissingSides[0]
	}
	near := func(ms, want int64) bool { return ms > want-300 && ms < want+300 }

	t.Run("none", func(t *testing.T) {
		h := stereo(t)
		a := h.callUp()
		h.advance(6 * time.Second)
		a.HangUp()
		h.advance(time.Second)
		if r := h.recordings()[0]; r.MissingSides == nil || len(r.MissingSides) != 0 {
			t.Errorf("%+v", r)
		}
	})
	t.Run("one begins late", func(t *testing.T) {
		h := stereo(t)
		h.ast.LateRecordings(1)
		a := h.callUp()
		h.advance(6 * time.Second)
		h.ast.BeginLate()
		h.advance(2 * time.Second)
		h.control(ActionPause)
		h.advance(3 * time.Second)
		h.control(ActionResume)
		h.advance(5 * time.Second)
		a.HangUp()
		h.advance(5 * time.Second)
		if m := only(t, h); m.Side != SideFrom || m.FromMS != 0 || m.ToMS == nil || !near(*m.ToMS, 5000) {
			t.Errorf("%+v", m)
		}
		if r := h.recordings()[0]; len(r.Pauses) != 1 || !near(r.PausedMS, 3000) {
			t.Errorf("pauses %+v", r)
		}
	})
	t.Run("one never begins", func(t *testing.T) {
		h := stereo(t)
		h.ast.LateRecordings(1)
		a := h.callUp()
		h.advance(6 * time.Second)
		a.HangUp()
		h.advance(5 * time.Second)
		if m := only(t, h); m.Side != SideFrom || m.FromMS != 0 || m.ToMS != nil {
			t.Errorf("%+v", m)
		}
	})
	t.Run("Asterisk has no file of one", func(t *testing.T) {
		h := stereo(t)
		h.svc.SetPort(noFile{h.ast})
		a := h.callUp()
		h.advance(6 * time.Second)
		a.HangUp()
		h.advance(5 * time.Second)
		if m := only(t, h); m.Side != SideTo || m.FromMS != 0 || m.ToMS != nil {
			t.Errorf("%+v", m)
		}
	})
	t.Run("one begins late after a move", func(t *testing.T) {
		h := stereo(t)
		a1 := h.phone(h.ext("1", "201", "10"), "a1", fake.Behaviour{})
		b := h.ext("2", "202", "10")
		h.phone(b, "b1", fake.Behaviour{AnswerAfter: time.Second})
		b2 := h.phone(b, "b2", fake.Behaviour{})
		a1.Dial("202")
		h.advance(6 * time.Second)
		h.ast.LateRecordings(1)
		h.moveB(b2)
		h.advance(4 * time.Second)
		h.ast.BeginLate()
		h.advance(5 * time.Second)
		a1.HangUp()
		h.advance(5 * time.Second)
		if m := only(t, h); m.Side != SideTo || !near(m.FromMS, 5000) || m.ToMS == nil || !near(*m.ToMS, 9000) {
			t.Errorf("%+v", m)
		}
	})
	t.Run("one broke off before a move", func(t *testing.T) {
		h := stereo(t)
		a1 := h.phone(h.ext("1", "201", "10"), "a1", fake.Behaviour{})
		b := h.ext("2", "202", "10")
		h.phone(b, "b1", fake.Behaviour{AnswerAfter: time.Second})
		b2 := h.phone(b, "b2", fake.Behaviour{})
		a1.Dial("202")
		h.advance(5 * time.Second)
		name := NamePrefix + h.recordings()[0].ID + "-2"
		if err := h.eng.WithCall(t.Context(), "c1", func(c *engine.Call) error {
			c.Companion(CompanionName).Event(c, nil, asterisk.RecordingFinished{At: asterisk.At{At: c.Now()}, Recording: asterisk.Recording{Name: name}})
			return nil
		}); err != nil {
			t.Fatal(err)
		}
		h.advance(5 * time.Second)
		h.moveB(b2)
		h.advance(5 * time.Second)
		a1.HangUp()
		h.advance(5 * time.Second)
		if m := only(t, h); m.Side != SideTo || !near(m.FromMS, 4000) || m.ToMS == nil || !near(*m.ToMS, 9000) {
			t.Errorf("%+v", m)
		}
	})
	t.Run("a lost one is noted once", func(t *testing.T) {
		h := stereo(t)
		a := h.callUp()
		h.advance(6 * time.Second)
		a.HangUp()
		h.advance(time.Second)
		id := h.recordings()[0].ID
		all := []trackInfo{{Name: NamePrefix + id + "-1"}, {Name: NamePrefix + id + "-2"}}
		h.svc.lostSides(t.Context(), id, all[1:], all)
		h.svc.lostSides(t.Context(), id, all[1:], all) // the server stopped before the file was made
		only(t, h)
	})
}

// noFile is an Asterisk that lost the file of the second side.
type noFile struct{ *fake.Fake }

func (n noFile) StoredRecording(ctx context.Context, name string, w io.Writer) error {
	if sideOf(name) == SideTo {
		return asterisk.NewError("get stored recording", asterisk.ErrNotFound, "Recording not found")
	}
	return n.Fake.StoredRecording(ctx, name, w)
}
