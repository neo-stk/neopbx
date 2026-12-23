package voicemail

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
	"github.com/neodeskapp/neopbx/neopbx-server/backup/copies"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// TestHousekeepingDeletesOldMessagesAndBoxesOfDeletedExtensions: messages
// past the retention go with their files, a deleted extension's box goes
// with its messages, and the quota warning goes out once.
func TestHousekeepingDeletesOldMessagesAndBoxesOfDeletedExtensions(t *testing.T) {
	h := newHarness(t)
	bob, _ := h.extension("202", "Bob Example", "b1", fake.Behaviour{})
	carol, _ := h.extension("203", "Carol Example", "c1", fake.Behaviour{})
	old := h.putMessage(h.box(bob), "+493023125017", start.Add(-40*24*time.Hour), true)
	fresh := h.putMessage(h.box(bob), "+493023125017", start.Add(-2*24*time.Hour), false)
	gone := h.putMessage(h.box(carol), "202", start.Add(-time.Hour), false)
	h.setSettings(func(s *Settings) { s.RetentionDays = 30; s.QuotaBytes = 80000; s.WarnPercent = 50 })
	if _, err := h.db.Exec(h.ctx, `DELETE FROM extensions WHERE id = ?`, carol.id); err != nil {
		t.Fatal(err)
	}
	warned := 0
	warn := func(ctx context.Context, q store.Querier, used, quota int64) error { warned++; return nil }
	res, err := h.svc.Housekeeping(h.ctx, warn)
	if err != nil {
		t.Fatal(err)
	}
	if res.Expired != 1 || res.Orphans != 1 || !res.Warned {
		t.Fatalf("result %+v", res)
	}
	var expired []auditRow
	for _, a := range h.audits {
		if a.action == "voicemail.messages_expired" {
			expired = append(expired, a)
		}
	}
	if len(expired) != 1 || expired[0].box != h.box(bob).ID || expired[0].details["count"] != 1 {
		t.Fatalf("expiry audit entries %+v, want one for bob's box with count 1", expired)
	}
	if h.fileExists(old.file) || h.fileExists(gone.file) || !h.fileExists(fresh.file) {
		t.Fatal("the wrong files went")
	}
	left := h.messages(h.box(bob))
	if len(left) != 1 || left[0].ID != fresh.ID {
		t.Fatalf("left %+v", left)
	}
	var n int
	if err := h.db.QueryRow(h.ctx, `SELECT COUNT(*) FROM voicemail_boxes WHERE kind = 'extension' AND extension_id IS NULL`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("%d boxes without an extension left, %v", n, err)
	}
	if _, err := h.svc.Housekeeping(h.ctx, warn); err != nil || warned != 1 {
		t.Fatalf("warned %d times, %v", warned, err)
	}
}

// Nothing expires while the drive with the recordings is away, also when a
// new message has made the folder again on the empty mount point (#2763).
func TestNoMessageExpiresWhileItsDriveIsAway(t *testing.T) {
	h := newHarness(t)
	bob, _ := h.extension("202", "Bob Example", "b1", fake.Behaviour{})
	for range 3 {
		h.putMessage(h.box(bob), "+493023125017", start.Add(-40*24*time.Hour), true)
	}
	h.setSettings(func(s *Settings) { s.RetentionDays = 0 })
	root := filepath.Join(h.svc.o.MediaDir, Folder)
	run := func(expired int, away bool) {
		t.Helper()
		if is, err := h.svc.FilesAway(h.ctx); err != nil || is != away {
			t.Errorf("away is %v, %v, want %v", is, err, away)
		}
		if res, err := h.svc.Housekeeping(h.ctx, nil); err != nil || res.Expired != expired {
			t.Errorf("%d expired, %v, want %d", res.Expired, err, expired)
		}
	}
	move := func(from, to string) {
		t.Helper()
		if err := os.Rename(from, to); err != nil {
			t.Fatal(err)
		}
	}
	// An update while the drive is away marks nothing
	move(root, root+"-drive")
	h.putMessage(h.box(bob), "+493023125018", start.Add(-time.Hour), false)
	h.setSettings(func(s *Settings) { s.RetentionDays = 30 })
	run(0, true)
	run(0, true)
	move(root, root+"-point")
	move(root+"-drive", root)
	run(3, false)
	// With the marker, the folder made again is known at once
	h.putMessage(h.box(bob), "+493023125017", start.Add(-40*24*time.Hour), true)
	move(root, root+"-drive")
	move(root+"-point", root)
	// A file no row names may be one of another drive's: it stays too
	stray := filepath.Join(h.svc.o.MediaDir, MessagesFolder, "9", "stray.wav")
	if err := os.MkdirAll(filepath.Dir(stray), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(stray, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(stray, start.Add(-48*time.Hour), start.Add(-48*time.Hour)); err != nil {
		t.Fatal(err)
	}
	run(0, true)
	if _, err := os.Stat(stray); err != nil {
		t.Errorf("a file without a row went while the drive is away: %v", err)
	}
}

// However many new messages come while the drive is away, they do not make the
// mount point the folder with the recordings: the oldest one is missing.
func TestNewMessagesDoNotMakeTheMountPointTheirFolder(t *testing.T) {
	h := newHarness(t)
	bob, _ := h.extension("202", "Bob Example", "b1", fake.Behaviour{})
	for range 3 {
		h.putMessage(h.box(bob), "+493023125017", start.Add(-40*24*time.Hour), true)
	}
	h.setSettings(func(s *Settings) { s.RetentionDays = 30 })
	root := filepath.Join(h.svc.o.MediaDir, MessagesFolder)
	if err := os.Rename(root, root+"-drive"); err != nil {
		t.Fatal(err)
	}
	for range 4 {
		h.putMessage(h.box(bob), "+493023125018", start.Add(-time.Hour), false)
	}
	if res, err := h.svc.Housekeeping(h.ctx, nil); err != nil || res.Expired != 0 {
		t.Errorf("%d expired while the drive is away, %v", res.Expired, err)
	}
	// The way out when the files are lost for good
	if err := os.WriteFile(filepath.Join(root, copies.Marker), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if res, err := h.svc.Housekeeping(h.ctx, nil); err != nil || res.Expired != 3 {
		t.Errorf("%d expired with the marker put there by hand, %v, want 3", res.Expired, err)
	}
}
