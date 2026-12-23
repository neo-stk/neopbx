package voicemail

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
	"github.com/neodeskapp/neopbx/neopbx-server/backup/copies"
	lostfiles "github.com/neodeskapp/neopbx/neopbx-server/backup/found"
	"github.com/neodeskapp/neopbx/neopbx-server/backup/target"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// A message whose file is gone from the server plays from its copy in the
// archive, in the console and on the phone, and its file is back afterwards. A
// copy that is another file, or that another mailbox's name is on, does not
// play (#2903).
func TestAMessageWhoseFileIsGonePlaysFromItsCopy(t *testing.T) {
	h := newHarness(t)
	bob, phone := h.extension("202", "Bob Example", "b1", fake.Behaviour{})
	box := h.box(bob)
	nas := t.TempDir()
	id, err := h.db.Insert(h.ctx, `INSERT INTO backup_targets (name, kind, settings, created_at, updated_at) VALUES ('NAS', 'folder', '{}', ?, ?)`, store.TimeValue(start), store.TimeValue(start))
	if err != nil {
		t.Fatal(err)
	}
	h.svc.SetArchive(copies.Targets{Secret: "a server secret", DataDir: t.TempDir(), Target: func(context.Context, int64) (target.Settings, error) {
		return target.Settings{Kind: target.KindFolder, Path: nas}, nil
	}, ServerID: func(context.Context) (string, error) { return "server1", nil }})
	h.setSettings(func(s *Settings) { s.ArchiveTargetID, s.ArchiveAfterDays = idText(id), 0 })
	m := h.putMessage(box, "+493023125017", start.Add(-48*time.Hour), false)
	if n, err := h.svc.RunArchive(h.ctx); n != 1 || err != nil {
		t.Fatalf("archived %d, %v", n, err)
	}
	local := filepath.Join(h.media, m.file)
	want, err := os.ReadFile(local)
	if err != nil {
		t.Fatal(err)
	}
	found, _ := filepath.Glob(filepath.Join(nas, "voicemail", "server1", "*.wav"))
	if len(found) != 1 {
		t.Fatalf("the target holds %v", found)
	}
	lose := func() {
		t.Helper()
		if err := os.Remove(local); err != nil {
			t.Fatal(err)
		}
	}
	plays := func(when string, is bool) {
		t.Helper()
		f, err := h.svc.ReadMessageFile(h.ctx, m)
		if !is {
			if !errors.Is(err, os.ErrNotExist) {
				t.Errorf("%s: it plays, %v", when, err)
			}
			return
		}
		if err != nil {
			t.Fatalf("%s: %v", when, err)
		}
		defer f.Close()
		if b, err := io.ReadAll(f); err != nil || string(b) != string(want) {
			t.Errorf("%s: %d bytes, want %d, %v", when, len(b), len(want), err)
		}
	}
	// A folder without any of its files may be a drive that is away: nothing is
	// written there until an admin says it is the right one
	lose()
	plays("while the folder counts as away", true)
	if h.fileExists(m.file) {
		t.Error("the file was written to what may be an empty mount point")
	}
	if err := os.WriteFile(filepath.Join(h.media, MessagesFolder, copies.Marker), nil, 0o640); err != nil {
		t.Fatal(err)
	}
	plays("from the copy", true)
	if !h.fileExists(m.file) {
		t.Error("the file is not back on the server")
	}

	lose()
	phone.Dial("*97")
	h.sync()
	h.dtmf(phone, keyNew)
	h.until("the message plays on the phone", func() bool { return h.played(strings.TrimSuffix(m.file, ".wav")) })
	if !h.fileExists(m.file) {
		t.Error("the phone was told to play a file that is not there")
	}

	// Another file under the copy's name, as long as the message
	lose()
	copied, err := os.ReadFile(found[0])
	if err != nil {
		t.Fatal(err)
	}
	other := append([]byte(nil), copied...)
	other[len(other)-1] ^= 1
	if err := os.WriteFile(found[0], other, 0o600); err != nil {
		t.Fatal(err)
	}
	plays("another file", false)

	// Nor is it taken back into the mailbox when the database lost the message
	it := lostfiles.Item{Kind: lostfiles.KindVoicemail, Copy: filepath.Base(found[0]), TargetID: idText(id), Box: box.ID}
	gap := lostfiles.Gap{From: start, SeenAt: start, Until: start.Add(lostfiles.KeepFor)}
	if err := h.svc.Found().Adopt(h.ctx, gap, it); !errors.Is(err, lostfiles.ErrChanged) {
		t.Errorf("another file is taken back: %v", err)
	}

	// The right file under the name of another mailbox
	name := filepath.Base(found[0])
	theirs := strings.Replace(name, "-box"+idText(box.ID)+"-", "-box999-", 1)
	if err := os.WriteFile(filepath.Join(filepath.Dir(found[0]), theirs), copied, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := h.db.Exec(h.ctx, `UPDATE voicemail_messages SET archive_name = ?`, theirs); err != nil {
		t.Fatal(err)
	}
	plays("another mailbox's", false)
	if h.fileExists(m.file) {
		t.Error("a file that is not the message was put on the server")
	}
}
