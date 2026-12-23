package console

import (
	"context"
	"strings"
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// Who may switch the recording transcripts of a queue and an extension
// (#602): off and back to the server's setting with the right to edit it,
// on only with server.config and a password proved lately, as the server's
// own switch. A save that does not name the setting leaves it.
func TestRecordingTranscriptsOfAQueueAndAnExtension(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		main := defaultDepartment(t, owner)
		sales := s.department(owner, "Sales")
		s.addUser(owner, "gina", main, "group_admin")
		s.addUser(owner, "sam", sales, "group_admin")
		gina, sam := s.login("gina", "gina-password", "192.0.2.191"), s.login("sam", "sam-password", "192.0.2.192")
		ext := owner.do("POST", "/api/extensions", map[string]any{"number": "201", "name": "Ben", "department_id": main}).want(t, 201, "extension").data()
		queue := owner.do("POST", "/api/queues", map[string]any{"number": "700", "name": "Support", "department_id": main}).want(t, 201, "queue").data()
		if ext["recording_transcripts"] != "server" || queue["recording_transcripts"] != "server" {
			t.Fatalf("new ones do not follow the server: %v, %v", ext["recording_transcripts"], queue["recording_transcripts"])
		}
		differ := func() any {
			return owner.do("GET", "/api/speech/settings", nil).want(t, 200, "settings").data()["recording_transcripts_differ"]
		}
		if differ() != false {
			t.Error("the settings page says some differ")
		}
		owner.stepUp(ownerPassword)
		for _, path := range []string{"/api/extensions/" + ext["id"].(string), "/api/queues/" + queue["id"].(string)} {
			patch := func(c *client, v string) answer {
				return c.do("PATCH", path, map[string]any{"recording_transcripts": v})
			}
			state := func(want string) {
				t.Helper()
				if got := owner.do("GET", path, nil).want(t, 200, "read").data()["recording_transcripts"]; got != want {
					t.Fatalf("%s: %v, want %s", path, got, want)
				}
			}
			if a := patch(gina, "on"); a.status != 403 || a.code() != "recording_transcripts_on_denied" {
				t.Errorf("%s: a department's admin turns them on: %d %s", path, a.status, a.raw)
			}
			if a := patch(sam, "off"); a.status != 404 {
				t.Errorf("%s: another department's admin: %d", path, a.status)
			}
			if a := patch(gina, "sometimes"); a.code() != "recording_transcripts_invalid" {
				t.Errorf("%s: an unknown value: %d %s", path, a.status, a.raw)
			}
			state("server")
			patch(gina, "off").want(t, 200, "off")
			state("off")
			patch(gina, "server").want(t, 200, "back to the server's setting")
			patch(owner, "on").want(t, 200, "on")
			// She may save the rest, also with the value it has.
			gina.do("PATCH", path, map[string]any{"name": "New name"}).want(t, 200, "another field")
			patch(gina, "on").want(t, 200, "the value it has")
			state("on")
		}
		if differ() != true {
			t.Error("the settings page does not say that some differ")
		}
		if a := gina.do("POST", "/api/queues", map[string]any{"number": "701", "name": "Two", "department_id": main, "recording_transcripts": "on"}); a.status != 403 {
			t.Errorf("a new queue with transcripts on: %d", a.status)
		}
		if a := gina.do("POST", "/api/extensions", map[string]any{"number": "202", "name": "Two", "department_id": main, "recording_transcripts": "on"}); a.status != 403 {
			t.Errorf("a new extension with transcripts on: %d", a.status)
		}
		if a := gina.do("POST", "/api/extensions/bulk", map[string]any{"items": []any{map[string]any{"number": "202", "name": "Two", "department_id": main, "recording_transcripts": "on"}}}); a.status != 403 {
			t.Errorf("new extensions with transcripts on: %d", a.status)
		}
		several := map[string]any{"ids": []any{ext["id"]}, "recording_transcripts": "off"}
		gina.do("POST", "/api/extensions/bulk/update", several).want(t, 200, "several off")
		several["recording_transcripts"] = "on"
		if a := gina.do("POST", "/api/extensions/bulk/update", several); !strings.Contains(string(a.raw), "recording_transcripts_on_denied") {
			t.Errorf("several on: %d %s", a.status, a.raw)
		}
		if got := owner.do("GET", "/api/extensions/"+ext["id"].(string), nil).data()["recording_transcripts"]; got != "off" {
			t.Errorf("after the refusal it is %v", got)
		}
		fresh := s.login("olivia", ownerPassword, "192.0.2.193")
		if a := fresh.do("PATCH", "/api/queues/"+queue["id"].(string), map[string]any{"recording_transcripts": "server"}); a.status != 200 {
			t.Errorf("back to the server without a step-up: %d %s", a.status, a.raw)
		}
		if a := fresh.do("PATCH", "/api/queues/"+queue["id"].(string), map[string]any{"recording_transcripts": "on"}); a.code() != "step_up_required" {
			t.Errorf("on without a step-up: %d %s", a.status, a.raw)
		}
		var n int
		if err := db.QueryRow(context.Background(), `SELECT COUNT(*) FROM audit_log WHERE action IN ('queue.updated', 'extension.updated')
			AND details LIKE '%"recording_transcripts":"on"%' AND details LIKE '%"recording_transcripts_before":"server"%'`).Scan(&n); err != nil || n != 2 {
			t.Errorf("%d audit entries name the switch, want 2 (%v)", n, err)
		}
	})
}

// A recording found again without its call answers why it gets no
// transcript.
func TestARecordingWithoutItsCallGetsNoTranscript(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		addRecording(t, s, "00000000000000f1", defaultDepartment(t, owner))
		if _, err := db.Exec(t.Context(), `UPDATE recordings SET reason = 'recovered', call_id = ''`); err != nil {
			t.Fatal(err)
		}
		readyLocalEngine(t, s, "words")
		if a := owner.do("POST", "/api/speech/recordings/00000000000000f1/transcribe", map[string]any{}); a.status != 409 || a.code() != "speech_call_unknown" {
			t.Errorf("%d %s", a.status, a.raw)
		}
	})
}

// On was set for the company a queue or an extension leaves: in the new
// one it follows the server again, and off stays (#602).
func TestRecordingTranscriptsStayWithTheCompany(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		main := defaultDepartment(t, owner)
		owner.stepUp(ownerPassword)
		owner.do("PATCH", "/api/settings/accounts", map[string]any{"multi_company": true}).want(t, 200, "companies")
		other := s.department(owner, "Other company")
		for _, tc := range []struct{ kind, number, value, want string }{
			{"extensions", "201", "on", "server"}, {"extensions", "202", "off", "off"}, {"queues", "700", "on", "server"}, {"queues", "701", "off", "off"},
		} {
			id := owner.do("POST", "/api/"+tc.kind, map[string]any{"number": tc.number, "name": "N" + tc.number, "department_id": main,
				"recording_transcripts": tc.value}).want(t, 201, tc.kind).data()["id"].(string)
			got := owner.do("PATCH", "/api/"+tc.kind+"/"+id, map[string]any{"department_id": other}).want(t, 200, "move").data()
			// The entry of the move says that it fell back
			var n int
			if err := db.QueryRow(context.Background(), `SELECT COUNT(*) FROM audit_log WHERE target_id = ? AND action = ?
				AND details LIKE '%"recording_transcripts":"server"%' AND details LIKE '%"recording_transcripts_before":"on"%'`,
				id, strings.TrimSuffix(tc.kind, "s")+".updated").Scan(&n); err != nil || (n == 1) != (tc.value == "on") {
				t.Errorf("%s with %s: %d audit entries of the change (%v)", tc.kind, tc.value, n, err)
			}
			if got["recording_transcripts"] != tc.want {
				t.Errorf("%s with %s has %v in the new company, want %s", tc.kind, tc.value, got["recording_transcripts"], tc.want)
			}
		}
	})
}
