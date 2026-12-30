package console

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

func faxArchiveTarget(t *testing.T, owner *client) (id, dir string) {
	t.Helper()
	dir = t.TempDir()
	return owner.do("POST", "/api/backup-targets", map[string]any{"name": "Archive", "kind": "folder", "path": dir, "own_disk": true}).
		want(t, 201, "target").data()["id"].(string), dir
}

// The archive (FAX-04): the PDFs of faxes received and sent go to the
// backup target under names that tell no number; a deleted fax takes its
// copy with it, also with its box; a target that fails is named in the
// settings and on Admin home and costs no fax.
func TestFaxesAreCopiedToABackupTarget(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		w := newFaxWorld(t, s)
		owner := w.owner
		tgt, dir := faxArchiveTarget(t, owner)
		run := func() { _, _ = s.srv.Deps().Fax.RunArchive(t.Context()) }
		state := func() map[string]any {
			t.Helper()
			return owner.do("GET", "/api/fax/settings", nil).want(t, 200, "settings").data()["archive"].(map[string]any)
		}
		run()
		if got := copies(t, dir); len(got) != 0 {
			t.Fatalf("copied without a target: %v", got)
		}
		for _, bad := range []string{"999", "../1"} {
			if a := owner.do("PATCH", "/api/fax/settings", map[string]any{"archive_target_id": bad}); a.status != 422 || a.code() != "fax_archive_target_invalid" {
				t.Errorf("target %s: %d %s", bad, a.status, a.raw)
			}
		}
		if a := owner.do("PATCH", "/api/fax/settings", map[string]any{"archive_after_days": -1}); a.code() != "fax_settings_invalid" {
			t.Errorf("-1 days: %d %s", a.status, a.raw)
		}
		owner.do("PATCH", "/api/fax/settings", map[string]any{"archive_target_id": tgt}).want(t, 200, "settings")
		if a := owner.do("DELETE", "/api/backup-targets/"+tgt, nil); a.status != 409 || a.code() != "backup_target_used_by_fax_archive" {
			t.Errorf("the archive's target was deleted: %d %s", a.status, a.raw)
		}
		// Two faxes went between the boxes: each was sent and received
		run()
		got := copies(t, dir)
		names := regexp.MustCompile(`/fax/[^/]+/fax-\d{8}-\d{6}-(in|out)-box\d+-sha[0-9a-f]{64}-code[0-9a-f]{64}-[0-9a-f]{32}\.pdf$`)
		if len(got) != 4 {
			t.Fatalf("the target holds %v", got)
		}
		for _, name := range got {
			if !names.MatchString(name) {
				t.Errorf("a copy is named %s", name)
			}
			if data, err := os.ReadFile(name); err != nil || !strings.HasPrefix(string(data), "%PDF") {
				t.Errorf("%s is no PDF: %v", name, err)
			}
		}
		if st := state(); st["failed"] != false || st["waiting"].(float64) != 0 || st["last_run_at"] == nil {
			t.Errorf("after the copies the state is %v", st)
		}
		if log := owner.do("GET", "/api/audit-log?limit=100", nil).want(t, 200, "audit"); strings.Count(string(log.raw), `"fax.archived"`) != 2 {
			t.Error("the audit log does not name each box once")
		}
		run()
		if again := copies(t, dir); len(again) != 4 {
			t.Fatalf("a second run copied again: %v", again)
		}
		w.ben.do("DELETE", "/api/faxes/"+w.benFax, nil).want(t, 200, "ben deletes his fax")
		run()
		if got := copies(t, dir); len(got) != 3 {
			t.Fatalf("after a deleted fax the target holds %v", got)
		}
		owner.do("DELETE", "/api/fax/boxes/"+w.salesBox, nil).want(t, 200, "delete the sales box")
		run()
		if got := copies(t, dir); len(got) != 1 || !strings.Contains(got[0], "-out-box"+w.benBox+"-") {
			t.Fatalf("after a deleted box the target holds %v", got)
		}

		owner.do("POST", "/api/fax/boxes", map[string]any{"name": "Workshop", "number": "889"}).want(t, 201, "another box")
		// The target fails: a file stands where its folder goes
		folder := filepath.Join(dir, "fax")
		if err := os.Rename(folder, folder+"-off"); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(folder, []byte("in the way"), 0o600); err != nil {
			t.Fatal(err)
		}
		w.ben.sendFax(map[string]string{"box_id": w.benBox, "number": "889"}, faxPNG()).want(t, 201, "ben to the workshop")
		run()
		if st := state(); st["failed"] != true || st["waiting"].(float64) != 2 || st["last_error"] == "" {
			t.Fatalf("with a broken target the state is %v", st)
		}
		if item := homeAttentionMap(t, owner.do("GET", "/api/console/home", nil).want(t, 200, "home").data())["backup_target_away"]; item == nil || item["href"] != "/admin/settings/backup" {
			t.Errorf("Admin home shows %v", item)
		}
		// Who may not see the targets reads that the archive fails
		limited := w.token(t, owner, "192.0.2.180", map[string]any{"name": "Settings", "permissions": []string{"server.config"}})
		home := homeAttentionMap(t, limited.do("GET", "/api/console/home", nil).want(t, 200, "home").data())
		if item := home["fax_archive_failed"]; item == nil || item["href"] != "/admin/settings/mail#fax-archive" || home["backup_target_away"] != nil {
			t.Errorf("Admin home without backup.view shows %v", home)
		}
		if err := os.Remove(folder); err != nil {
			t.Fatal(err)
		}
		if err := os.Rename(folder+"-off", folder); err != nil {
			t.Fatal(err)
		}
		run()
		if got := copies(t, dir); len(got) != 3 || state()["failed"] != false {
			t.Fatalf("with the target back: copies %v, state %v", got, state())
		}
		// Off, one that is not due yet gets no copy either: the settings
		// count it before and the audit log keeps the number (#2820)
		owner.do("PATCH", "/api/fax/settings", map[string]any{"archive_after_days": 10}).want(t, 200, "later copies")
		w.ben.sendFax(map[string]string{"box_id": w.benBox, "number": "889"}, faxPNG()).want(t, 201, "one more")
		if st := state(); st["waiting"] != 0.0 || st["without_copy"] != 2.0 {
			t.Errorf("a fax and its end at the workshop that are not due: %v", st)
		}
		owner.do("PATCH", "/api/fax/settings", map[string]any{"archive_target_id": ""}).want(t, 200, "the archive off")
		if log := string(owner.do("GET", "/api/audit-log?limit=1", nil).want(t, 200, "audit").raw); !strings.Contains(log, `"without_copy":2`) {
			t.Errorf("the audit log does not say how many get no copy: %s", log)
		}
	})
}

// server.config alone neither picks the archive's target nor reads its
// error, which can name the target's path or host; a department's manager
// reads no fax settings at all.
func TestTheFaxArchiveNeedsTheRightToSeeBackupTargets(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		w := newFaxWorld(t, s)
		tgt, dir := faxArchiveTarget(t, w.owner)
		limited := w.token(t, w.owner, "192.0.2.181", map[string]any{"name": "Settings", "permissions": []string{"server.config"}})
		if a := limited.do("PATCH", "/api/fax/settings", map[string]any{"archive_target_id": tgt}); a.status != 403 {
			t.Errorf("server.config alone picked the target: %d %s", a.status, a.raw)
		}
		limited.do("PATCH", "/api/fax/settings", map[string]any{"archive_after_days": 3}).want(t, 200, "another setting")
		s.addUser(w.owner, "mara", w.sales, "manager")
		mara := s.login("mara", "mara-password", "192.0.2.182")
		mara.stepUp("mara-password")
		if a := mara.do("PATCH", "/api/fax/settings", map[string]any{"archive_keep": true}); a.status != 403 {
			t.Errorf("a department's manager changed the archive: %d %s", a.status, a.raw)
		}
		w.owner.do("PATCH", "/api/fax/settings", map[string]any{"archive_target_id": tgt, "archive_after_days": 0}).want(t, 200, "target")
		if err := os.WriteFile(filepath.Join(dir, "fax"), []byte("in the way"), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec(t.Context(), `INSERT INTO fax_archive_removals (target_id, name, created_at) VALUES (?, 'fax-20261201-080000-in-box1-0123456789abcdef0123456789abcdef.pdf', ?)`,
			vmID(t, tgt), store.TimeValue(time.Now())); err != nil {
			t.Fatal(err)
		}
		if _, err := s.srv.Deps().Fax.RunArchive(t.Context()); err == nil {
			t.Fatal("the archive ran without its folder")
		}
		a := limited.do("GET", "/api/fax/settings", nil).want(t, 200, "settings")
		if a.data()["archive"].(map[string]any)["failed"] != true || strings.Contains(string(a.raw), dir) {
			t.Errorf("the state without backup.view: %s", a.raw)
		}
		if st := a.data()["archive"].(map[string]any); st["copies_not_removed"].(float64) != 1 || st["removal_error"] == "" {
			t.Errorf("the copy that stays: %v", st)
		}
	})
}

// With several companies the archive is still the server's: nobody whose
// role is one of a company's reads or changes it, and the faxes of every
// company go to the one target.
func TestTheFaxArchiveIsNotACompanys(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		w := newLinkedCompanies(t, s, db)
		tgt, dir := faxArchiveTarget(t, w.owner)
		for i, role := range []string{"manager", "group_admin"} {
			name := []string{"mara", "gina"}[i]
			s.addUser(w.owner, name, w.b, role)
			c := s.login(name, name+"-password", []string{"192.0.2.191", "192.0.2.192"}[i])
			c.stepUp(name + "-password")
			for _, change := range []map[string]any{{"archive_target_id": tgt}, {"archive_keep": true}, {"archive_after_days": 1}} {
				if a := c.do("PATCH", "/api/fax/settings", change); a.status != 403 {
					t.Errorf("a %s of company B changed %v: %d %s", role, change, a.status, a.raw)
				}
			}
			if a := c.do("GET", "/api/fax/settings", nil); a.status != 403 {
				t.Errorf("a %s of company B reads the archive's settings: %d %s", role, a.status, a.raw)
			}
		}
		w.owner.do("PATCH", "/api/fax/settings", map[string]any{"archive_target_id": tgt}).want(t, 200, "target")
		w.owner.do("POST", "/api/fax/boxes", map[string]any{"name": "B fax", "kind": "department", "department_id": w.b, "number": "890"}).want(t, 201, "a box of company B")
		w.ana.sendFax(map[string]string{"number": "889"}, faxPNG()).want(t, 201, "in company A")
		w.carl.sendFax(map[string]string{"number": "890"}, faxPNG()).want(t, 201, "in company B")
		if _, err := s.srv.Deps().Fax.RunArchive(t.Context()); err != nil {
			t.Fatal(err)
		}
		if got := copies(t, dir); len(got) != 4 {
			t.Fatalf("the target holds %v", got)
		}
	})
}
