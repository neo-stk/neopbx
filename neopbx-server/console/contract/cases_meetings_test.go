//go:build contract

package contract_test

import (
	"net/url"

	"github.com/neodeskapp/neopbx/neopbx-server/console/contract"
)

// Video meetings. The test stack runs with NEOPBX_MEETINGS off, so the
// console's meetings work and everything that needs the SFU says
// meetings_off: a guest's join, dial-out, recording. Each role's turn
// makes a scheduled meeting with an invitee, reads, lists, changes and
// mails it, sets up its personal room, and deletes the meeting again. The
// meeting page's routes refuse a key that belongs to nobody. The settings
// show the refusal of a browser session without a step-up.
func init() {
	sysAdmin := contract.Roles("signed-out", "manager", "system_admin")
	key := map[string]string{"X-Meeting-Key": "0000000000000000000000000000000000000000000000000000000000000000"}
	contract.Group("meetings",
		contract.Case{Name: "status", Path: "/api/meetings/status"},
		contract.Case{
			Name: "create", Method: "POST", Path: "/api/meetings",
			Body: map[string]any{"kind": "scheduled", "title": "Quarterly review", "starts_at": "2027-01-11T09:00:00.000Z",
				"ends_at": "2027-01-11T10:00:00.000Z", "time_zone": "Europe/Berlin", "passcode": "482913", "lobby": true,
				"invitees": []any{map[string]any{"email": "kai.lang@example.org", "name": "Kai Lang"}}},
			Capture:  map[string]string{"meeting": "data.id", "link": "data.link"},
			Volatile: []string{"data.link", "data.number", "data.url", "data.organiser", "data.department_id"},
		},
		contract.Case{
			Name: "create-without-times", Method: "POST", Path: "/api/meetings",
			Body: map[string]any{"kind": "scheduled", "title": "No times"}, Roles: contract.Roles("owner"),
		},
		contract.Case{
			Name: "create-bad-passcode", Method: "POST", Path: "/api/meetings",
			Body: map[string]any{"title": "Now", "passcode": "12ab"}, Roles: contract.Roles("owner"),
		},
		contract.Case{Name: "list", Path: "/api/meetings", Query: url.Values{"upcoming": {"true"}, "limit": {"10"}},
			Volatile: []string{"data.items", "data.total"}},
		contract.Case{Name: "list-all", Path: "/api/meetings", Query: url.Values{"scope": {"all"}, "limit": {"1"}},
			Volatile: []string{"data.items", "data.total"}},
		contract.Case{Name: "read", Path: "/api/meetings/{meeting}",
			Volatile: []string{"data.link", "data.number", "data.url", "data.organiser", "data.department_id"}},
		contract.Case{Name: "update", Method: "PATCH", Path: "/api/meetings/{meeting}", Body: map[string]any{"title": "Quarterly review 2027", "lobby": false},
			Volatile: []string{"data.link", "data.number", "data.url", "data.organiser", "data.department_id"}},
		contract.Case{Name: "participants", Path: "/api/meetings/{meeting}/participants"},
		contract.Case{Name: "participant-missing", Method: "POST", Path: "/api/meetings/{meeting}/participants/999999999/actions", Body: map[string]any{"action": "admit"}},
		contract.Case{Name: "end-not-live", Method: "POST", Path: "/api/meetings/{meeting}/actions", Body: map[string]any{"action": "end"}},
		contract.Case{Name: "dial-out-off", Method: "POST", Path: "/api/meetings/{meeting}/dial-out", Body: map[string]any{"number": "030 23125017"}},
		contract.Case{Name: "join-by-phone-off", Method: "POST", Path: "/api/meetings/{meeting}/join-by-phone"},
		contract.Case{Name: "invite", Method: "POST", Path: "/api/meetings/{meeting}/invitations", Body: map[string]any{}},
		contract.Case{Name: "invitation-file", Path: "/api/meetings/{meeting}/invitation.ics", Volatile: []string{"$"}},
		contract.Case{Name: "recordings", Path: "/api/meetings/{meeting}/recordings"},
		contract.Case{Name: "recording-missing", Path: "/api/meetings/recordings/999999999/file", Roles: contract.Roles("owner")},
		contract.Case{Name: "recording-delete-missing", Method: "DELETE", Path: "/api/meetings/recordings/999999999", Roles: contract.Roles("owner")},
		contract.Case{Name: "by-link", Path: "/api/meet/{link}", NoSession: true},
		contract.Case{Name: "by-link-file", Path: "/api/meet/{link}/invitation.ics", NoSession: true, Volatile: []string{"$"}},
		contract.Case{Name: "join-off", Method: "POST", Path: "/api/meet/{link}/join", Body: map[string]any{"name": "Kai Lang", "passcode": "482913"}},
		contract.Case{Name: "check-off", Method: "POST", Path: "/api/meet/{link}/check", Roles: contract.Roles("owner")},
		contract.Case{Name: "me-unknown-key", Path: "/api/meet/{link}/me", Headers: key, NoSession: true,
			Covers: []string{"POST /api/meet/{link}/token", "POST /api/meet/{link}/leave", "GET /api/meet/{link}/participants",
				"POST /api/meet/{link}/participants/{pid}/actions", "POST /api/meet/{link}/actions", "POST /api/meet/{link}/hand",
				"GET /api/meet/{link}/messages", "POST /api/meet/{link}/messages", "POST /api/meet/{link}/dial-out",
				"POST /api/meet/{link}/files", "GET /api/meet/{link}/files/{file}", "GET /api/meet/{link}/questions", "POST /api/meet/{link}/questions",
				"POST /api/meet/{link}/questions/{question}/actions", "GET /api/meet/{link}/polls", "POST /api/meet/{link}/polls",
				"POST /api/meet/{link}/polls/{poll}/votes", "POST /api/meet/{link}/polls/{poll}/actions",
				"GET /api/meet/{link}/shown", "POST /api/meet/{link}/shown/board", "POST /api/meet/{link}/shown/files", "DELETE /api/meet/{link}/shown/{shown}", "POST /api/meet/{link}/shown/{shown}/page",
				"GET /api/meet/{link}/shown/{shown}/pages/{page}", "POST /api/meet/{link}/shown/{shown}/strokes", "DELETE /api/meet/{link}/shown/{shown}/strokes", "DELETE /api/meet/{link}/shown/{shown}/strokes/{stroke}"}},
		contract.Case{Name: "chat-unknown-key", Method: "POST", Path: "/api/meet/{link}/messages", Headers: key, Body: map[string]any{"body": "Hello"},
			Roles: contract.Roles("owner")},
		contract.Case{Name: "delete", Method: "DELETE", Path: "/api/meetings/{meeting}"},
		contract.Case{Name: "personal-setup", Method: "POST", Path: "/api/meetings/personal",
			Volatile: []string{"data.link", "data.number", "data.url", "data.organiser", "data.department_id", "data.id"}},
		contract.Case{Name: "personal", Path: "/api/meetings/personal",
			Volatile: []string{"data.link", "data.number", "data.url", "data.organiser", "data.department_id", "data.id"}},
		contract.Case{Name: "knocks", Path: "/api/meetings/knocks"},
		contract.Case{Name: "settings", Path: "/api/meetings/settings", Roles: sysAdmin},
		contract.Case{Name: "settings-without-step-up", Method: "PUT", Path: "/api/meetings/settings",
			Body: map[string]any{"max_participants": 50, "recording_retention_days": 30, "dial_in_number": "+493023125100"}, Roles: sysAdmin},
	)
}
