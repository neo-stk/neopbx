package voicemail

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
	"github.com/neodeskapp/neopbx/neopbx-server/backup/copies"
)

// While the drive with the greetings is away, one that is uploaded is refused
// and one spoken on the phone waits: it opens in the console, callers hear the
// standard greeting, and it is on the drive and plays once that is back
// (#2917).
func TestAGreetingSpokenWhileItsDriveIsAwayMovesThereOnceItIsBack(t *testing.T) {
	h := newHarness(t)
	h.svc.o.DataDir = t.TempDir()
	_, caller := h.extension("201", "Alice Example", "a1", fake.Behaviour{})
	bob, _ := h.extension("202", "Bob Example", "b1", fake.Behaviour{})
	box := h.box(bob)
	record := func(kind string) Greeting {
		t.Helper()
		if err := h.svc.saveGreetingRecording(h.ctx, box, kind, "r1", 0); err != nil {
			t.Fatal(err)
		}
		g, err := GetGreeting(h.ctx, h.db, box.ID, kind)
		if err != nil {
			t.Fatal(err)
		}
		return g
	}
	first := record(GreetingName)
	record(GreetingName) // marks the folder
	drive := filepath.Join(h.media, GreetingsFolder)
	if _, err := os.Stat(filepath.Join(drive, copies.Marker)); err != nil {
		t.Fatalf("the folder has no marker: %v", err)
	}
	if err := errors.Join(os.Rename(drive, drive+"-off"), os.Mkdir(drive, 0o750)); err != nil {
		t.Fatal(err)
	}
	if _, err := h.svc.WriteGreetingFiles(h.ctx, convertTone(t), toneWAV(time.Second)); !errors.Is(err, ErrGreetingsAway) {
		t.Errorf("an uploaded one is taken: %v", err)
	}
	spoken := record(GreetingUnavailable)
	replaced := record(GreetingBusy)
	record(GreetingBusy)
	if below, _ := os.ReadDir(drive); len(below) != 0 {
		t.Errorf("below the mount point are %v", below)
	}
	if h.fileExists(replaced.folder) {
		t.Error("one that was replaced stays")
	}
	opens := func(when, below string) Greeting {
		t.Helper()
		g, err := GetGreeting(h.ctx, h.db, box.ID, GreetingUnavailable)
		if err != nil {
			t.Fatal(err)
		}
		path, err := h.svc.GreetingFile(g, false)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat(path); err != nil || filepath.Dir(filepath.Dir(path)) != below {
			t.Errorf("%s: it is %s, %v, want it in %s", when, path, err, below)
		}
		return g
	}
	opens("while the drive is away", filepath.Join(h.svc.o.DataDir, GreetingsWaitingDir))
	if n, why, err := h.svc.Waiting(h.ctx); n != 2 || why != "" || err != nil {
		t.Errorf("%d wait, %q, %v", n, why, err)
	}
	h.refresh()
	caller.Dial("*4202")
	h.advance(500 * time.Millisecond)
	if !h.played("voicemail/greeting_extension") || h.played(spoken.folder+"/sound") {
		t.Errorf("callers do not hear the standard greeting: %v", h.ast.Actions())
	}
	caller.HangUp()
	h.advance(time.Second)
	if err := h.svc.bringGreetingsBack(h.ctx); err != nil {
		t.Fatal(err)
	}
	opens("after a look at the drive", filepath.Join(h.svc.o.DataDir, GreetingsWaitingDir))

	if err := errors.Join(os.Remove(drive), os.Rename(drive+"-off", drive)); err != nil {
		t.Fatal(err)
	}
	if err := h.svc.bringGreetingsBack(h.ctx); err != nil {
		t.Fatal(err)
	}
	moved := opens("once it is back", drive)
	if n, _, err := h.svc.Waiting(h.ctx); n != 0 || err != nil {
		t.Errorf("%d still wait, %v", n, err)
	}
	h.refresh()
	caller.Dial("*4202")
	h.advance(500 * time.Millisecond)
	if !h.played(moved.folder + "/sound") {
		t.Errorf("callers do not hear it: %v", h.ast.Actions())
	}
	if err := h.svc.cleanGreetings(h.ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(h.svc.o.DataDir, GreetingsWaitingDir)); !os.IsNotExist(err) {
		t.Errorf("the empty folder stays: %v", err)
	}
	_ = first
}
