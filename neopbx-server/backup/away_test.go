package backup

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
	"github.com/neodeskapp/neopbx/neopbx-server/backup/target/targettest"
	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/signinproof"
	"github.com/neodeskapp/neopbx/neopbx-server/internal/clock"
	"github.com/neodeskapp/neopbx/neopbx-server/serverzone"
)

// awayWorld is a server whose daily schedule keeps two backups and copies
// them to a target whose folder is drive.
type awayWorld struct {
	*testing.T
	in    *install
	s     *Service
	clock *clock.Manual
	row   TargetRow
	drive string
	n     *notes
}

func eachAwayWorld(t *testing.T, test func(w *awayWorld)) {
	defer serverzone.Swap(time.UTC)()
	for _, kind := range []string{target.KindFolder, target.KindSFTP} {
		t.Run(kind, func(t *testing.T) {
			root := t.TempDir()
			w := &awayWorld{T: t, in: newInstall(t, "sqlite"), clock: clock.NewManual(time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC)),
				drive: filepath.Join(root, "drive"), n: &notes{}}
			w.s = newService(t, w.in, w.clock, w.n)
			set := target.Settings{Kind: kind, Path: w.drive}
			if kind == target.KindSFTP {
				set = targettest.SFTP(t, root)
				set.Folder = "drive"
			}
			var err error
			if w.row, err = w.s.CreateTarget(t.Context(), "NAS", true, set); err != nil {
				t.Fatal(err)
			}
			if _, err := w.s.SetSchedule(t.Context(), Schedule{Enabled: true, Frequency: Daily, Time: "02:30", KeepCount: 2, TargetIDs: []int64{w.row.ID}}, nil); err != nil {
				t.Fatal(err)
			}
			w.s.Start(t.Context())
			test(w)
		})
	}
}

func (w *awayWorld) move(from, to string) {
	w.Helper()
	if err := os.Rename(from, to); err != nil {
		w.Fatal(err)
	}
}

// check counts the backups on the server and in the folder of the target,
// and whether Admin home names the target.
func (w *awayWorld) check(what string, local, copied int, away bool) {
	w.Helper()
	list, err := List(w.in.cfg().BackupDir)
	if err != nil {
		w.Fatal(err)
	}
	there, _ := filepath.Glob(filepath.Join(w.drive, "neopbx-*.tar"))
	places, err := copies.AwayPlaces(w.Context(), w.in.env.Store)
	if err != nil {
		w.Fatal(err)
	}
	if len(list) != local || len(there) != copied || (len(places) == 1) != away {
		w.Errorf("%s: %d backups on the server, %d on the target, away %+v; want %d, %d, %v", what, len(list), len(there), places, local, copied, away)
	}
	if away && len(places) == 1 && (places[0].Feature != copies.Backups || places[0].Place != w.row.Settings.Place() || places[0].Folder != "") {
		w.Errorf("%s: away is %+v", what, places[0])
	}
	_, last, _ := w.s.Status()
	row, err := w.s.Target(w.Context(), w.row.ID)
	if err != nil {
		w.Fatal(err)
	}
	if ok := len(last.Uploads) == 1 && last.Uploads[0].OK; ok == away || strings.Contains(row.LastError, copies.ErrAway.Error()) != away {
		w.Errorf("%s: the copy counts as done: %v, %+v, the target says %q", what, ok, last.Uploads, row.LastError)
	}
}

const awayDay = 24 * time.Hour

// While the drive of a target is away no backup counts as copied and none is
// written to the empty mount point, and the server keeps its own past their
// time: the copy of the ones that expire would only be on the target (#2823).
func TestABackupIsNoCopyWhileTheDriveOfItsTargetIsAway(t *testing.T) {
	eachAwayWorld(t, func(w *awayWorld) {
		w.clock.Advance(3 * awayDay)
		w.check("at first", 2, 2, false)
		w.move(w.drive, w.drive+"-off")
		w.clock.Advance(awayDay)
		w.check("the folder is missing", 3, 0, true)
		if err := os.Mkdir(w.drive, 0o700); err != nil {
			w.Fatal(err)
		}
		w.clock.Advance(3 * awayDay)
		w.check("on the empty mount point", 6, 0, true)
		if len(w.n.ops) != 4 {
			w.Errorf("%d failures were notified, want 4", len(w.n.ops))
		}
		if err := os.Remove(w.drive); err != nil {
			w.Fatal(err)
		}
		w.move(w.drive+"-off", w.drive)
		w.clock.Advance(time.Hour)
		if p, err := copies.AwayPlaces(w.Context(), w.in.env.Store); err != nil || len(p) != 0 {
			w.Errorf("an hour after the drive is back away are %+v, %v", p, err)
		}
		w.clock.Advance(awayDay - time.Hour)
		w.check("the drive is back", 2, 2, false)
	})
}

// A target from before the server kept what it holds: one that took backups
// and has none is away too.
func TestATargetFromBeforeTheMarkerIsAwayWithoutItsBackups(t *testing.T) {
	eachAwayWorld(t, func(w *awayWorld) {
		w.clock.Advance(2 * awayDay)
		w.check("at first", 2, 2, false)
		forget := func() {
			w.Helper()
			if err := os.Remove(filepath.Join(w.drive, copies.Marker)); err != nil {
				w.Fatal(err)
			}
			if _, err := w.in.env.Store.Exec(w.Context(), `DELETE FROM server_config WHERE key LIKE 'backup_target.%'`); err != nil {
				w.Fatal(err)
			}
		}
		forget()
		w.move(w.drive, w.drive+"-off")
		w.clock.Advance(awayDay)
		w.check("away", 3, 0, true)
		w.move(w.drive+"-off", w.drive)
		w.clock.Advance(awayDay)
		w.check("back", 2, 2, false)
		// One that is there goes on
		forget()
		w.clock.Advance(awayDay)
		w.check("still there", 2, 2, false)
	})
}

// A target that was pointed at another place on purpose takes the next backup
// there: each one is whole, and none is looked for that was left behind.
func TestABackupGoesToTheNewPlaceOfItsTarget(t *testing.T) {
	eachAwayWorld(t, func(w *awayWorld) {
		w.clock.Advance(3 * awayDay)
		next := w.row.Settings
		if next.Kind == target.KindFolder {
			next.Path += "2"
		} else {
			next.Folder += "2"
		}
		var err error
		if w.row, err = w.s.UpdateTarget(w.Context(), signinproof.ForTest(), w.row.ID, "NAS", true, next); err != nil {
			w.Fatal(err)
		}
		w.drive += "2"
		w.clock.Advance(awayDay)
		w.check("the new place", 2, 1, false)
		w.move(w.drive, w.drive+"-off")
		w.clock.Advance(awayDay)
		w.check("the new place is away", 3, 0, true)
	})
}

// A backup made by hand is no copy either.
func TestABackupMadeByHandIsNoCopyWhileTheDriveIsAway(t *testing.T) {
	eachAwayWorld(t, func(w *awayWorld) {
		w.clock.Advance(2 * awayDay)
		w.move(w.drive, w.drive+"-off")
		op, err := w.s.begin("backup", "manual", auditlog.Actor{})
		if err != nil {
			w.Fatal(err)
		}
		w.s.finish(context.Background(), op, w.s.runBackup(w.Context(), op, CreateOptions{Kind: KindManual}, []int64{w.row.ID}, 0, 0))
		w.check("by hand", 3, 0, true)
	})
}

// While a target is away no old backup goes, so one that would fill the disk
// is not made either: the database may be on that disk. Those that are there
// stay, and a full disk stops nothing while all targets are there.
func TestNoBackupFillsTheDiskWhileATargetIsAway(t *testing.T) {
	eachAwayWorld(t, func(w *awayWorld) {
		full, asked := false, int64(0)
		w.s.full = func(_ context.Context, more int64) bool { asked = more; return full }
		w.clock.Advance(3 * awayDay)
		full = true
		w.clock.Advance(awayDay)
		w.check("full, with the target there", 2, 2, false)
		full = false
		w.move(w.drive, w.drive+"-off")
		w.clock.Advance(2 * awayDay)
		w.check("away", 4, 0, true)
		full = true
		w.clock.Advance(3 * awayDay)
		list, err := List(w.in.cfg().BackupDir)
		if err != nil || len(list) != 4 {
			w.Errorf("on a full disk %d backups are there, %v, want the 4 from before", len(list), err)
		}
		if _, last, _ := w.s.Status(); last.State != "failed" || last.ErrorCode != "backup_no_space" {
			w.Errorf("the run says %+v", last)
		}
		if want := 2 * list[0].SizeBytes; asked != want {
			w.Errorf("asked for room for %d bytes, want %d", asked, want)
		}
		// Back since the last look: the next one is made, and old ones go
		w.clock.Advance(14*time.Hour + 20*time.Minute)
		w.move(w.drive+"-off", w.drive)
		w.clock.Advance(awayDay - 14*time.Hour - 20*time.Minute)
		w.check("the drive is back", 2, 2, false)
	})
}

// Test opens the target as a copy does, so it says that the drive is away, and
// it finds a folder that takes no files.
func TestTheTestOfATargetFindsWhatACopyWould(t *testing.T) {
	eachAwayWorld(t, func(w *awayWorld) {
		test := func(what string, backups int, want func(error) bool) {
			w.Helper()
			list, limits, err := w.s.TestTarget(w.Context(), w.row.ID)
			if len(list) != backups || limits != nil || !want(err) {
				w.Errorf("%s: %d backups, %v, %v", what, len(list), limits, err)
			}
		}
		fine := func(err error) bool { return err == nil }
		test("before the first backup", 0, fine)
		if _, err := os.Stat(w.drive); !os.IsNotExist(err) {
			w.Errorf("the test left the folder it made: %v", err)
		}
		w.clock.Advance(awayDay)
		test("with a backup there", 1, fine)
		if os.Getuid() != 0 {
			if err := os.Chmod(w.drive, 0o500); err != nil {
				w.Fatal(err)
			}
			test("no right to write", 1, func(err error) bool { var e *WriteError; return errors.As(err, &e) })
			if err := os.Chmod(w.drive, 0o700); err != nil {
				w.Fatal(err)
			}
		}
		w.move(w.drive, w.drive+"-off")
		if err := os.Mkdir(w.drive, 0o700); err != nil {
			w.Fatal(err)
		}
		test("the drive is away", 0, func(err error) bool { return errors.Is(err, copies.ErrAway) })
	})
}
