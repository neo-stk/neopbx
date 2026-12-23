package meetings

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// A meeting recording that ends while its drive is away can be played
// meanwhile and is on the drive once that is back. On a full disk none starts
// meanwhile (#2888).
func TestAMeetingRecordingThatEndsWhileItsDriveIsAwayMovesThereOnceItIsBack(t *testing.T) {
	w := newWorld(t)
	w.svc.dataDir = t.TempDir()
	anna := w.person("anna", w.department("Sales"), "user")
	m := w.instant(anna, Input{})
	w.join(m, "Anna", &anna, "")
	m, _ = Get(w.ctx, w.db, m.id)
	drive := w.svc.RecordingsDir()
	record := func() *Recording {
		t.Helper()
		r, err := w.svc.StartRecording(w.ctx, m, actor(anna), "Anna")
		if err != nil {
			t.Fatal(err)
		}
		// The egress writes the file by itself, wherever the drive is
		if err := os.WriteFile(filepath.Join(drive, r.file), []byte("mp4 of a meeting"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := w.svc.HandleEvent(w.ctx, &Event{Event: "egress_ended", EgressInfo: &EgressInfo{EgressID: r.egressID, Status: "EGRESS_COMPLETE",
			FileResults: []struct {
				Filename string      `json:"filename"`
				Size     json.Number `json:"size"`
				Duration json.Number `json:"duration"`
			}{{Filename: r.file, Size: "16", Duration: "1000000000"}}}}); err != nil {
			t.Fatal(err)
		}
		got, err := GetRecording(w.ctx, w.db, r.id)
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	plays := func(r *Recording, folder, when string) {
		t.Helper()
		path, err := w.svc.RecordingPath(r)
		if err != nil {
			t.Fatalf("%s: %v", when, err)
		}
		if b, err := os.ReadFile(path); err != nil || len(b) != 16 || filepath.Dir(path) != folder {
			t.Errorf("%s: %d bytes in %s, %v", when, len(b), path, err)
		}
	}
	keep := func(want int, when string) {
		t.Helper()
		if n, err := w.svc.KeepWaiting(w.ctx); n != want || err != nil {
			t.Errorf("%s: moved %d, %v, want %d", when, n, err, want)
		}
	}
	first := record()
	if _, err := w.svc.ExpireRecordings(w.ctx); err != nil { // marks the folder
		t.Fatal(err)
	}
	keep(0, "with the drive there")

	if err := errors.Join(os.Rename(drive, drive+"-off"), os.Mkdir(drive, 0o750)); err != nil {
		t.Fatal(err)
	}
	w.now = w.now.Add(time.Minute)
	kept := record()
	w.now = w.now.Add(time.Minute)
	deleted := record()
	select {
	case <-w.svc.WaitingKicked():
	default:
		t.Error("nothing looks after a recording that just ended")
	}
	keep(2, "while the drive is away")
	keep(0, "again")
	if below, _ := os.ReadDir(drive); len(below) != 0 {
		t.Errorf("left below the mount point: %v", below)
	}
	wait := filepath.Join(w.svc.dataDir, WaitingDir)
	plays(kept, wait, "while the drive is away")
	if n, why, err := w.svc.Waiting(w.ctx); n != 2 || why != "" || err != nil {
		t.Errorf("%d wait, %q, %v", n, why, err)
	}
	w.svc.diskFull = func(context.Context, int64) bool { return true }
	if _, err := w.svc.StartRecording(w.ctx, m, actor(anna), "Anna"); !errors.Is(err, ErrNoRoom) {
		t.Errorf("one starts on a full disk: %v", err)
	}
	w.svc.diskFull = nil
	if err := w.svc.DeleteRecording(w.ctx, deleted, actor(anna)); err != nil {
		t.Errorf("one that waits is not deleted: %v", err)
	}

	if err := errors.Join(os.Remove(drive), os.Rename(drive+"-off", drive)); err != nil {
		t.Fatal(err)
	}
	keep(1, "once it is back")
	plays(kept, drive, "on the drive")
	plays(first, drive, "from before")
	keep(0, "afterwards")
	if _, err := os.Stat(wait); !os.IsNotExist(err) {
		t.Errorf("the folder stays: %v", err)
	}
}
