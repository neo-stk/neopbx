package recording

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
)

// While the code of a door goes out every track of the recording is
// silent, also one that starts just then; the recording goes on with its
// length, and a paused one stays paused (#1197).
func TestARecordingIsSilentWhileADoorsCodeGoesOut(t *testing.T) {
	h := newEngineHarness(t, []Rule{serverRule(ModeAlways)}, func(c *engine.Config) {
		c.Doors = func(ext string) (engine.Door, bool) {
			return engine.Door{ExtensionID: "2", Code: "7391", Key: "#", People: map[string]bool{"1": true}}, ext == "2"
		}
	})
	a, b := h.ext("1", "201", "10"), h.ext("2", "202", "10")
	a1 := h.phone(a, "a1", fake.Behaviour{})
	h.phone(b, "b1", fake.Behaviour{AnswerAfter: time.Second, HangUpAfter: 20 * time.Second})
	a1.Dial("202")
	h.advance(4 * time.Second)
	counts := func() (int, int) { return h.ast.Count("mute-recording npr-"), h.ast.Count("unmute-recording npr-") }
	a1.SendDTMF("#")
	h.settle()
	if !h.ast.Did("dtmf ") {
		t.Fatalf("no code went out: %v", h.ast.Actions())
	}
	if on, off := counts(); on != 2 || off != 0 {
		t.Fatalf("while the code goes out %d tracks are silent, want both parties': %v", on, h.ast.Actions())
	}
	first := func(what string) int {
		for i, a := range h.ast.Actions() {
			if strings.HasPrefix(a, what) {
				return i
			}
		}
		return -1
	}
	if first("mute-recording") > first("dtmf ") {
		t.Error("the code went out before the recording was silent")
	}
	h.advance(3 * time.Second)
	if on, off := counts(); on != 2 || off != 2 {
		t.Fatalf("after it %d mutes and %d unmutes", on, off)
	}
	h.advance(20 * time.Second)
	rows := h.recordings()
	if len(rows) != 1 || rows[0].State != StateReady {
		t.Fatalf("recordings %+v", rows)
	}
	if _, pcm := h.file(rows[0]); len(pcm)/2 < 18*8000 {
		t.Errorf("the recording lost its length: %d samples", len(pcm)/2)
	}
}

// loudTracks counts the running tracks of recordings and names those that
// are not silent.
func loudTracks(h *harness) (running int, names []string) {
	state := map[string]string{}
	for _, act := range h.ast.Actions() {
		if f := strings.Fields(act); len(f) > 1 && strings.HasPrefix(f[1], "npr-") {
			switch f[0] {
			case "record", "mute-recording", "unmute-recording", "delete-stored-recording":
				state[f[1]] = f[0]
			}
		}
	}
	for n, s := range state {
		if s == "delete-stored-recording" {
			continue
		}
		if running++; s != "mute-recording" {
			names = append(names, n)
		}
	}
	return running, names
}

// The silence outlasts what happens to the call while the code goes out: a
// hold and a resume leave the one file silent, and when somebody else takes
// the call over, the file of the new parties starts silent too. It ends when
// the code is out, also when the server restarts meanwhile.
func TestADoorsCodeStaysOutOfTheRecordingAcrossAHoldAndATransfer(t *testing.T) {
	for _, tc := range []struct {
		name  string
		files int
		then  func(h *harness, a1 *fake.Phone) error
	}{
		{"held through the API", 1, func(h *harness, _ *fake.Phone) error {
			if err := h.eng.Hold(context.Background(), "c1", "1"); err != nil {
				return err
			}
			h.advance(300 * time.Millisecond)
			return h.eng.Resume(context.Background(), "c1", "1")
		}},
		{"held by the phone", 1, func(h *harness, a1 *fake.Phone) error {
			a1.Hold()
			h.advance(300 * time.Millisecond)
			a1.Resume()
			return nil
		}},
		{"handed on", 2, func(h *harness, _ *fake.Phone) error {
			return h.eng.Transfer(context.Background(), "c1", "1", "203")
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newEngineHarness(t, []Rule{serverRule(ModeAlways)}, func(c *engine.Config) {
				c.Doors = func(ext string) (engine.Door, bool) {
					return engine.Door{ExtensionID: "2", Code: "7391", Key: "#", People: map[string]bool{"1": true}}, ext == "2"
				}
			})
			a, b, other := h.ext("1", "201", "10"), h.ext("2", "202", "10"), h.ext("3", "203", "10")
			a1 := h.phone(a, "a1", fake.Behaviour{})
			h.phone(b, "b1", fake.Behaviour{AnswerAfter: time.Second, HangUpAfter: 30 * time.Second})
			h.phone(other, "o1", fake.Behaviour{AnswerAfter: 100 * time.Millisecond})
			a1.Dial("202")
			h.advance(4 * time.Second)
			a1.SendDTMF("#")
			h.settle()
			if err := tc.then(h, a1); err != nil {
				t.Fatal(err)
			}
			h.advance(400 * time.Millisecond)
			if n, l := loudTracks(h); n != 2 || len(l) != 0 {
				t.Fatalf("while the code goes out %d tracks run, not silent are %v", n, l)
			}
			h.advance(3 * time.Second)
			if n, l := loudTracks(h); n != 2 || len(l) != 2 {
				t.Fatalf("after the code %d tracks run and %v can be heard", n, l)
			}
			h.advance(40 * time.Second)
			if rows := h.recordings(); len(rows) != tc.files {
				t.Errorf("%d recordings, want %d", len(rows), tc.files)
			}
		})
	}
}

// A server that restarts while the code goes out does not leave the rest of
// the call silent.
func TestARestartWhileADoorsCodeGoesOutEndsTheSilence(t *testing.T) {
	h := newEngineHarness(t, []Rule{serverRule(ModeAlways)}, func(c *engine.Config) {
		c.Doors = func(ext string) (engine.Door, bool) {
			return engine.Door{ExtensionID: "2", Code: "7391", Key: "#", People: map[string]bool{"1": true}}, ext == "2"
		}
	})
	a1 := h.phone(h.ext("1", "201", "10"), "a1", fake.Behaviour{})
	h.phone(h.ext("2", "202", "10"), "b1", fake.Behaviour{AnswerAfter: time.Second})
	a1.Dial("202")
	h.advance(4 * time.Second)
	a1.SendDTMF("#")
	h.settle()
	if n, l := loudTracks(h); n != 2 || len(l) != 0 {
		t.Fatalf("while the code goes out %d tracks run, not silent are %v", n, l)
	}
	h.restart()
	h.advance(5 * time.Second)
	if n, l := loudTracks(h); n != 2 || len(l) != 2 {
		t.Fatalf("after the restart %d tracks run and %v can be heard", n, l)
	}
}
