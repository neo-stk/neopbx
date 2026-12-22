package recording

import (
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
