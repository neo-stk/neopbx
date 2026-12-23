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

// The same when a number moves to another line: the rule of a line keeps the
// calls of every number on it, whoever answers them (#2908). Alone or together
// with the department, which alone would keep them as long.
func TestANumberMovesToAnotherLineThatKeepsForLessOnlyWithAStepUp(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		owner.stepUp(ownerPassword)
		script := s.client("192.0.2.83")
		script.bearer = owner.do("POST", "/api/tokens", map[string]any{"name": "script", "full": true}).want(t, 201, "token").data()["token"].(string)
		person := s.login("olivia", ownerPassword, "192.0.2.84")
		made := func(path string, body map[string]any) string {
			t.Helper()
			return owner.do("POST", path, body).want(t, 201, path).data()["id"].(string)
		}
		home, other := made("/api/departments", map[string]any{"name": "Home"}), made("/api/departments", map[string]any{"name": "Other"})
		line := func(n string) string {
			return made("/api/trunks", map[string]any{"name": "Line " + n, "template_id": "generic", "transport": "udp", "main_number": "+4930231258" + n,
				"numbers": []string{"+4930231258" + n}, "settings": map[string]any{"mode": "address", "host": "192.0.2.2" + n[:1], "caller_id_mode": "pai"}})
		}
		long, short, bare := line("80"), line("90"), line("70")
		for trunk, days := range map[string]int{long: 3650, short: 100} {
			made("/api/recording-rules", map[string]any{"name": "Line", "applies_to": "trunk", "target_id": trunk, "mode": "always", "retention_days": days})
		}
		number := made("/api/dids", map[string]any{"number": "+493023125881", "trunk_id": long, "department_id": home})
		path := "/api/dids/" + number
		back := map[string]any{"trunk_id": long, "department_id": home}
		for _, c := range []struct {
			name string
			body map[string]any
			says string
		}{
			{"to a line that keeps for less", map[string]any{"trunk_id": short}, `"previous_retention_days":3650`},
			{"to a line without a rule", map[string]any{"trunk_id": bare}, `"previous_recorded":true`},
			{"line and department together", map[string]any{"trunk_id": short, "department_id": other}, `"previous_retention_days":3650`},
		} {
			if a := script.do("PATCH", path, c.body); a.status != 403 || a.code() != "retention_token" {
				t.Errorf("%s: a token: %d %s", c.name, a.status, a.raw)
			}
			if a := person.do("PATCH", path, c.body); a.status != 403 || a.code() != "step_up_required" {
				t.Errorf("%s: a session without a step-up: %d %s", c.name, a.status, a.raw)
			}
			if d := owner.do("GET", path, nil).want(t, 200, "read").data(); d["trunk_id"] != long || d["department_id"] != home {
				t.Errorf("%s: it moved all the same: %v", c.name, d)
			}
			owner.do("PATCH", path, c.body).want(t, 200, c.name+" after a step-up")
			if log := string(owner.do("GET", "/api/audit-log?limit=3", nil).want(t, 200, "audit").raw); !strings.Contains(log, c.says) {
				t.Errorf("%s: the audit log lacks %s: %s", c.name, c.says, log)
			}
			script.do("PATCH", path, back).want(t, 200, c.name+", back, kept longer")
		}
	})
}

// The recording rule of an extension or a queue moves with it, so the people of
// its new department see and change it, and those of the old one do not (#2898).
func TestARecordingRuleMovesWithItsExtensionAndItsQueue(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		owner.stepUp(ownerPassword)
		made := func(path string, body map[string]any) string {
			t.Helper()
			return owner.do("POST", path, body).want(t, 201, path).data()["id"].(string)
		}
		from, to := made("/api/departments", map[string]any{"name": "Sales"}), made("/api/departments", map[string]any{"name": "Support"})
		ext := made("/api/extensions", map[string]any{"number": "271", "name": "Emma Example", "department_id": from})
		other := made("/api/extensions", map[string]any{"number": "272", "name": "Erik Example", "department_id": from})
		queue := made("/api/queues", map[string]any{"number": "871", "name": "Support", "department_id": from})
		rule := func(applies, target string) string {
			return made("/api/recording-rules", map[string]any{"name": "Rule", "applies_to": applies, "target_id": target, "mode": "always", "retention_days": 400})
		}
		rules := map[string]string{"an extension": rule("extension", ext), "one of several": rule("extension", other), "a queue": rule("queue", queue)}
		one := map[string]any{"department_id": to}
		owner.do("PATCH", "/api/extensions/"+ext, one).want(t, 200, "move the extension")
		owner.do("POST", "/api/extensions/bulk/update", map[string]any{"ids": []string{other}, "department_id": to}).want(t, 200, "move several")
		owner.do("PATCH", "/api/queues/"+queue, one).want(t, 200, "move the queue")
		for name, id := range rules {
			if r := owner.do("GET", "/api/recording-rules/"+id, nil).want(t, 200, "read").data(); r["department_id"] != to {
				t.Errorf("%s: its rule is in department %v, want %s", name, r["department_id"], to)
			}
		}
	})
}
