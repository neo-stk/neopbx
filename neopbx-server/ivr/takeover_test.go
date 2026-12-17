package ivr

import (
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/engine"
)

// A caller who hears a menu's greeting at a restart hears it again from
// its start and chooses as before; the call log keeps one menu stretch
// (#2016).
func TestACallerInAMenuStaysInItAcrossARestart(t *testing.T) {
	h := newHarness(t, mainMenu())
	h.alice.Dial("500")
	h.settle()
	h.advance(time.Second)
	h.restart()
	if got := h.plays(); len(got) != 2 || got[1] != "1550+1700" {
		t.Fatalf("the greeting does not start again after the restart: %v", got)
	}
	h.advance(time.Second)
	h.alice.SendDTMF("1")
	h.settle()
	if !h.bob.Ringing() {
		t.Fatalf("bob does not ring after 1: %v", h.ast.Leftovers())
	}
	h.bob.Answer()
	h.settle()
	h.alice.HangUp()
	h.settle()
	segs := ivrSegments(h.record("c1"))
	if len(segs) != 1 || segs[0].Result != ResultKey || segs[0].Detail != "1" {
		t.Errorf("menu segments %+v", segs)
	}
	h.clean()
}

// A caller who waited for a key at a restart waits on, the menu keeps how
// often nothing came, and the menu's timeout still applies (#2016).
func TestACallerWaitingInAMenuKeepsTheirTriesAcrossARestart(t *testing.T) {
	m := mainMenu()
	m.Repeats = 1
	m.TimeoutDestination = toExt("bob")
	h := newHarness(t, m)
	h.alice.Dial("500")
	h.settle()
	// The greeting (two prompts, 4 s), the wait (5 s), the greeting
	// again, then the wait at the restart
	h.advance(14 * time.Second)
	plays := len(h.plays())
	h.advance(time.Second)
	h.restart()
	if got := h.plays(); len(got) != plays {
		t.Fatalf("a waiting caller hears the greeting again: %v", got)
	}
	h.advance(6 * time.Second)
	if !h.bob.Ringing() {
		t.Fatalf("the menu's timeout did not send the caller on: %v", h.ast.Leftovers())
	}
	h.alice.HangUp()
	h.settle()
	h.clean()
}

// A caller who hears that their key was wrong when the server restarts
// hears the greeting again after it and chooses as before (#2016).
func TestACallerWhoPressedAWrongKeyStaysInTheMenuAcrossARestart(t *testing.T) {
	h := newHarness(t, mainMenu())
	h.alice.Dial("500")
	h.advance(time.Second)
	h.alice.SendDTMF("5")
	h.settle()
	if got := h.plays(); got[len(got)-1] != "1900" {
		t.Fatalf("the wrong key is not told: %v", got)
	}
	h.restart()
	if got := h.plays(); got[len(got)-1] != "1550+1700" {
		t.Fatalf("the greeting does not play again after the restart: %v", got)
	}
	h.advance(time.Second)
	h.alice.SendDTMF("1")
	h.settle()
	if !h.bob.Ringing() {
		t.Fatalf("bob does not ring after 1: %v", h.ast.Leftovers())
	}
	h.alice.HangUp()
	h.settle()
	h.clean()
}

// The wrong keys count on across a restart: a caller at the last try goes
// where too many wrong keys send them, not to a fresh set of tries
// (#2016).
func TestTheWrongKeysCountOnAcrossARestart(t *testing.T) {
	m := mainMenu()
	m.MaxInvalid = 2
	m.InvalidDestination = toExt("bob")
	h := newHarness(t, m)
	h.alice.Dial("500")
	h.advance(time.Second)
	h.alice.SendDTMF("5")
	h.advance(3 * time.Second) // the notice, then the greeting again
	h.restart()
	h.advance(time.Second)
	h.alice.SendDTMF("5")
	h.settle()
	if !h.bob.Ringing() {
		t.Fatalf("the second wrong key did not send the caller on: %v", h.plays())
	}
	h.alice.HangUp()
	h.settle()
	h.clean()
}

// Menus that cannot be read when the new engine connects make the
// takeover wait and try again, so the caller is not hung up (#2016).
func TestACallerInAMenuWaitsForMenusThatCannotBeRead(t *testing.T) {
	h := newHarness(t, mainMenu())
	h.alice.Dial("500")
	h.advance(time.Second)
	h.down.Store(true)
	h.restart()
	h.advance(6 * time.Second)
	if h.alice.Calls() != 1 {
		t.Fatalf("the caller was hung up while the menus could not be read: %v", h.ast.Leftovers())
	}
	h.down.Store(false)
	h.advance(3 * time.Second)
	h.alice.SendDTMF("1")
	h.settle()
	if !h.bob.Ringing() {
		t.Fatalf("bob does not ring after 1: %v", h.ast.Leftovers())
	}
	h.alice.HangUp()
	h.settle()
	h.clean()
}

// The snapshot does not grow with the keys a caller presses: what was
// entered before is not kept (#2016).
func TestTheMenuSnapshotDoesNotGrowWithTheKeys(t *testing.T) {
	m := mainMenu()
	m.Options = append(m.Options, Option{Key: "*", Action: ActionRepeat})
	h := newHarness(t, m)
	h.alice.Dial("500")
	h.advance(time.Second)
	size := func() int {
		n := 0
		for _, v := range h.ast.Globals(engine.SnapshotVar("")) {
			n = max(n, len(v))
		}
		return n
	}
	h.alice.SendDTMF("*")
	h.advance(time.Second)
	first := size()
	for range 30 {
		h.alice.SendDTMF("*")
		h.advance(time.Second)
	}
	if n := size(); first == 0 || n > first+20 {
		t.Fatalf("the snapshot grew from %d to %d bytes", first, n)
	}
	h.alice.HangUp()
	h.settle()
	h.clean()
}
