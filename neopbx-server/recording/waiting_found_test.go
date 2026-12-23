package recording

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/backup/copies"
	"github.com/neodeskapp/neopbx/neopbx-server/backup/found"
)

// A recording that waits for its drive and that a restored database does not
// know is found, also while the drive is away, is taken back in and moves to
// the drive like any other; one an admin deletes goes from both places
// (#2755, #2873).
func TestARecordingThatWaitsIsFoundAfterARestore(t *testing.T) {
	d := newAwayDrive(t)
	ctx := t.Context()
	d.down()
	back, gone := d.call(), d.call()
	old := d.clk.Now().Add(-2 * time.Hour)
	for _, r := range []Row{back, gone} {
		if !strings.HasPrefix(r.File, WaitingDir+"/") {
			t.Fatalf("the recording does not wait: %q", r.File)
		}
		if err := os.Chtimes(d.svc.path(r.File), old, old); err != nil {
			t.Fatal(err)
		}
		if _, err := d.db.Exec(ctx, `DELETE FROM recordings WHERE id = ?`, r.ID); err != nil {
			t.Fatal(err)
		}
	}
	gap := found.Gap{From: d.clk.Now().Add(-24 * time.Hour), SeenAt: d.clk.Now(), Until: d.clk.Now().Add(found.KeepFor)}
	src := d.svc.Found()
	find := func(drive bool, want ...Row) map[string]found.Item {
		t.Helper()
		items, not, err := src.Find(ctx, gap, nil)
		if err != nil || (len(not) == 0) != drive {
			t.Fatalf("not looked at: %v, %v", not, err)
		}
		out := map[string]found.Item{}
		for _, it := range items {
			out[idOf(it.File)] = it
		}
		for _, r := range want {
			if it := out[r.ID]; it.File != r.File || !it.CanAdopt {
				t.Errorf("%s is listed as %+v", r.File, it)
			}
		}
		if len(out) != len(want) {
			t.Errorf("listed are %v, want %d", items, len(want))
		}
		return out
	}
	// What waits stays while it has no entry
	if _, err := d.svc.bringBack(ctx); err != nil {
		t.Fatal(err)
	}
	items := find(false, back, gone)
	if err := src.Adopt(ctx, gap, items[back.ID]); err != nil {
		t.Fatal(err)
	}
	d.plays(back.ID, "taken back while the drive is away")
	d.waiting(1, "")

	d.up()
	if n, err := d.svc.bringBack(ctx); n != 1 || err != nil {
		t.Errorf("moved %d, %v", n, err)
	}
	d.plays(back.ID, "on the drive")
	// A move that was cut short left the other one on the drive too
	other := d.svc.path(bothPlaces(gone.File)[1])
	if err := copies.CopyWhole(ctx, d.svc.path(gone.File), other, gone.SizeBytes, gone.SHA256); err != nil {
		t.Fatal(err)
	}
	if err := src.Remove(ctx, find(true, gone)[gone.ID]); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{d.svc.path(gone.File), other} {
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Errorf("%s stays: %v", path, err)
		}
	}
	find(true)
}

// The database of a backup may say that a recording waits which was moved to
// the drive since: its file is found there, and it is no lost one.
func TestARecordingMovedSinceTheBackupIsFoundOnTheDrive(t *testing.T) {
	d := newAwayDrive(t)
	ctx := t.Context()
	d.down()
	r := d.call()
	d.up()
	if n, err := d.svc.bringBack(ctx); n != 1 || err != nil {
		t.Fatalf("moved %d, %v", n, err)
	}
	if _, err := d.db.Exec(ctx, `UPDATE recordings SET file = ? WHERE id = ?`, r.File, r.ID); err != nil {
		t.Fatal(err)
	}
	if d.svc.lostItsFile(ctx, r.ID, r.File) {
		t.Error("a recording whose file is on the drive counts as one without")
	}
	if n, err := d.svc.bringBack(ctx); n != 1 || err != nil {
		t.Errorf("moved %d, %v", n, err)
	}
	d.waiting(0, "")
	d.plays(r.ID, "after the restore")

	// A file that is not the recording, only as long, does not become it
	if _, err := d.db.Exec(ctx, `UPDATE recordings SET file = ? WHERE id = ?`, r.File, r.ID); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(d.media, bothPlaces(r.File)[1]), bytes.Repeat([]byte("x"), int(r.SizeBytes)), 0o640); err != nil {
		t.Fatal(err)
	}
	if n, err := d.svc.bringBack(ctx); n != 0 || err != nil {
		t.Errorf("moved %d, %v", n, err)
	}
	d.waiting(1, "no such file")
}
