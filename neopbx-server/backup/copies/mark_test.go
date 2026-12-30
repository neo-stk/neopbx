package copies

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/backup/target"
	"github.com/neodeskapp/neopbx/neopbx-server/backup/target/targettest"
	"github.com/neodeskapp/neopbx/neopbx-server/bridges"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
)

const twinID = "00112233aabbccdd"

// twin is one of the servers with the id twinID on the target set. dataDir is
// "" for one on a new machine.
func twin(t *testing.T, set target.Settings, dataDir string) *placeWorld {
	t.Helper()
	db := storetest.Migrated(t)
	if err := store.PutConfig(t.Context(), db, bridges.KeyServerID, twinID, placeNow); err != nil {
		t.Fatal(err)
	}
	w := newPlaceWorld(t, db, set)
	if dataDir != "" {
		w.a.DataDir = dataDir
	}
	return w
}

func (w *placeWorld) marks() Marks {
	return Marks{DB: w.db, DataDir: w.a.DataDir, TargetID: w.id, Settings: w.set, Now: placeNow}
}

// removes checks whether the server removes the copies that have to go.
func (w *placeWorld) removes(when string, want bool) {
	w.Helper()
	err := placeKind.Remove(w.Context(), w.db, w.a, placeNow)
	if left := w.waiting(); want && (err != nil || left != 0) || !want && (!errors.Is(err, ErrOtherServer) || left == 0) {
		w.Errorf("%s: %d copies wait for their removal, %v; want them removed: %v", when, left, err, want)
	}
}

func (w *placeWorld) seesOther(when string, want bool) {
	w.Helper()
	list, err := OtherServers(w.Context(), w.db, w.a.DataDir)
	if at, there := list[w.set.Place()]; err != nil || there != want || want && !at.Equal(placeNow) {
		w.Errorf("%s: sees another server: %v, %v, want %v", when, list, err, want)
	}
}

func copyDir(t *testing.T, from string) string {
	t.Helper()
	to := t.TempDir()
	if err := os.CopyFS(to, os.DirFS(from)); err != nil {
		t.Fatal(err)
	}
	return to
}

func eachKind(t *testing.T, fn func(t *testing.T, set target.Settings)) {
	for name, make := range map[string]func(t *testing.T) target.Settings{
		"folder": func(t *testing.T) target.Settings { return target.Settings{Kind: target.KindFolder, Path: t.TempDir()} },
		"sftp":   func(t *testing.T) target.Settings { return targettest.SFTP(t, t.TempDir()) },
		"ftp":    func(t *testing.T) target.Settings { return targettest.FTP(t, t.TempDir(), target.TLSExplicit).Settings },
		"s3":     func(t *testing.T) target.Settings { return targettest.NewS3(t, "backups").Settings },
	} {
		t.Run(name, func(t *testing.T) { fn(t, make(t)) })
	}
}

// A backup restored on a second machine gives that one the first one's id.
// Neither removes anything on the target from the moment the second one uses
// it, until an admin says which goes on. That one does then, and the other one
// not. A restore on the same machine asks nobody (#2924).
func TestTwoServersWithOneIDRemoveNothingUntilAnAdminSaysWhichGoesOn(t *testing.T) {
	eachKind(t, func(t *testing.T, set target.Settings) {
		first := twin(t, set, "")
		first.mustPut("a.pdf")
		first.removes("alone", true)
		first.mustPut("b.pdf")
		first = twin(t, set, first.a.DataDir)
		first.mustPut("c.pdf")
		first.removes("after a restore on the same machine", true)
		first.seesOther("alone", false)

		second := twin(t, set, "")
		first.mustPut("d.pdf")
		second.mustPut("e.pdf")
		second.seesOther("after its first copy", true)
		second.removes("restored on a second machine", false)
		first.removes("while the second one is there", false)
		first.seesOther("while the second one is there", true)
		second.removes("again", false)
		for _, w := range []*placeWorld{first, second} {
			var n int
			if err := w.db.QueryRow(t.Context(), `SELECT COUNT(*) FROM audit_log WHERE action = 'backup.target_other_server'`).Scan(&n); err != nil || n != 1 {
				t.Errorf("the audit log says it %d times, %v", n, err)
			}
			if err := w.put("f.pdf"); err != nil {
				t.Errorf("a copy does not go there any more: %v", err)
			}
		}

		if err := second.marks().TakeOver(t.Context()); err != nil {
			t.Fatal(err)
		}
		second.seesOther("after the admin's word", false)
		second.removes("after the admin's word", true)
		first.removes("after the word for the second one", false)
		second.mustPut("g.pdf")
		second.removes("later", true)
		if err := first.marks().TakeOver(t.Context()); err != nil {
			t.Fatal(err)
		}
		first.removes("after the word for the first one", true)
		second.mustPut("h.pdf")
		second.removes("after the word for the first one", false)
	})
}

// A copy of the whole disk has the first server's marks too. It is another
// server as soon as one of the two looked at the target since, whichever that
// is.
func TestACopyOfTheWholeDiskIsAnotherServer(t *testing.T) {
	for name, cloneFirst := range map[string]bool{"the clone looks first": true, "the first one looks first": false} {
		t.Run(name, func(t *testing.T) {
			set := target.Settings{Kind: target.KindFolder, Path: t.TempDir()}
			first := twin(t, set, "")
			first.mustPut("a.pdf")
			first.removes("alone", true)
			clone := twin(t, set, copyDir(t, first.a.DataDir))
			early, late := first, clone
			if cloneFirst {
				early, late = clone, first
			}
			if err := early.marks().Look(t.Context(), false); err != nil {
				t.Fatal(err)
			}
			late.mustPut("b.pdf")
			late.removes("the one that looks second", false)
			early.mustPut("c.pdf")
			early.removes("the one that looked first", false)
		})
	}
}

// What a server knows of its marks outlives a target that takes none for days,
// and two targets at one place are no second server. A look alone leaves no
// mark where none is, such as below the mount point of a drive that is away.
func TestAServerKnowsItsOwnMarks(t *testing.T) {
	drive := t.TempDir()
	w := twin(t, target.Settings{Kind: target.KindFolder, Path: drive}, "")
	if err := w.marks().Look(t.Context(), false); err != nil {
		t.Fatal(err)
	}
	if list, _ := os.ReadDir(drive); len(list) != 0 {
		t.Errorf("a look alone leaves %v", list)
	}
	w.mustPut("a.pdf")
	folder := filepath.Join(drive, marksDir, twinID)
	blocked := filepath.Join(folder, "."+markName+".partial", "x")
	if err := os.MkdirAll(blocked, 0o750); err != nil {
		t.Fatal(err)
	}
	for range 2 * keptMarks {
		if err := w.marks().Look(t.Context(), true); err == nil || errors.Is(err, ErrOtherServer) {
			t.Fatalf("a target that takes no mark: %v", err)
		}
	}
	if err := os.RemoveAll(filepath.Dir(blocked)); err != nil {
		t.Fatal(err)
	}
	w.removes("once it takes one again", true)

	link := filepath.Join(t.TempDir(), "mount")
	if err := os.Symlink(drive, link); err != nil {
		t.Fatal(err)
	}
	other := w.marks()
	other.Settings.Path, other.Now = link, placeNow.Add(time.Hour)
	for range 2 {
		if err := errors.Join(other.Look(t.Context(), true), w.marks().Look(t.Context(), true)); err != nil {
			t.Errorf("the same place under another name: %v", err)
		}
	}
}

// A server that found another one stays as it is when its target is written in
// another way, and answers so without asking the target (#2924).
func TestAServerThatFoundAnotherStaysSoUnderAnotherPath(t *testing.T) {
	drive := t.TempDir()
	set := target.Settings{Kind: target.KindFolder, Path: drive}
	first, second := twin(t, set, ""), twin(t, set, "")
	first.mustPut("a.pdf")
	second.mustPut("b.pdf")
	first.removes("while the second one is there", false)

	link := filepath.Join(t.TempDir(), "mount")
	if err := os.Symlink(drive, link); err != nil {
		t.Fatal(err)
	}
	other := first.marks()
	other.Settings.Path = link
	for range 2 {
		if err := other.Look(t.Context(), true); !errors.Is(err, ErrOtherServer) {
			t.Errorf("under another path: %v", err)
		}
	}
	if err := other.TakeOver(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := other.Look(t.Context(), true); err != nil {
		t.Errorf("after the admin's word there: %v", err)
	}

	mark := filepath.Join(drive, marksDir, twinID, markName)
	before, err := os.ReadFile(mark)
	if err != nil {
		t.Fatal(err)
	}
	if err := second.marks().Look(t.Context(), true); !errors.Is(err, ErrOtherServer) {
		t.Errorf("the second one: %v", err)
	}
	if after, err := os.ReadFile(mark); err != nil || string(after) != string(before) {
		t.Errorf("a server that waits for the admin's word changed the mark: %v", err)
	}
}
