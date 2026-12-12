package engine

import (
	"strings"
	"testing"
	"time"
)

// A caller who leaves a room while recording their name (hangs up, or is
// a fax machine that fax detection takes) leaves no name behind: the
// recording is discarded with its file (#1491).
func TestANameTheCallerLeftDuringIsDiscarded(t *testing.T) {
	room := openRoom()
	room.Announce = AnnounceNames
	w := newConfWorld(t, room, [2]string{}, true)
	w.a1.Dial("800")
	w.advance(5 * time.Second)
	if !w.ast.Did("record neopbx-conference/r1-") {
		t.Fatalf("no name recorded: %v", w.ast.Actions())
	}
	w.a1.HangUp()
	w.settle()
	for _, name := range w.ast.Stored() {
		if strings.HasPrefix(name, "neopbx-conference/") {
			t.Fatalf("the name of a caller who left stays: %v", w.ast.Stored())
		}
	}
}

// A caller who recorded their name and was admitted keeps it: the room
// says it when they leave, so leaving does not discard it.
func TestANameOfAnAdmittedCallerStaysForTheirLeaving(t *testing.T) {
	room := openRoom()
	room.Announce = AnnounceNames
	w := newConfWorld(t, room, [2]string{}, true)
	w.a1.Dial("800")
	w.advance(5 * time.Second)
	w.b1.Dial("800")
	w.advance(10 * time.Second)
	if !w.a1.TalksTo(w.b1) {
		t.Fatal("alice and bob do not talk")
	}
	names := w.ast.Stored()
	if len(names) != 2 {
		t.Fatalf("names stored %v", names)
	}
	w.a1.HangUp()
	w.advance(5 * time.Second)
	if !strings.Contains(w.said(), "conference.person_left") {
		t.Fatalf("nobody heard alice leave: %q", w.said())
	}
	if after := w.ast.Stored(); len(after) != len(names) {
		t.Fatalf("a name went when its caller left the room: %v, before %v", after, names)
	}
}
