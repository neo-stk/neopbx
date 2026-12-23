package chat

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"filippo.io/age"

	"github.com/neodeskapp/neopbx/neopbx-server/backup/copies"
	"github.com/neodeskapp/neopbx/neopbx-server/backup/target"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
)

// archiveWorld is an SMS world whose archive goes to a folder target in a
// temporary folder, in a zone an hour east of UTC, so a message at 23:30
// UTC belongs to the next day.
type archiveWorld struct {
	*smsWorld
	dir        string
	targetErr  error
	passphrase string
}

// archiveServer is the server's id in the tests: the archive's folder.
const archiveServer = "a1b2c3d4"

func newArchiveWorld(t *testing.T, db *store.DB) *archiveWorld {
	t.Helper()
	w := &archiveWorld{smsWorld: newSMSWorld(t, db), dir: t.TempDir()}
	zone := time.FixedZone("CET", 3600)
	w.s.o.Archive = &Archive{DataDir: t.TempDir(),
		Target: func(_ context.Context, id int64) (target.Settings, error) {
			if w.targetErr != nil {
				return target.Settings{}, w.targetErr
			}
			if id != 7 {
				return target.Settings{}, errors.New("no such backup target")
			}
			return target.Settings{Kind: target.KindFolder, Path: w.dir}, nil
		},
		Passphrase: func(context.Context) (string, error) { return w.passphrase, nil },
		ServerID:   func(context.Context) (string, error) { return archiveServer, nil },
		TempDir:    t.TempDir(),
		Zone:       func() *time.Location { return zone },
	}
	return w
}

// setArchive saves the archive's settings as Chat settings does, with
// the backup schedule's passphrase as it is now.
func (w *archiveWorld) setArchive(targetID string, team bool) {
	w.t.Helper()
	w.tx(func(tx *store.Tx) error {
		st, err := ReadSettings(w.ctx, tx)
		if err != nil {
			return err
		}
		before := st
		st.ArchiveTargetID, st.ArchiveTeamChats = targetID, team
		if err := WriteSettings(w.ctx, tx, st, w.clock.now()); err != nil {
			return err
		}
		return w.s.SaveArchive(w.ctx, tx, before, st, w.passphrase != "")
	})
}

// folder is the archive's folder of this server on the target.
func (w *archiveWorld) folder() string { return filepath.Join(w.dir, ArchiveDir, archiveServer) }

// at moves the clock to a moment in UTC.
func (w *archiveWorld) at(month time.Month, day, hour, minute int) {
	w.clock.mu.Lock()
	w.clock.t = time.Date(2026, month, day, hour, minute, 0, 0, time.UTC)
	w.clock.mu.Unlock()
}

func (w *archiveWorld) run() int {
	w.t.Helper()
	n, err := w.s.RunArchive(w.ctx)
	if err != nil {
		w.t.Fatalf("the archive: %v", err)
	}
	return n
}

func (w *archiveWorld) status() ArchiveStatus {
	w.t.Helper()
	return must(ReadArchiveStatus(w.ctx, w.db))
}

// written lists the archive's files on the target.
func (w *archiveWorld) written() []string {
	w.t.Helper()
	entries, err := os.ReadDir(w.folder())
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		w.t.Fatal(err)
	}
	var out []string
	for _, e := range entries {
		if e.Name() != copies.Marker {
			out = append(out, e.Name())
		}
	}
	return out
}

// open reads a day's file: its transcripts and its other entries.
func (w *archiveWorld) open(name string) (dayFile, map[string][]byte) {
	w.t.Helper()
	raw, err := os.ReadFile(filepath.Join(w.folder(), name))
	if err != nil {
		w.t.Fatal(err)
	}
	var r io.Reader = bytes.NewReader(raw)
	if w.passphrase != "" {
		id, err := age.NewScryptIdentity(w.passphrase)
		if err != nil {
			w.t.Fatal(err)
		}
		if r, err = age.Decrypt(r, id); err != nil {
			w.t.Fatalf("decrypt %s: %v", name, err)
		}
	}
	gz, err := gzip.NewReader(r)
	if err != nil {
		w.t.Fatalf("%s is no gzip: %v", name, err)
	}
	tr := tar.NewReader(gz)
	var day dayFile
	files := map[string][]byte{}
	for {
		h, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			w.t.Fatal(err)
		}
		data, err := io.ReadAll(tr)
		if err != nil {
			w.t.Fatal(err)
		}
		if h.Name == "transcripts.json" {
			if err := json.Unmarshal(data, &day); err != nil {
				w.t.Fatal(err)
			}
			continue
		}
		files[h.Name] = data
	}
	return day, files
}

// bodies are the texts of a day's file, per conversation title.
func bodies(d dayFile) map[string][]string {
	out := map[string][]string{}
	for _, t := range d.Conversations {
		for _, m := range t.Messages {
			out[t.Conversation.Title] = append(out[t.Conversation.Title], m.Body)
		}
	}
	return out
}

func TestTheArchiveWritesYesterdaysConversationsWithPeopleOutside(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		w := newArchiveWorld(t, db)
		ada := w.account("ada", w.main, "user")
		w.setArchive("7", false)
		w.at(12, 6, 9, 0)
		w.inbound("493023125831", "Is my order ready?")
		c := must2v(w.s.Create(w.ctx, w.viewer(ada), act, CreateInput{Kind: KindDirect, AccountID: idText(w.ben)}))
		must(w.s.Send(w.ctx, w.viewer(ada), act, mustID(c.ID), SendInput{Body: "Lunch at noon?"}))
		// 23:30 UTC is half past midnight of 7 December in the server's zone.
		w.at(12, 6, 23, 30)
		w.inbound("493023125831", "Still there?")
		w.at(12, 7, 9, 0)
		if n := w.run(); n != 1 {
			t.Errorf("the run wrote %d days, want 1", n)
		}
		if got := w.written(); !slices.Equal(got, []string{"chat-2026-12-06.tar.gz"}) {
			t.Fatalf("the target holds %v", got)
		}
		day, files := w.open("chat-2026-12-06.tar.gz")
		want := map[string][]string{"+493023125831": {"Is my order ready?"}}
		if got := bodies(day); len(got) != 1 || !slices.Equal(got["+493023125831"], want["+493023125831"]) {
			t.Errorf("the day's messages %v, want %v (no team chat, nothing of today)", got, want)
		}
		if day.Day != "2026-12-06" || day.TimeZone != "CET" || len(files) != 0 {
			t.Errorf("the day %q in %q with files %v", day.Day, day.TimeZone, files)
		}
		if st := w.status(); st.ArchivedThrough != "2026-12-06" || st.LastError != "" || st.LastRunAt == nil {
			t.Errorf("the status %+v", st)
		}
		// The same day is not written again.
		if n := w.run(); n != 0 {
			t.Errorf("a second run wrote %d days", n)
		}
	})
}

func TestTeamChatsAndTheirFilesGoOnlyWithTheirSwitch(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		w := newArchiveWorld(t, db)
		ada := w.account("ada", w.main, "user")
		av := w.viewer(ada)
		w.setArchive("7", false)
		w.at(12, 6, 9, 0)
		c := must2v(w.s.Create(w.ctx, av, act, CreateInput{Kind: KindDirect, AccountID: idText(w.ben)}))
		must(w.s.Send(w.ctx, av, act, mustID(c.ID), SendInput{Body: "Lunch at noon?"}))
		w.at(12, 7, 9, 0)
		if n := w.run(); n != 1 || len(w.written()) != 0 {
			t.Errorf("without the switch the run wrote %d days and %v", n, w.written())
		}
		if p := must(w.s.PreferencesOf(w.ctx, ada)); p.TeamChatsArchived {
			t.Error("the chat says team chats are archived while they are not")
		}
		w.setArchive("7", true)
		if p := must(w.s.PreferencesOf(w.ctx, ada)); !p.TeamChatsArchived {
			t.Error("the chat does not say that team chats are archived")
		}
		photo := pngOf(t, 4, 3)
		f := must(w.s.Upload(w.ctx, av, act, "lunch/menu.png", photo))
		must(w.s.Send(w.ctx, av, act, mustID(c.ID), SendInput{Body: "Here is the menu", FileIDs: []string{f.ID}}))
		w.at(12, 8, 9, 0)
		if n := w.run(); n != 1 {
			t.Errorf("the run wrote %d days", n)
		}
		day, files := w.open("chat-2026-12-07.tar.gz")
		if got := bodies(day); !slices.Equal(got["Ada Test, Ben Test"], []string{"Here is the menu"}) {
			t.Errorf("the team chat in the archive %v", got)
		}
		if len(day.Conversations) == 1 && (day.Conversations[0].Conversation.Peer != nil || day.Conversations[0].Conversation.UnreadCount != 0) {
			t.Errorf("the conversation holds a reader's view: %+v", day.Conversations[0].Conversation)
		}
		if got := files["files/"+f.ID+"/menu.png"]; !bytes.Equal(got, photo) {
			t.Errorf("the file in the archive: %d bytes of %v", len(got), keys(files))
		}
	})
}

func keys(m map[string][]byte) []string {
	var out []string
	for k := range m {
		out = append(out, k)
	}
	return out
}

func TestMissedDaysAreCaughtUpOldestFirstAndAFailedDayIsTriedAgain(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		w := newArchiveWorld(t, db)
		w.setArchive("7", false)
		for _, d := range []int{6, 7, 8} {
			w.at(12, d, 9, 0)
			w.inbound("493023125831", "Order of day "+idText(int64(d)))
		}
		// The target is down: nothing is written and the mark stays.
		w.targetErr = errors.New("the SFTP server does not answer")
		w.at(12, 8, 9, 0)
		if n, err := w.s.RunArchive(w.ctx); n != 0 || err == nil {
			t.Errorf("a run against a target that is down: %d %v", n, err)
		}
		if st := w.status(); st.ArchivedThrough != "2026-12-05" || !strings.Contains(st.LastError, "does not answer") || st.LastRunAt == nil {
			t.Errorf("the status after a failed run %+v", st)
		}
		// Back the next day, the 7 December fails on the target (a folder
		// stands where its file goes): the 6th is written first, the mark
		// stops there and the error names the day.
		w.targetErr = nil
		if err := os.MkdirAll(filepath.Join(w.folder(), "chat-2026-12-07.tar.gz"), 0o700); err != nil {
			t.Fatal(err)
		}
		w.at(12, 9, 9, 0)
		if n, err := w.s.RunArchive(w.ctx); n != 1 || err == nil {
			t.Errorf("a run that fails on the second day: %d %v", n, err)
		}
		if st := w.status(); st.ArchivedThrough != "2026-12-06" || !strings.Contains(st.LastError, "2026-12-07") {
			t.Errorf("the status after the second day failed %+v", st)
		}
		if err := os.Remove(filepath.Join(w.folder(), "chat-2026-12-07.tar.gz")); err != nil {
			t.Fatal(err)
		}
		if n := w.run(); n != 2 {
			t.Errorf("the next run wrote %d days, want the 7th and the 8th", n)
		}
		want := []string{"chat-2026-12-06.tar.gz", "chat-2026-12-07.tar.gz", "chat-2026-12-08.tar.gz"}
		if got := w.written(); !slices.Equal(got, want) {
			t.Errorf("the target holds %v, want %v", got, want)
		}
		day, _ := w.open("chat-2026-12-07.tar.gz")
		if got := bodies(day)["+493023125831"]; !slices.Equal(got, []string{"Order of day 7"}) {
			t.Errorf("the 7th holds %v", got)
		}
		if st := w.status(); st.ArchivedThrough != "2026-12-08" || st.LastError != "" {
			t.Errorf("the status after the catch-up %+v", st)
		}
	})
}

func TestNothingIsArchivedWithTheArchiveOff(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		w := newArchiveWorld(t, db)
		w.at(12, 6, 9, 0)
		w.inbound("493023125831", "Is my order ready?")
		w.at(12, 8, 9, 0)
		if n := w.run(); n != 0 || len(w.written()) != 0 {
			t.Errorf("the archive is off and wrote %d days: %v", n, w.written())
		}
		if st := w.status(); st != (ArchiveStatus{}) {
			t.Errorf("the status of an archive that is off %+v", st)
		}
	})
}

func TestTheArchiveIsEncryptedWithTheBackupPassphrase(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		w := newArchiveWorld(t, db)
		w.setArchive("7", false)
		w.passphrase = "fernhill backup passphrase"
		w.at(12, 6, 9, 0)
		w.inbound("493023125831", "Is my order ready?")
		w.at(12, 7, 9, 0)
		w.run()
		if got := w.written(); !slices.Equal(got, []string{"chat-2026-12-06.tar.gz.age"}) {
			t.Fatalf("the target holds %v", got)
		}
		raw, err := os.ReadFile(filepath.Join(w.folder(), "chat-2026-12-06.tar.gz.age"))
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.HasPrefix(raw, []byte("age-encryption.org/v1")) || bytes.Contains(raw, []byte("order")) {
			t.Errorf("the file is not encrypted: %q", raw[:min(len(raw), 40)])
		}
		day, _ := w.open("chat-2026-12-06.tar.gz.age")
		if got := bodies(day)["+493023125831"]; !slices.Equal(got, []string{"Is my order ready?"}) {
			t.Errorf("the decrypted day holds %v", got)
		}
		// A passphrase that does not open writes nothing in plain.
		w.s.o.Archive.Passphrase = func(context.Context) (string, error) { return "", errors.New("the passphrase does not open") }
		w.at(12, 7, 10, 0)
		w.inbound("493023125831", "Hello?")
		w.at(12, 8, 9, 0)
		if _, err := w.s.RunArchive(w.ctx); err == nil || len(w.written()) != 1 || w.status().ArchivedThrough != "2026-12-06" {
			t.Errorf("an unreadable passphrase: %v, wrote %v", err, w.written())
		}
	})
}

func must2v[T any](v T, _ bool, err error) T {
	if err != nil {
		panic(err)
	}
	return v
}

func TestSwitchingTheArchiveOnSendsNothingFromBefore(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		w := newArchiveWorld(t, db)
		ada := w.account("ada", w.main, "user")
		av := w.viewer(ada)
		w.at(1, 5, 9, 0)
		c := must2v(w.s.Create(w.ctx, av, act, CreateInput{Kind: KindDirect, AccountID: idText(w.ben)}))
		must(w.s.Send(w.ctx, av, act, mustID(c.ID), SendInput{Body: "private, January"}))
		w.inbound("493023125831", "a customer in January")
		w.at(12, 6, 9, 0)
		w.inbound("493023125831", "a customer the day before")
		w.at(12, 7, 8, 0)
		w.inbound("493023125831", "a customer before the switch")
		must(w.s.Send(w.ctx, av, act, mustID(c.ID), SendInput{Body: "the team before the switch"}))
		w.at(12, 7, 9, 0)
		w.setArchive("7", true)
		if n := w.run(); n != 0 || len(w.written()) != 0 {
			t.Errorf("switching on wrote %d days: %v", n, w.written())
		}
		if st := w.status(); st.ArchivedThrough != "2026-12-06" {
			t.Errorf("the mark after switching on %+v, want the day before", st)
		}
		w.at(12, 7, 10, 0)
		must(w.s.Send(w.ctx, av, act, mustID(c.ID), SendInput{Body: "the team after the switch"}))
		w.at(12, 8, 9, 0)
		if n := w.run(); n != 1 {
			t.Errorf("the next day the run wrote %d days, want 1", n)
		}
		if got := w.written(); !slices.Equal(got, []string{"chat-2026-12-07.tar.gz"}) {
			t.Fatalf("the target holds %v", got)
		}
		got := bodies(w.day("chat-2026-12-07.tar.gz"))
		if !slices.Equal(got["+493023125831"], []string{"a customer before the switch"}) ||
			!slices.Equal(got["Ada Test, Ben Test"], []string{"the team after the switch"}) || len(got) != 2 {
			t.Errorf("the first day holds %v; the day it was switched on goes, the team's messages only from the switch on", got)
		}
	})
}

func TestDaysWhileTheArchiveWasOffAreNotCaughtUp(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		w := newArchiveWorld(t, db)
		ada := w.account("ada", w.main, "user")
		av := w.viewer(ada)
		w.at(12, 1, 9, 0)
		w.setArchive("7", true)
		w.inbound("493023125831", "first")
		w.at(12, 2, 9, 0)
		w.run()
		w.setArchive("", true)
		w.at(12, 3, 9, 0)
		c := must2v(w.s.Create(w.ctx, av, act, CreateInput{Kind: KindDirect, AccountID: idText(w.ben)}))
		must(w.s.Send(w.ctx, av, act, mustID(c.ID), SendInput{Body: "written while the archive was off"}))
		w.inbound("493023125831", "a customer while the archive was off")
		w.at(12, 4, 9, 0)
		if n := w.run(); n != 0 {
			t.Errorf("the archive is off and went through %d days", n)
		}
		w.at(12, 10, 9, 0)
		w.inbound("493023125831", "a customer the day it went on again")
		w.setArchive("7", true)
		w.at(12, 11, 9, 0)
		w.run()
		if got := w.written(); !slices.Equal(got, []string{"chat-2026-12-01.tar.gz", "chat-2026-12-10.tar.gz"}) {
			t.Errorf("the target holds %v, want the day before it went off and the day it went on again", got)
		}
	})
}

func TestTeamMessagesFromBeforeTheSwitchStayOut(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		w := newArchiveWorld(t, db)
		ada := w.account("ada", w.main, "user")
		av := w.viewer(ada)
		w.at(12, 5, 9, 0)
		w.setArchive("7", false)
		c := must2v(w.s.Create(w.ctx, av, act, CreateInput{Kind: KindDirect, AccountID: idText(w.ben)}))
		w.at(12, 7, 8, 0)
		must(w.s.Send(w.ctx, av, act, mustID(c.ID), SendInput{Body: "before the switch"}))
		w.inbound("493023125831", "a customer")
		w.at(12, 7, 10, 0)
		w.setArchive("7", true)
		w.at(12, 7, 11, 0)
		must(w.s.Send(w.ctx, av, act, mustID(c.ID), SendInput{Body: "after the switch"}))
		w.at(12, 8, 9, 0)
		w.run()
		// Off and on again: a new start.
		w.at(12, 8, 10, 0)
		w.setArchive("7", false)
		w.at(12, 8, 11, 0)
		must(w.s.Send(w.ctx, av, act, mustID(c.ID), SendInput{Body: "while the switch was off"}))
		w.at(12, 8, 12, 0)
		w.setArchive("7", true)
		w.at(12, 8, 13, 0)
		must(w.s.Send(w.ctx, av, act, mustID(c.ID), SendInput{Body: "on again"}))
		w.at(12, 9, 9, 0)
		w.run()
		if got := bodies(w.day("chat-2026-12-07.tar.gz")); !slices.Equal(got["Ada Test, Ben Test"], []string{"after the switch"}) ||
			!slices.Equal(got["+493023125831"], []string{"a customer"}) {
			t.Errorf("the 7th holds %v", got)
		}
		if got := bodies(w.day("chat-2026-12-08.tar.gz")); !slices.Equal(got["Ada Test, Ben Test"], []string{"on again"}) {
			t.Errorf("the 8th holds %v", got)
		}
	})
}

func TestARemovedPassphraseStopsTheArchiveUntilItIsSavedAgain(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		w := newArchiveWorld(t, db)
		w.passphrase = "set when the admin saved"
		w.setArchive("7", false)
		w.at(12, 6, 9, 0)
		w.inbound("493023125831", "one")
		w.at(12, 7, 9, 0)
		w.run()
		w.passphrase = ""
		w.inbound("493023125831", "two")
		w.at(12, 8, 9, 0)
		if _, err := w.s.RunArchive(w.ctx); !errors.Is(err, ErrArchivePassphraseGone) {
			t.Errorf("a run without the passphrase it was saved with: %v", err)
		}
		if got := w.written(); !slices.Equal(got, []string{"chat-2026-12-06.tar.gz.age"}) {
			t.Errorf("the target holds %v; nothing goes plain", got)
		}
		if st := w.status(); st.ArchivedThrough != "2026-12-06" || !st.Failed || !strings.Contains(st.LastError, "no passphrase any more") {
			t.Errorf("the status %+v", st)
		}
		// A save that confirms it (Chat settings with the warning shown and
		// its box ticked) archives plain.
		w.setArchive("7", false)
		w.run()
		if got := w.written(); !slices.Equal(got, []string{"chat-2026-12-06.tar.gz.age", "chat-2026-12-07.tar.gz"}) {
			t.Errorf("after saving again the target holds %v", got)
		}
		if got := bodies(w.day("chat-2026-12-07.tar.gz"))["+493023125831"]; !slices.Equal(got, []string{"two"}) {
			t.Errorf("the 7th holds %v", got)
		}
	})
}

func TestADayOnTheTargetAlreadyGetsASecondNameAndOtherServersAreLeftAlone(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		w := newArchiveWorld(t, db)
		w.setArchive("7", false)
		w.inbound("493023125831", "ours")
		other := filepath.Join(w.dir, ArchiveDir, "ffff0000")
		for _, p := range []string{filepath.Join(other, "chat-2026-12-06.tar.gz"), filepath.Join(w.folder(), "chat-2026-12-06.tar.gz")} {
			if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(p, []byte("there before"), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		w.at(12, 7, 9, 0)
		w.run()
		if got := w.written(); !slices.Equal(got, []string{"chat-2026-12-06-2.tar.gz", "chat-2026-12-06.tar.gz"}) {
			t.Fatalf("the target holds %v", got)
		}
		for _, p := range []string{filepath.Join(other, "chat-2026-12-06.tar.gz"), filepath.Join(w.folder(), "chat-2026-12-06.tar.gz")} {
			if raw, _ := os.ReadFile(p); string(raw) != "there before" {
				t.Errorf("%s was overwritten", p)
			}
		}
		if got := bodies(w.day("chat-2026-12-06-2.tar.gz"))["+493023125831"]; !slices.Equal(got, []string{"ours"}) {
			t.Errorf("the second name holds %v", got)
		}
		if st := w.status(); st.SecondName != "chat-2026-12-06-2.tar.gz" {
			t.Errorf("the status does not name the second name: %+v", st)
		}
	})
}

func TestYesterdayIsWrittenFromFivePastMidnight(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		w := newArchiveWorld(t, db)
		w.setArchive("7", false)
		w.inbound("493023125831", "late")
		// 23:04 UTC is 00:04 of the 7th in the server's zone.
		w.at(12, 6, 23, 4)
		if n := w.run(); n != 0 {
			t.Errorf("at 00:04 the run wrote %d days", n)
		}
		w.at(12, 6, 23, 5)
		if n := w.run(); n != 1 || len(w.written()) != 1 {
			t.Errorf("at 00:05 the run wrote %d days: %v", n, w.written())
		}
	})
}

func TestARunWritesAtMostThirtyDays(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		w := newArchiveWorld(t, db)
		w.at(11, 1, 9, 0)
		w.setArchive("7", false)
		w.inbound("493023125831", "first of November")
		w.at(12, 6, 9, 0)
		w.inbound("493023125831", "sixth of December")
		w.at(12, 8, 9, 0)
		if n := w.run(); n != maxArchiveDays || w.status().ArchivedThrough != "2026-11-30" {
			t.Errorf("the first run went through %d days to %s", n, w.status().ArchivedThrough)
		}
		if n := w.run(); n != 7 || w.status().ArchivedThrough != "2026-12-07" {
			t.Errorf("the second run went through %d days to %s", n, w.status().ArchivedThrough)
		}
		if got := w.written(); !slices.Equal(got, []string{"chat-2026-11-01.tar.gz", "chat-2026-12-06.tar.gz"}) {
			t.Errorf("the target holds %v", got)
		}
	})
}

func TestAConversationDeletedWhileTheDayIsWrittenStaysOut(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		w := newArchiveWorld(t, db)
		w.setArchive("7", false)
		w.inbound("493023125831", "keep")
		w.inbound("493023125832", "deleted meanwhile")
		var gone int64
		if err := db.QueryRow(w.ctx, `SELECT c.id FROM chat_conversations c JOIN chat_contacts k ON k.id = c.contact_id WHERE k.address = ?`, "+493023125832").Scan(&gone); err != nil {
			t.Fatal(err)
		}
		once := false
		defer func(old func()) { beforeArchiveUpload = old }(beforeArchiveUpload)
		beforeArchiveUpload = func() {
			if !once {
				once = true
				if _, err := db.Exec(w.ctx, `DELETE FROM chat_conversations WHERE id = ?`, gone); err != nil {
					t.Error(err)
				}
			}
		}
		w.at(12, 7, 9, 0)
		w.run()
		if got := bodies(w.day("chat-2026-12-06.tar.gz")); len(got) != 1 || !slices.Equal(got["+493023125831"], []string{"keep"}) {
			t.Errorf("the day holds %v", got)
		}
	})
}

// day reads the transcripts of a day's file.
func (w *archiveWorld) day(name string) dayFile {
	w.t.Helper()
	d, _ := w.open(name)
	return d
}

// While the folder of the archive's target is not the one with the files
// written before, as with its drive away or after the target was pointed
// elsewhere, no day is written beside them and none counts as archived, so
// retention keeps its chats (#2812).
func TestNoChatIsArchivedBesideADriveThatIsAway(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		w := newArchiveWorld(t, db)
		if _, err := db.Exec(w.ctx, `INSERT INTO backup_targets (id, name, kind, settings, created_at, updated_at) VALUES (7, 'NAS', 'folder', '{}', ?, ?)`,
			store.TimeValue(w.clock.now()), store.TimeValue(w.clock.now())); err != nil {
			t.Fatal(err)
		}
		w.dir = filepath.Join(w.dir, "drive")
		first := w.dir
		w.setArchive("7", false)
		w.inbound("493023125831", "the 6th")
		w.at(12, 7, 9, 0)
		w.run()
		w.inbound("493023125831", "the 7th")
		away := func(what, was string) {
			t.Helper()
			if n, err := w.s.RunArchive(w.ctx); n != 0 || !errors.Is(err, copies.ErrAway) {
				t.Errorf("%s: the run wrote %d days, %v", what, n, err)
			}
			if st := w.status(); st.ArchivedThrough != "2026-12-06" || !st.Failed {
				t.Errorf("%s: the status %+v", what, st)
			}
			want := []copies.AwayPlace{{TargetID: 7, Target: "NAS", Feature: ArchiveDir, Place: w.dir, Was: was, Folder: ArchiveDir + "/" + archiveServer}}
			if p, err := copies.AwayPlaces(w.ctx, db); err != nil || !slices.Equal(p, want) {
				t.Errorf("%s: away are %+v, %v", what, p, err)
			}
			w.retain(1)
			if got := w.left(); !slices.Equal(got, []string{"the 7th"}) {
				t.Errorf("%s: retention left %v, want the chats without an archive", what, got)
			}
		}
		if err := os.Rename(first, first+"-off"); err != nil {
			t.Fatal(err)
		}
		w.at(12, 12, 9, 0)
		away("the drive is away", "")
		if err := os.MkdirAll(w.folder(), 0o700); err != nil {
			t.Fatal(err)
		}
		away("on the empty mount point", "")
		w.dir = first + "2"
		away("pointed at another folder", first)
		// Admin home hears that it is back also with the archive off
		w.dir = first + "-off"
		if err := os.RemoveAll(first); err != nil {
			t.Fatal(err)
		}
		if err := os.Rename(first+"-off", first); err != nil {
			t.Fatal(err)
		}
		w.dir = first
		w.setArchive("", false)
		w.run()
		if p, err := copies.AwayPlaces(w.ctx, db); err != nil || len(p) != 0 {
			t.Errorf("once it is back away are %v, %v", p, err)
		}
	})
}

// An archive from before the server kept which file it wrote last learns it
// from the target at the next run, also with no day to write, so a drive that
// goes away after that is noticed (#2812).
func TestAnArchiveFromBeforeLearnsItsLastFile(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		w := newArchiveWorld(t, db)
		w.dir = filepath.Join(w.dir, "drive")
		w.setArchive("7", false)
		w.inbound("493023125831", "the 6th")
		w.at(12, 7, 9, 0)
		w.run()
		if _, err := db.Exec(w.ctx, `DELETE FROM server_config WHERE key LIKE 'backup_target.%' OR key LIKE 'chat.archive_last_file.%'`); err != nil {
			t.Fatal(err)
		}
		if err := os.Remove(filepath.Join(w.folder(), copies.Marker)); err != nil {
			t.Fatal(err)
		}
		w.at(12, 7, 10, 0)
		w.run()
		if err := os.Rename(w.dir, w.dir+"-off"); err != nil {
			t.Fatal(err)
		}
		w.inbound("493023125831", "the 7th")
		w.at(12, 8, 9, 0)
		if n, err := w.s.RunArchive(w.ctx); n != 0 || !errors.Is(err, copies.ErrAway) {
			t.Errorf("wrote %d days beside the drive, %v", n, err)
		}
	})
}
