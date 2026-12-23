package voicemail

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
	"github.com/neodeskapp/neopbx/neopbx-server/backup/found"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// A message left while the drive with the messages is away can be heard
// meanwhile, is found after a restore, and is on the drive once that is back;
// one that is deleted goes from both places. A full disk takes none (#2888).
func TestAMessageLeftWhileTheDriveIsAwayMovesThereOnceItIsBack(t *testing.T) {
	h := newHarness(t)
	data := t.TempDir()
	h.svc.o.DataDir = data
	bob, phone := h.extension("202", "Bob Example", "b1", fake.Behaviour{})
	box := h.box(bob)
	h.putMessage(box, "+493023125017", start.Add(-48*time.Hour), false)
	if _, err := h.svc.Housekeeping(h.ctx, nil); err != nil { // marks the folder
		t.Fatal(err)
	}
	drive := filepath.Join(h.media, MessagesFolder)
	rename := func(from, to string) {
		t.Helper()
		if err := os.Rename(from, to); err != nil {
			t.Fatal(err)
		}
	}
	leaves := func() Message {
		t.Helper()
		id, err := h.svc.saveRecorded(h.ctx, recorded{name: "r1", boxID: box.ID, at: h.clk.Now()})
		if err != nil {
			t.Fatal(err)
		}
		m, err := GetMessage(h.ctx, h.db, id)
		if err != nil {
			t.Fatal(err)
		}
		return m
	}
	plays := func(id int64, when string) {
		t.Helper()
		m, err := GetMessage(h.ctx, h.db, id)
		if err != nil {
			t.Fatal(err)
		}
		f, err := h.svc.ReadMessageFile(h.ctx, m)
		if err != nil {
			t.Fatalf("%s: %v", when, err)
		}
		defer f.Close()
		if b, err := io.ReadAll(f); err != nil || int64(len(b)) != m.SizeBytes {
			t.Errorf("%s: %d of %d bytes, %v", when, len(b), m.SizeBytes, err)
		}
	}
	waiting := func(want int) {
		t.Helper()
		if n, why, err := h.svc.Waiting(h.ctx); n != want || why != "" || err != nil {
			t.Errorf("%d wait, %q, %v, want %d", n, why, err, want)
		}
	}

	rename(drive, drive+"-off")
	if err := os.Mkdir(drive, 0o750); err != nil {
		t.Fatal(err)
	}
	kept, deleted, lost := leaves(), leaves(), leaves()
	if below, _ := os.ReadDir(drive); len(below) != 0 || !strings.HasPrefix(kept.file, WaitingDir+"/") {
		t.Errorf("written below the mount point: %v, %s", below, kept.file)
	}
	plays(kept.ID, "while the drive is away")
	waiting(3)
	if n, err := h.svc.bringBack(h.ctx); n != 0 || err != nil {
		t.Errorf("moved %d while the drive is away, %v", n, err)
	}
	// The menu says that there are new ones and that this one does not play now,
	// and it stays new: the lamp is on until somebody heard it
	phone.Dial("*97")
	h.sync()
	h.dtmf(phone, keyNew+keyNext)
	h.until("the menu says that the message does not play", func() bool { return h.played("error/technical") })
	if h.played(strings.TrimSuffix(kept.file, ".wav")) {
		t.Error("the phone was told to play a file Asterisk does not read")
	}
	if m, err := GetMessage(h.ctx, h.db, kept.ID); err != nil || m.Heard {
		t.Errorf("a message nobody could hear counts as heard, %v", err)
	}
	phone.HangUp()
	h.sync()
	h.svc.o.DiskFull = func(context.Context, int64) bool { return true }
	if _, err := h.svc.saveRecorded(h.ctx, recorded{name: "r2", boxID: box.ID, at: h.clk.Now()}); err == nil {
		t.Error("a message was kept on a full disk")
	}
	h.svc.o.DiskFull = nil

	// One a restored database does not know is found where it waits
	if _, err := h.db.Exec(h.ctx, `DELETE FROM voicemail_messages WHERE id = ?`, lost.ID); err != nil {
		t.Fatal(err)
	}
	p, _ := h.svc.mediaPath(lost.file)
	old := h.clk.Now().Add(-2 * time.Hour)
	if err := os.Chtimes(p, old, old); err != nil {
		t.Fatal(err)
	}
	gap := found.Gap{From: h.clk.Now().Add(-24 * time.Hour), SeenAt: h.clk.Now(), Until: h.clk.Now().Add(found.KeepFor)}
	if _, err := h.db.Exec(h.ctx, `UPDATE voicemail_boxes SET created_at = '2026-01-01T00:00:00.000Z'`); err != nil {
		t.Fatal(err)
	}
	items, not, err := h.svc.Found().Find(h.ctx, gap, nil)
	if err != nil || len(items) != 1 || items[0].File != lost.file || !items[0].CanAdopt || len(not) != 1 {
		t.Fatalf("found %+v, not looked at %v, %v", items, not, err)
	}
	if err := h.svc.Found().Adopt(h.ctx, gap, items[0]); err != nil {
		t.Fatal(err)
	}
	waiting(3)

	if err := os.Remove(drive); err != nil {
		t.Fatal(err)
	}
	rename(drive+"-off", drive)
	if err := h.db.InTx(h.ctx, func(tx *store.Tx) error { _, err := deleteMessage(h.ctx, tx, deleted.ID); return err }); err != nil {
		t.Fatal(err)
	}
	h.svc.RemoveFiles(deleted.file)
	if n, err := h.svc.bringBack(h.ctx); n != 2 || err != nil {
		t.Errorf("moved %d, %v", n, err)
	}
	waiting(0)
	plays(kept.ID, "on the drive")
	if m, _ := GetMessage(h.ctx, h.db, kept.ID); !strings.HasPrefix(m.file, MessagesFolder+"/") || !h.fileExists(m.file) || h.fileExists(kept.file) {
		t.Errorf("the message is in %s", m.file)
	}
	for _, file := range bothPlaces(deleted.file) {
		if p, _ := h.svc.mediaPath(file); fileThere(p) {
			t.Errorf("%s of a deleted message stays", file)
		}
	}
	if err := h.svc.cleanWaiting(h.ctx); err != nil {
		t.Fatal(err)
	}
	if fileThere(filepath.Join(data, WaitingDir)) {
		t.Error("the empty folder stays")
	}
}

func fileThere(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}
