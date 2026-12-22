package console

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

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

// copies lists the files below dir.
func copies(t *testing.T, dir string) []string {
	t.Helper()
	var out []string
	err := filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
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
		tgt := owner.do("POST", "/api/backup-targets", map[string]any{"name": "Archive", "kind": "folder", "path": dir}).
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
		if err := os.RemoveAll(folder); err != nil {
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
		if item := homeAttentionMap(t, owner.do("GET", "/api/console/home", nil).want(t, 200, "home").data())["voicemail_archive_failed"]; item == nil {
			t.Error("Admin home does not name the failed archive")
		}
		if err := os.Remove(folder); err != nil {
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
		tgt := owner.do("POST", "/api/backup-targets", map[string]any{"name": "Archive", "kind": "folder", "path": dir}).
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
