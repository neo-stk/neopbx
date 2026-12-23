package fax

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/backup/copies"
	"github.com/neodeskapp/neopbx/neopbx-server/backup/found"
	"github.com/neodeskapp/neopbx/neopbx-server/backup/target"
	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
)

// nameOfCopy is the name of the copy of a fax document adds.
func nameOfCopy(x Fax) string {
	f, err := os.CreateTemp("", "fax-*.pdf")
	if err != nil {
		panic(err)
	}
	defer os.Remove(f.Name())
	_, err = f.WriteString("%PDF-1.4 test")
	name := ""
	if err == nil {
		name, err = archive.Name(context.Background(), &copies.Targets{Secret: "a server secret", ServerID: func(context.Context) (string, error) { return "server1", nil }},
			f.Name(), func(hash string) string { return copyNameOf(x, hash) })
	}
	if err := errors.Join(err, f.Close()); err != nil {
		panic(err)
	}
	return name
}

// document adds a fax that ended days ago, with its files.
func (f *fixture) document(b Box, status string, days int) int64 {
	f.t.Helper()
	at := httpx.TimeOf(f.now.Add(-time.Duration(days) * 24 * time.Hour))
	token := newToken()
	if err := f.s.writeFiles(f.ctx, token, map[string][]byte{pdfName: []byte("%PDF-1.4 test")}); err != nil {
		f.t.Fatal(err)
	}
	id, err := insertFax(f.ctx, f.db, Fax{BoxID: b.ID, DepartmentID: b.DepartmentID, Direction: DirectionIn, Status: status,
		file: token, FileBytes: 13, CreatedAt: at})
	if err != nil {
		f.t.Fatal(err)
	}
	if _, err := f.db.Exec(f.ctx, `UPDATE faxes SET finished_at = ? WHERE id = ?`, store.TimeValue(at.Time), id); err != nil {
		f.t.Fatal(err)
	}
	return id
}

// The retention and the archive: a copy goes with its fax unless the
// copies are kept; then a fax past the retention waits for its copy, while
// a failed one, which gets none, goes. A young fax waits for its days.
func TestTheRetentionAndTheCopiesOfFaxes(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f := newFixture(t, db)
		_, b := f.sender()
		dir := t.TempDir()
		reachable := true
		f.s.SetArchive(copies.Targets{Secret: "a server secret", DataDir: t.TempDir(),
			Target: func(context.Context, int64) (target.Settings, error) {
				if !reachable {
					return target.Settings{}, os.ErrDeadlineExceeded
				}
				return target.Settings{Kind: target.KindFolder, Path: dir}, nil
			},
			ServerID: func(context.Context) (string, error) { return "server1", nil },
		})
		var tgt int64
		f.tx(func(tx *store.Tx) error {
			var err error
			tgt, err = tx.Insert(f.ctx, `INSERT INTO backup_targets (name, kind, settings, created_at, updated_at) VALUES ('Archive', 'folder', '{}', ?, ?)`,
				store.TimeValue(f.now), store.TimeValue(f.now))
			return err
		})
		set := func(change func(*Settings)) {
			t.Helper()
			x := f.s.Settings()
			change(&x)
			f.tx(func(tx *store.Tx) error { return SaveSettings(f.ctx, tx, x, f.now) })
			if err := f.s.Reload(f.ctx); err != nil {
				t.Fatal(err)
			}
		}
		check := func(what string, faxes, copied int) {
			t.Helper()
			files, err := filepath.Glob(filepath.Join(dir, "fax", "server1", "*.pdf"))
			if err != nil {
				t.Fatal(err)
			}
			if n := f.count(`SELECT COUNT(*) FROM faxes`); n != faxes || len(files) != copied {
				t.Fatalf("%s: %d faxes and %d copies, want %d and %d", what, n, len(files), faxes, copied)
			}
		}
		set(func(x *Settings) { x.ArchiveTargetID, x.ArchiveAfterDays, x.RetentionDays = idText(tgt), 2, 30 })
		old := f.document(b, StatusReceived, 10)
		f.document(b, StatusReceived, 1)
		f.document(b, StatusFailed, 10)
		if n, err := f.s.RunArchive(f.ctx); err != nil || n != 1 {
			t.Fatalf("copied %d, %v", n, err)
		}
		check("after the first run", 3, 1)
		f.now = f.now.Add(25 * 24 * time.Hour)
		f.s.sweep(f.ctx)
		check("past the retention", 1, 1)
		if _, err := GetFax(f.ctx, db, old); err == nil {
			t.Fatal("the old fax stays")
		}
		if n, err := f.s.RunArchive(f.ctx); err != nil || n != 1 {
			t.Fatalf("copied %d, %v", n, err)
		}
		check("the copy went with its fax, the young one has its own", 1, 1)

		set(func(x *Settings) { x.ArchiveKeep = true })
		reachable = false
		f.document(b, StatusReceived, 40)
		f.document(b, StatusFailed, 40)
		if _, err := f.s.RunArchive(f.ctx); err == nil {
			t.Fatal("a target that does not answer is no error")
		}
		f.s.sweep(f.ctx)
		check("a fax without its copy waits", 2, 1)
		reachable = true
		if _, err := f.s.RunArchive(f.ctx); err != nil {
			t.Fatal(err)
		}
		f.s.sweep(f.ctx)
		if _, err := f.s.RunArchive(f.ctx); err != nil {
			t.Fatal(err)
		}
		check("the kept copy stays", 1, 2)
	})
}

// lateTarget runs before while a copy is on its way, and answers with late
// once it is written.
type lateTarget struct {
	target.Target
	before func() error
	late   error
}

func (l lateTarget) Put(ctx context.Context, name, path string) error {
	if l.before != nil {
		if err := l.before(); err != nil {
			return err
		}
	}
	if err := l.Target.Put(ctx, name, path); err != nil {
		return err
	}
	return l.late
}

// No copy of a deleted fax stays: not one whose end the server did not see,
// not one of a fax deleted while it was copied, and not one that was copied
// while the deletion was on its way.
func TestNoCopyOutlivesADeletedFax(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f := newFixture(t, db)
		_, b := f.sender()
		dir := t.TempDir()
		f.s.SetArchive(copies.Targets{Secret: "a server secret", DataDir: t.TempDir(),
			Target: func(context.Context, int64) (target.Settings, error) {
				return target.Settings{Kind: target.KindFolder, Path: dir}, nil
			},
			ServerID: func(context.Context) (string, error) { return "server1", nil },
		})
		var tgt int64
		f.tx(func(tx *store.Tx) error {
			var err error
			tgt, err = tx.Insert(f.ctx, `INSERT INTO backup_targets (name, kind, settings, created_at, updated_at) VALUES ('Archive', 'folder', '{}', ?, ?)`,
				store.TimeValue(f.now), store.TimeValue(f.now))
			return err
		})
		put := func(id int64, before func() error, late error) error {
			x, err := GetFax(f.ctx, db, id)
			if err != nil {
				return err
			}
			to, err := archive.Open(f.ctx, db, f.s.archive.Load(), tgt, f.now)
			if err != nil {
				return err
			}
			defer to.Close()
			_, err = archive.Put(f.ctx, db, lateTarget{to, before, late}, tgt, id, nameOfCopy(x), filepath.Join(f.s.folder(x.file), pdfName), f.now)
			return err
		}
		remove := func(id int64) error {
			return db.InTx(f.ctx, func(tx *store.Tx) error { _, err := DeleteFax(f.ctx, tx, id); return err })
		}
		copied := func() int {
			files, err := filepath.Glob(filepath.Join(dir, "fax", "server1", "*.pdf"))
			if err != nil {
				t.Fatal(err)
			}
			return len(files)
		}
		gone := func(what string) {
			t.Helper()
			if n := copied(); n != 1 {
				t.Fatalf("%s: %d copies before the removal, want 1", what, n)
			}
			if err := archive.Remove(f.ctx, db, f.s.archive.Load(), f.now); err != nil {
				t.Fatal(err)
			}
			if n := copied(); n != 0 {
				t.Fatalf("%s: %d copies stay", what, n)
			}
		}

		id := f.document(b, StatusReceived, 1)
		if err := put(id, nil, os.ErrDeadlineExceeded); err == nil {
			t.Fatal("a target that answers too late is no error")
		}
		if n := f.count(`SELECT COUNT(*) FROM faxes WHERE archived_at IS NOT NULL`); n != 0 {
			t.Fatal("a copy whose end nobody saw counts as complete")
		}
		if err := remove(id); err != nil {
			t.Fatal(err)
		}
		gone("cut off")

		id = f.document(b, StatusReceived, 1)
		// The removal runs too, before the copy is there. The document is
		// kept back from the deletion, as it is while it is being read
		if err := put(id, func() error {
			if err := remove(id); err != nil {
				return err
			}
			return archive.Remove(f.ctx, db, f.s.archive.Load(), f.now)
		}, nil); err != nil {
			t.Fatal(err)
		}
		gone("deleted while copied")

		id = f.document(b, StatusReceived, 1)
		done := make(chan error, 1)
		f.tx(func(tx *store.Tx) error {
			if err := archive.Drop(f.ctx, tx, f.now, `x.id = ?`, id); err != nil {
				return err
			}
			started := make(chan struct{})
			go func() {
				x := put(id, nil, nil)
				close(started)
				done <- x
			}()
			// Long enough for a copy nothing holds back
			select {
			case <-started:
			case <-time.After(300 * time.Millisecond):
			}
			_, err := tx.Exec(f.ctx, `DELETE FROM faxes WHERE id = ?`, id)
			return err
		})
		if err := <-done; err != nil {
			t.Fatal(err)
		}
		if err := archive.Remove(f.ctx, db, f.s.archive.Load(), f.now); err != nil {
			t.Fatal(err)
		}
		if n := copied(); n != 0 {
			t.Fatalf("copied during the deletion: %d copies stay", n)
		}
	})
}

// archived sets up the archive of a fixture on the folder it returns.
func (f *fixture) archived(change func(*Settings)) string {
	f.t.Helper()
	dir := f.t.TempDir()
	f.s.SetArchive(copies.Targets{Secret: "a server secret", DataDir: f.t.TempDir(),
		Target: func(context.Context, int64) (target.Settings, error) {
			return target.Settings{Kind: target.KindFolder, Path: dir}, nil
		},
		ServerID: func(context.Context) (string, error) { return "server1", nil },
	})
	x := f.s.Settings()
	f.tx(func(tx *store.Tx) error {
		id, err := tx.Insert(f.ctx, `INSERT INTO backup_targets (name, kind, settings, created_at, updated_at) VALUES ('Archive', 'folder', '{}', ?, ?)`,
			store.TimeValue(f.now), store.TimeValue(f.now))
		x.ArchiveTargetID = idText(id)
		return err
	})
	change(&x)
	f.tx(func(tx *store.Tx) error { return SaveSettings(f.ctx, tx, x, f.now) })
	if err := f.s.Reload(f.ctx); err != nil {
		f.t.Fatal(err)
	}
	return filepath.Join(dir, "fax", "server1")
}

// Faxes whose document is gone from the server never get a copy: they go
// for their age all the same, and more of them than one run copies do not
// keep the others from theirs. While the whole folder is away, such as a
// drive that is not mounted, nothing goes.
func TestFaxesWithoutTheirDocumentExpireAndHoldUpNoCopy(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f := newFixture(t, db)
		_, b := f.sender()
		dir := f.archived(func(x *Settings) { x.ArchiveKeep, x.RetentionDays = true, 30 })
		f.document(b, StatusReceived, 40)
		root := filepath.Join(f.s.o.MediaDir, Dir)
		entries, err := os.ReadDir(root)
		if err != nil || len(entries) != 1 {
			t.Fatalf("%v, %v", entries, err)
		}
		if here, err := f.s.filesHere(f.ctx, true); !here || err != nil {
			t.Fatalf("the folder with the documents counts as away: %v", err)
		}
		if err := os.RemoveAll(filepath.Join(root, entries[0].Name())); err != nil {
			t.Fatal(err)
		}
		at := store.TimeValue(f.now.Add(-40 * 24 * time.Hour))
		f.tx(func(tx *store.Tx) error {
			for range copies.Batch {
				id, err := insertFax(f.ctx, tx, Fax{BoxID: b.ID, DepartmentID: b.DepartmentID, Direction: DirectionIn, Status: StatusReceived,
					file: newToken(), FileBytes: 13, CreatedAt: httpx.TimeOf(f.now.Add(-40 * 24 * time.Hour))})
				if err != nil {
					return err
				}
				if _, err := tx.Exec(f.ctx, `UPDATE faxes SET finished_at = ? WHERE id = ?`, at, id); err != nil {
					return err
				}
			}
			return nil
		})
		f.document(b, StatusReceived, 1)
		if n, err := f.s.RunArchive(f.ctx); n != 1 || err == nil {
			t.Fatalf("copied %d, %v", n, err)
		}
		if err := os.Rename(root, root+"-away"); err != nil {
			t.Fatal(err)
		}
		f.s.sweep(f.ctx)
		if n := f.count(`SELECT COUNT(*) FROM faxes`); n != copies.Batch+2 {
			t.Fatalf("without the folder %d faxes are left", n)
		}
		// A new fax waits elsewhere; a folder no fax names on the empty mount
		// point may be one of another drive's and stays too
		f.document(b, StatusReceived, 2)
		stray := filepath.Join(root, newToken())
		if err := os.MkdirAll(stray, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(stray, f.now.Add(-48*time.Hour), f.now.Add(-48*time.Hour)); err != nil {
			t.Fatal(err)
		}
		f.s.sweep(f.ctx)
		if _, err := os.Stat(stray); err != nil {
			t.Errorf("a folder without a fax went while the drive is away: %v", err)
		}
		if n := f.count(`SELECT COUNT(*) FROM faxes`); n != copies.Batch+3 {
			t.Fatalf("with the folder made again %d faxes are left", n)
		}
		if away, err := f.s.FilesAway(f.ctx); !away || err != nil {
			t.Errorf("the documents are away: %v, %v", away, err)
		}
		_ = os.RemoveAll(root)
		if err := os.Rename(root+"-away", root); err != nil {
			t.Fatal(err)
		}
		f.s.sweep(f.ctx)
		if n := f.count(`SELECT COUNT(*) FROM faxes`); n != 2 {
			t.Errorf("%d faxes are left, want the two young ones", n)
		}
		if files, _ := filepath.Glob(filepath.Join(dir, "*.pdf")); len(files) != 1 {
			t.Errorf("copies %v", files)
		}
	})
}

// A copy that cannot be removed is noted with the reason until it is gone,
// also after the archive is switched off, and more of them than one run
// removes do not keep the others back.
func TestACopyOfAFaxThatCannotBeRemovedIsNoted(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f := newFixture(t, db)
		_, b := f.sender()
		dir := f.archived(func(*Settings) {})
		run := func() {
			t.Helper()
			if _, err := f.s.RunArchive(f.ctx); err != nil {
				t.Fatal(err)
			}
		}
		state := func(what string, n int, why string) {
			t.Helper()
			st, err := ReadArchiveStatus(f.ctx, db, f.now)
			if err != nil || st.CopiesNotRemoved != n || !strings.Contains(st.RemovalError, why) || (why == "") != (st.RemovalError == "") {
				t.Errorf("%s: %+v, %v", what, st, err)
			}
		}
		// Folders with something in them stand where the copies were
		f.tx(func(tx *store.Tx) error {
			for i := range copies.Batch {
				name := fmt.Sprintf("fax-20261201-080000-in-box1-%032x.pdf", i)
				if err := os.MkdirAll(filepath.Join(dir, name, "in the way"), 0o700); err != nil {
					return err
				}
				if _, err := tx.Exec(f.ctx, `INSERT INTO fax_archive_removals (target_id, name, created_at) VALUES ((SELECT MAX(id) FROM backup_targets), ?, ?)`,
					name, store.TimeValue(f.now)); err != nil {
					return err
				}
			}
			return nil
		})
		id := f.document(b, StatusReceived, 1)
		x, err := GetFax(f.ctx, db, id)
		if err != nil {
			t.Fatal(err)
		}
		state("before the run", 0, "")
		run()
		f.tx(func(tx *store.Tx) error { _, err := DeleteFax(f.ctx, tx, id); return err })
		run()
		if _, err := os.Stat(filepath.Join(dir, nameOfCopy(x))); !os.IsNotExist(err) {
			t.Errorf("the copy behind the others stays: %v", err)
		}
		state("after the run", copies.Batch, "fax-20261201")
		off := f.s.Settings()
		off.ArchiveTargetID = ""
		f.tx(func(tx *store.Tx) error { return SaveSettings(f.ctx, tx, off, f.now) })
		state("with the archive off", copies.Batch, "fax-20261201")
		stuck, _ := filepath.Glob(filepath.Join(dir, "*.pdf"))
		for _, p := range stuck {
			if err := os.RemoveAll(p); err != nil {
				t.Fatal(err)
			}
		}
		run()
		state("once they are gone", 0, "")
	})
}

// Two targets that are the same place share their files, and so does one
// target the archive goes back to. What a failed try left on the first is
// noted for removal there; the copy made since has the same name and stays,
// for as long as its fax does or, with the copies kept, for good (#2833).
func TestTheRemovalOfAFailedCopyLeavesTheGoodOneAlone(t *testing.T) {
	for _, c := range []struct {
		what                    string
		shared, back, keep, age bool // age: the fax goes for its age, else somebody deletes it
		want                    int
	}{
		{what: "one place, deleted", shared: true},
		{what: "one place, copies kept", shared: true, keep: true, age: true, want: 1},
		{what: "one place, copies not kept", shared: true, age: true},
		{what: "back to the first, deleted", back: true},
		// What the second may hold stays with it: nothing tells the good one
		{what: "back to the first, copies kept", back: true, keep: true, age: true, want: 2},
		{what: "two places, deleted"},
	} {
		t.Run(c.what, func(t *testing.T) {
			storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
				f := newFixture(t, db)
				_, b := f.sender()
				root := t.TempDir()
				paths := map[int64]string{}
				f.s.SetArchive(copies.Targets{Secret: "a server secret", DataDir: t.TempDir(),
					Target: func(_ context.Context, id int64) (target.Settings, error) {
						return target.Settings{Kind: target.KindFolder, Path: paths[id]}, nil
					},
					ServerID: func(context.Context) (string, error) { return "server1", nil },
				})
				var ids [2]int64
				f.tx(func(tx *store.Tx) error {
					for i := range ids {
						var err error
						if ids[i], err = tx.Insert(f.ctx, `INSERT INTO backup_targets (name, kind, settings, created_at, updated_at) VALUES (?, 'folder', '{}', ?, ?)`,
							fmt.Sprint("target ", i), store.TimeValue(f.now), store.TimeValue(f.now)); err != nil {
							return err
						}
						paths[ids[i]] = filepath.Join(root, "nas")
						if i == 1 && !c.shared {
							paths[ids[i]] = filepath.Join(root, "other")
						}
					}
					return nil
				})
				set := func(change func(*Settings)) {
					t.Helper()
					x := f.s.Settings()
					change(&x)
					f.tx(func(tx *store.Tx) error { return SaveSettings(f.ctx, tx, x, f.now) })
					if err := f.s.Reload(f.ctx); err != nil {
						t.Fatal(err)
					}
				}
				set(func(x *Settings) { x.ArchiveKeep, x.RetentionDays = c.keep, 30 })
				id := f.document(b, StatusReceived, 10)
				x, err := GetFax(f.ctx, db, id)
				if err != nil {
					t.Fatal(err)
				}
				put := func(targetID int64, late error) {
					t.Helper()
					to, err := archive.Open(f.ctx, db, f.s.archive.Load(), targetID, f.now)
					if err != nil {
						t.Fatal(err)
					}
					defer to.Close()
					if _, err := archive.Put(f.ctx, db, lateTarget{to, nil, late}, targetID, id, nameOfCopy(x), filepath.Join(f.s.folder(x.file), pdfName), f.now); (err != nil) != (late != nil) {
						t.Fatal(err)
					}
				}
				// The first answers too late: nobody knows whether the copy is there
				put(ids[0], os.ErrDeadlineExceeded)
				if c.back {
					put(ids[1], os.ErrDeadlineExceeded)
					put(ids[0], nil)
				} else {
					put(ids[1], nil)
				}
				good := filepath.Join(paths[ids[1]], "fax", "server1", nameOfCopy(x))
				if c.back {
					good = filepath.Join(paths[ids[0]], "fax", "server1", nameOfCopy(x))
				}
				remove := func() {
					t.Helper()
					if err := archive.Remove(f.ctx, db, f.s.archive.Load(), f.now); err != nil {
						t.Errorf("%v", err)
					}
				}
				remove()
				if _, err := os.Stat(good); err != nil {
					t.Errorf("the good copy went: %v", err)
				}
				if st, err := archive.ReadRemovals(f.ctx, db); err != nil || st.CopiesNotRemoved != 0 {
					t.Errorf("%+v, %v", st, err)
				}
				if c.age {
					f.now = f.now.Add(25 * 24 * time.Hour)
					set(func(x *Settings) { x.ArchiveTargetID = idText(ids[1]) })
					if n, err := f.s.expire(f.ctx, f.s.Settings(), f.now, found.Gap{}, false); err != nil || n != 1 {
						t.Fatalf("%d expired, %v", n, err)
					}
				} else {
					f.tx(func(tx *store.Tx) error { _, err := DeleteFax(f.ctx, tx, id); return err })
				}
				remove()
				left, _ := filepath.Glob(filepath.Join(root, "*", "fax", "server1", "*.pdf"))
				if len(left) != c.want {
					t.Errorf("%d copies stay: %v, want %d", len(left), left, c.want)
				}
				if n := f.count(`SELECT COUNT(*) FROM fax_archive_removals`); n != 0 {
					t.Errorf("%d removals wait", n)
				}
			})
		})
	}
}

// After a restore a fax without an entry stays for the time the server says,
// and one from the time the database lost does not go for its age; then both
// go as before (#2801).
func TestNoFaxGoesRightAfterARestore(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f := newFixture(t, db)
		_, b := f.sender()
		x := f.s.Settings()
		x.RetentionDays = 7
		f.tx(func(tx *store.Tx) error { return SaveSettings(f.ctx, tx, x, f.now) })
		if err := f.s.Reload(f.ctx); err != nil {
			t.Fatal(err)
		}
		stray := func() string {
			t.Helper()
			token := newToken()
			if err := f.s.writeFiles(f.ctx, token, map[string][]byte{pdfName: []byte("%PDF-1.4 test")}); err != nil {
				t.Fatal(err)
			}
			at := f.now.Add(-48 * time.Hour)
			if err := os.Chtimes(f.s.folder(token), at, at); err != nil {
				t.Fatal(err)
			}
			return f.s.folder(token)
		}
		there := func(folder string) bool {
			_, err := os.Stat(folder)
			return err == nil
		}
		left := stray()
		f.s.sweep(f.ctx)
		if there(left) {
			t.Error("without a restore a folder no fax names stays")
		}
		restored := func(at time.Time) {
			t.Helper()
			// A start in the past: the mark of the one before is ahead of it
			if err := db.DeleteConfig(f.ctx, "backup.database_mark"); err != nil {
				t.Fatal(err)
			}
			if _, err := found.Look(f.ctx, db, t.TempDir(), "s1", at.AddDate(0, 0, -20), at); err != nil {
				t.Fatal(err)
			}
		}
		lost, old := f.document(b, StatusReceived, 10), f.document(b, StatusReceived, 25)
		left = stray()
		restored(f.now)
		f.s.sweep(f.ctx)
		if _, err := GetFax(f.ctx, db, lost); err != nil || !there(left) {
			t.Errorf("right after the restore: the fax of the lost time %v, its folder without an entry there %v", err, there(left))
		}
		if _, err := GetFax(f.ctx, db, old); err == nil {
			t.Error("a fax the backup holds stays past its retention")
		}
		restored(f.now.Add(-found.KeepFor))
		f.s.sweep(f.ctx)
		if _, err := GetFax(f.ctx, db, lost); err == nil || there(left) {
			t.Error("once the time is over they stay for ever")
		}
	})
}
