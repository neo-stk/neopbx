package console

import (
	"bytes"
	"context"
	"encoding/binary"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/recording"
)

// The routes of call recording, through the whole pipeline.

func TestRecordingRulesKeepDepartmentsApart(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		main := defaultDepartment(t, owner)
		sales := s.department(owner, "Sales")
		s.addUser(owner, "mara", sales, "manager")
		s.addUser(owner, "gina", sales, "group_admin")
		mara := s.login("mara", "mara-password", "192.0.2.171")
		gina := s.login("gina", "gina-password", "192.0.2.172")

		server := owner.do("POST", "/api/recording-rules", map[string]any{"name": "External calls", "applies_to": "server",
			"mode": "always", "direction": "external", "announcement": "notice"}).want(t, 201, "server rule").data()
		if server["department_id"] != "" || server["direction"] != "external" || server["enabled"] != true {
			t.Fatalf("rule %v", server)
		}
		head := owner.do("POST", "/api/recording-rules", map[string]any{"name": "Head office", "applies_to": "department",
			"department_id": main, "mode": "on_demand"}).want(t, 201, "department rule").data()["id"].(string)
		if a := gina.do("GET", "/api/recording-rules", nil); a.status != 403 {
			t.Errorf("a group admin lists rules: %d", a.status)
		}
		if a := mara.do("POST", "/api/recording-rules", map[string]any{"name": "Mine", "applies_to": "server", "mode": "never"}); a.status != 403 {
			t.Errorf("a manager made a server rule: %d %s", a.status, a.raw)
		}
		own := mara.do("POST", "/api/recording-rules", map[string]any{"name": "Sales", "applies_to": "department",
			"department_id": sales, "mode": "always", "announcement": "notice_key", "objection_key": "9"}).want(t, 201, "own department").data()["id"].(string)
		if a := mara.do("GET", "/api/recording-rules/"+head, nil); a.status != 404 {
			t.Errorf("another department's rule: %d", a.status)
		}
		if a := mara.do("PATCH", "/api/recording-rules/"+server["id"].(string), map[string]any{"enabled": false}); a.status != 403 {
			t.Errorf("a manager changed the server rule: %d", a.status)
		}
		list := mara.do("GET", "/api/recording-rules", nil).want(t, 200, "list").items()
		if len(list) != 2 {
			t.Errorf("the manager lists %v", list)
		}
		if a := mara.do("POST", "/api/recording-rules", map[string]any{"name": "Bad", "applies_to": "department", "department_id": sales,
			"mode": "sometimes"}); a.code() != "recording_rule_invalid" {
			t.Errorf("a bad mode: %d %s", a.status, a.raw)
		}
		if a := mara.do("POST", "/api/recording-rules", map[string]any{"name": "Bad", "applies_to": "extension", "target_id": "999", "mode": "always"}); a.code() != "recording_rule_target_invalid" {
			t.Errorf("an unknown extension: %d %s", a.status, a.raw)
		}
		// A queue rule belongs to the queue's department: the Sales manager
		// cannot reach a queue of the head office, whatever department_id
		// the body names.
		queue, err := db.Insert(context.Background(), `INSERT INTO queues (number, department_id, name, strategy, created_at, updated_at) VALUES ('801', ?, 'Head office queue', 'ring_all', '2026-12-05T08:00:00.000Z', '2026-12-05T08:00:00.000Z')`, main)
		if err != nil {
			t.Fatal(err)
		}
		qid := strconv.FormatInt(queue, 10)
		if a := mara.do("POST", "/api/recording-rules", map[string]any{"name": "Not mine", "applies_to": "queue", "department_id": sales,
			"target_id": qid, "mode": "never"}); a.status != 403 {
			t.Errorf("a manager made a rule for another department's queue: %d %s", a.status, a.raw)
		}
		qr := owner.do("POST", "/api/recording-rules", map[string]any{"name": "Queue", "applies_to": "queue", "target_id": qid,
			"mode": "always"}).want(t, 201, "queue rule").data()
		if qr["department_id"] != main || qr["target_id"] != qid {
			t.Errorf("queue rule %v", qr)
		}
		mara.do("PATCH", "/api/recording-rules/"+own, map[string]any{"retention_days": 30}).want(t, 200, "update")
		mara.do("DELETE", "/api/recording-rules/"+own, nil).want(t, 200, "delete")
		log := owner.do("GET", "/api/audit-log?limit=50", nil).want(t, 200, "audit")
		for _, action := range []string{"recording_rule.created", "recording_rule.updated", "recording_rule.deleted"} {
			if !strings.Contains(string(log.raw), `"`+action+`"`) {
				t.Errorf("no audit entry %s", action)
			}
		}
	})
}

// addRecording writes a ready recording with a small file and returns its
// id.
func addRecording(t *testing.T, s *server, id, dept string, parties ...string) string {
	t.Helper()
	media := filepath.Join(s.srv.deps.Config.MediaDir)
	rel := filepath.Join(recording.Dir, "2026", "12", id+".wav")
	var b bytes.Buffer
	pcm := make([]int16, 8000)
	for i := range pcm {
		pcm[i] = int16(i % 200)
	}
	b.WriteString("RIFF")
	_ = binary.Write(&b, binary.LittleEndian, uint32(36+len(pcm)*2))
	b.WriteString("WAVEfmt ")
	for _, v := range []any{uint32(16), uint16(1), uint16(1), uint32(8000), uint32(16000), uint16(2), uint16(16)} {
		_ = binary.Write(&b, binary.LittleEndian, v)
	}
	b.WriteString("data")
	_ = binary.Write(&b, binary.LittleEndian, uint32(len(pcm)*2))
	_ = binary.Write(&b, binary.LittleEndian, pcm)
	if err := os.MkdirAll(filepath.Dir(filepath.Join(media, rel)), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(media, rel), b.Bytes(), 0o640); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if _, err := s.db.Exec(ctx, `INSERT INTO recordings (id, call_id, department_id, direction, from_number, to_number, reason,
		started_at, ended_at, duration_ms, state, file, size_bytes, channels, location, created_at)
		VALUES (?, 'c1', ?, 'inbound', '+493023125001', '201', 'rule', '2026-12-05T08:00:00.000Z', '2026-12-05T08:00:01.000Z',
		1000, 'ready', ?, ?, 1, 'local', '2026-12-05T08:00:00.000Z')`, id, dept, rel, b.Len()); err != nil {
		t.Fatal(err)
	}
	for _, p := range parties {
		if _, err := s.db.Exec(ctx, `INSERT INTO recording_parties (recording_id, extension_id) VALUES (?, ?)`, id, p); err != nil {
			t.Fatal(err)
		}
	}
	return filepath.Join(media, rel)
}

func TestRecordingsAreSeenByTheirPartiesAndTheirDepartment(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		main := defaultDepartment(t, owner)
		sales := s.department(owner, "Sales")
		benID := s.addUser(owner, "ben", main, "user")
		s.addUser(owner, "mara", sales, "manager")
		ben := s.login("ben", "ben-password", "192.0.2.173")
		mara := s.login("mara", "mara-password", "192.0.2.174")
		ext := owner.do("POST", "/api/extensions", map[string]any{"number": "201", "name": "Ben", "account_id": benID}).
			want(t, 201, "extension").data()["id"].(string)

		bensFile := addRecording(t, s, "00000000000000c1", main, ext)
		addRecording(t, s, "00000000000000c2", main)
		salesFile := addRecording(t, s, "00000000000000c3", sales)

		ids := func(c *client, query string) string {
			var out []string
			for _, it := range c.do("GET", "/api/recordings"+query, nil).want(t, 200, "list").items() {
				out = append(out, it.(map[string]any)["id"].(string))
			}
			return strings.Join(out, ",")
		}
		if got := ids(ben, ""); got != "00000000000000c1" {
			t.Errorf("ben sees %s", got)
		}
		if got := ids(mara, ""); got != "00000000000000c3" {
			t.Errorf("the sales manager sees %s", got)
		}
		if got := ids(owner, "?limit=2"); strings.Count(got, ",") != 1 {
			t.Errorf("the owner's first page %s", got)
		}
		if a := ben.do("GET", "/api/recordings/00000000000000c2", nil); a.status != 404 {
			t.Errorf("ben reads a recording he was not in: %d", a.status)
		}
		got := ben.do("GET", "/api/recordings/00000000000000c1", nil).want(t, 200, "own").data()
		if got["state"] != "ready" || got["extension_ids"].([]any)[0] != ext {
			t.Fatalf("recording %v", got)
		}

		// Playing answers ranges; a play from the start and a download are
		// audited.
		ben.headers["Range"] = "bytes=44-143"
		a := ben.do("GET", "/api/recordings/00000000000000c1/audio", nil)
		delete(ben.headers, "Range")
		if a.status != 206 || len(a.raw) != 100 || a.header.Get("Content-Type") != "audio/wav" {
			t.Fatalf("range: %d, %d bytes, %s", a.status, len(a.raw), a.header.Get("Content-Type"))
		}
		file, _ := os.ReadFile(bensFile)
		if !bytes.Equal(a.raw, file[44:144]) {
			t.Error("the range holds other bytes")
		}
		ben.do("GET", "/api/recordings/00000000000000c1/audio", nil).want(t, 200, "play")
		dl := ben.do("GET", "/api/recordings/00000000000000c1/download", nil).want(t, 200, "download")
		if !strings.Contains(dl.header.Get("Content-Disposition"), "attachment") {
			t.Errorf("download headers %v", dl.header)
		}

		// Deleting needs recording.delete in the recording's department.
		if a := ben.do("DELETE", "/api/recordings/00000000000000c1", nil); a.status != 403 {
			t.Errorf("a user deleted a recording: %d", a.status)
		}
		if a := mara.do("DELETE", "/api/recordings/00000000000000c2", nil); a.status != 404 {
			t.Errorf("the sales manager deleted another department's recording: %d", a.status)
		}
		mara.do("DELETE", "/api/recordings/00000000000000c3", nil).want(t, 200, "delete")
		if _, err := os.Stat(salesFile); !os.IsNotExist(err) {
			t.Error("the deleted recording's file is still there")
		}
		log := owner.do("GET", "/api/audit-log?limit=50", nil).want(t, 200, "audit")
		for _, action := range []string{"recording.played", "recording.downloaded", "recording.deleted"} {
			if !strings.Contains(string(log.raw), `"`+action+`"`) {
				t.Errorf("no audit entry %s", action)
			}
		}
		if n := strings.Count(string(log.raw), `"recording.played"`); n != 1 {
			t.Errorf("%d play entries; the range request must not count", n)
		}

		// A live call that is not there.
		if a := ben.do("POST", "/api/calls/nope/recording", map[string]any{"action": "start"}); a.status != 404 {
			t.Errorf("control of a missing call: %d %s", a.status, a.raw)
		}
		if a := ben.do("POST", "/api/calls/nope/recording", map[string]any{"action": "explode"}); a.code() != "recording_action_invalid" {
			t.Errorf("a bad action: %d %s", a.status, a.raw)
		}
	})
}

func TestRecordingSettingsAreCheckedAndAudited(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		got := owner.do("GET", "/api/recordings/settings", nil).want(t, 200, "settings").data()
		if got["stereo"] != true || got["retention_days"].(float64) != 90 || got["storage"] == nil {
			t.Fatalf("settings %v", got)
		}
		// A browser session proves the password first; an API token with
		// server.config saves without (decisions P26 and P43).
		if a := owner.do("PATCH", "/api/recordings/settings", map[string]any{"retention_days": 60}); a.status != 403 || a.code() != "step_up_required" {
			t.Fatalf("a save without a step-up: %d %s", a.status, a.raw)
		}
		owner.stepUp(ownerPassword)
		tok := owner.do("POST", "/api/tokens", map[string]any{"name": "recording script", "permissions": []string{"server.config"}}).
			want(t, 201, "token").data()["token"].(string)
		script := s.client("192.0.2.71")
		script.bearer = tok
		if got := script.do("PATCH", "/api/recordings/settings", map[string]any{"retention_days": 60}).want(t, 200, "a token saves").data(); got["retention_days"].(float64) != 60 {
			t.Fatalf("saved by the token %v", got)
		}
		if a := owner.do("PATCH", "/api/recordings/settings", map[string]any{"toggle_code": "12"}); a.code() != "recording_setting_invalid" {
			t.Errorf("a bad code: %d %s", a.status, a.raw)
		}
		if a := owner.do("PATCH", "/api/recordings/settings", map[string]any{"archive_target_id": "77"}); a.code() != "recording_setting_invalid" {
			t.Errorf("an unknown target: %d %s", a.status, a.raw)
		}
		got = owner.do("PATCH", "/api/recordings/settings", map[string]any{"retention_days": 30, "encrypt": true, "quota_bytes": 1}).
			want(t, 200, "save").data()
		if got["retention_days"].(float64) != 30 || got["encrypt"] != true || got["toggle_code"] != "*1" {
			t.Errorf("saved %v", got)
		}
		if st := got["storage"].(map[string]any); st["full"] != false {
			t.Errorf("an empty server is full: %v", st)
		}
		if !strings.Contains(string(owner.do("GET", "/api/audit-log?limit=10", nil).raw), `"recording.settings_updated"`) {
			t.Error("no audit entry")
		}
	})
}

// The archive reaches the backup targets of a running server: a recording
// moved to a folder target leaves the server and still plays.
func TestArchiveMovesRecordingsToABackupTarget(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		main := defaultDepartment(t, owner)
		folder := t.TempDir()
		tgt := owner.do("POST", "/api/backup-targets", map[string]any{"name": "Archive", "kind": "folder", "path": folder}).
			want(t, 201, "target").data()["id"].(string)
		owner.stepUp(ownerPassword)
		owner.do("PATCH", "/api/recordings/settings", map[string]any{"archive_target_id": tgt, "archive_after_days": 1, "archive_mode": "move"}).
			want(t, 200, "settings")
		local := addRecording(t, s, "00000000000000d1", main)
		want, _ := os.ReadFile(local)
		ctx := context.Background()
		if _, err := db.Exec(ctx, `UPDATE recordings SET started_at = '2020-01-01T00:00:00.000Z' WHERE id = '00000000000000d1'`); err != nil {
			t.Fatal(err)
		}
		n, err := s.srv.deps.Recording.RunArchive(ctx, nil)
		if err != nil || n != 1 {
			t.Fatalf("archived %d: %v", n, err)
		}
		if _, err := os.Stat(local); !os.IsNotExist(err) {
			t.Error("the moved recording is still on the server")
		}
		if _, err := os.Stat(filepath.Join(folder, recording.Dir, "00000000000000d1.wav")); err != nil {
			t.Errorf("not in the archive: %v", err)
		}
		got := owner.do("GET", "/api/recordings/00000000000000d1/audio", nil).want(t, 200, "play from the archive")
		if !bytes.Equal(got.raw, want) {
			t.Error("the archive played other bytes")
		}

		// A copy that cannot be removed keeps the recording, and both ways
		// to delete say so (#2758)
		copied := filepath.Join(folder, recording.Dir, "00000000000000d1.wav")
		if err := os.Rename(copied, copied+".bak"); err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(filepath.Join(copied, "x"), 0o750); err != nil {
			t.Fatal(err)
		}
		if a := owner.do("DELETE", "/api/recordings/00000000000000d1", nil); a.status != 502 || a.code() != "recording_archive_copy_failed" {
			t.Errorf("delete: %d %s", a.status, a.raw)
		}
		many := map[string]any{"ids": []string{"00000000000000d1"}}
		if a := owner.do("POST", "/api/recordings/delete", many).want(t, 200, "delete several"); !strings.Contains(string(a.raw), `"result":"failed"`) {
			t.Errorf("delete several: %s", a.raw)
		}
		owner.do("GET", "/api/recordings/00000000000000d1", nil).want(t, 200, "the entry stays")
		if log := string(owner.do("GET", "/api/audit-log?limit=50", nil).want(t, 200, "audit").raw); strings.Contains(log, `"recording.deleted"`) {
			t.Errorf("the audit log says it was deleted: %s", log)
		}
		if err := os.RemoveAll(copied); err != nil {
			t.Fatal(err)
		}
		if err := os.Rename(copied+".bak", copied); err != nil {
			t.Fatal(err)
		}
		owner.do("DELETE", "/api/recordings/00000000000000d1", nil).want(t, 200, "delete once the copy can go")
		if _, err := os.Stat(copied); !os.IsNotExist(err) {
			t.Error("the copy is still in the archive")
		}
	})
}
