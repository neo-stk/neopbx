package recording

import (
	"context"
	"testing"
	"time"

	"github.com/neo-stk/neopbx/neopbx-server/asterisk/fake"
	"github.com/neo-stk/neopbx/neopbx-server/engine"
)

// moveB moves extension 2's part of call c1 to device b2, which answers.
func (h *harness) moveB(b2 *fake.Phone) {
	h.t.Helper()
	if _, err := h.eng.MoveCall(context.Background(), engine.MoveRequest{CallID: "c1", ExtensionID: "2", DeviceID: "b2"}); err != nil {
		h.t.Fatal(err)
	}
	h.settle()
	b2.Answer()
	h.settle()
}

// A call that moves to another device of a party stays one recording
// without a gap, in stereo with each party in its channel before and
// after the move, and mixed (docs/own-devices.md).
func TestAMovedCallStaysOneRecording(t *testing.T) {
	for _, stereo := range []bool{true, false} {
		name := "mixed"
		if stereo {
			name = "stereo"
		}
		t.Run(name, func(t *testing.T) {
			h := newHarness(t, []Rule{serverRule(ModeAlways)}, func(s *Settings) { s.Stereo = stereo })
			a := h.ext("1", "201", "10")
			b := h.ext("2", "202", "10")
			a1 := h.phone(a, "a1", fake.Behaviour{})
			b1 := h.phone(b, "b1", fake.Behaviour{AnswerAfter: time.Second})
			b2 := h.phone(b, "b2", fake.Behaviour{})
			a1.Dial("202")
			h.advance(time.Second)
			if !a1.TalksTo(b1) {
				t.Fatal("not talking")
			}
			h.advance(5 * time.Second)
			h.moveB(b2)
			if !a1.TalksTo(b2) || b1.Calls() != 0 {
				t.Fatal("the call did not move")
			}
			h.advance(5 * time.Second)
			a1.HangUp()
			h.advance(time.Second)
			rows := h.recordings()
			if len(rows) != 1 {
				t.Fatalf("%d recordings, want one", len(rows))
			}
			r := rows[0]
			if r.State != StateReady {
				t.Fatalf("recording %+v", r)
			}
			info, pcm := h.file(r)
			ch := info.Channels
			if (stereo && ch != 2) || (!stereo && ch != 1) {
				t.Fatalf("%d channels", ch)
			}
			frames := len(pcm) / ch
			if frames < 9*8000 || frames > 11*8000 {
				t.Fatalf("the file is %d frames, the call talked 10 seconds", frames)
			}
			// Every channel has sound in each second, before and after the
			// move: no gap.
			for c := 0; c < ch; c++ {
				for sec := 0; sec+1 <= frames/8000; sec++ {
					part := make([]int16, 0, 8000)
					for i := sec * 8000; i < (sec+1)*8000; i++ {
						part = append(part, pcm[i*ch+c])
					}
					if !loud(part) {
						t.Errorf("channel %d is silent in second %d", c, sec)
					}
				}
			}
			if segs := h.segments("c1", "recording"); len(segs) != 1 || segs[0].Result != "call_ended" {
				t.Errorf("recording segments %+v", segs)
			}
			h.assertClean()
		})
	}
}

// A pause goes on after the move and ends from the new device.
func TestAPausedRecordingStaysPausedAfterTheMove(t *testing.T) {
	h := newHarness(t, []Rule{serverRule(ModeOnDemand)})
	a := h.ext("1", "201", "10")
	b := h.ext("2", "202", "10")
	a1 := h.phone(a, "a1", fake.Behaviour{})
	h.phone(b, "b1", fake.Behaviour{AnswerAfter: time.Second})
	b2 := h.phone(b, "b2", fake.Behaviour{})
	a1.Dial("202")
	h.advance(2 * time.Second)
	a1.SendDTMF("*1")
	h.advance(5 * time.Second) // the announcement
	a1.SendDTMF("*2")          // pause
	h.advance(5 * time.Second) // the paused announcement
	h.moveB(b2)
	h.advance(3 * time.Second)
	if n := h.ast.Count("mute-recording npr-"); n < 3 {
		t.Errorf("the new piece was not muted while paused: %d mutes, %v", n, h.ast.Actions())
	}
	b2.SendDTMF("*2") // resume from the new device
	h.advance(8 * time.Second)
	a1.HangUp()
	h.advance(time.Second)
	rows := h.recordings()
	if len(rows) != 1 {
		t.Fatalf("%d recordings", len(rows))
	}
	r := rows[0]
	if len(r.Pauses) != 1 || r.Channels != 2 {
		t.Fatalf("pauses %+v channels %d", r.Pauses, r.Channels)
	}
	_, pcm := h.file(r)
	p := r.Pauses[0]
	// The moved party's channel (the callee's, channel 2) is silent through
	// the pause and loud after it.
	side := func(from, to int64) []int16 {
		var out []int16
		for i := from * 8; i < to*8 && int(2*i+1) < len(pcm); i++ {
			out = append(out, pcm[2*i+1])
		}
		return out
	}
	if loud(side(p.FromMS+100, p.ToMS-100)) {
		t.Error("the moved party is heard during the pause")
	}
	if !loud(side(p.ToMS+100, p.ToMS+2000)) {
		t.Error("the moved party is silent after the pause")
	}
	h.assertClean()
}
