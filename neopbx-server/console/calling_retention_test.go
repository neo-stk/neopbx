package console

import (
	"strings"
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// Fewer days in the call journal delete calls for good: only a person who
// proved the password sets them, an API token never (#2791).
func TestOnlyASignedInPersonShortensTheCallJournal(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		const path = "/api/calling/settings"
		tok := owner.do("POST", "/api/tokens", map[string]any{"name": "settings script", "permissions": []string{"server.config"}})
		if tok.status != 201 {
			owner.stepUp(ownerPassword)
			tok = owner.do("POST", "/api/tokens", map[string]any{"name": "settings script", "permissions": []string{"server.config"}})
		}
		script := s.client("192.0.2.72")
		script.bearer = tok.want(t, 201, "token").data()["token"].(string)
		person := s.login("olivia", ownerPassword, "192.0.2.73")
		days := func(c *client, n int) answer { return c.do("PATCH", path, map[string]any{"journal_retention_days": n}) }
		saved := func(want float64) {
			t.Helper()
			if got := person.do("GET", path, nil).want(t, 200, "read").data()["journal_retention_days"]; got != want {
				t.Errorf("saved are %v days, want %v", got, want)
			}
		}
		if a := days(script, 364); a.status != 403 || a.code() != "calling_retention_token" {
			t.Errorf("a token shortens it: %d %s", a.status, a.raw)
		}
		if a := days(person, 364); a.status != 403 || a.code() != "step_up_required" {
			t.Errorf("without a step-up: %d %s", a.status, a.raw)
		}
		saved(365)
		// The same days, more, for ever, and everything else need neither
		days(script, 365).want(t, 200, "the same days")
		days(script, 400).want(t, 200, "more days")
		days(person, 0).want(t, 200, "for ever")
		person.do("PATCH", path, map[string]any{"area_code": "30"}).want(t, 200, "another setting")
		saved(0)
		// Any number is less than for ever
		if a := days(script, 3650); a.status != 403 || a.code() != "calling_retention_token" {
			t.Errorf("a token ends for ever: %d %s", a.status, a.raw)
		}
		person.stepUp(ownerPassword)
		days(person, 30).want(t, 200, "after a step-up")
		saved(30)
		log := string(person.do("GET", "/api/audit-log?limit=5", nil).want(t, 200, "audit").raw)
		if !strings.Contains(log, `"journal_retention_days":30`) || !strings.Contains(log, `"previous_journal_retention_days":0`) {
			t.Errorf("the audit log does not name both numbers: %s", log)
		}
		// While the saved number cannot be read nothing is deleted
		if err := db.SetConfig(t.Context(), calling.KeyRetentionDays, "many"); err != nil {
			t.Fatal(err)
		}
		if a := days(script, 3650); a.status != 403 {
			t.Errorf("a token replaces a number that cannot be read: %d %s", a.status, a.raw)
		}
	})
}
