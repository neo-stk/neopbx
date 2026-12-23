package recording

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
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
			if _, err := os.Stat(filepath.Join(folder, Dir, testServer, r.ID+".wav")); err != nil {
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

// The copy of a recording is named where it is, also once its target points
// at another place: that is what somebody confirms to leave and what the
// audit log keeps (#2824).
func TestACopyIsNamedWhereItIsAfterItsTargetWasMoved(t *testing.T) {
	first, second := t.TempDir(), t.TempDir()
	at := first
	h := newHarness(t, nil, func(s *Settings) { s.ArchiveTargetID, s.ArchiveAfterDays = "4", 30 })
	h.svc.o.Target = func(context.Context, int64) (target.Settings, error) {
		return target.Settings{Kind: target.KindFolder, Path: at}, nil
	}
	ctx := t.Context()
	if _, err := h.db.Exec(ctx, `INSERT INTO backup_targets (id, name, kind, settings, created_at, updated_at) VALUES (4, 'NAS', 'folder', ?, ?, ?)`,
		`{"path":"`+first+`"}`, store.TimeValue(start), store.TimeValue(start)); err != nil {
		t.Fatal(err)
	}
	r := addReady(t, h, "0000000000000211", start.AddDate(0, 0, -50), nil)
	if n, err := h.svc.RunArchive(ctx, nil); n != 1 || err != nil {
		t.Fatalf("archived %d, %v", n, err)
	}
	at = second
	if _, err := h.db.Exec(ctx, `UPDATE backup_targets SET settings = ?`, `{"path":"`+second+`"}`); err != nil {
		t.Fatal(err)
	}
	run := h.svc.NewRemoval()
	var left *Copy
	run.Deleted = func(_ *store.Tx, _ Row, c *Copy) error { left = c; return nil }
	want := Copy{TargetID: "4", Target: "NAS", Place: first, File: "recordings/" + testServer + "/" + r.ID + ".wav"}
	if c, err := h.svc.CopyOf(ctx, r.ID); err != nil || c != want {
		t.Errorf("the copy is %+v, %v, want %+v", c, err, want)
	}
	for _, other := range []string{"NAS/" + want.File, second + "/" + want.File} {
		run.LeaveCopy = other
		if err := run.Remove(ctx, r); !errors.Is(err, ErrArchiveCopy) || left != nil {
			t.Errorf("with the answer to %s: %v, left %+v", other, err, left)
		}
	}
	run.LeaveCopy = first + "/" + want.File
	if err := run.Remove(ctx, r); err != nil || left == nil || *left != want {
		t.Errorf("leave it: %v, left %+v", err, left)
	}
	// Without a word on where the copies were found, it is where the target points
	if _, err := h.db.Exec(ctx, `DELETE FROM server_config WHERE key LIKE 'backup_target.%'`); err != nil {
		t.Fatal(err)
	}
	other := addReady(t, h, "0000000000000212", start.AddDate(0, 0, -50), nil)
	if _, err := h.db.Exec(ctx, `UPDATE recordings SET archive_target_id = 4, archive_name = ? WHERE id = ?`, other.ID+".wav", other.ID); err != nil {
		t.Fatal(err)
	}
	if c, err := h.svc.CopyOf(ctx, other.ID); err != nil || c.Place != second {
		t.Errorf("the copy is %+v, %v, want it in %s", c, err, second)
	}
}

// Recordings that cannot be archived while others go through are kept for
// Admin home, with the oldest one's age and why, until they go through or
// the archive is off (#2834).
func TestRecordingsThatCannotBeArchivedAreCounted(t *testing.T) {
	folder := t.TempDir()
	h := newHarness(t, nil, func(s *Settings) { s.ArchiveTargetID, s.ArchiveAfterDays = "4", 30 })
	h.svc.o.Target = func(context.Context, int64) (target.Settings, error) {
		return target.Settings{Kind: target.KindFolder, Path: folder}, nil
	}
	ctx := t.Context()
	if err := h.db.InTx(ctx, func(tx *store.Tx) error { return SaveSettings(ctx, tx, h.svc.settings(), start) }); err != nil {
		t.Fatal(err)
	}
	check := func(what string, archived, count int, oldest time.Time, why string) {
		t.Helper()
		if n, err := h.svc.RunArchive(ctx, nil); n != archived || err != nil {
			t.Errorf("%s: archived %d, %v, want %d", what, n, err, archived)
		}
		got, err := ReadNotArchived(ctx, h.db)
		if err != nil || got.Count != count || !got.OldestAt.Equal(oldest) || !strings.Contains(got.Error, why) || (why == "") != (got.Error == "") {
			t.Errorf("%s: %+v, %v, want %d from %s for %q", what, got, err, count, oldest, why)
		}
	}
	addReady(t, h, "0000000000000221", start.AddDate(0, 0, -90), nil)
	if n, err := h.svc.RunRetention(ctx, nil); n != 0 || err != nil {
		t.Fatalf("the retention deleted %d, %v", n, err)
	}
	check("one that works", 1, 0, time.Time{}, "")
	// Folders with something in them stand where the copies go
	for i, id := range []string{"0000000000000222", "0000000000000223"} {
		addReady(t, h, id, start.AddDate(0, 0, -80+i), nil)
		if err := os.MkdirAll(filepath.Join(folder, Dir, testServer, id+".wav", "x"), 0o750); err != nil {
			t.Fatal(err)
		}
	}
	lost := addReady(t, h, "0000000000000224", start.AddDate(0, 0, -70), nil)
	if err := os.Remove(filepath.Join(h.media, lost.File)); err != nil {
		t.Fatal(err)
	}
	addReady(t, h, "0000000000000225", start.AddDate(0, 0, -60), nil)
	check("three that do not", 1, 3, start.AddDate(0, 0, -80), "0000000000000222")
	for _, id := range []string{"0000000000000222", "0000000000000223"} {
		if err := os.RemoveAll(filepath.Join(folder, Dir, testServer, id+".wav")); err != nil {
			t.Fatal(err)
		}
	}
	check("one that is lost", 2, 1, start.AddDate(0, 0, -70), "missing on the server")
	set := h.svc.settings()
	set.ArchiveTargetID = ""
	if err := h.db.InTx(ctx, func(tx *store.Tx) error { return SaveSettings(ctx, tx, set, start) }); err != nil {
		t.Fatal(err)
	}
	if got, err := ReadNotArchived(ctx, h.db); err != nil || got.Count != 0 {
		t.Errorf("with the archive off: %+v, %v", got, err)
	}
}

// A drive that does not answer is away too: here a file is in the place of the
// folder, so that looking for a recording fails instead of finding none.
func TestADriveThatDoesNotAnswerIsAway(t *testing.T) {
	h := newHarness(t, nil, func(*Settings) {})
	ctx := t.Context()
	r := addReady(t, h, "0000000000000231", start.AddDate(0, 0, -50), nil)
	if _, err := h.svc.RunRetention(ctx, nil); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(h.svc.Dir(), h.svc.Dir()+"-off"); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(h.svc.Dir(), nil, 0o640); err != nil {
		t.Fatal(err)
	}
	if err := h.svc.Remove(ctx, r); !errors.Is(err, ErrFilesAway) {
		t.Errorf("deleted by hand: %v", err)
	}
}

// What an earlier try left on another target goes only while the recording is
// on the server: with its drive away it may be the last of it.
func TestAnEarlierCopyStaysWhileTheRecordingIsAway(t *testing.T) {
	paths := map[int64]string{4: t.TempDir(), 5: t.TempDir()}
	h := newHarness(t, nil, func(s *Settings) { s.ArchiveTargetID, s.ArchiveAfterDays = "4", 30 })
	h.svc.o.Target = func(_ context.Context, id int64) (target.Settings, error) {
		return target.Settings{Kind: target.KindFolder, Path: paths[id]}, nil
	}
	ctx := t.Context()
	for id := range paths {
		if _, err := h.db.Exec(ctx, `INSERT INTO backup_targets (id, name, kind, settings, created_at, updated_at) VALUES (?, ?, 'folder', '{}', ?, ?)`,
			id, idText(id), store.TimeValue(start), store.TimeValue(start)); err != nil {
			t.Fatal(err)
		}
	}
	r := addReady(t, h, "0000000000000241", start.AddDate(0, 0, -50), nil)
	if n, err := h.svc.RunArchive(ctx, nil); n != 1 || err != nil {
		t.Fatalf("archived %d, %v", n, err)
	}
	// Nobody saw the end of that copy
	if _, err := h.db.Exec(ctx, `UPDATE recordings SET location = ?, archived_at = NULL`, LocationLocal); err != nil {
		t.Fatal(err)
	}
	if _, err := h.svc.RunRetention(ctx, nil); err != nil {
		t.Fatal(err)
	}
	set := h.svc.settings()
	set.ArchiveTargetID = "5"
	h.svc.settingsV.Store(&set)
	drive := h.svc.Dir()
	if err := os.Rename(drive, drive+"-off"); err != nil {
		t.Fatal(err)
	}
	earlier := filepath.Join(paths[4], Dir, testServer, r.ID+".wav")
	if n, err := h.svc.RunArchive(ctx, nil); n != 0 || err != nil {
		t.Errorf("with the drive away: archived %d, %v", n, err)
	}
	if _, err := os.Stat(earlier); err != nil {
		t.Errorf("the earlier copy went: %v", err)
	}
	if err := os.Rename(drive+"-off", drive); err != nil {
		t.Fatal(err)
	}
	if n, err := h.svc.RunArchive(ctx, nil); n != 1 || err != nil {
		t.Errorf("once it is back: archived %d, %v", n, err)
	}
	if _, err := os.Stat(earlier); !os.IsNotExist(err) {
		t.Errorf("the earlier copy stays: %v", err)
	}
}
