package fax

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/backup/copies"
	"github.com/neodeskapp/neopbx/neopbx-server/backup/target"
	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
)

// document adds a fax that ended days ago, with its files.
func (f *fixture) document(b Box, status string, days int) int64 {
	f.t.Helper()
	at := httpx.TimeOf(f.now.Add(-time.Duration(days) * 24 * time.Hour))
	token := newToken()
	if err := f.s.writeFiles(token, map[string][]byte{pdfName: []byte("%PDF-1.4 test")}); err != nil {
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
		f.s.SetArchive(copies.Targets{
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
		f.s.SetArchive(copies.Targets{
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
			to, err := archive.Open(f.ctx, f.s.archive.Load(), tgt)
			if err != nil {
				return err
			}
			defer to.Close()
			_, err = archive.Put(f.ctx, db, lateTarget{to, before, late}, tgt, id, archiveName(x), filepath.Join(f.s.folder(x.file), pdfName), f.now)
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
			if err := archive.Remove(f.ctx, db, f.s.archive.Load()); err != nil {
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
			return archive.Remove(f.ctx, db, f.s.archive.Load())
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
		if err := archive.Remove(f.ctx, db, f.s.archive.Load()); err != nil {
			t.Fatal(err)
		}
		if n := copied(); n != 0 {
			t.Fatalf("copied during the deletion: %d copies stay", n)
		}
	})
}
