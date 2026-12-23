package recording

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/backup/copies"
	"github.com/neodeskapp/neopbx/neopbx-server/backup/target"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// While the drive with the recordings is away none goes for its age and none
// somebody deletes, also when a new recording made the folder again on the
// empty mount point: their files would come back with the drive and nothing
// would name them (#2792). Both go once it is back.
func TestNoRecordingGoesWhileTheDriveWithTheRecordingsIsAway(t *testing.T) {
	folder := t.TempDir()
	h := newHarness(t, nil, func(s *Settings) { s.ArchiveTargetID, s.ArchiveAfterDays = "4", 30 })
	h.svc.o.Target = func(context.Context, int64) (target.Settings, error) {
		return target.Settings{Kind: target.KindFolder, Path: folder}, nil
	}
	ctx := t.Context()
	if _, err := h.db.Exec(ctx, `INSERT INTO backup_targets (id, name, kind, settings, created_at, updated_at) VALUES (4, 'Archive', 'folder', '{}', ?, ?)`,
		store.TimeValue(start), store.TimeValue(start)); err != nil {
		t.Fatal(err)
	}
	past := start.Add(-time.Hour)
	expired := addReady(t, h, "0000000000000201", start.AddDate(0, 0, -100), &past)
	deleted := addReady(t, h, "0000000000000202", start.AddDate(0, 0, -50), nil)
	kept := addReady(t, h, "0000000000000203", start.AddDate(0, 0, -40), nil)
	if n, err := h.svc.RunArchive(ctx, nil); n != 3 || err != nil {
		t.Fatalf("archived %d, %v", n, err)
	}
	drive := h.svc.Dir()
	away := func(what string, want bool) {
		t.Helper()
		if is, err := h.svc.FilesAway(ctx); is != want || err != nil {
			t.Errorf("%s: away %v, %v, want %v", what, is, err, want)
		}
	}
	away("at first", false)
	if err := os.Rename(drive, drive+"-off"); err != nil {
		t.Fatal(err)
	}
	none := func(what string) {
		t.Helper()
		away(what, true)
		if n, err := h.svc.RunRetention(ctx, nil); n != 0 || err != nil {
			t.Errorf("%s: the retention deleted %d, %v", what, n, err)
		}
		if err := h.svc.Remove(ctx, deleted); !errors.Is(err, ErrFilesAway) {
			t.Errorf("%s: deleted by hand: %v", what, err)
		}
		for _, r := range []Row{expired, deleted, kept} {
			if _, err := Get(ctx, h.db, r.ID); err != nil {
				t.Errorf("%s: %s: %v", what, r.ID, err)
			}
			if _, err := os.Stat(filepath.Join(folder, Dir, r.ID+".wav")); err != nil {
				t.Errorf("%s: the copy of %s: %v", what, r.ID, err)
			}
		}
	}
	none("the folder is missing")
	addReady(t, h, "0000000000000204", start, nil)
	none("on the empty mount point")
	if r, err := Get(ctx, h.db, deleted.ID); err != nil || r.DeleteFailedAt == nil {
		t.Errorf("the one deleted by hand does not say that it waits: %+v, %v", r, err)
	}
	if r, err := Get(ctx, h.db, expired.ID); err != nil || r.DeleteFailedAt != nil {
		t.Errorf("the expired one counts as a deletion that failed: %+v, %v", r, err)
	}
	if err := os.RemoveAll(drive); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(drive+"-off", drive); err != nil {
		t.Fatal(err)
	}
	away("the drive is back", false)
	if n, err := h.svc.RunRetention(ctx, nil); n != 2 || err != nil {
		t.Errorf("once it is back the retention deleted %d, %v", n, err)
	}
	for _, r := range []Row{expired, deleted} {
		if _, err := Get(ctx, h.db, r.ID); !errors.Is(err, ErrRecordingNotFound) {
			t.Errorf("%s stays: %v", r.ID, err)
		}
		if _, err := os.Stat(filepath.Join(h.media, r.File)); !os.IsNotExist(err) {
			t.Errorf("the file of %s stays: %v", r.ID, err)
		}
	}
	// The marker says it from now on, also for a folder without the files
	if _, err := os.Stat(filepath.Join(drive, copies.Marker)); err != nil {
		t.Errorf("the folder has no marker: %v", err)
	}
	if err := os.Remove(filepath.Join(h.media, kept.File)); err != nil {
		t.Fatal(err)
	}
	if err := h.svc.Remove(ctx, kept); err != nil {
		t.Errorf("one whose file is gone while the folder is there: %v", err)
	}
}
