package console

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// vmExtension adds an extension for an account and returns the extension's
// id and its box's.
func vmExtension(t *testing.T, s *server, owner *client, number, name, dept, account string) (ext, box string) {
	t.Helper()
	body := map[string]any{"number": number, "name": name, "department_id": dept}
	if account != "" {
		body["account_id"] = account
	}
	ext = owner.do("POST", "/api/extensions", body).want(t, 201, "extension "+number).data()["id"].(string)
	if err := s.srv.Deps().Voicemail.Refresh(context.Background()); err != nil {
		t.Fatal(err)
	}
	var id int64
	if err := s.db.QueryRow(context.Background(), `SELECT id FROM voicemail_boxes WHERE extension_id = ?`, vmID(t, ext)).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return ext, idString(id)
}

// copies lists the files below dir, but for the server's mark.
func copies(t *testing.T, dir string) []string {
	t.Helper()
	var out []string
	err := filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() && !strings.HasPrefix(d.Name(), ".") && !strings.HasPrefix(p, filepath.Join(dir, "servers")) {
			out = append(out, p)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// The archive (VM-11): the housekeeping copies a message to the backup
// target and the message stays; a target that fails is named in the
// settings and on Admin home and costs no message, also past the
// retention; a deleted message takes its copy with it, one that goes for
// its age only while the copies are not kept.
func TestVoicemailIsCopiedToABackupTarget(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		main := defaultDepartment(t, owner)
		owner.stepUp(ownerPassword)
		_, box := vmExtension(t, s, owner, "201", "Ben", main, "")
		dir := t.TempDir()
		tgt := owner.do("POST", "/api/backup-targets", map[string]any{"name": "Archive", "kind": "folder", "path": dir, "own_disk": true}).
			want(t, 201, "target").data()["id"].(string)
		set := func(body map[string]any) map[string]any {
			t.Helper()
			return owner.do("PATCH", "/api/voicemail/settings", body).want(t, 200, "settings").data()
		}
		run := func() {
			t.Helper()
			if _, err := s.srv.Deps().Voicemail.Housekeeping(t.Context(), nil); err != nil {
				t.Fatal(err)
			}
		}
		state := func() map[string]any {
			t.Helper()
			return owner.do("GET", "/api/voicemail/settings", nil).want(t, 200, "settings").data()["archive"].(map[string]any)
		}
		messages := func() int {
			t.Helper()
			return len(owner.do("GET", "/api/voicemail/boxes/"+box+"/messages", nil).want(t, 200, "messages").items())
		}
		if a := owner.do("PATCH", "/api/voicemail/settings", map[string]any{"archive_target_id": "999"}); a.code() != "voicemail_archive_target_invalid" {
			t.Errorf("a target that is not there: %d %s", a.status, a.raw)
		}
		set(map[string]any{"archive_target_id": tgt})
		if a := owner.do("DELETE", "/api/backup-targets/"+tgt, nil); a.status != 409 || a.code() != "backup_target_used_by_voicemail_archive" {
			t.Errorf("the archive's target was deleted: %d %s", a.status, a.raw)
		}

		msg := leaveMessage(t, s, box, "+493023125017")
		run()
		got := copies(t, dir)
		if len(got) != 1 || !strings.Contains(got[0], "/voicemail/") || strings.Contains(got[0], "23125017") {
			t.Fatalf("the target holds %v", got)
		}
		if data, err := os.ReadFile(got[0]); err != nil || string(data[:4]) != "RIFF" {
			t.Fatalf("the copy is no recording: %v", err)
		}
		if st := state(); messages() != 1 || st["failed"] != false || st["waiting"].(float64) != 0 || st["last_run_at"] == nil {
			t.Fatalf("after the copy %d messages, state %v", messages(), st)
		}
		run()
		if got := copies(t, dir); len(got) != 1 {
			t.Fatalf("a second run copied again: %v", got)
		}
		owner.do("DELETE", "/api/voicemail/messages/"+msg, nil).want(t, 200, "delete")
		run()
		if got := copies(t, dir); len(got) != 0 {
			t.Fatalf("the copy of a deleted message stays: %v", got)
		}

		// The target fails: a file stands where its folder goes. The
		// message is past the retention and waits for its copy.
		set(map[string]any{"retention_days": 1, "archive_keep": true})
		leaveMessage(t, s, box, "+493023125018")
		if _, err := db.Exec(t.Context(), `UPDATE voicemail_messages SET received_at = ?`, "2026-12-01T08:00:00.000Z"); err != nil {
			t.Fatal(err)
		}
		folder := filepath.Join(dir, "voicemail")
		if err := os.Rename(folder, folder+"-off"); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(folder, []byte("in the way"), 0o600); err != nil {
			t.Fatal(err)
		}
		run()
		st := state()
		if messages() != 1 || st["failed"] != true || st["waiting"].(float64) != 1 || st["last_error"] == "" {
			t.Fatalf("with a broken target %d messages, state %v", messages(), st)
		}
		home := homeAttentionMap(t, owner.do("GET", "/api/console/home", nil).want(t, 200, "home").data())
		if item := home["backup_target_away"]; item == nil || item["severity"] != "critical" || item["details"].(map[string]any)["targets"] == "" {
			t.Errorf("Admin home does not name the target: %v", item)
		}
		if home["voicemail_archive_failed"] != nil {
			t.Error("Admin home names the same fault twice")
		}
		if err := os.Remove(folder); err != nil {
			t.Fatal(err)
		}
		if err := os.Rename(folder+"-off", folder); err != nil {
			t.Fatal(err)
		}
		run()
		if got := copies(t, dir); messages() != 0 || len(got) != 1 || state()["failed"] != false {
			t.Fatalf("with the target back %d messages, copies %v, state %v", messages(), got, state())
		}
		run()
		if got := copies(t, dir); len(got) != 1 {
			t.Fatalf("a kept copy went: %v", got)
		}
		// Without the copies kept, one goes with its message
		set(map[string]any{"archive_keep": false})
		leaveMessage(t, s, box, "+493023125019")
		run()
		if _, err := db.Exec(t.Context(), `UPDATE voicemail_messages SET received_at = ?`, "2026-12-01T08:00:00.000Z"); err != nil {
			t.Fatal(err)
		}
		if got := copies(t, dir); messages() != 1 || len(got) != 2 {
			t.Fatalf("before the retention %d messages, copies %v", messages(), got)
		}
		run()
		if got := copies(t, dir); messages() != 0 || len(got) != 1 {
			t.Fatalf("after the retention %d messages, copies %v", messages(), got)
		}
		// Off, one that is not due yet gets no copy either: the settings
		// count it before and the audit log keeps the number (#2820)
		set(map[string]any{"archive_after_days": 10})
		leaveMessage(t, s, box, "+493023125020")
		if st := state(); st["waiting"] != 0.0 || st["without_copy"] != 1.0 {
			t.Errorf("a message that is not due: %v", st)
		}
		set(map[string]any{"archive_target_id": ""})
		if log := string(owner.do("GET", "/api/audit-log?limit=1", nil).want(t, 200, "audit").raw); !strings.Contains(log, `"without_copy":1`) {
			t.Errorf("the audit log does not say how many get no copy: %s", log)
		}
	})
}

// Whoever goes takes the copies of their messages along: deleting an
// account removes them from the target. A copy that somebody removed on the
// target already is no error and does not come up again.
func TestADeletedAccountLeavesNoCopiesInTheVoicemailArchive(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		main := defaultDepartment(t, owner)
		owner.stepUp(ownerPassword)
		benID := s.addUser(owner, "ben", main, "user")
		_, box := vmExtension(t, s, owner, "201", "Ben", main, benID)
		dir := t.TempDir()
		tgt := owner.do("POST", "/api/backup-targets", map[string]any{"name": "Archive", "kind": "folder", "path": dir, "own_disk": true}).
			want(t, 201, "target").data()["id"].(string)
		owner.do("PATCH", "/api/voicemail/settings", map[string]any{"archive_target_id": tgt}).want(t, 200, "settings")
		leaveMessage(t, s, box, "+493023125017")
		leaveMessage(t, s, box, "+493023125018")
		run := func() {
			t.Helper()
			if _, err := s.srv.Deps().Voicemail.Housekeeping(t.Context(), nil); err != nil {
				t.Fatal(err)
			}
		}
		run()
		got := copies(t, dir)
		if len(got) != 2 {
			t.Fatalf("the target holds %v", got)
		}
		if err := os.Remove(got[0]); err != nil {
			t.Fatal(err)
		}
		owner.do("DELETE", "/api/users/"+benID, nil).want(t, 200, "delete the account")
		run()
		if got := copies(t, dir); len(got) != 0 {
			t.Errorf("copies of a deleted account stay: %v", got)
		}
		var waiting int
		if err := db.QueryRow(t.Context(), `SELECT COUNT(*) FROM voicemail_archive_removals`).Scan(&waiting); err != nil || waiting != 0 {
			t.Errorf("%d removals still wait, %v", waiting, err)
		}
	})
}

// A copy that cannot be removed shows in the settings with the reason until
// it is gone, also after the archive is switched off, and only backup.view
// reads the reason. It does not keep the others back.
func TestACopyThatCannotBeRemovedShowsInTheVoicemailSettings(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		owner.stepUp(ownerPassword)
		_, box := vmExtension(t, s, owner, "201", "Ben", defaultDepartment(t, owner), "")
		dir := t.TempDir()
		tgt := owner.do("POST", "/api/backup-targets", map[string]any{"name": "Archive", "kind": "folder", "path": dir, "own_disk": true}).
			want(t, 201, "target").data()["id"].(string)
		token := owner.do("POST", "/api/tokens", map[string]any{"name": "Settings", "permissions": []string{"server.config"}}).
			want(t, 201, "token").data()["token"].(string)
		limited := s.client("192.0.2.189")
		limited.headers["Authorization"] = "Bearer " + token
		owner.do("PATCH", "/api/voicemail/settings", map[string]any{"archive_target_id": tgt}).want(t, 200, "settings")
		run := func() {
			t.Helper()
			if _, err := s.srv.Deps().Voicemail.Housekeeping(t.Context(), nil); err != nil {
				t.Fatal(err)
			}
		}
		state := func(c *client) (float64, string) {
			t.Helper()
			st := c.do("GET", "/api/voicemail/settings", nil).want(t, 200, "settings").data()["archive"].(map[string]any)
			return st["copies_not_removed"].(float64), st["removal_error"].(string)
		}
		first := leaveMessage(t, s, box, "+493023125017")
		run()
		stuck := copies(t, dir)[0]
		second := leaveMessage(t, s, box, "+493023125018")
		run()
		// A folder with a file in it stands where the first copy was
		if err := os.Remove(stuck); err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(filepath.Join(stuck, "in the way"), 0o700); err != nil {
			t.Fatal(err)
		}
		owner.do("DELETE", "/api/voicemail/messages/"+first, nil).want(t, 200, "delete")
		owner.do("DELETE", "/api/voicemail/messages/"+second, nil).want(t, 200, "delete")
		if n, why := state(owner); n != 0 || why != "" {
			t.Errorf("before the run: %v %q", n, why)
		}
		run()
		if got := copies(t, dir); len(got) != 0 {
			t.Errorf("the other copy stays too: %v", got)
		}
		if n, why := state(owner); n != 1 || !strings.Contains(why, filepath.Base(stuck)) {
			t.Errorf("the settings say %v %q", n, why)
		}
		if n, why := state(limited); n != 1 || why == "" || strings.Contains(why, filepath.Base(stuck)) {
			t.Errorf("without backup.view: %v %q", n, why)
		}
		owner.do("PATCH", "/api/voicemail/settings", map[string]any{"archive_target_id": ""}).want(t, 200, "archive off")
		if n, _ := state(owner); n != 1 {
			t.Errorf("with the archive off: %v", n)
		}
		if err := os.RemoveAll(stuck); err != nil {
			t.Fatal(err)
		}
		run()
		if n, why := state(owner); n != 0 || why != "" {
			t.Errorf("once it could be removed: %v %q", n, why)
		}
	})
}

// Messages whose recording is gone from the server never get a copy: they
// go for their age all the same, and more of them than one run copies do
// not keep the others from theirs. While the whole folder is away, such as
// a drive that is not mounted, nothing goes.
func TestVoicemailWithoutItsRecordingExpiresAndHoldsUpNoCopy(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		owner.stepUp(ownerPassword)
		_, box := vmExtension(t, s, owner, "201", "Ben", defaultDepartment(t, owner), "")
		dir := t.TempDir()
		tgt := owner.do("POST", "/api/backup-targets", map[string]any{"name": "Archive", "kind": "folder", "path": dir, "own_disk": true}).
			want(t, 201, "target").data()["id"].(string)
		run := func() {
			t.Helper()
			if _, err := s.srv.Deps().Voicemail.Housekeeping(t.Context(), nil); err != nil {
				t.Fatal(err)
			}
		}
		left := func() (n int) {
			t.Helper()
			if err := db.QueryRow(t.Context(), `SELECT COUNT(*) FROM voicemail_messages`).Scan(&n); err != nil {
				t.Fatal(err)
			}
			return n
		}
		// The folder with the recording is known before the recording is lost
		leaveMessage(t, s, box, "+493023125017")
		run()
		owner.do("PATCH", "/api/voicemail/settings", map[string]any{"archive_target_id": tgt, "archive_keep": true}).want(t, 200, "settings")
		if _, err := db.Exec(t.Context(), `UPDATE voicemail_messages SET file = 'voicemail/messages/1/abcdef012345.wav'`); err != nil {
			t.Fatal(err)
		}
		for range 9 { // 512 messages, more than archiveBatch
			if _, err := db.Exec(t.Context(), `INSERT INTO voicemail_messages (box_id, caller_number, received_at, duration_ms, size_bytes, file)
				SELECT box_id, caller_number, received_at, duration_ms, size_bytes, file FROM voicemail_messages`); err != nil {
				t.Fatal(err)
			}
		}
		leaveMessage(t, s, box, "+493023125018")
		run()
		if got := copies(t, dir); len(got) != 1 || left() != 513 {
			t.Fatalf("%d copies, %d messages", len(got), left())
		}

		owner.do("PATCH", "/api/voicemail/settings", map[string]any{"retention_days": 1}).want(t, 200, "retention")
		if _, err := db.Exec(t.Context(), `UPDATE voicemail_messages SET received_at = ?`, "2026-12-01T08:00:00.000Z"); err != nil {
			t.Fatal(err)
		}
		folder := filepath.Join(s.srv.Deps().Config.MediaDir, "voicemail", "messages")
		if err := os.Rename(folder, folder+"-away"); err != nil {
			t.Fatal(err)
		}
		run()
		if n := left(); n != 513 {
			t.Errorf("without the folder %d messages are left", n)
		}
		if err := os.Rename(folder+"-away", folder); err != nil {
			t.Fatal(err)
		}
		run()
		if n := left(); n != 0 {
			t.Errorf("%d messages without a recording stay past their time", n)
		}
	})
}

// Admin home names a mailbox whose PIN somebody keeps trying, to who may
// see it, while it is locked.
func TestAdminHomeNamesAMailboxWhosePINSomebodyTries(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		main := defaultDepartment(t, owner)
		sales := s.department(owner, "Sales")
		s.addUser(owner, "mara", sales, "manager")
		_, box := vmExtension(t, s, owner, "201", "Ben", main, "")
		mara := s.login("mara", "mara-password", "192.0.2.188")
		names := func(c *client) any {
			t.Helper()
			item := homeAttentionMap(t, c.do("GET", "/api/console/home", nil).want(t, 200, "home").data())["voicemail_wrong_pins"]
			if item == nil {
				return nil
			}
			return item["details"].(map[string]any)["names"]
		}
		for lockouts, want := range map[int]any{2: nil, 3: "Ben (201)"} {
			if _, err := db.Exec(t.Context(), `UPDATE voicemail_boxes SET pin_lockouts = ?, locked_until = ? WHERE id = ?`,
				lockouts, store.TimeValue(s.srv.Deps().Voicemail.Now().Add(time.Hour)), vmID(t, box)); err != nil {
				t.Fatal(err)
			}
			if got := names(owner); got != want {
				t.Errorf("after %d lockouts Admin home names %v, want %v", lockouts, got, want)
			}
			if got := names(mara); got != nil {
				t.Errorf("another department's manager sees %v", got)
			}
		}
		owner.do("POST", "/api/voicemail/boxes/"+box+"/unlock", nil).want(t, 200, "unlock")
		if got := names(owner); got != nil {
			t.Errorf("after the unlock Admin home names %v", got)
		}
	})
}

// Who reads the settings without backup.view neither picks the archive's
// target nor reads the error, which can name its path or host.
func TestTheVoicemailArchiveNeedsTheRightToSeeBackupTargets(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		owner.stepUp(ownerPassword)
		_, box := vmExtension(t, s, owner, "201", "Ben", defaultDepartment(t, owner), "")
		leaveMessage(t, s, box, "+493023125017")
		dir := t.TempDir()
		tgt := owner.do("POST", "/api/backup-targets", map[string]any{"name": "Archive", "kind": "folder", "path": dir, "own_disk": true}).
			want(t, 201, "target").data()["id"].(string)
		token := owner.do("POST", "/api/tokens", map[string]any{"name": "Settings", "permissions": []string{"server.config"}}).
			want(t, 201, "token").data()["token"].(string)
		limited := s.client("192.0.2.181")
		limited.headers["Authorization"] = "Bearer " + token
		if a := limited.do("PATCH", "/api/voicemail/settings", map[string]any{"archive_target_id": tgt}); a.status != 403 {
			t.Errorf("server.config alone picked the target: %d %s", a.status, a.raw)
		}
		limited.do("PATCH", "/api/voicemail/settings", map[string]any{"archive_after_days": 0}).want(t, 200, "another setting")
		owner.do("PATCH", "/api/voicemail/settings", map[string]any{"archive_target_id": tgt}).want(t, 200, "target")
		if err := os.WriteFile(filepath.Join(dir, "voicemail"), []byte("in the way"), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := s.srv.Deps().Voicemail.Housekeeping(t.Context(), nil); err != nil {
			t.Fatal(err)
		}
		a := limited.do("GET", "/api/voicemail/settings", nil).want(t, 200, "settings")
		if a.data()["archive"].(map[string]any)["failed"] != true || strings.Contains(string(a.raw), dir) {
			t.Errorf("the state without backup.view: %s", a.raw)
		}
	})
}

// Delete all messages reaches the boxes voicemail.edit reaches and no
// others, in one department or company; without the confirmation nothing
// goes.
func TestDeletingAllVoicemailKeepsToTheDepartments(t *testing.T) {
	for _, companies := range []bool{false, true} {
		t.Run(map[bool]string{false: "departments", true: "companies"}[companies], func(t *testing.T) {
			eachDB(t, func(t *testing.T, db *store.DB) { deleteAllVoicemail(t, db, companies) })
		})
	}
}

func deleteAllVoicemail(t *testing.T, db *store.DB, companies bool) {
	s := newServer(t, db, nil)
	owner := s.setup()
	owner.stepUp(ownerPassword)
	owner.do("PATCH", "/api/settings/accounts", map[string]any{"multi_company": companies}).want(t, 200, "mode")
	main := defaultDepartment(t, owner)
	sales := s.department(owner, "Sales")
	s.addUser(owner, "mara", sales, "manager")
	benID := s.addUser(owner, "ben", main, "user")
	_, benBox := vmExtension(t, s, owner, "201", "Ben", main, benID)
	_, salesBox := vmExtension(t, s, owner, "301", "Sales desk", sales, "")
	mara := s.login("mara", "mara-password", "192.0.2.182")
	ben := s.login("ben", "ben-password", "192.0.2.183")
	count := func(box string) int {
		t.Helper()
		return len(owner.do("GET", "/api/voicemail/boxes/"+box+"/messages", nil).want(t, 200, "messages").items())
	}
	leaveMessage(t, s, benBox, "+493023125017")
	leaveMessage(t, s, salesBox, "+493023125018")
	leaveMessage(t, s, salesBox, "+493023125019")

	ben.stepUp("ben-password")
	if a := ben.do("POST", "/api/voicemail/purge", map[string]any{"confirm": true}); a.status != 403 {
		t.Errorf("a user deleted all voicemail: %d %s", a.status, a.raw)
	}
	if a := mara.do("POST", "/api/voicemail/purge", map[string]any{"confirm": true}); a.status != 403 || count(salesBox) != 2 {
		t.Errorf("deleted without the step-up: %d %s", a.status, a.raw)
	}
	// An API token has no password to confirm: it never deletes everything
	token := owner.do("POST", "/api/tokens", map[string]any{"name": "Voicemail", "permissions": []string{"voicemail.edit"}}).
		want(t, 201, "token").data()["token"].(string)
	script := s.client("192.0.2.187")
	script.headers["Authorization"] = "Bearer " + token
	if a := script.do("POST", "/api/voicemail/purge", map[string]any{"confirm": true}); a.status != 403 || a.code() != "token_not_allowed" || count(salesBox) != 2 {
		t.Errorf("an API token deleted all voicemail: %d %s", a.status, a.raw)
	}
	mara.stepUp("mara-password")
	if a := mara.do("POST", "/api/voicemail/purge", map[string]any{}); a.code() != "voicemail_purge_unconfirmed" || count(salesBox) != 2 {
		t.Errorf("without the confirmation: %d %s", a.status, a.raw)
	}
	if a := mara.do("POST", "/api/voicemail/purge", map[string]any{"confirm": true, "department_id": main}); a.status == 200 || count(benBox) != 1 {
		t.Errorf("another department's messages: %d %s", a.status, a.raw)
	}
	got := mara.do("POST", "/api/voicemail/purge", map[string]any{"confirm": true}).want(t, 200, "purge").data()
	if got["messages"].(float64) != 2 || got["boxes"].(float64) != 1 || count(salesBox) != 0 || count(benBox) != 1 {
		t.Fatalf("deleted %v; Sales has %d, Ben %d", got, count(salesBox), count(benBox))
	}
	if log := owner.do("GET", "/api/audit-log?limit=50", nil).want(t, 200, "audit"); strings.Count(string(log.raw), `"voicemail.messages_purged"`) != 1 {
		t.Error("the audit log does not name the box once")
	}
	owner.stepUp(ownerPassword)
	owner.do("POST", "/api/voicemail/purge", map[string]any{"confirm": true}).want(t, 200, "purge all")
	if count(benBox) != 0 {
		t.Error("the owner's purge left a message")
	}
}

// Calling out from the menu is an administrator's switch: the person whose
// box it is cannot turn it on, a manager of another department neither, and
// a shared mailbox has no extension to call as.
func TestDiallingOutIsAnAdministratorsSwitch(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		main := defaultDepartment(t, owner)
		sales := s.department(owner, "Sales")
		s.addUser(owner, "mara", sales, "manager")
		benID := s.addUser(owner, "ben", main, "user")
		_, box := vmExtension(t, s, owner, "201", "Ben", main, benID)
		ben := s.login("ben", "ben-password", "192.0.2.184")
		mara := s.login("mara", "mara-password", "192.0.2.185")
		on := map[string]any{"dial_out": true}
		if d := ben.do("GET", "/api/voicemail/boxes/"+box, nil).want(t, 200, "own box").data(); d["dial_out"] != false {
			t.Errorf("dialling out is %v on a new box", d["dial_out"])
		}
		if a := ben.do("PATCH", "/api/voicemail/boxes/"+box, on); a.status != 403 {
			t.Errorf("Ben switched it on himself: %d %s", a.status, a.raw)
		}
		if a := mara.do("PATCH", "/api/voicemail/boxes/"+box, on); a.status != 404 {
			t.Errorf("another department's manager: %d %s", a.status, a.raw)
		}
		if d := owner.do("PATCH", "/api/voicemail/boxes/"+box, on).want(t, 200, "on").data(); d["dial_out"] != true {
			t.Errorf("saved %v", d["dial_out"])
		}
		shared := owner.do("POST", "/api/voicemail/boxes", map[string]any{"number": "690", "name": "Support"}).want(t, 201, "shared").data()["id"].(string)
		if a := owner.do("PATCH", "/api/voicemail/boxes/"+shared, on); a.code() != "voicemail_dial_out_shared" {
			t.Errorf("a shared mailbox: %d %s", a.status, a.raw)
		}
	})
}
