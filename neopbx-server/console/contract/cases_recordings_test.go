//go:build contract

package contract_test

import (
	"net/url"

	"github.com/neodeskapp/neopbx/neopbx-server/console/contract"
)

// Call recording: each role's turn lists the rules, makes a rule of the
// whole server, reads, changes and deletes it, then lists and plays the
// seeded recordings it may see (devseed's recordings step: 5eed...01 is a
// Support call of Mira Novak, ...03 one of Ben Schulz with Mira), reads
// the settings and asks for the recording of a call that does not run.
// The manager of Support deletes the failed recording ...05. A browser
// session needs a step-up to change the settings, an API token with
// server.config none: a session is refused, then the owner
// writes with a token it makes and revokes, so no step-up reaches the
// groups after this one. The refusal is shown to the system admin: the
// owner may still hold a step-up of the me group, which lasts five
// minutes.
func init() {
	recordingBearer := map[string]string{"Authorization": "Bearer {secret:recording_token}"}
	contract.Group("recordings",
		contract.Case{Name: "rules", Path: "/api/recording-rules", Query: url.Values{"limit": {"3"}}},
		contract.Case{Name: "rules-of-extensions", Path: "/api/recording-rules", Query: url.Values{"applies_to": {"extension"}}},
		contract.Case{
			Name: "rule-create", Method: "POST", Path: "/api/recording-rules",
			Body: map[string]any{"name": "Night line", "applies_to": "server", "direction": "inbound", "mode": "on_demand",
				"announcement": "notice"},
			Capture: map[string]string{"rule": "data.id"},
		},
		contract.Case{
			Name: "rule-create-bad-mode", Method: "POST", Path: "/api/recording-rules", Roles: contract.Roles("owner"),
			Body: map[string]any{"name": "Odd", "applies_to": "server", "mode": "sometimes"}, BadBody: "mode is not one of the modes",
		},
		contract.Case{
			Name: "rule-create-unknown-extension", Method: "POST", Path: "/api/recording-rules", Roles: contract.Roles("owner"),
			Body: map[string]any{"name": "Nobody", "applies_to": "extension", "target_id": "999999", "mode": "always"},
		},
		contract.Case{Name: "rule-read", Path: "/api/recording-rules/{rule}"},
		// One with days of its own takes a step-up to go off or away (#2861):
		// TestARuleThatKeepsLongerEndsOnlyByASignedInPerson
		contract.Case{Name: "rule-update", Method: "PATCH", Path: "/api/recording-rules/{rule}", Body: map[string]any{"enabled": false, "position": 9}},
		contract.Case{Name: "rule-delete", Method: "DELETE", Path: "/api/recording-rules/{rule}"},
		contract.Case{Name: "list", Path: "/api/recordings", Query: url.Values{"limit": {"2"}}, Volatile: []string{"data.items[*].sha256"}},
		contract.Case{Name: "list-inbound", Path: "/api/recordings", Query: url.Values{"direction": {"inbound"}, "state": {"ready"}},
			Volatile: []string{"data.items[*].sha256"}},
		contract.Case{Name: "list-bad-time", Path: "/api/recordings", Query: url.Values{"from": {"yesterday"}}, Roles: contract.Roles("owner")},
		contract.Case{Name: "read", Path: "/api/recordings/5eed000000000001"},
		contract.Case{Name: "read-own", Path: "/api/recordings/5eed000000000003"},
		contract.Case{Name: "play-part", Path: "/api/recordings/5eed000000000003/audio", Headers: map[string]string{"Range": "bytes=0-99"}},
		contract.Case{Name: "download", Path: "/api/recordings/5eed000000000002/download"},
		contract.Case{Name: "download-none", Path: "/api/recordings/download"},
		contract.Case{Name: "download-unknown", Path: "/api/recordings/download", Query: url.Values{"ids": {"5eed000000000001,nope"}}},
		contract.Case{Name: "delete-many-count", Method: "POST", Path: "/api/recordings/delete",
			Body: map[string]any{"direction": "inbound", "to": "2099-01-01T00:00:00.000Z", "dry_run": true}},
		contract.Case{Name: "delete-many-unknown", Method: "POST", Path: "/api/recordings/delete", Body: map[string]any{"ids": []any{"nope"}}},
		contract.Case{Name: "delete-many-without-time", Method: "POST", Path: "/api/recordings/delete", Roles: contract.Roles("owner"),
			Body: map[string]any{"direction": "inbound"}},
		contract.Case{Name: "settings", Path: "/api/recordings/settings", Volatile: []string{"data.storage.free_bytes"}},
		contract.Case{
			Name: "settings-without-step-up", Method: "PATCH", Path: "/api/recordings/settings", Roles: contract.Roles("system_admin"),
			Body: map[string]any{"retention_days": 90},
		},
		contract.Case{
			Name: "settings-token", Method: "POST", Path: "/api/tokens", StepUp: true, Roles: contract.Roles("owner"),
			Body:          map[string]any{"name": "Recording script", "permissions": []string{"server.config"}},
			Capture:       map[string]string{"recording_token_id": "data.item.id"},
			CaptureSecret: map[string]string{"recording_token": "data.token"},
		},
		contract.Case{
			Name: "settings-bad-code", Method: "PATCH", Path: "/api/recordings/settings", Roles: contract.Roles("owner"),
			Body: map[string]any{"pause_code": "12"}, Headers: recordingBearer, NoCookies: true,
		},
		contract.Case{
			Name: "settings-save", Method: "PATCH", Path: "/api/recordings/settings", Roles: contract.Roles("owner"),
			Body: map[string]any{"retention_days": 90, "stereo": true}, Volatile: []string{"data.storage.free_bytes"},
			Headers: recordingBearer, NoCookies: true,
		},
		contract.Case{
			Name: "settings-messages-shorter-token", Method: "PATCH", Path: "/api/recordings/settings", Roles: contract.Roles("owner"),
			Body: map[string]any{"message_retention_days": 20}, Headers: recordingBearer, NoCookies: true,
		},
		// Calls the setting keeps longer would go sooner (#2866)
		contract.Case{
			Name: "rule-shorter-token", Method: "POST", Path: "/api/recording-rules", Roles: contract.Roles("owner"),
			Body:    map[string]any{"name": "Shorter", "applies_to": "server", "mode": "on_demand", "retention_days": 3},
			Headers: recordingBearer, NoCookies: true,
		},
		contract.Case{Name: "settings-token-revoke", Method: "DELETE", Path: "/api/tokens/{recording_token_id}", Roles: contract.Roles("owner")},
		contract.Case{Name: "call-state", Path: "/api/calls/nope/recording"},
		contract.Case{Name: "call-start", Method: "POST", Path: "/api/calls/nope/recording", Body: map[string]any{"action": "start"}},
		contract.Case{Name: "list-not-deleted", Path: "/api/recordings", Query: url.Values{"state": {"not_deleted"}}, Roles: contract.Roles("owner")},
		// Only a system role may leave the copy in the archive
		contract.Case{Name: "delete-leave-copy-refused", Method: "DELETE", Path: "/api/recordings/5eed000000000005",
			Query: url.Values{"leave_copy": {"/mnt/nas/recordings/5eed000000000005.wav"}}, Roles: contract.Roles("manager")},
		// Nor does a script, whatever its rights
		contract.Case{
			Name: "delete-token", Method: "POST", Path: "/api/tokens", StepUp: true, Roles: contract.Roles("owner"),
			Body:          map[string]any{"name": "Deleting script", "permissions": []string{"recording.view", "recording.delete"}},
			Capture:       map[string]string{"deleting_token_id": "data.item.id"},
			CaptureSecret: map[string]string{"deleting_token": "data.token"},
		},
		contract.Case{Name: "delete-leave-copy-token", Method: "DELETE", Path: "/api/recordings/5eed000000000001",
			Query: url.Values{"leave_copy": {"/mnt/nas/recordings/5eed000000000001.wav"}}, Roles: contract.Roles("owner"),
			Headers: map[string]string{"Authorization": "Bearer {secret:deleting_token}"}, NoCookies: true},
		contract.Case{Name: "delete-token-revoke", Method: "DELETE", Path: "/api/tokens/{deleting_token_id}", Roles: contract.Roles("owner")},
		contract.Case{Name: "delete", Method: "DELETE", Path: "/api/recordings/5eed000000000005"},
	)
}
