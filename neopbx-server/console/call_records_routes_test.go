package console

import (
	"context"
	"net"
	"strings"
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// The call record output is off on a new server, belongs to the server's
// administrators, and every change of it is checked and audited. Dropped
// records show on Admin home until they are sent again.
func TestTheCallRecordOutputIsTheServerAdministratorsAndAudited(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		sales := s.department(owner, "Sales")
		s.addUser(owner, "mara", sales, "manager")
		mara := s.login("mara", "mara-password", "192.0.2.174")
		const path = "/api/settings/call-records"
		for _, c := range []struct{ method, path string }{{"GET", path}, {"PATCH", path}, {"POST", path + "/test"}, {"POST", path + "/resend"}} {
			if a := mara.do(c.method, c.path, map[string]any{}); a.status != 403 {
				t.Errorf("a manager of a department: %s %s: %d", c.method, c.path, a.status)
			}
		}
		got := owner.do("GET", path, nil).want(t, 200, "read").data()
		if got["enabled"] != false || got["tls"] != true || got["allow_plain"] != false {
			t.Errorf("a new server's output: %v", got)
		}
		if a := owner.do("PATCH", path, map[string]any{"enabled": true}); a.code() != "step_up_required" {
			t.Errorf("a change without confirming the password: %d %s", a.status, a.raw)
		}
		owner.stepUp(ownerPassword)
		for name, c := range map[string]struct {
			body map[string]any
			code string
		}{
			"a file name with a folder":        {map[string]any{"file_name": "../../etc/passwd"}, "call_records_setting_invalid"},
			"another machine without TLS":      {map[string]any{"mode": "socket", "host": "192.0.2.10", "port": 5000, "tls": false}, "call_records_plain_refused"},
			"a cloud's metadata service":       {map[string]any{"enabled": true, "mode": "socket", "host": "169.254.169.254", "port": 80}, "call_records_address_refused"},
			"a department that is not there":   {map[string]any{"department_id": "999"}, "call_records_setting_invalid"},
			"files kept for less than no days": {map[string]any{"keep_days": -1}, "call_records_setting_invalid"},
			"a field nobody knows":             {map[string]any{"fields": []string{"id", "caller_id_received"}}, "call_records_setting_invalid"},
		} {
			if a := owner.do("PATCH", path, c.body); a.status != 400 || a.code() != c.code {
				t.Errorf("%s: %d %s", name, a.status, a.raw)
			}
		}
		l, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		port := l.Addr().(*net.TCPAddr).Port
		target := map[string]any{"enabled": true, "mode": "socket", "host": "127.0.0.1", "port": port, "tls": false}
		if a := owner.do("POST", path+"/test", target).want(t, 200, "test").data(); a["ok"] != true {
			t.Errorf("a target that answers: %v", a)
		}
		// An API token changes the settings, but not where the records go
		script := s.client("192.0.2.175")
		script.bearer = owner.do("POST", "/api/tokens", map[string]any{"name": "script", "permissions": []string{"server.config"}}).want(t, 201, "token").data()["token"].(string)
		for _, c := range []struct{ method, path string }{{"PATCH", path}, {"POST", path + "/test"}} {
			if a := script.do(c.method, c.path, target); a.status != 403 || a.code() != "call_records_target_token" {
				t.Errorf("a token chose another target: %s %s: %d %s", c.method, c.path, a.status, a.raw)
			}
		}
		if a := script.do("POST", path+"/test", map[string]any{}).want(t, 200, "a token tests the saved target").data(); a["ok"] != true {
			t.Errorf("a token's test of the saved target: %v", a)
		}
		l.Close()
		if a := owner.do("POST", path+"/test", target).want(t, 200, "test").data(); a["ok"] != false || a["error"] != "connect_failed" {
			t.Errorf("a target that does not answer: %v", a)
		}
		if got := owner.do("GET", path, nil).want(t, 200, "read").data(); got["enabled"] != false || got["mode"] != "file" {
			t.Errorf("a test saved the settings: %v", got)
		}
		script.do("PATCH", path, map[string]any{"enabled": true, "department_id": sales, "keep_days": 3650}).want(t, 200, "save")
		// Nor can it make the files go sooner: 0 is the journal's 365 days
		for _, sooner := range []map[string]any{{"keep_days": 1}, {"keep_days": 0}, {"max_total_mb": 20}} {
			if a := script.do("PATCH", path, sooner); a.status != 403 || a.code() != "call_records_keep_token" {
				t.Errorf("a token saved %v: %d %s", sooner, a.status, a.raw)
			}
		}

		// A journal retention that cannot be read deletes nothing: the files can
		// still be kept for another time
		if err := db.SetConfig(t.Context(), calling.KeyRetentionDays, "many"); err != nil {
			t.Fatal(err)
		}
		script.do("PATCH", path, map[string]any{"keep_days": 0}).want(t, 200, "as long as the journal")
		if a := script.do("PATCH", path, map[string]any{"keep_days": 3650}); a.status != 403 {
			t.Errorf("a token ends for ever: %d %s", a.status, a.raw)
		}
		owner.do("PATCH", path, map[string]any{"keep_days": 3650}).want(t, 200, "a number of days")

		attention := func() string { return string(owner.do("GET", "/api/console/home", nil).want(t, 200, "home").raw) }
		if strings.Contains(attention(), "call_records_not_written") {
			t.Error("Admin home names an output that works")
		}
		ctx := context.Background()
		if _, err := db.Exec(ctx, `INSERT INTO calls (id, department_id, direction, started_at) VALUES ('c1', ?, 'inbound', '2026-12-05T08:00:00.000Z')`, sales); err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec(ctx, `INSERT INTO cdr_queue (call_id, state) VALUES ('c1', 'dropped')`); err != nil {
			t.Fatal(err)
		}
		if home := attention(); !strings.Contains(home, "call_records_not_written") || !strings.Contains(home, `"dropped":"1"`) {
			t.Errorf("Admin home does not count the dropped record: %s", home)
		}
		if st := owner.do("POST", path+"/resend", nil).want(t, 200, "send again").data()["status"].(map[string]any); st["dropped"] != 0.0 || st["waiting"] != 1.0 {
			t.Errorf("status after sending again: %v", st)
		}
		log := string(owner.do("GET", "/api/audit-log?limit=50", nil).want(t, 200, "audit").raw)
		if !strings.Contains(log, `"keep_days":3650`) {
			t.Errorf("the audit log does not say how long the files are kept: %s", log)
		}
		if strings.Count(log, `"call_records.settings_updated"`) != 3 || strings.Count(log, `"call_records.resent"`) != 1 {
			t.Errorf("audit log: %s", log)
		}
		owner.do("PATCH", path, map[string]any{"mode": "socket", "host": "127.0.0.1", "port": port, "tls": false}).want(t, 200, "another target")
		if log := string(owner.do("GET", "/api/audit-log?limit=50", nil).want(t, 200, "audit").raw); strings.Count(log, `"call_records.target_changed"`) != 1 ||
			strings.Count(log, `"call_records.settings_updated"`) != 3 {
			t.Errorf("audit log after a change of the target: %s", log)
		}
	})
}
