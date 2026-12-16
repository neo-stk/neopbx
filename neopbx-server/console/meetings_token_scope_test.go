package console

import (
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// An API token of a person reaches the person's own meetings, the ones
// they are invited to and their passcodes and links only when its
// permissions name the meeting permissions; otherwise the meeting routes
// answer as for anyone without them (#2104).
func TestATokenSeesThePersonsMeetingsOnlyWithTheMeetingPermissions(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s, _ := meetingServer(t, db)
		owner := s.setup()
		dept := s.department(owner, "Sales")
		s.addUser(owner, "anna", dept, "manager")
		if _, err := db.Exec(t.Context(), `UPDATE accounts SET email = 'anna@fernhill.example' WHERE username = 'anna'`); err != nil {
			t.Fatal(err)
		}
		anna := s.login("anna", "anna-password", "192.0.2.20")
		own := anna.do("POST", "/api/meetings", map[string]any{"title": "Sales weekly", "passcode": "482913"}).want(t, 201, "meeting").data()
		anna.do("POST", "/api/meetings/personal", nil).want(t, 201, "personal room")
		start := time.Now().Add(time.Hour).UTC().Truncate(time.Minute)
		invited := owner.do("POST", "/api/meetings", map[string]any{"kind": "scheduled", "title": "Board", "passcode": "771204",
			"starts_at": start.Format(time.RFC3339), "ends_at": start.Add(time.Hour).Format(time.RFC3339),
			"invitees": []map[string]any{{"email": "anna@fernhill.example", "name": "Anna"}}}).want(t, 201, "invitation").data()

		token := func(permissions ...string) *client {
			c := s.client("192.0.2.21")
			c.bearer = anna.do("POST", "/api/tokens", map[string]any{"name": "script", "permissions": permissions}).want(t, 201, "token").data()["token"].(string)
			return c
		}
		secrets := []string{"482913", "771204", own["link"].(string), invited["link"].(string)}

		other := token("phonebook.view")
		for _, scope := range []string{"", "?scope=mine", "?scope=invited", "?scope=all"} {
			a := other.do("GET", "/api/meetings"+scope, nil).want(t, 200, "list "+scope)
			if n := a.data()["total"]; n != float64(0) {
				t.Errorf("a token without the meeting permissions lists %v meetings with %q", n, scope)
			}
			for _, secret := range secrets {
				if strings.Contains(string(a.raw), secret) {
					t.Errorf("the list %q shows %q to a token without the meeting permissions", scope, secret)
				}
			}
		}
		other.do("GET", "/api/meetings/"+own["id"].(string), nil).want(t, 404, "her meeting by its id")
		other.do("GET", "/api/meetings/personal", nil).want(t, 404, "her personal room")
		other.do("POST", "/api/meetings/personal", nil).want(t, 403, "her personal room made or read")
		count := func() int {
			t.Helper()
			var n int
			if err := db.QueryRow(t.Context(), `SELECT COUNT(*) FROM meetings`).Scan(&n); err != nil {
				t.Fatal(err)
			}
			return n
		}
		before := count()
		other.do("POST", "/api/meetings", map[string]any{"title": "From a script"}).want(t, 403, "a meeting made by a token without the meeting permissions")
		token("meeting.view").do("POST", "/api/meetings", map[string]any{"title": "From a script"}).want(t, 403, "a meeting made by a token that may only see meetings")
		if n := count(); n != before {
			t.Errorf("refused tokens made %d meetings", n-before)
		}

		// A token with meeting.edit alone lists and reads her meeting, with
		// its passcode, alike
		edit := token("meeting.edit")
		if !strings.Contains(string(edit.do("GET", "/api/meetings?scope=mine", nil).want(t, 200, "her own meetings, edit only").raw), "482913") {
			t.Error("a token with meeting.edit alone lists her meetings without their passcode")
		}
		edit.do("GET", "/api/meetings/"+own["id"].(string), nil).want(t, 200, "her meeting by its id, edit only")

		meetings := token("meeting.view", "meeting.edit")
		mine := meetings.do("GET", "/api/meetings?scope=mine", nil).want(t, 200, "her own meetings")
		if !strings.Contains(string(mine.raw), "482913") {
			t.Errorf("a token with the meeting permissions does not see her meeting's passcode: %s", mine.raw)
		}
		if !strings.Contains(string(meetings.do("GET", "/api/meetings?scope=invited", nil).want(t, 200, "her invitations").raw), invited["link"].(string)) {
			t.Error("a token with the meeting permissions does not see the meeting she is invited to")
		}
	})
}
