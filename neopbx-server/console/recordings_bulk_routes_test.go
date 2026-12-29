package console

import (
	"archive/zip"
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// Deleting and downloading several recordings holds each against the
// rights in its department: a delete says what became of each, a download
// is all or nothing, and each recording has an audit entry of its own.
func TestSeveralRecordingsAreDeletedAndDownloadedByTheirDepartments(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		main := defaultDepartment(t, owner)
		sales := s.department(owner, "Sales")
		s.addUser(owner, "mara", sales, "manager")
		s.addUser(owner, "ben", main, "user")
		mara := s.login("mara", "mara-password", "192.0.2.174")
		ben := s.login("ben", "ben-password", "192.0.2.173")
		const s1, s2, s3, m1 = "00000000000000d1", "00000000000000d2", "00000000000000d3", "00000000000000d4"
		files := map[string]string{s1: addRecording(t, s, s1, sales), s2: addRecording(t, s, s2, sales), s3: addRecording(t, s, s3, sales), m1: addRecording(t, s, m1, main)}
		exists := func(id string) bool {
			_, err := os.Stat(files[id])
			return err == nil
		}
		entries := func(action string) map[string]bool {
			t.Helper()
			out := map[string]bool{}
			for _, it := range owner.do("GET", "/api/audit-log?limit=100&action="+action, nil).want(t, 200, "audit").items() {
				e := it.(map[string]any)
				if e["action"] == action {
					out[e["target_id"].(string)] = true
				}
			}
			return out
		}

		// Downloads: one recording of another department refuses them all and
		// is named; nothing is written to the audit log
		a := mara.do("GET", "/api/recordings/download?ids="+s1+","+m1, nil)
		if a.status != 404 || a.code() != "recordings_not_found" || !strings.Contains(string(a.raw), m1) || strings.Contains(string(a.raw), s1) {
			t.Fatalf("a download with another department's recording: %d %s", a.status, a.raw)
		}
		if got := entries("recording.downloaded"); len(got) != 0 {
			t.Errorf("a refused download is in the audit log: %v", got)
		}
		z := mara.do("GET", "/api/recordings/download?ids="+s1+","+s2, nil).want(t, 200, "download")
		zr, err := zip.NewReader(bytes.NewReader(z.raw), int64(len(z.raw)))
		if err != nil || len(zr.File) != 2 {
			t.Fatalf("the ZIP file: %v", err)
		}
		for i, id := range []string{s1, s2} {
			f, err := zr.File[i].Open()
			if err != nil {
				t.Fatal(err)
			}
			got, _ := io.ReadAll(f)
			want, _ := os.ReadFile(files[id])
			if !strings.Contains(zr.File[i].Name, id) || !bytes.Equal(got, want) {
				t.Errorf("%s holds other audio than recording %s", zr.File[i].Name, id)
			}
		}
		if got := entries("recording.downloaded"); len(got) != 2 || !got[s1] || !got[s2] {
			t.Errorf("audit entries of the download: %v", got)
		}
		many := make([]string, 201)
		for i := range many {
			many[i] = strconv.Itoa(i)
		}
		for _, q := range []string{"", s1 + "," + s1, strings.Join(many, ",")} {
			if a := mara.do("GET", "/api/recordings/download?ids="+q, nil); a.code() != "recordings_choice_invalid" {
				t.Errorf("ids %.40q: %d %s", q, a.status, a.raw)
			}
		}

		// Deletes
		if a := ben.do("POST", "/api/recordings/delete", map[string]any{"ids": []string{m1}}); a.status != 403 {
			t.Errorf("a user without the permission deleted: %d", a.status)
		}
		got := mara.do("POST", "/api/recordings/delete", map[string]any{"ids": []string{s1, m1, "nope"}}).want(t, 200, "delete").data()
		results := map[string]string{}
		for _, it := range got["items"].([]any) {
			results[it.(map[string]any)["id"].(string)] = it.(map[string]any)["result"].(string)
		}
		if got["deleted"] != 1.0 || results[s1] != "deleted" || results[m1] != "not_found" || results["nope"] != "not_found" {
			t.Errorf("results: %v", got)
		}
		if exists(s1) || !exists(m1) {
			t.Error("the wrong files are gone")
		}
		// By filter: the time is needed, a dry run only counts, and only the
		// recordings of her department match
		if a := mara.do("POST", "/api/recordings/delete", map[string]any{"direction": "inbound"}); a.code() != "recordings_to_required" {
			t.Errorf("a filter without its time: %d %s", a.status, a.raw)
		}
		if a := mara.do("POST", "/api/recordings/delete", map[string]any{}); a.code() != "recordings_choice_invalid" {
			t.Errorf("a delete of nothing in particular: %d %s", a.status, a.raw)
		}
		before := map[string]any{"direction": "inbound", "to": "2026-12-05T07:00:00.000Z"}
		if got := mara.do("POST", "/api/recordings/delete", before).want(t, 200, "earlier").data(); got["matched"] != 0.0 {
			t.Errorf("recordings made after the time match: %v", got)
		}
		filter := map[string]any{"direction": "inbound", "to": "2026-12-06T00:00:00.000Z", "dry_run": true}
		if got := mara.do("POST", "/api/recordings/delete", filter).want(t, 200, "dry run").data(); got["matched"] != 2.0 || got["deleted"] != 0.0 || !exists(s2) {
			t.Errorf("dry run: %v", got)
		}
		filter["dry_run"] = false
		if got := mara.do("POST", "/api/recordings/delete", filter).want(t, 200, "by filter").data(); got["deleted"] != 2.0 || got["remaining"] != 0.0 {
			t.Errorf("by filter: %v", got)
		}
		if exists(s2) || exists(s3) || !exists(m1) {
			t.Error("the filter deleted the wrong files")
		}
		if got := entries("recording.deleted"); len(got) != 3 || got[m1] {
			t.Errorf("audit entries of the deletes: %v", got)
		}
	})
}

// Hearing a recording is not the right to delete it: a person who reaches
// two departments and may delete in one of them deletes there only, by id
// and by filter. A ZIP file is refused before anything is read when it
// would be too large.
func TestSeveralRecordingsAreDeletedOnlyWhereThePersonMayDelete(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		main := defaultDepartment(t, owner)
		sales := s.department(owner, "Sales")
		mara := s.addUser(owner, "mara", sales, "manager")
		owner.stepUp(ownerPassword)
		owner.do("POST", "/api/roles", map[string]any{"key": "listener", "name": "Listener", "base_role": "user",
			"permissions": []string{"recording.view"}}).want(t, 201, "role")
		if _, err := db.Exec(context.Background(), `INSERT INTO memberships (account_id, department_id, role, created_at) VALUES (?, ?, 'listener', '2026-12-05T08:00:00.000Z')`, mara, main); err != nil {
			t.Fatal(err)
		}
		c := s.login("mara", "mara-password", "192.0.2.174")
		const own, heard = "00000000000000e1", "00000000000000e2"
		addRecording(t, s, own, sales)
		file := addRecording(t, s, heard, main)
		c.do("GET", "/api/recordings/"+heard, nil).want(t, 200, "the recording she may only hear")

		got := c.do("POST", "/api/recordings/delete", map[string]any{"ids": []string{heard}}).want(t, 200, "by id").data()
		if got["deleted"] != 0.0 || got["items"].([]any)[0].(map[string]any)["result"] != "forbidden" {
			t.Errorf("by id: %v", got)
		}
		if _, err := db.Exec(context.Background(), `UPDATE recordings SET size_bytes = ? WHERE id = ?`, int64(2)<<30, heard); err != nil {
			t.Fatal(err)
		}
		if a := c.do("GET", "/api/recordings/download?ids="+own+","+heard, nil); a.status != 413 || a.code() != "recordings_too_large" {
			t.Errorf("a ZIP file of more than 2 GiB: %d %.200s", a.status, a.raw)
		}
		got = c.do("POST", "/api/recordings/delete", map[string]any{"direction": "inbound", "to": "2026-12-06T00:00:00.000Z"}).want(t, 200, "by filter").data()
		if got["matched"] != 1.0 || got["deleted"] != 1.0 {
			t.Errorf("by filter: %v", got)
		}
		if _, err := os.Stat(file); err != nil {
			t.Errorf("the recording she may only hear: %v", err)
		}
	})
}

// Only the ids a dry run names are exact. A recording that was not finished at
// the question is not among them and stays, whatever became of it since. The
// same filters leave it alone only when its call ended after to: when a
// recording was finished is not kept (docs/recording.md).
func TestOnlyTheIDsOfADryRunDeleteExactlyWhatItCounted(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		main := defaultDepartment(t, owner)
		asked := time.Date(2026, 12, 6, 0, 0, 0, 0, time.UTC)
		before, after := store.TimeValue(asked.Add(-time.Minute)), store.TimeValue(asked.Add(time.Minute))
		type at struct {
			state string
			ended any
		}
		for i, tc := range []struct {
			name           string
			question, then at
			filterTakes    bool
		}{
			{"was being saved", at{"processing", before}, at{"ready", before}, true},
			{"was going on and failed without an end", at{"recording", nil}, at{"failed", nil}, true},
			{"was going on and ended later", at{"recording", nil}, at{"ready", after}, false},
		} {
			done, late := fmt.Sprintf("00000000000000a%d", i), fmt.Sprintf("00000000000000b%d", i)
			addRecording(t, s, done, main)
			addRecording(t, s, late, main)
			set := func(a at) {
				t.Helper()
				if _, err := db.Exec(t.Context(), "UPDATE recordings SET state = ?, ended_at = ? WHERE id = ?", a.state, a.ended, late); err != nil {
					t.Fatal(err)
				}
			}
			set(tc.question)
			const path = "/api/recordings/delete"
			filter := map[string]any{"direction": "inbound", "to": "2026-12-06T00:00:00.000Z", "dry_run": true}
			got := owner.do("POST", path, filter).want(t, 200, "the question").data()
			items := got["items"].([]any)
			if got["matched"] != 1.0 || got["remaining"] != 1.0 || got["deleted"] != 0.0 || len(items) != 1 ||
				items[0].(map[string]any)["id"] != done || items[0].(map[string]any)["result"] != "pending" {
				t.Fatalf("%s: the question: %v", tc.name, got)
			}
			set(tc.then)
			owner.do("POST", path, map[string]any{"ids": []any{items[0].(map[string]any)["id"]}}).want(t, 200, "by id")
			owner.do("GET", "/api/recordings/"+done, nil).want(t, 404, "the one that was counted")
			owner.do("GET", "/api/recordings/"+late, nil).want(t, 200, "the one that was not: "+tc.name)
			delete(filter, "dry_run")
			want := 0.0
			if tc.filterTakes {
				want = 1
			}
			if got := owner.do("POST", path, filter).want(t, 200, "by filter").data(); got["deleted"] != want {
				t.Errorf("%s: the filter took %v, want %v", tc.name, got["deleted"], want)
			}
		}
	})
}
