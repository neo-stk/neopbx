package fax

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/backup/found"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
)

// A fax that comes while the drive with the faxes is away opens meanwhile, is
// found after a restore, and is on the drive once that is back; one that is
// deleted goes from both places. On a full disk it stays with Asterisk (#2888).
func TestAFaxThatComesWhileTheDriveIsAwayMovesThereOnceItIsBack(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f := newFixture(t, db)
		_, b := f.sender()
		data := t.TempDir()
		f.s.o.DataDir = data
		f.document(b, StatusReceived, 2)
		f.s.sweep(f.ctx) // marks the folder
		drive := filepath.Join(f.s.o.MediaDir, Dir)
		move := func(from, to string) {
			t.Helper()
			if err := os.Rename(from, to); err != nil {
				t.Fatal(err)
			}
		}
		there := func(path string) bool { _, err := os.Stat(path); return err == nil }
		opens := func(id int64, when string) string {
			t.Helper()
			x, err := GetFax(f.ctx, db, id)
			if err != nil {
				t.Fatal(err)
			}
			if pdf, err := f.s.Document(f.ctx, x); err != nil || len(pdf) != 13 {
				t.Errorf("%s: %d bytes, %v", when, len(pdf), err)
			}
			return x.file
		}
		waiting := func(want int) {
			t.Helper()
			if n, why, err := f.s.Waiting(f.ctx); n != want || why != "" || err != nil {
				t.Errorf("%d wait, %q, %v, want %d", n, why, err, want)
			}
		}

		move(drive, drive+"-off")
		if err := os.Mkdir(drive, 0o750); err != nil {
			t.Fatal(err)
		}
		kept, deleted, lost := f.document(b, StatusReceived, 0), f.document(b, StatusReceived, 0), f.document(b, StatusReceived, 0)
		if below, _ := os.ReadDir(drive); len(below) != 0 {
			t.Errorf("written below the mount point: %v", below)
		}
		token := opens(kept, "while the drive is away")
		waiting(3)
		if n, err := f.s.bringBack(f.ctx); n != 0 || err != nil {
			t.Errorf("moved %d while the drive is away, %v", n, err)
		}
		// Asterisk reads the pages of a fax to send from the media folder
		out := newToken()
		if err := f.s.writeFiles(f.ctx, out, map[string][]byte{pdfName: []byte("%PDF-1.4 test"), tifName: []byte("tif")}); err != nil {
			t.Fatal(err)
		}
		if !there(filepath.Join(f.s.folder(out), tifName)) || !f.s.waits(out) {
			t.Error("a fax to send is not where Asterisk and the server look for it")
		}
		if err := f.s.removeFolder(out); err != nil || there(f.s.folder(out)) || f.s.waits(out) {
			t.Errorf("the files of a fax that was not sent stay, %v", err)
		}
		f.s.o.DiskFull = func(context.Context, int64) bool { return true }
		if err := f.s.writeFiles(f.ctx, newToken(), map[string][]byte{pdfName: []byte("x")}); err == nil {
			t.Error("a fax was written to a full disk")
		}
		f.s.o.DiskFull = nil

		// One a restored database does not know is found where it waits, and no
		// sweep takes it while files are kept
		lostToken := opens(lost, "before the restore")
		if _, err := db.Exec(f.ctx, `DELETE FROM faxes WHERE id = ?`, lost); err != nil {
			t.Fatal(err)
		}
		old := f.now.Add(-2 * time.Hour)
		if err := os.Chtimes(f.s.waitingFolder(lostToken), old, old); err != nil {
			t.Fatal(err)
		}
		gap := found.Gap{From: f.now.Add(-24 * time.Hour), SeenAt: f.now, Until: f.now.Add(found.KeepFor)}
		items, not, err := f.s.Found().Find(f.ctx, gap, nil)
		if err != nil || len(items) != 1 || items[0].File != WaitingDir+"/"+lostToken || len(not) != 1 {
			t.Fatalf("found %+v, not looked at %v, %v", items, not, err)
		}
		if err := f.s.Found().Remove(f.ctx, items[0]); err != nil || f.s.waits(lostToken) {
			t.Errorf("one an admin deletes stays, %v", err)
		}

		if err := os.RemoveAll(drive); err != nil {
			t.Fatal(err)
		}
		move(drive+"-off", drive)
		gone := opens(deleted, "before it is deleted")
		if _, err := db.Exec(f.ctx, `DELETE FROM faxes WHERE id = ?`, deleted); err != nil {
			t.Fatal(err)
		}
		f.s.RemoveFolders([]string{gone})
		if n, err := f.s.bringBack(f.ctx); n != 1 || err != nil {
			t.Errorf("moved %d, %v", n, err)
		}
		waiting(0)
		opens(kept, "on the drive")
		if !there(filepath.Join(drive, token, pdfName)) || f.s.waits(token) || f.s.waits(gone) || there(filepath.Join(drive, gone)) {
			t.Error("the files are not where they should be once the drive is back")
		}

		// The last one that waited was deleted: why it could not be moved goes too
		if err := store.PutConfig(f.ctx, db, keyWaitingError, "no space left", f.now); err != nil {
			t.Fatal(err)
		}
		if _, err := f.s.bringBack(f.ctx); err != nil {
			t.Fatal(err)
		}
		if why, _, err := db.GetConfig(f.ctx, keyWaitingError); why != "" || err != nil {
			t.Errorf("nothing waits, and the last error is %q, %v", why, err)
		}
	})
}

// A fax that arrived whole while the disk had no room for it is taken in as
// received once there is room, not as one that was cut off (#2888).
func TestAFaxThatHadNoRoomIsTakenInAsItArrived(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f := newFixture(t, db)
		_, b := f.sender()
		f.s.o.DataDir = t.TempDir()
		f.document(b, StatusReceived, 2)
		f.s.sweep(f.ctx) // marks the folder
		drive := filepath.Join(f.s.o.MediaDir, Dir)
		if err := errors.Join(os.Rename(drive, drive+"-off"), os.Mkdir(drive, 0o750)); err != nil {
			t.Fatal(err)
		}
		full := true
		f.s.o.DiskFull = func(context.Context, int64) bool { return full }

		token := newToken()
		f.s.enqueue(job{kind: jobStart, token: token, boxID: b.ID, from: "+493023125950", callID: "c1", at: f.now.Add(-3 * time.Hour)})
		if err := os.WriteFile(f.s.spoolFile(token), faxTIFF(t, 2), 0o640); err != nil {
			t.Fatal(err)
		}
		f.s.enqueue(job{kind: jobReceived, token: token, result: engine.FaxResult{CallID: "c1", Success: true, Status: "SUCCESS", Pages: 2, Outcome: engine.OutcomeAnswered}})
		f.s.RunOnce(f.ctx)
		if _, err := os.Stat(f.s.spoolFile(token)); err != nil {
			t.Fatalf("the only file of the fax is gone: %v", err)
		}
		full = false
		f.s.sweep(f.ctx) // which ends what has been receiving for hours
		f.s.tryNoRoom()
		f.s.RunOnce(f.ctx)
		var status, code string
		if err := db.QueryRow(f.ctx, `SELECT status, error FROM faxes WHERE file = ?`, token).Scan(&status, &code); err != nil {
			t.Fatal(err)
		}
		if status != StatusReceived || code != "" || !f.s.waits(token) || len(f.s.noRoom) != 0 {
			t.Errorf("the fax is %s, %q, it waits %v", status, code, f.s.waits(token))
		}
	})
}
