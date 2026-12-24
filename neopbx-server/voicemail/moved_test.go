package voicemail

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
	"github.com/neodeskapp/neopbx/neopbx-server/backup/copies"
	lostfiles "github.com/neodeskapp/neopbx/neopbx-server/backup/found"
	"github.com/neodeskapp/neopbx/neopbx-server/backup/target"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// onNAS gives the server an archive in a folder and answers what it holds.
func (h *harness) onNAS() (nas string, targetID int64, names func() []string) {
	h.t.Helper()
	nas = filepath.Join(h.t.TempDir(), "nas")
	id, err := h.db.Insert(h.ctx, `INSERT INTO backup_targets (name, kind, settings, created_at, updated_at) VALUES ('NAS', 'folder', '{}', ?, ?)`, store.TimeValue(start), store.TimeValue(start))
	if err != nil {
		h.t.Fatal(err)
	}
	h.svc.SetArchive(copies.Targets{Secret: "a server secret", DataDir: h.t.TempDir(), Target: func(context.Context, int64) (target.Settings, error) {
		return target.Settings{Kind: target.KindFolder, Path: nas}, nil
	}, ServerID: func(context.Context) (string, error) { return "server1", nil }})
	h.setSettings(func(s *Settings) { s.ArchiveTargetID, s.ArchiveAfterDays = idText(id), 0 })
	return nas, id, func() (out []string) {
		found, _ := filepath.Glob(filepath.Join(nas, "voicemail", "server1", "*.wav"))
		for _, f := range found {
			out = append(out, filepath.Base(f))
		}
		slices.Sort(out)
		return out
	}
}

func (h *harness) move(m Message, to Box) Message {
	h.t.Helper()
	if err := h.db.InTx(h.ctx, func(tx *store.Tx) error { return MoveMessage(h.ctx, tx, h.svc, m, to) }); err != nil {
		h.t.Fatal(err)
	}
	h.svc.Moved()
	got, err := GetMessage(h.ctx, h.db, m.ID)
	if err != nil {
		h.t.Fatal(err)
	}
	return got
}

// The copy of a message that was moved names the mailbox it is in, also with
// the archive off by now and when its file is gone. The old copy goes only once
// the new one is on the target, and after a restore the message goes back to
// the mailbox it was moved to (#2918).
func TestTheCopyOfAMovedMessageNamesItsMailbox(t *testing.T) {
	h := newHarness(t)
	ann, _ := h.extension("201", "Ann Example", "a1", fake.Behaviour{})
	bob, _ := h.extension("202", "Bob Example", "b1", fake.Behaviour{})
	from, to := h.box(ann), h.box(bob)
	nas, id, names := h.onNAS()
	kept := h.putMessage(from, "+493023125016", start.Add(-49*time.Hour), false)
	m := h.putMessage(from, "+493023125017", start.Add(-48*time.Hour), false)
	if n, err := h.svc.RunArchive(h.ctx); n != 2 || err != nil {
		t.Fatalf("archived %d, %v", n, err)
	}
	if err := h.svc.FollowMoves(h.ctx); err != nil {
		t.Fatal(err)
	}
	before := names()
	h.setSettings(func(s *Settings) { s.ArchiveTargetID = "" })
	m = h.move(m, to)
	select {
	case <-h.svc.MovedKicked():
	default:
		t.Error("nothing looks after the copy of a message that was just moved")
	}
	holds := func(when string, boxes ...int64) {
		t.Helper()
		var want []string
		for i, x := range []Message{kept, m} {
			for _, b := range boxes[i:] {
				if i == 0 && b != boxes[0] {
					break
				}
				want = append(want, "-box"+idText(b)+"- "+token(x.file))
			}
		}
		var got []string
		for _, n := range names() {
			_, box, _ := copyName(n)
			got = append(got, "-box"+idText(box)+"- "+token(n))
		}
		slices.Sort(got)
		slices.Sort(want)
		if !slices.Equal(got, want) {
			t.Errorf("%s the target holds %v, want %v", when, got, want)
		}
	}

	// The target takes no new copy: a folder with something in it is there
	renamed, err := h.svc.archiveName(h.ctx, m, to.Number, filepath.Join(h.media, m.file))
	if err != nil {
		t.Fatal(err)
	}
	blocked := filepath.Join(nas, "voicemail", "server1", renamed)
	if err := os.MkdirAll(filepath.Join(blocked, "x"), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := h.svc.FollowMoves(h.ctx); err == nil {
		t.Error("a copy that did not work is no error")
	}
	if err := os.RemoveAll(blocked); err != nil {
		t.Fatal(err)
	}
	if got := names(); !slices.Equal(got, before) {
		t.Errorf("without the new copy the target holds %v, want %v", got, before)
	}

	// Its file is gone meanwhile, so the old copy is all there is
	if err := os.WriteFile(filepath.Join(h.media, MessagesFolder, copies.Marker), nil, 0o640); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(h.media, m.file)); err != nil {
		t.Fatal(err)
	}
	if err := h.svc.FollowMoves(h.ctx); err != nil {
		t.Fatal(err)
	}
	holds("after the move", from.ID, to.ID)
	if data, err := h.svc.MessageData(h.ctx, m); err != nil || int64(len(data)) != m.SizeBytes {
		t.Errorf("it does not play from the new copy: %d bytes, %v", len(data), err)
	}
	if err := h.svc.FollowMoves(h.ctx); err != nil {
		t.Fatal(err)
	}
	holds("after another run", from.ID, to.ID)

	// The database is put back to before the message came
	if _, err := h.db.Exec(h.ctx, `DELETE FROM voicemail_messages`); err != nil {
		t.Fatal(err)
	}
	gap := lostfiles.Gap{From: start.AddDate(0, 0, -30), SeenAt: start, Until: start.Add(lostfiles.KeepFor)}
	if _, err := h.db.Exec(h.ctx, `UPDATE voicemail_boxes SET created_at = ?`, store.TimeValue(start.AddDate(0, 0, -60))); err != nil {
		t.Fatal(err)
	}
	items, _, err := h.svc.Found().Find(h.ctx, gap, []lostfiles.TargetRef{{ID: id, Name: "NAS"}})
	if err != nil {
		t.Fatal(err)
	}
	into := map[string]string{}
	for _, it := range items {
		into[strings.TrimPrefix(it.ID, lostfiles.KindVoicemail+":")] = it.Into
	}
	if into[token(m.file)] != "202 Bob Example" || into[token(kept.file)] != "201 Ann Example" {
		t.Errorf("after a restore they go to %v", into)
	}
}

// A message that is moved on, or deleted, while its copy gets the new name
// leaves no copy nobody knows of.
func TestAMessageDeletedWhileItsCopyIsRenamedLeavesNone(t *testing.T) {
	h := newHarness(t)
	ann, _ := h.extension("201", "Ann Example", "a1", fake.Behaviour{})
	bob, _ := h.extension("202", "Bob Example", "b1", fake.Behaviour{})
	_, _, names := h.onNAS()
	m := h.putMessage(h.box(ann), "+493023125017", start.Add(-48*time.Hour), false)
	if n, err := h.svc.RunArchive(h.ctx); n != 1 || err != nil {
		t.Fatalf("archived %d, %v", n, err)
	}
	h.move(m, h.box(bob))
	restore := h.db.SetQueryHook(func(ctx context.Context, query string) {
		if strings.HasPrefix(query, "UPDATE voicemail_messages SET archive_name = ?") {
			t.Error("the row of a deleted message is changed")
		}
	})
	restore()
	once := false
	restore = h.db.SetQueryHook(func(ctx context.Context, query string) {
		// Right after the new copy was noted for removal, before it is written
		if !once && strings.HasPrefix(query, "INSERT INTO voicemail_archive_removals") {
			once = true
			if err := h.db.InTx(h.ctx, func(tx *store.Tx) error { _, err := DeleteMessage(h.ctx, tx, m); return err }); err != nil {
				t.Error(err)
			}
		}
	})
	err := h.svc.FollowMoves(h.ctx)
	restore()
	if err != nil {
		t.Fatal(err)
	}
	if !once {
		t.Fatal("the message was not deleted meanwhile")
	}
	if got := names(); len(got) != 0 {
		t.Errorf("the target holds %v of a deleted message", got)
	}
}

// A message whose file is gone is forwarded without anybody having played it,
// and the target is asked before the transaction that writes the new message
// begins, however long it takes (#2919). One that has no copy says so.
func TestAMessageWhoseFileIsGoneIsForwarded(t *testing.T) {
	h := newHarness(t)
	ann, phone := h.extension("201", "Ann Example", "a1", fake.Behaviour{})
	bob, _ := h.extension("202", "Bob Example", "b1", fake.Behaviour{})
	nas, _, _ := h.onNAS()
	m := h.putMessage(h.box(ann), "+493023125017", start.Add(-48*time.Hour), false)
	if n, err := h.svc.RunArchive(h.ctx); n != 1 || err != nil {
		t.Fatalf("archived %d, %v", n, err)
	}
	if err := errors.Join(os.WriteFile(filepath.Join(h.media, MessagesFolder, copies.Marker), nil, 0o640), os.Remove(filepath.Join(h.media, m.file))); err != nil {
		t.Fatal(err)
	}
	_ = phone
	data, err := h.svc.MessageData(h.ctx, m)
	if err != nil {
		t.Fatal(err)
	}
	var forwarded Message
	if err := h.db.InTx(h.ctx, func(tx *store.Tx) error {
		forwarded, _, err = h.svc.CopyMessage(h.ctx, tx, m, data, h.box(bob), start)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if got, err := h.svc.MessageData(h.ctx, forwarded); err != nil || string(got) != string(data) {
		t.Errorf("the forwarded message has %d bytes, want %d, %v", len(got), len(data), err)
	}
	if err := errors.Join(os.Remove(filepath.Join(h.media, m.file)), os.RemoveAll(nas)); err != nil {
		t.Fatal(err)
	}
	if _, err := h.svc.MessageData(h.ctx, m); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("without a copy: %v", err)
	}
}

// A backup from before a message was moved names the copy it had then. The
// restored message, whose file is gone, plays from the one it has since, and
// that gets the name of its mailbox again. A file this server did not archive
// does not count (#2956).
func TestAMessageMovedSinceTheBackupPlaysFromItsCopy(t *testing.T) {
	h := newHarness(t)
	ann, _ := h.extension("201", "Ann Example", "a1", fake.Behaviour{})
	bob, _ := h.extension("202", "Bob Example", "b1", fake.Behaviour{})
	from, to := h.box(ann), h.box(bob)
	nas, _, names := h.onNAS()
	m := h.putMessage(from, "+493023125017", start.Add(-48*time.Hour), false)
	if n, err := h.svc.RunArchive(h.ctx); n != 1 || err != nil {
		t.Fatalf("archived %d, %v", n, err)
	}
	then := names()[0]
	h.move(m, to)
	if err := h.svc.FollowMoves(h.ctx); err != nil {
		t.Fatal(err)
	}
	since := names()
	if len(since) != 1 || since[0] == then {
		t.Fatalf("after the move the target holds %v", since)
	}

	// The database is as before the move, without the voicemail files
	if _, err := h.db.Exec(h.ctx, `UPDATE voicemail_messages SET box_id = ?, archive_name = ? WHERE id = ?`, from.ID, then, m.ID); err != nil {
		t.Fatal(err)
	}
	sound, err := os.ReadFile(filepath.Join(h.media, m.file))
	if err != nil {
		t.Fatal(err)
	}
	if err := errors.Join(os.Remove(filepath.Join(h.media, m.file)), os.WriteFile(filepath.Join(h.media, MessagesFolder, copies.Marker), nil, 0o640)); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(nas, "voicemail", "server1")
	stray := "voicemail-20261201-000000-202-box" + idText(to.ID) + "-" + token(m.file) + ".wav"
	if err := errors.Join(os.Rename(filepath.Join(dir, since[0]), filepath.Join(nas, "aside")), os.WriteFile(filepath.Join(dir, stray), sound, 0o600)); err != nil {
		t.Fatal(err)
	}
	if data, err := h.svc.MessageData(h.ctx, m); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("a file this server did not archive plays: %d bytes, %v", len(data), err)
	}
	if err := errors.Join(os.Remove(filepath.Join(dir, stray)), os.Rename(filepath.Join(nas, "aside"), filepath.Join(dir, since[0]))); err != nil {
		t.Fatal(err)
	}
	if data, err := h.svc.MessageData(h.ctx, m); err != nil || !slices.Equal(data, sound) {
		t.Fatalf("it plays %d bytes, %v", len(data), err)
	}
	if _, err := os.Stat(filepath.Join(h.media, m.file)); err != nil {
		t.Errorf("its file is not back: %v", err)
	}
	if err := h.svc.FollowMoves(h.ctx); err != nil {
		t.Fatal(err)
	}
	if got := names(); len(got) != 1 || got[0] != then {
		t.Errorf("the target holds %v, want %s", got, then)
	}
}
