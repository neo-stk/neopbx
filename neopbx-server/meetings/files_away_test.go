package meetings

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/backup/copies"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// While the drive with the meeting recordings is away none goes: not for its
// age, not by a person and not with its meeting. All of it works once the
// drive is back (#2862).
func TestNoMeetingRecordingGoesWhileItsDriveIsAway(t *testing.T) {
	w := newWorld(t)
	anna := w.person("anna", w.department("Sales"), "user")
	drive := w.svc.RecordingsDir()
	add := func(m *Meeting, days int) *Recording {
		at := w.now.AddDate(0, 0, -days)
		id, err := w.db.Insert(w.ctx, `INSERT INTO meeting_recordings (meeting_id, department_id, session, state, started_by, started_at) VALUES (?, ?, 1, 'done', 'Anna', ?)`,
			m.id, m.department, store.TimeValue(at))
		if err != nil {
			t.Fatal(err)
		}
		file := recordingFile(m.id, id, at)
		if _, err := w.db.Exec(w.ctx, `UPDATE meeting_recordings SET file = ? WHERE id = ?`, file, id); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(drive, file), []byte("mp4"), 0o600); err != nil {
			t.Fatal(err)
		}
		r, err := GetRecording(w.ctx, w.db, id)
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	weekly, daily := w.instant(anna, Input{}), w.instant(anna, Input{})
	byHand, withMeeting, last := add(weekly, 3), add(daily, 2), add(weekly, 1)
	if n, err := w.svc.ExpireRecordings(w.ctx); n != 0 || err != nil { // marks the folder
		t.Fatalf("%d, %v", n, err)
	}
	if err := os.Rename(drive, drive+"-off"); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(drive, 0o750); err != nil {
		t.Fatal(err)
	}
	w.now = w.now.Add(time.Duration(DefaultRetentionDays+1) * 24 * time.Hour)
	if away, err := w.svc.FilesAway(w.ctx); !away || err != nil {
		t.Errorf("away %v, %v", away, err)
	}
	if n, err := w.svc.ExpireRecordings(w.ctx); n != 0 || err != nil {
		t.Errorf("expired %d, %v", n, err)
	}
	if err := w.svc.DeleteRecording(w.ctx, byHand, actor(anna)); !errors.Is(err, ErrFilesAway) {
		t.Errorf("by hand: %v", err)
	}
	if err := w.svc.Delete(w.ctx, anna, actor(anna), daily.id); !errors.Is(err, ErrFilesAway) {
		t.Errorf("with its meeting: %v", err)
	}
	for _, r := range []*Recording{byHand, withMeeting, last} {
		if _, err := GetRecording(w.ctx, w.db, r.id); err != nil {
			t.Errorf("%d: %v", r.id, err)
		}
	}

	if err := os.Remove(drive); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(drive+"-off", drive); err != nil {
		t.Fatal(err)
	}
	if away, err := w.svc.FilesAway(w.ctx); away || err != nil {
		t.Errorf("away once the drive is back: %v, %v", away, err)
	}
	// It goes again right after the run looked
	restore := w.db.SetQueryHook(func(_ context.Context, query string) {
		if strings.HasPrefix(query, "SELECT id, file FROM meeting_recordings WHERE state IN") {
			_ = os.Rename(drive, drive+"-off")
			_ = os.Mkdir(drive, 0o750)
		}
	})
	n, err := w.svc.ExpireRecordings(w.ctx)
	restore()
	if n != 0 || err != nil {
		t.Errorf("expired %d after the drive went during the run, %v", n, err)
	}
	if err := errors.Join(os.Remove(drive), os.Rename(drive+"-off", drive)); err != nil {
		t.Fatal(err)
	}
	if err := w.svc.DeleteRecording(w.ctx, byHand, actor(anna)); err != nil {
		t.Error(err)
	}
	if err := w.svc.Delete(w.ctx, anna, actor(anna), daily.id); err != nil {
		t.Error(err)
	}
	if n, err := w.svc.ExpireRecordings(w.ctx); n != 1 || err != nil {
		t.Errorf("expired %d, %v", n, err)
	}
	if left, _ := os.ReadDir(drive); len(left) != 1 || left[0].Name() != copies.Marker {
		t.Errorf("files that stay: %v", left)
	}
}
