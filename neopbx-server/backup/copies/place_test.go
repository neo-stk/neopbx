package copies

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/backup/target"
	"github.com/neodeskapp/neopbx/neopbx-server/backup/target/targettest"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
)

// placeWorld is a target with copies of faxes that wait for their removal.
type placeWorld struct {
	*testing.T
	db   *store.DB
	id   int64
	set  target.Settings
	a    *Targets
	file string
}

var (
	placeKind = Kind{Dir: "fax", Names: regexp.MustCompile(`^[a-z]\.pdf$`), Table: "faxes", Removals: "fax_archive_removals", Config: "fax"}
	placeNow  = time.Date(2026, 12, 5, 9, 0, 0, 0, time.UTC)
)

func newPlaceWorld(t *testing.T, db *store.DB, set target.Settings) *placeWorld {
	t.Helper()
	w := &placeWorld{T: t, db: db, set: set, file: filepath.Join(t.TempDir(), "x.pdf")}
	w.a = &Targets{DataDir: t.TempDir(), Target: func(context.Context, int64) (target.Settings, error) { return w.set, nil },
		ServerID: func(context.Context) (string, error) { return "server1", nil }}
	if err := os.WriteFile(w.file, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	var err error
	if w.id, err = db.Insert(t.Context(), `INSERT INTO backup_targets (name, kind, settings, created_at, updated_at) VALUES ('NAS', ?, '{}', ?, ?)`,
		set.Kind, store.TimeValue(placeNow), store.TimeValue(placeNow)); err != nil {
		t.Fatal(err)
	}
	return w
}

// put copies a file to the target and notes that the copy has to go again.
func (w *placeWorld) put(names ...string) error {
	t, err := placeKind.Open(w.Context(), w.db, w.a, w.id, placeNow)
	if err != nil {
		return err
	}
	defer t.Close()
	for _, n := range names {
		if err := t.Put(w.Context(), n, w.file); err != nil {
			return err
		}
		if _, err := w.db.Exec(w.Context(), `INSERT INTO fax_archive_removals (target_id, name, created_at) VALUES (?, ?, ?)`, w.id, n, store.TimeValue(placeNow)); err != nil {
			return err
		}
	}
	return nil
}

func (w *placeWorld) mustPut(names ...string) {
	w.Helper()
	if err := w.put(names...); err != nil {
		w.Fatal(err)
	}
}

// away checks that nothing is copied to the place and no copy counts as
// removed, and that Admin home hears of it, with where the copies were last.
func (w *placeWorld) away(what, was string) {
	w.Helper()
	before := w.waiting()
	if err := w.put("z.pdf"); !errors.Is(err, ErrAway) {
		w.Errorf("%s: a copy would go there: %v", what, err)
	}
	if err := placeKind.Remove(w.Context(), w.db, w.a, placeNow); !errors.Is(err, ErrAway) {
		w.Errorf("%s: the removals: %v", what, err)
	}
	if n := w.waiting(); n != before {
		w.Errorf("%s: %d copies wait for their removal, want %d", what, n, before)
	}
	want := []AwayPlace{{TargetID: w.id, Target: "NAS", Feature: "fax", Place: w.set.Place(), Was: was, Folder: "fax/server1"}}
	if p, err := AwayPlaces(w.Context(), w.db); err != nil || !slices.Equal(p, want) {
		w.Errorf("%s: away are %+v, %v, want %+v", what, p, err, want)
	}
}

// here checks that the copies that wait are removed.
func (w *placeWorld) here(what string) {
	w.Helper()
	if err := placeKind.Remove(w.Context(), w.db, w.a, placeNow); err != nil || w.waiting() != 0 {
		w.Errorf("%s: %d copies stay, %v", what, w.waiting(), err)
	}
	if p, err := AwayPlaces(w.Context(), w.db); err != nil || len(p) != 0 {
		w.Errorf("%s: away are %v, %v", what, p, err)
	}
}

func (w *placeWorld) waiting() (n int) {
	w.Helper()
	if err := w.db.QueryRow(w.Context(), `SELECT COUNT(*) FROM fax_archive_removals`).Scan(&n); err != nil {
		w.Fatal(err)
	}
	return n
}

func (w *placeWorld) move(from, to string) {
	w.Helper()
	if err := os.Rename(from, to); err != nil {
		w.Fatal(err)
	}
}

func (w *placeWorld) write(name string, body string) {
	w.Helper()
	if err := os.MkdirAll(filepath.Dir(name), 0o700); err != nil {
		w.Fatal(err)
	}
	if err := os.WriteFile(name, []byte(body), 0o600); err != nil {
		w.Fatal(err)
	}
}

// eachFolder runs a test on the kinds of target that are a folder, or on the
// ones given: with a target whose folder is drive.
func eachFolder(t *testing.T, test func(w *placeWorld, drive string), kinds ...string) {
	if len(kinds) == 0 {
		kinds = []string{target.KindFolder, target.KindSFTP}
	}
	for _, kind := range kinds {
		t.Run(kind, func(t *testing.T) {
			storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
				root := t.TempDir()
				set := target.Settings{Kind: kind, Path: filepath.Join(root, "drive")}
				if kind == target.KindSFTP {
					set = targettest.SFTP(t, root)
					set.Folder = "drive"
				}
				test(newPlaceWorld(t, db, set), filepath.Join(root, "drive"))
			})
		})
	}
}

// A folder that is missing, or that something made again on the empty mount
// point, is a fault of the target, on an SFTP server too (#2811). No copy
// counts as removed and none is written there.
func TestAMissingFolderIsAFaultOfTheTarget(t *testing.T) {
	eachFolder(t, func(w *placeWorld, drive string) {
		w.mustPut("a.pdf", "b.pdf")
		w.move(drive, drive+"-off")
		w.away("the folder is missing", "")
		if _, err := os.Stat(drive); !os.IsNotExist(err) {
			w.Errorf("something made the folder again: %v", err)
		}
		w.write(filepath.Join(drive, "fax", "server1", "z.pdf"), "x")
		w.away("on the empty mount point", "")
		if err := os.RemoveAll(drive); err != nil {
			w.Fatal(err)
		}
		w.move(drive+"-off", drive)
		w.here("the drive is back")
	}, target.KindSFTP)
}

// The drive goes away in the middle of a run on an SFTP server.
func TestAnSFTPFolderThatGoesAwayDuringARunLosesNoCopy(t *testing.T) {
	eachFolder(t, func(w *placeWorld, drive string) {
		run, err := placeKind.Open(w.Context(), w.db, w.a, w.id, placeNow)
		if err != nil {
			w.Fatal(err)
		}
		defer run.Close()
		if err := run.Put(w.Context(), "a.pdf", w.file); err != nil {
			w.Fatal(err)
		}
		w.move(drive, drive+"-off")
		if err := run.Put(w.Context(), "b.pdf", w.file); !errors.Is(err, ErrAway) {
			w.Errorf("a copy: %v", err)
		}
		if err := run.Delete(w.Context(), "a.pdf"); !errors.Is(err, ErrAway) {
			w.Errorf("a removal: %v", err)
		}
	}, target.KindSFTP)
}

// A folder that had the marker is away without it also when the server
// expects no copy in it: the first new one would go to the mount point
// (#2816). An empty marker says that the folder is new on purpose.
func TestAMarkedFolderWithoutCopiesIsAwayWithoutItsMarker(t *testing.T) {
	eachFolder(t, func(w *placeWorld, drive string) {
		w.mustPut("a.pdf")
		w.here("the only copy goes")
		w.move(drive, drive+"-off")
		if err := w.put("b.pdf"); !errors.Is(err, ErrAway) {
			w.Errorf("a copy while it is away: %v", err)
		}
		w.away("away", "")
		w.write(filepath.Join(drive, "fax", "server1", Marker), "")
		w.mustPut("c.pdf")
		w.here("a new folder on purpose")
	})
}

// The same for a folder of the server's own files.
func TestAnEmptyFolderOfTheServerIsAwayWithoutItsMarker(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		dir := t.TempDir()
		here := func(what string, want bool) {
			t.Helper()
			is, err := Here(t.Context(), db, "test.files_marked", dir, true, placeNow, func() ([]string, error) { return nil, nil })
			if err != nil || is != want {
				t.Errorf("%s: %v, %v, want %v", what, is, err, want)
			}
		}
		here("a new folder", true)
		if err := os.Remove(filepath.Join(dir, Marker)); err != nil {
			t.Fatal(err)
		}
		here("the marker is gone", false)
	})
}

// A target pointed at another place keeps its copies at the old one: none
// counts as removed because the new place lacks it, no new one goes there,
// and Admin home names both (#2817). They are removed once the target points
// back or they were moved, also when a marker from an earlier stay is at the
// new place. An empty marker leaves them behind for good.
func TestCopiesStayAtTheOldPlaceOfATargetThatWasMoved(t *testing.T) {
	check := func(w *placeWorld, next target.Settings, copyAll, copyOne, word func()) {
		old := w.set
		w.mustPut("a.pdf", "b.pdf", "c.pdf")
		w.set = next
		w.away("moved", old.Place())
		copyOne()
		w.away("one was copied", old.Place())
		w.set = old
		w.here("pointed back")
		w.mustPut("a.pdf", "b.pdf", "c.pdf")
		w.set = next
		copyAll()
		w.here("all were copied")
		// Back at the first place, whose marker is still there
		w.mustPut("d.pdf")
		w.set = old
		w.away("back at the first place", next.Place())
		word()
		w.here("left behind on purpose")
		// The word counts once
		w.set = next
		w.mustPut("e.pdf")
		w.set = old
		w.away("back once more", next.Place())
	}
	eachFolder(t, func(w *placeWorld, drive string) {
		next := w.set
		if next.Kind == target.KindFolder {
			next.Path = drive + "2"
		} else {
			next = targettest.SFTP(w.T, filepath.Dir(drive))
			next.Folder = "drive2"
		}
		to := filepath.Join(drive+"2", "fax", "server1")
		check(w, next,
			func() {
				if err := os.RemoveAll(drive + "2"); err != nil {
					w.Fatal(err)
				}
				if err := os.CopyFS(drive+"2", os.DirFS(drive)); err != nil {
					w.Fatal(err)
				}
			},
			func() { w.write(filepath.Join(to, "a.pdf"), "x") },
			func() { w.write(filepath.Join(drive, "fax", "server1", Marker), "") })
	})
	t.Run(target.KindS3, func(t *testing.T) {
		storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
			s3 := targettest.NewS3(t, "one", "two")
			w := newPlaceWorld(t, db, s3.Settings)
			next := w.set
			next.Bucket = "two"
			check(w, next,
				func() {
					for _, n := range []string{"a", "b", "c"} {
						s3.Set("two", "fax/server1/"+n+".pdf", []byte("x"))
					}
				},
				func() { s3.Set("two", "fax/server1/a.pdf", []byte("x")) },
				func() { s3.Set("one", "fax/server1/"+Marker, []byte{}) })
		})
	})
}

// A bucket or prefix that is missing in a storage is a fault of the target
// (#2811): the storage answers that a copy that is not there was removed. A
// single copy that is missing is gone.
func TestAMissingBucketOrPrefixIsAFaultOfTheTarget(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		s3 := targettest.NewS3(t, "one")
		w := newPlaceWorld(t, db, s3.Settings)
		w.mustPut("a.pdf", "b.pdf")
		s3.Rename("one", "other")
		if err := placeKind.Remove(t.Context(), db, w.a, placeNow); err == nil || !strings.Contains(err.Error(), "NoSuchBucket") || w.waiting() != 2 {
			t.Errorf("without the bucket %d copies wait: %v", w.waiting(), err)
		}
		s3.Rename("other", "one")
		s3.Set("one", "fax/server1/a.pdf", nil)
		s3.Set("one", "fax/server1/b.pdf", nil)
		w.away("without the prefix", "")
		s3.Set("one", "fax/server1/b.pdf", []byte("x"))
		w.here("with one of the copies")
		// An empty prefix nobody expects anything in is where the next goes
		w.mustPut("c.pdf")
		if got := slices.DeleteFunc(s3.Keys("one"), func(k string) bool { return strings.HasPrefix(k, marksDir+"/") }); !slices.Equal(got, []string{"fax/server1/c.pdf"}) {
			t.Errorf("the bucket holds %v", got)
		}
	})
}

// A bucket that was made again with its empty folders holds nothing: such a
// folder is an object too (#2811).
func TestABucketWithAnEmptyFolderHoldsNoCopies(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		s3 := targettest.NewS3(t, "one")
		w := newPlaceWorld(t, db, s3.Settings)
		w.mustPut("a.pdf", "b.pdf")
		s3.Set("one", "fax/server1/a.pdf", nil)
		s3.Set("one", "fax/server1/b.pdf", nil)
		s3.Set("one", "fax/server1/", []byte{})
		w.away("only the folder is there", "")
	})
}

// An admin makes the empty marker as another account, which the server may
// not write to. Its word counts once all the same, and the audit log keeps
// that it was given, as nobody signs in for it (#2817).
func TestAnEmptyMarkerOfAnotherAccountCountsOnceAndIsAudited(t *testing.T) {
	eachFolder(t, func(w *placeWorld, drive string) {
		w.mustPut("a.pdf")
		w.move(drive, drive+"-off")
		w.away("away", "")
		marker := filepath.Join(drive, "fax", "server1", Marker)
		w.write(marker, "")
		if err := os.Chmod(marker, 0o444); err != nil {
			w.Fatal(err)
		}
		w.here("the empty marker")
		w.mustPut("b.pdf")
		if st, err := os.Stat(marker); err != nil || st.Size() == 0 {
			w.Errorf("the marker is still empty: %v, %v", st, err)
		}
		var n int
		var details string
		if err := w.db.QueryRow(w.Context(), `SELECT COUNT(*), MAX(details) FROM audit_log WHERE action = 'backup.target_starts_empty'`).Scan(&n, &details); err != nil ||
			n != 1 || !strings.Contains(details, w.set.Place()) {
			w.Errorf("%d audit entries: %s, %v", n, details, err)
		}
	})
}

// A first copy that never arrived is no copy that is missing: its removal ends
// and the target is not away (#2863). Once one arrived, the place counts.
func TestATargetWhoseFirstCopyNeverArrivedIsNotAway(t *testing.T) {
	eachFolder(t, func(w *placeWorld, drive string) {
		file := w.file
		w.file += "-gone" // the copy fails before anything is there
		if err := w.put("a.pdf"); err == nil {
			w.Fatal("the copy of a file that is not there worked")
		}
		w.file = file
		drop := func(name string) {
			w.Helper()
			if _, err := w.db.Exec(w.Context(), `INSERT INTO fax_archive_removals (target_id, name, created_at) VALUES (?, ?, ?)`, w.id, name, store.TimeValue(placeNow)); err != nil {
				w.Fatal(err)
			}
		}
		drop("a.pdf")
		if err := placeKind.Remove(w.Context(), w.db, w.a, placeNow); err != nil {
			w.Errorf("the removal of a copy that never arrived: %v", err)
		}
		if n := w.waiting(); n != 0 {
			w.Errorf("%d removals wait", n)
		}
		if places, err := AwayPlaces(w.Context(), w.db); len(places) != 0 || err != nil {
			w.Errorf("away: %+v, %v", places, err)
		}
		// The next one arrives; from now on the drive may be away
		w.mustPut("b.pdf")
		w.move(drive, drive+"-off")
		w.away("the drive went after the first copy", "")
	}, target.KindFolder, target.KindSFTP)
}
