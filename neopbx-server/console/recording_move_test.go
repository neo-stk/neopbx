package console

import (
	"strings"
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// An extension, several at once, a queue and a number move to a department
// whose recording rules keep their calls for less, or do not record them, only
// for a signed-in person who confirmed the password; the audit log has both
// (#2891).
func TestAMoveThatKeepsRecordingsForLessTakesASignedInPerson(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		owner.stepUp(ownerPassword)
		script := s.client("192.0.2.81")
		script.bearer = owner.do("POST", "/api/tokens", map[string]any{"name": "script", "full": true}).want(t, 201, "token").data()["token"].(string)
		person := s.login("olivia", ownerPassword, "192.0.2.82")
		made := func(path string, body map[string]any) string {
			t.Helper()
			return owner.do("POST", path, body).want(t, 201, path).data()["id"].(string)
		}
		long, short := made("/api/departments", map[string]any{"name": "Long"}), made("/api/departments", map[string]any{"name": "Short"})
		silent := made("/api/departments", map[string]any{"name": "Silent"})
		for dept, rule := range map[string]map[string]any{long: {"mode": "always", "retention_days": 3650}, short: {"mode": "always", "retention_days": 100},
			silent: {"mode": "never", "retention_days": 3650}} {
			rule["name"], rule["applies_to"], rule["department_id"] = "Rule", "department", dept
			made("/api/recording-rules", rule)
		}
		ext := made("/api/extensions", map[string]any{"number": "271", "name": "Emma Example", "department_id": long})
		other := made("/api/extensions", map[string]any{"number": "272", "name": "Erik Example", "department_id": long})
		queue := made("/api/queues", map[string]any{"number": "871", "name": "Support", "department_id": long})
		trunk := made("/api/trunks", map[string]any{"name": "Line", "template_id": "generic", "transport": "udp",
			"main_number": "+493023125870", "numbers": []string{"+493023125870"}, "settings": map[string]any{"mode": "address", "host": "192.0.2.20", "caller_id_mode": "pai"}})
		number := made("/api/dids", map[string]any{"number": "+493023125871", "trunk_id": trunk, "department_id": long})
		bulk := func(to string) map[string]any {
			return map[string]any{"ids": []string{ext, other}, "department_id": to}
		}
		one := func(to string) map[string]any { return map[string]any{"department_id": to} }
		for _, c := range []struct {
			name, method, path string
			body               func(to string) map[string]any
		}{
			{"an extension", "PATCH", "/api/extensions/" + ext, one},
			{"several extensions", "POST", "/api/extensions/bulk/update", bulk},
			{"a queue", "PATCH", "/api/queues/" + queue, one},
			{"a number", "PATCH", "/api/dids/" + number, one},
		} {
			for to, says := range map[string]string{short: `"previous_retention_days":3650`, silent: `"previous_recorded":true`} {
				if a := script.do(c.method, c.path, c.body(to)); a.status != 403 || a.code() != "retention_token" {
					t.Errorf("%s: a token: %d %s", c.name, a.status, a.raw)
				}
				if a := person.do(c.method, c.path, c.body(to)); a.status != 403 || a.code() != "step_up_required" {
					t.Errorf("%s: a session without a step-up: %d %s", c.name, a.status, a.raw)
				}
				// Nothing moved, so a token still changes it where it is
				script.do(c.method, c.path, c.body(long)).want(t, 200, c.name+" stays")
				owner.do(c.method, c.path, c.body(to)).want(t, 200, c.name+" after a step-up")
				if log := string(owner.do("GET", "/api/audit-log?limit=3", nil).want(t, 200, "audit").raw); !strings.Contains(log, says) {
					t.Errorf("%s: the audit log lacks %s: %s", c.name, says, log)
				}
				script.do(c.method, c.path, c.body(long)).want(t, 200, c.name+" back, kept longer")
			}
		}
		check := bulk(short)
		check["check"] = true
		script.do("POST", "/api/extensions/bulk/update", check).want(t, 200, "a check changes nothing")
	})
}
