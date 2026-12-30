package console

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/backup/found"
	"github.com/neodeskapp/neopbx/neopbx-server/bridges"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/fax"
	"github.com/neodeskapp/neopbx/neopbx-server/meetings"
	"github.com/neodeskapp/neopbx/neopbx-server/voicemail"
)

// lostWorld is a server whose database was put back to before some files
// were made.
type lostWorld struct {
	*server
	t           *testing.T
	owner       *client
	media, nas  string
	target, box string
	faxBox      int64
	wav         []byte
}

const (
	lostMessage = "00112233445566778899aabb"
	lostFax     = "00112233445566778899aabbccddeeff"
	lostRec     = "0011223344556677"
	planted     = "0011223344556688"
)

func testWAV(seconds int) []byte {
	data := make([]byte, 16000*seconds)
	head := []byte("RIFF\x00\x00\x00\x00WAVEfmt \x10\x00\x00\x00\x01\x00\x01\x00\x40\x1f\x00\x00\x80\x3e\x00\x00\x02\x00\x10\x00data")
	n := len(data)
	return append(append(head, byte(n), byte(n>>8), byte(n>>16), byte(n>>24)), data...)
}

// file writes one on the server or on the target that is as old as age.
func (w *lostWorld) file(root, name string, data []byte, age time.Duration) string {
	w.t.Helper()
	p := filepath.Join(root, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(p), 0o750); err != nil {
		w.t.Fatal(err)
	}
	if err := os.WriteFile(p, data, 0o640); err != nil {
		w.t.Fatal(err)
	}
	at := w.clock.Now().Add(-age)
	for _, path := range []string{p, filepath.Dir(p)} {
		if err := os.Chtimes(path, at, at); err != nil {
			w.t.Fatal(err)
		}
	}
	return p
}

func newLostWorld(t *testing.T, db *store.DB) *lostWorld {
	media := t.TempDir()
	return lostWorldOn(t, db, newServer(t, db, map[string]string{"NEOPBX_MEDIA_DIR": media}), media)
}

func lostWorldOn(t *testing.T, db *store.DB, s *server, media string) *lostWorld {
	t.Helper()
	w := &lostWorld{server: s, t: t, owner: s.setup(), media: media, nas: t.TempDir(), wav: testWAV(3)}
	main := defaultDepartment(t, w.owner)
	w.owner.stepUp(ownerPassword)
	_, w.box = vmExtension(t, s, w.owner, "201", "Ben", main, "")
	w.target = w.owner.do("POST", "/api/backup-targets", map[string]any{"name": "NAS", "kind": "folder", "path": w.nas, "own_disk": true}).want(t, 201, "target").data()["id"].(string)
	if err := db.QueryRow(t.Context(), `SELECT id FROM fax_boxes ORDER BY id LIMIT 1`).Scan(&w.faxBox); err != nil {
		id := w.owner.do("POST", "/api/fax-boxes", map[string]any{"name": "Office", "kind": "shared", "department_id": main, "number": "880"}).want(t, 201, "fax box").data()["id"].(string)
		w.faxBox = vmID(t, id)
	}
	// Everything so far is from before the backup
	for _, table := range []string{"voicemail_boxes", "fax_boxes"} {
		if _, err := db.Exec(t.Context(), `UPDATE `+table+` SET created_at = ?`, store.TimeValue(w.clock.Now().AddDate(0, 0, -90))); err != nil {
			t.Fatal(err)
		}
	}
	return w
}

// archived makes a recording that went to the target and that the database
// does not know any more.
func (w *lostWorld) archived(id string, age time.Duration) {
	w.t.Helper()
	local := addRecording(w.t, w.server, id, defaultDepartment(w.t, w.owner))
	w.owner.do("PATCH", "/api/recordings/settings", map[string]any{"archive_target_id": w.target, "archive_after_days": 1}).want(w.t, 200, "archive")
	if _, err := w.db.Exec(w.t.Context(), `UPDATE recordings SET started_at = '2020-01-01T00:00:00.000Z' WHERE id = ?`, id); err != nil {
		w.t.Fatal(err)
	}
	if n, err := w.srv.deps.Recording.RunArchive(w.t.Context(), nil); err != nil || n != 1 {
		w.t.Fatalf("archived %d: %v", n, err)
	}
	copied, at := filepath.Join(w.nas, copyFile(w.t, w.db, id)), w.clock.Now().Add(-age)
	if err := errors.Join(os.Chtimes(copied, at, at), os.Remove(local)); err != nil {
		w.t.Fatal(err)
	}
	if _, err := w.db.Exec(w.t.Context(), `DELETE FROM recordings WHERE id = ?`, id); err != nil {
		w.t.Fatal(err)
	}
}

// putBack tells the server at its start that the database is from ago.
func (w *lostWorld) putBack(ago time.Duration) {
	w.t.Helper()
	if _, err := found.Look(w.t.Context(), w.db, w.t.TempDir(), "0011223344556677", w.clock.Now().Add(-ago), false, w.clock.Now()); err != nil {
		w.t.Fatal(err)
	}
}

func (w *lostWorld) housekeeping() {
	w.t.Helper()
	d := w.srv.Deps()
	if _, err := d.Voicemail.Housekeeping(w.t.Context(), nil); err != nil {
		w.t.Fatal(err)
	}
	if _, err := d.Recording.RunRetention(w.t.Context(), nil); err != nil {
		w.t.Fatal(err)
	}
}

func (w *lostWorld) list() map[string]map[string]any {
	w.t.Helper()
	if err := w.srv.Deps().Found.Scan(w.t.Context()); err != nil {
		w.t.Fatal(err)
	}
	out := map[string]map[string]any{}
	for _, it := range w.owner.do("GET", "/api/backups/found-files", nil).want(w.t, 200, "found files").data()["items"].([]any) {
		m := it.(map[string]any)
		out[m["id"].(string)] = m
	}
	return out
}

func there(paths ...string) (n int) {
	for _, p := range paths {
		if _, err := os.Stat(p); err == nil {
			n++
		}
	}
	return n
}

// After a restore nothing the database does not know is deleted, on the
// server or on a target; an admin sees it, takes back in what says whose it
// is, also past its retention, or removes it for good. Without a restore what
// a crash left goes as before (#2755, #2801).
func TestARestoreKeepsAndListsTheFilesItsDatabaseDoesNotKnow(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		w := newLostWorld(t, db)
		ctx := t.Context()
		const day = 24 * time.Hour
		stray := w.file(w.media, "voicemail/messages/"+w.box+"/"+strings.Repeat("ab", 12)+".wav", w.wav, 2*time.Hour)
		w.housekeeping()
		if there(stray) != 0 {
			t.Error("without a restore a file a crash left stays")
		}

		message := w.file(w.media, "voicemail/messages/"+w.box+"/"+lostMessage+".wav", w.wav, 10*day)
		greeting := w.file(w.media, "voicemail/greetings/"+strings.Repeat("cd", 8)+"/sound.wav", w.wav, 10*day)
		paper := w.file(w.media, "fax/"+lostFax+"/fax.pdf", []byte("%PDF-1.4\n1 0 obj<</Type /Page /A 1>>endobj"), 10*day)
		rec := w.file(w.media, "recordings/2026/12/"+lostRec+".wav", w.wav, 10*day)
		chatFile := w.file(w.media, "chat/00/"+lostFax, []byte("x"), 10*day)
		all := []string{message, greeting, paper, rec, chatFile}

		w.owner.do("PATCH", "/api/voicemail/settings", map[string]any{"retention_days": 7}).want(t, 200, "retention")
		w.putBack(20 * day)
		w.housekeeping()
		if n := there(all...); n != len(all) {
			t.Fatalf("%d of %d files are left after a restore", n, len(all))
		}
		items := w.list()
		for id, adopt := range map[string]bool{"voicemail:" + lostMessage: true, "greeting:" + strings.Repeat("cd", 8): false, "fax:" + lostFax: false,
			"recording:" + lostRec: true, "chat_file:" + lostFax: false} {
			if it := items[id]; it == nil || it["can_adopt"] != adopt {
				t.Errorf("%s is listed as %v, want can_adopt %v", id, it, adopt)
			}
		}
		if it := items["voicemail:"+lostMessage]; it != nil && it["into"] != "201 Ben" {
			t.Errorf("the message goes to %v", it["into"])
		}

		says := func(c *client) map[string]any {
			return homeAttentionMap(t, c.do("GET", "/api/console/home", nil).want(t, 200, "home").data())["files_without_entry"]
		}
		if item := says(w.owner); item == nil || item["count"].(float64) != float64(len(items)) || item["details"].(map[string]any)["kept_until"] == "" {
			t.Errorf("Admin home says %v", item)
		}
		token := func(perms ...string) *client {
			c := w.client("192.0.2.84")
			c.bearer = w.owner.do("POST", "/api/tokens", map[string]any{"name": strings.Join(perms, " "), "permissions": perms}).want(t, 201, "token").data()["token"].(string)
			return c
		}
		if item := says(token("server.config")); item != nil {
			t.Errorf("without backup.view one reads %v", item)
		}

		// Neither a script nor somebody without the right touches them
		ids := map[string]any{"ids": []string{"voicemail:" + lostMessage}}
		for _, what := range []string{"adopt", "remove"} {
			path := "/api/backups/found-files/" + what
			if a := token("backup.view").do("POST", path, ids); a.status != 403 {
				t.Errorf("%s with backup.view: %d", what, a.status)
			}
			if a := token("backup.restore").do("POST", path, ids); a.status != 403 || a.code() != "found_files_need_console" {
				t.Errorf("%s with a token: %d %s", what, a.status, a.raw)
			}
		}
		change := func(what string, ids ...string) (float64, string) {
			t.Helper()
			a := w.owner.do("POST", "/api/backups/found-files/"+what, map[string]any{"ids": ids}).want(t, 200, what).data()
			raw, _ := json.Marshal(a["failed"])
			return a["done"].(float64), string(raw)
		}
		if n, failed := change("adopt", "voicemail:"+lostMessage, "recording:"+lostRec, "fax:"+lostFax, "voicemail:gone"); n != 2 ||
			!strings.Contains(failed, "found_file_no_owner") || !strings.Contains(failed, "found_file_gone") {
			t.Errorf("%v were taken in, the others: %s", n, failed)
		}
		messages := w.owner.do("GET", "/api/voicemail/boxes/"+w.box+"/messages", nil).want(t, 200, "messages").data()["items"].([]any)
		if len(messages) != 1 || messages[0].(map[string]any)["duration_ms"].(float64) != 3000 {
			t.Errorf("the mailbox holds %v", messages)
		}
		r := w.owner.do("GET", "/api/recordings/"+lostRec, nil).want(t, 200, "recording").data()
		if r["state"] != "ready" || r["duration_ms"].(float64) != 3000 || r["reason"] != "recovered" {
			t.Errorf("the recording is %v", r)
		}
		if a := w.owner.do("GET", "/api/recordings/"+lostRec+"/audio", nil); a.status != 200 {
			t.Errorf("the recording plays with %d", a.status)
		}
		// Ten days old with a retention of seven: it stays while the server
		// keeps such files, and goes for its age afterwards
		w.housekeeping()
		if there(message) != 1 {
			t.Error("a message taken back in went for its age at once")
		}

		if n, failed := change("remove", "greeting:"+strings.Repeat("cd", 8), "chat_file:"+lostFax, "fax:"+lostFax); n != 3 || failed != "[]" {
			t.Errorf("%v were removed, %s", n, failed)
		}
		if there(greeting, chatFile, paper) != 0 || there(message, rec) != 2 {
			t.Error("the wrong files were removed")
		}
		// What has an entry by now is not removed any more
		if n, failed := change("remove", "voicemail:"+lostMessage, "recording:"+lostRec); n != 0 || !strings.Contains(failed, "found_file_gone") || there(message, rec) != 2 {
			t.Errorf("%v with an entry were removed, %s", n, failed)
		}
		// One that got its entry after the last look stays too
		again := []string{"voicemail:" + strings.Repeat("56", 12), "recording:8899aabbccddeeff"}
		vmFile, recFile := "voicemail/messages/"+w.box+"/"+strings.Repeat("56", 12)+".wav", "recordings/2026/12/8899aabbccddeeff.wav"
		raced := []string{w.file(w.media, vmFile, w.wav, 10*day), w.file(w.media, recFile, w.wav, 10*day)}
		if items := w.list(); len(items) != 2 {
			t.Fatalf("listed are %v", items)
		}
		at := store.TimeValue(w.clock.Now())
		if _, err := db.Exec(ctx, `INSERT INTO voicemail_messages (box_id, received_at, duration_ms, size_bytes, file) VALUES (?, ?, 3000, 10, ?)`, vmID(t, w.box), at, vmFile); err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec(ctx, `INSERT INTO recordings (id, call_id, reason, started_at, state, file, created_at) VALUES ('8899aabbccddeeff', '', 'rule', ?, 'ready', ?, ?)`, at, recFile, at); err != nil {
			t.Fatal(err)
		}
		if n, _ := change("remove", again...); n != 0 || there(raced...) != 2 {
			t.Errorf("%v files that got an entry since the last look were removed, %d are left", n, there(raced...))
		}
		if len(w.list()) != 0 || says(w.owner) != nil {
			t.Error("something is listed after all was taken in or removed")
		}
		var actions int
		if err := db.QueryRow(ctx, `SELECT COUNT(*) FROM audit_log WHERE action IN ('backup.files_adopted', 'backup.files_removed')`).Scan(&actions); err != nil || actions != 3 {
			t.Errorf("%d audit entries, %v", actions, err)
		}

		// The time is over: what nobody took in goes as before
		late := w.file(w.media, "voicemail/messages/"+w.box+"/"+strings.Repeat("ef", 12)+".wav", w.wav, 2*time.Hour)
		if err := db.DeleteConfig(ctx, "backup.database_mark"); err != nil {
			t.Fatal(err)
		}
		if _, err := found.Look(ctx, db, t.TempDir(), "0011223344556677", w.clock.Now().Add(-60*day), false, w.clock.Now().Add(-31*day)); err != nil {
			t.Fatal(err)
		}
		w.housekeeping()
		if there(late, message) != 0 {
			t.Error("files without an entry, or past their retention, stay for ever")
		}
	})
}

// Copies on a target that were made after the backup are listed and taken
// back in: a message, a fax and a recording that are not on the server any
// more, and the copy of a recording the database takes to be on the server.
// Copies from before the backup, kept on purpose, are not listed, and a
// mailbox made after the restore gets nobody else's messages.
func TestCopiesMadeAfterTheBackupComeBack(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		w := newLostWorld(t, db)
		ctx := t.Context()
		d := w.srv.Deps()
		const day = 24 * time.Hour
		id, err := bridges.ServerID(ctx, db)
		if err != nil {
			t.Fatal(err)
		}
		at := func(ago time.Duration) string { return w.clock.Now().UTC().Add(-ago).Format("20060102-150405") }
		kept := strings.Repeat("12", 12)
		w.file(w.nas, "voicemail/"+id+"/voicemail-"+at(40*day)+"-201-box"+w.box+"-"+kept+".wav", w.wav, 40*day)
		w.file(w.nas, "voicemail/"+id+"/voicemail-"+at(5*day)+"-201-box"+w.box+"-"+lostMessage+".wav", w.wav, 5*day)
		// The same from a file this server never archived (#2945)
		w.file(w.nas, "voicemail/"+id+"/voicemail-"+at(5*day)+"-201-box"+w.box+"-"+strings.Repeat("9a", 12)+".wav", w.wav, 5*day)
		w.file(w.nas, "voicemail/"+id+"/voicemail-"+at(5*day)+"-202-"+strings.Repeat("34", 12)+".wav", w.wav, 5*day)
		// From before the name had the mailbox's id: the number was Ben's in
		// the backup and may have been somebody else's by then
		w.file(w.nas, "voicemail/"+id+"/voicemail-"+at(5*day)+"-201-"+strings.Repeat("78", 12)+".wav", w.wav, 5*day)
		pdf := []byte("%PDF-1.4\n1 0 obj<</Type /Page /A 1>>endobj 2 0 obj<</Type /Page /A 1>>endobj")
		faxCopy := w.file(w.nas, "fax/"+id+"/fax-"+at(5*day)+"-out-box"+idString(w.faxBox)+"-"+lostFax+".pdf", pdf, 5*day)
		// The server's next run notes which of these older copies are its own
		if _, err := db.Exec(ctx, `INSERT INTO voicemail_messages (box_id, received_at, duration_ms, size_bytes, file, archived_at, archive_target_id, archive_name) VALUES (?, ?, 3000, ?, ?, ?, ?, ?)`,
			vmID(t, w.box), store.TimeValue(w.clock.Now().Add(-5*day)), len(w.wav), "voicemail/messages/"+w.box+"/"+lostMessage+".wav", store.TimeValue(w.clock.Now().Add(-5*day)), vmID(t, w.target),
			"voicemail-"+at(5*day)+"-201-box"+w.box+"-"+lostMessage+".wav"); err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec(ctx, `INSERT INTO faxes (box_id, department_id, direction, status, file, file_bytes, created_at, finished_at, archived_at, archive_target_id, archive_name)
			SELECT id, department_id, 'out', 'sent', ?, ?, ?, ?, ?, ?, ? FROM fax_boxes WHERE id = ?`, lostFax, len(pdf), store.TimeValue(w.clock.Now().Add(-5*day)), store.TimeValue(w.clock.Now().Add(-5*day)),
			store.TimeValue(w.clock.Now().Add(-5*day)), vmID(t, w.target), filepath.Base(faxCopy), w.faxBox); err != nil {
			t.Fatal(err)
		}
		onServer := []string{w.file(w.media, "voicemail/messages/"+w.box+"/"+lostMessage+".wav", w.wav, 5*day), w.file(w.media, "fax/"+lostFax+"/fax.pdf", pdf, 5*day)}
		if _, err := d.Voicemail.RunArchive(ctx); err != nil {
			t.Fatal(err)
		}
		if _, err := d.Fax.RunArchive(ctx); err != nil {
			t.Fatal(err)
		}
		for _, q := range []string{`DELETE FROM voicemail_messages`, `DELETE FROM faxes`} {
			if _, err := db.Exec(ctx, q); err != nil {
				t.Fatal(err)
			}
		}
		if err := errors.Join(os.Remove(onServer[0]), os.RemoveAll(filepath.Dir(onServer[1]))); err != nil {
			t.Fatal(err)
		}
		w.file(w.media, "voicemail/messages/.neopbx-files", []byte("x"), 0)
		w.file(w.media, "fax/.neopbx-files", []byte("x"), 0)
		// One the server archived, and a file somebody put there under a name
		// from before copies said what they were made of (#2926)
		w.archived(lostRec, 5*day)
		w.file(w.nas, "recordings/"+id+"/"+planted+".wav", w.wav, 5*day)
		// In the folder all servers shared, which no list of this one names
		w.file(w.nas, "recordings/0123456789abcdef.wav", w.wav, 5*day)
		moved := "8899aabbccddeeff"
		sum := sha256.Sum256(w.wav)
		w.file(w.nas, "recordings/"+moved+".wav", w.wav, 5*day)
		if _, err := db.Exec(ctx, `INSERT INTO recordings (id, call_id, reason, started_at, state, file, size_bytes, sha256, duration_ms, channels, created_at)
			VALUES (?, 'c1', 'rule', ?, 'ready', ?, 48044, ?, 3000, 1, ?)`, moved, store.TimeValue(w.clock.Now().Add(-30*day)), "recordings/2026/11/"+moved+".wav", hex.EncodeToString(sum[:]),
			store.TimeValue(w.clock.Now().Add(-30*day))); err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(filepath.Join(w.media, "recordings"), 0o750); err != nil {
			t.Fatal(err)
		}
		// So the folder counts as the one with the recordings
		w.file(w.media, "recordings/.neopbx-files", []byte("x"), 0)
		w.putBack(20 * day)
		// Extension 202 is a new one since
		_, _ = vmExtension(t, w.server, w.owner, "202", "Eve", defaultDepartment(t, w.owner), "")

		items := w.list()
		var got []string
		for id := range items {
			got = append(got, id)
		}
		slices.Sort(got)
		want := []string{"fax:" + lostFax, "recording:" + lostRec, "recording:" + planted, "recording:" + moved, "voicemail:" + lostMessage, "voicemail:" + strings.Repeat("34", 12), "voicemail:" + strings.Repeat("78", 12), "voicemail:" + strings.Repeat("9a", 12)}
		if !slices.Equal(got, want) {
			t.Fatalf("listed are %v, want %v", got, want)
		}
		if it := items["voicemail:"+strings.Repeat("34", 12)]; it["can_adopt"] != false || it["into"] != "" {
			t.Errorf("a message for 202 of before would go to the new 202: %v", it)
		}
		for _, id := range []string{"voicemail:" + strings.Repeat("9a", 12), "recording:" + planted} {
			if it := items[id]; it["can_adopt"] != false || it["reason"] != "unproven" || it["into"] != "" {
				t.Errorf("a file this server did not archive is listed as %v", it)
			}
		}
		if it := items["voicemail:"+strings.Repeat("78", 12)]; it["can_adopt"] != false || it["into"] != "" {
			t.Errorf("a message goes into a mailbox by its number alone: %v", it)
		}
		// The copy of a recording that has an entry may be the only one
		a := w.owner.do("POST", "/api/backups/found-files/remove", map[string]any{"ids": []string{"recording:" + moved}}).want(t, 200, "remove").data()
		if a["done"].(float64) != 0 || there(filepath.Join(w.nas, "recordings", moved+".wav")) != 1 {
			t.Errorf("the copy of a recording with an entry was removed: %v", a)
		}
		a = w.owner.do("POST", "/api/backups/found-files/adopt", map[string]any{"ids": want}).want(t, 200, "adopt").data()
		if a["done"].(float64) != 4 || len(a["failed"].([]any)) != 4 {
			t.Fatalf("taken in: %v", a)
		}
		var details string
		if err := db.QueryRow(ctx, `SELECT details FROM audit_log WHERE action = 'backup.files_adopted'`).Scan(&details); err != nil || !strings.Contains(details, lostMessage+".wav (201 Ben)") {
			t.Errorf("the audit log does not say where the files went: %s, %v", details, err)
		}
		list, _, err := voicemail.ListMessages(ctx, db, vmID(t, w.box), voicemail.MessageFilter{}, 10, 0)
		if err != nil || len(list) != 1 {
			t.Fatalf("the mailbox holds %v, %v", list, err)
		}
		if f, err := d.Voicemail.ReadMessageFile(ctx, list[0]); err != nil {
			t.Errorf("the message does not play: %v", err)
		} else {
			f.Close()
		}
		var state, direction string
		var pages int
		if err := db.QueryRow(ctx, `SELECT status, direction, pages FROM faxes WHERE file = ?`, lostFax).Scan(&state, &direction, &pages); err != nil ||
			state != fax.StatusSent || direction != fax.DirectionOut || pages != 2 {
			t.Errorf("the fax is %s, %s, %d pages, %v", state, direction, pages, err)
		}
		for _, id := range []string{lostRec, moved} {
			if r := w.owner.do("GET", "/api/recordings/"+id, nil).want(t, 200, "recording").data(); r["location"] != "archive" {
				t.Errorf("the recording %s is %v", id, r["location"])
			}
			if a := w.owner.do("GET", "/api/recordings/"+id+"/audio", nil); a.status != 200 {
				t.Errorf("the recording %s plays with %d", id, a.status)
			}
		}
		// The copy belongs to its entry again: who deletes the fax takes it
		// along
		w.owner.do("DELETE", "/api/faxes/"+faxID(t, db), nil).want(t, 200, "delete the fax")
		if _, err := d.Fax.RunArchive(ctx); err != nil {
			t.Fatal(err)
		}
		if there(faxCopy) != 0 {
			t.Error("the copy of a fax taken back in stays when the fax goes")
		}
		if got := w.list(); len(got) != 4 || got["recording:"+planted] == nil {
			t.Errorf("listed afterwards: %v", got)
		}
	})
}

// Meeting recordings, music and faxes only Asterisk has yet are listed too. A
// meeting recording goes back to the meeting its name says, unless that one is
// younger than the backup, and does not go for its age then; the others can
// only be deleted (#2902).
func TestARestoreListsMeetingRecordingsMusicAndSpooledFaxes(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		media, spool, films := t.TempDir(), t.TempDir(), t.TempDir()
		var meet *meetings.Service
		s := newServerWith(t, db, map[string]string{"NEOPBX_MEDIA_DIR": media, "NEOPBX_ASTERISK_SPOOL_DIR": spool}, func(o *Options) {
			var err error
			if meet, err = meetings.New(meetings.Options{DB: db, Secret: o.Secret, Now: o.Now, Settings: meetings.Settings{On: true, Recording: true, RecordingsDir: films}}); err != nil {
				t.Fatal(err)
			}
			o.Meetings = meet
		})
		w := lostWorldOn(t, db, s, media)
		const day = 24 * time.Hour
		var ids []string
		for _, title := range []string{"Weekly sales", "Made since"} {
			ids = append(ids, w.owner.do("POST", "/api/meetings", map[string]any{"title": title, "kind": "scheduled", "starts_at": "2026-12-20T09:00:00.000Z",
				"ends_at": "2026-12-20T10:00:00.000Z"}).want(t, 201, title).data()["id"].(string))
		}
		if _, err := db.Exec(t.Context(), `UPDATE meetings SET created_at = ? WHERE id = ?`, store.TimeValue(w.clock.Now().AddDate(0, 0, -200)), vmID(t, ids[0])); err != nil {
			t.Fatal(err)
		}
		name := func(meeting string) string {
			return "meeting-" + meeting + "-12-" + w.clock.Now().Add(-100*day).UTC().Format("20060102T150405Z") + ".mp4"
		}
		mp4 := []byte("\x00\x00\x00\x18ftypisom a meeting")
		back, other := w.file(films, name(ids[0]), mp4, 100*day), w.file(films, name(ids[1]), mp4, 100*day)
		var song []string
		for _, format := range []string{"wav", "sln16"} {
			song = append(song, w.file(media, "moh/class-9/001-0011223344556677."+format, w.wav, 10*day))
		}
		spooled := w.file(spool, "fax/"+lostFax+".tif", []byte("II*"), 10*day)
		w.putBack(150 * day)

		meeting, since := "meeting_recording:"+name(ids[0]), "meeting_recording:"+name(ids[1])
		items := w.list()
		for id, adopt := range map[string]bool{meeting: true, since: false, "music:0011223344556677": false, "fax:" + lostFax: false} {
			if it := items[id]; it == nil || it["can_adopt"] != adopt {
				t.Errorf("%s is listed as %v, want can_adopt %v", id, it, adopt)
			}
		}
		if len(items) != 4 || items[meeting]["into"] != "Weekly sales" {
			t.Errorf("listed are %v", items)
		}
		change := func(what string, ids ...string) map[string]any {
			t.Helper()
			return w.owner.do("POST", "/api/backups/found-files/"+what, map[string]any{"ids": ids}).want(t, 200, what).data()
		}
		if a := change("adopt", meeting, since); a["done"].(float64) != 1 {
			t.Errorf("taken back: %v", a)
		}
		recs := w.owner.do("GET", "/api/meetings/"+ids[0]+"/recordings", nil).want(t, 200, "recordings").items()
		if len(recs) != 1 {
			t.Fatalf("the meeting has %v", recs)
		}
		if a := w.owner.do("GET", "/api/meetings/recordings/"+recs[0].(map[string]any)["id"].(string)+"/file", nil); a.status != 200 || string(a.raw) != string(mp4) {
			t.Errorf("the recording downloads with %d", a.status)
		}
		// Past the 90 days meetings keep them, but from the lost time
		if n, err := meet.ExpireRecordings(t.Context()); n != 0 || err != nil || there(back) != 1 {
			t.Errorf("%d taken back went for their age, %v", n, err)
		}
		if a := change("remove", meeting, since, "music:0011223344556677", "fax:"+lostFax); a["done"].(float64) != 3 {
			t.Errorf("deleted: %v", a)
		}
		if there(append(song, other, spooled)...) != 0 || there(back) != 1 {
			t.Error("the wrong files were deleted")
		}
		if left := w.list(); len(left) != 0 {
			t.Errorf("listed afterwards: %v", left)
		}
	})
}

func faxID(t *testing.T, db *store.DB) string {
	t.Helper()
	var id int64
	if err := db.QueryRow(context.Background(), `SELECT id FROM faxes WHERE file = ?`, lostFax).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return idString(id)
}
