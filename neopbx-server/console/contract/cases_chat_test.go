//go:build contract

package contract_test

import (
	"net/url"
	"strings"

	"github.com/neodeskapp/neopbx/neopbx-server/console/contract"
)

// The chat: each role's turn lists its conversations and the seeded ones,
// makes a group of its own, sends, edits, reads, searches, exports and
// deletes in it, uploads a file, and tries the supervisor's routes (quick
// replies, contacts, settings, SMS numbers with their supervisor notice,
// office hours and auto reply),
// which chat.edit decides. The owner then runs an SMS conversation through
// the seeded test provider: start, transfer to the support line, take,
// close, reopen, hand to a queue that offers it to one agent, who
// declines it, and delete.
func init() {
	archive := map[string]string{"Authorization": "Bearer {secret:archive_token}"}
	// Switching the archive on starts it with that day: the mark is the
	// day before the recording.
	archiveDay := []string{"data.archive.archived_through"}
	contract.Group("chat",
		contract.Case{Name: "list", Path: "/api/chat/conversations", Query: url.Values{"limit": {"20"}}},
		contract.Case{Name: "list-waiting", Path: "/api/chat/conversations", Query: url.Values{"show": {"waiting"}}},
		contract.Case{Name: "list-bad-show", Path: "/api/chat/conversations", Query: url.Values{"show": {"everything"}}, Roles: contract.Roles("owner")},
		contract.Case{Name: "unread", Path: "/api/chat/unread"},
		contract.Case{Name: "people", Path: "/api/chat/people", Query: url.Values{"limit": {"5"}}},
		contract.Case{
			Name: "start-group", Method: "POST", Path: "/api/chat/conversations",
			Body:    map[string]any{"kind": "group", "title": "Contract check", "account_ids": []string{}},
			Capture: map[string]string{"conversation": "data.id"},
		},
		contract.Case{
			Name: "start-direct-with-nobody", Method: "POST", Path: "/api/chat/conversations",
			Body: map[string]any{"kind": "direct", "account_id": "999999999"}, Roles: contract.Roles("owner"),
		},
		contract.Case{Name: "read", Path: "/api/chat/conversations/{conversation}"},
		contract.Case{
			Name: "send", Method: "POST", Path: "/api/chat/conversations/{conversation}/messages",
			Body: map[string]any{"body": "Hello from the contract check", "client_id": "c-1"}, Capture: map[string]string{"message": "data.id"},
		},
		contract.Case{
			Name: "send-empty", Method: "POST", Path: "/api/chat/conversations/{conversation}/messages",
			Body: map[string]any{"body": "  "}, Roles: contract.Roles("owner"),
		},
		contract.Case{Name: "messages", Path: "/api/chat/conversations/{conversation}/messages", Query: url.Values{"limit": {"5"}}},
		contract.Case{Name: "messages-before", Path: "/api/chat/conversations/{conversation}/messages", Query: url.Values{"before_id": {"{message}"}, "limit": {"5"}}},
		contract.Case{Name: "edit", Method: "PATCH", Path: "/api/chat/messages/{message}", Body: map[string]any{"body": "Changed by the contract check"}},
		contract.Case{Name: "mark-read", Method: "POST", Path: "/api/chat/conversations/{conversation}/read", Body: map[string]any{}},
		contract.Case{Name: "typing", Method: "POST", Path: "/api/chat/conversations/{conversation}/typing"},
		contract.Case{Name: "members", Path: "/api/chat/conversations/{conversation}/members"},
		contract.Case{
			Name: "add-nobody", Method: "POST", Path: "/api/chat/conversations/{conversation}/members",
			Body: map[string]any{"account_id": "999999999"}, Roles: contract.Roles("owner"),
		},
		contract.Case{
			Name: "role-of-nobody", Method: "PATCH", Path: "/api/chat/conversations/{conversation}/members/999999999",
			Body: map[string]any{"role": "admin"}, Roles: contract.Roles("owner"),
		},
		contract.Case{Name: "mute", Method: "PATCH", Path: "/api/chat/conversations/{conversation}", Body: map[string]any{"muted": true}},
		contract.Case{Name: "search", Path: "/api/chat/search", Query: url.Values{"q": {"contract check"}}},
		contract.Case{Name: "search-too-short", Path: "/api/chat/search", Query: url.Values{"q": {"c"}}, Roles: contract.Roles("owner")},
		contract.Case{Name: "export", Path: "/api/chat/conversations/{conversation}/export", Query: url.Values{"format": {"json"}},
			VolatileHeaders: []string{"Content-Disposition"}},
		contract.Case{Name: "export-text", Path: "/api/chat/conversations/{conversation}/export", Volatile: []string{"$"},
			VolatileHeaders: []string{"Content-Disposition"}, Roles: contract.Roles("owner")},
		contract.Case{Name: "delete-message", Method: "DELETE", Path: "/api/chat/messages/{message}"},
		contract.Case{
			Name: "upload", Method: "POST", Path: "/api/chat/files",
			Multipart: []contract.Part{{Field: "file", FileName: "notes.txt", ContentType: "text/plain", Content: []byte("Order 4711 is packed.")}},
			Capture:   map[string]string{"file": "data.id"},
		},
		contract.Case{
			Name: "upload-refused", Method: "POST", Path: "/api/chat/files", Roles: contract.Roles("owner"),
			Multipart: []contract.Part{{Field: "file", FileName: "page.html", ContentType: "text/html", Content: []byte("<html><script>alert(1)</script></html>")}},
		},
		contract.Case{Name: "file", Path: "/api/chat/files/{file}"},
		contract.Case{Name: "leave", Method: "DELETE", Path: "/api/chat/conversations/{conversation}/members/999999999", Roles: contract.Roles("owner")},
		contract.Case{Name: "delete", Method: "DELETE", Path: "/api/chat/conversations/{conversation}"},
		contract.Case{Name: "preferences", Path: "/api/chat/preferences"},
		contract.Case{Name: "preferences-set", Method: "PATCH", Path: "/api/chat/preferences", Body: map[string]any{"digest_mail": true}},
		contract.Case{Name: "quick-replies", Path: "/api/chat/quick-replies"},
		contract.Case{
			Name: "quick-reply-add", Method: "POST", Path: "/api/chat/quick-replies",
			Body:    map[string]any{"category": "Orders", "language": "en", "title": "Order ready", "body": "Your order is ready to collect."},
			Capture: map[string]string{"reply": "data.id"},
		},
		contract.Case{Name: "quick-reply-update", Method: "PATCH", Path: "/api/chat/quick-replies/{reply}", Body: map[string]any{"title": "Order is ready"}},
		contract.Case{Name: "quick-reply-delete", Method: "DELETE", Path: "/api/chat/quick-replies/{reply}"},
		contract.Case{Name: "contacts", Path: "/api/chat/contacts", Capture: map[string]string{"contact": "data.items[0].id"}},
		contract.Case{Name: "contact-update", Method: "PATCH", Path: "/api/chat/contacts/{contact}", Body: map[string]any{"name": ""}, Roles: contract.Roles("manager", "owner")},
		contract.Case{Name: "settings", Path: "/api/chat/settings"},
		contract.Case{Name: "settings-set", Method: "PATCH", Path: "/api/chat/settings", Body: map[string]any{"edit_minutes": 60}},
		contract.Case{Name: "sms", Path: "/api/chat/sms", Volatile: []string{"data.webhook_path", "data.webhook_url"}},
		contract.Case{Name: "sms-set", Method: "PATCH", Path: "/api/chat/sms", Body: map[string]any{"provider": "test"},
			Volatile: []string{"data.webhook_path", "data.webhook_url"}},
		contract.Case{Name: "sms-numbers", Path: "/api/chat/sms/numbers", Capture: map[string]string{"number": "data.items[0].id",
			"number_dest_kind": "data.items[0].destination.kind", "number_dest": "data.items[0].destination.id"}},
		contract.Case{Name: "sms-number-add-unknown-did", Method: "POST", Path: "/api/chat/sms/numbers", Body: map[string]any{"did_id": "999999999"}},
		contract.Case{Name: "sms-number-update-unknown", Method: "PATCH", Path: "/api/chat/sms/numbers/999999999", Body: map[string]any{"enabled": true}},
		contract.Case{Name: "sms-number-delete-unknown", Method: "DELETE", Path: "/api/chat/sms/numbers/999999999"},
		// The supervisor notice (#516): set, refused out of its bounds, and
		// off again in each role's turn, so later answers see the number as
		// seeded.
		contract.Case{Name: "sms-number-notice", Method: "PATCH", Path: "/api/chat/sms/numbers/{number}", Body: map[string]any{"supervisor_notice_minutes": 15}},
		contract.Case{
			Name: "sms-number-notice-refused", Method: "PATCH", Path: "/api/chat/sms/numbers/{number}", Roles: contract.Roles("owner"),
			Body: map[string]any{"supervisor_notice_minutes": 1441}, BadBody: "more than 1440 minutes",
		},
		contract.Case{Name: "sms-number-notice-off", Method: "PATCH", Path: "/api/chat/sms/numbers/{number}", Body: map[string]any{"supervisor_notice_minutes": 0}},
		// The office hours (#517): the number follows the seeded office
		// hours with a closed destination, bad hours are refused, and an
		// empty schedule lets go of both in each role's turn.
		contract.Case{Name: "sms-hours-schedule", Path: "/api/schedules", As: "owner", Query: url.Values{"limit": {"1"}},
			Capture: map[string]string{"office": "data.items[0].id"}, Volatile: []string{"data.items[*].state"}},
		contract.Case{Name: "sms-number-hours", Method: "PATCH", Path: "/api/chat/sms/numbers/{number}", Body: map[string]any{"schedule_id": "{office}",
			"closed_destination": map[string]any{"kind": "{number_dest_kind}", "id": "{number_dest}"}}},
		contract.Case{Name: "sms-number-hours-refused", Method: "PATCH", Path: "/api/chat/sms/numbers/{number}", Roles: contract.Roles("owner"),
			Body: map[string]any{"schedule_id": "999999999"}},
		contract.Case{Name: "sms-number-hours-bad-kind", Method: "PATCH", Path: "/api/chat/sms/numbers/{number}", Roles: contract.Roles("owner"),
			Body: map[string]any{"schedule_id": "{office}", "closed_destination": map[string]any{"kind": "voicemail", "id": "{number_dest}"}}},
		// The auto reply outside the office hours: set, refused when too
		// long, and cleared before the schedule lets go.
		contract.Case{Name: "sms-number-auto-reply", Method: "PATCH", Path: "/api/chat/sms/numbers/{number}",
			Body: map[string]any{"closed_reply": "Thanks for your message. We're closed now and answer from 8:00 tomorrow."}},
		contract.Case{
			Name: "sms-number-auto-reply-refused", Method: "PATCH", Path: "/api/chat/sms/numbers/{number}", Roles: contract.Roles("owner"),
			Body: map[string]any{"closed_reply": strings.Repeat("x", 1531)}, BadBody: "an auto reply longer than 1530 characters",
		},
		contract.Case{Name: "sms-number-auto-reply-off", Method: "PATCH", Path: "/api/chat/sms/numbers/{number}", Body: map[string]any{"closed_reply": ""}},
		contract.Case{Name: "sms-number-hours-off", Method: "PATCH", Path: "/api/chat/sms/numbers/{number}", Body: map[string]any{"schedule_id": ""}},
		contract.Case{
			Name: "sms-start", Method: "POST", Path: "/api/chat/conversations", As: "owner",
			Body:    map[string]any{"kind": "external", "channel": "sms", "number_id": "{number}", "to": "030 23125829", "body": "Your repair is ready."},
			Capture: map[string]string{"sms": "data.id"},
		},
		contract.Case{
			Name: "sms-transfer", Method: "POST", Path: "/api/chat/conversations/{sms}/transfer", As: "owner",
			Body: map[string]any{"destination": map[string]any{"kind": "extension", "id": "999999999"}},
		},
		contract.Case{Name: "sms-take", Method: "POST", Path: "/api/chat/conversations/{sms}/take"},
		contract.Case{Name: "sms-close", Method: "POST", Path: "/api/chat/conversations/{sms}/close", Body: map[string]any{}},
		contract.Case{Name: "sms-reopen", Method: "POST", Path: "/api/chat/conversations/{sms}/reopen"},
		// A queue offers the conversation to one agent at a time (#523): a
		// hunt queue of Ben Schulz's (e2e_user) department with him alone
		// offers it to him; he declines it, and declining a chat nobody
		// offers the owner is refused.
		contract.Case{
			Name: "chat-queue-extension", Path: "/api/extensions", Query: url.Values{"q": {"301"}}, As: "owner", Roles: contract.Roles("owner"),
			Capture: map[string]string{"ext301": "data.items[0].id", "ext301_department": "data.items[0].department_id"},
		},
		contract.Case{
			Name: "chat-queue", Method: "POST", Path: "/api/queues", As: "owner", Roles: contract.Roles("owner"),
			Body: map[string]any{"number": "879", "name": "Chat queue", "department_id": "{ext301_department}", "strategy": "hunt",
				"agents": []any{map[string]any{"extension_id": "{ext301}"}}},
			Capture: map[string]string{"chat_queue": "data.id"},
		},
		contract.Case{
			Name: "sms-to-queue", Method: "POST", Path: "/api/chat/conversations/{sms}/transfer", As: "owner", Roles: contract.Roles("owner"),
			Body: map[string]any{"destination": map[string]any{"kind": "queue", "id": "{chat_queue}"}},
		},
		contract.Case{Name: "sms-offered", Path: "/api/chat/conversations/{sms}", As: "user", Roles: contract.Roles("owner")},
		contract.Case{Name: "sms-decline", Method: "POST", Path: "/api/chat/conversations/{sms}/decline", As: "user", Roles: contract.Roles("owner")},
		contract.Case{Name: "sms-decline-refused", Method: "POST", Path: "/api/chat/conversations/{sms}/decline", As: "owner", Roles: contract.Roles("owner")},
		contract.Case{Name: "chat-queue-delete", Method: "DELETE", Path: "/api/queues/{chat_queue}", As: "owner", Roles: contract.Roles("owner")},
		contract.Case{Name: "sms-delete", Method: "DELETE", Path: "/api/chat/conversations/{sms}", As: "owner"},
		contract.Case{
			Name: "webhook-unknown", Method: "POST", Path: "/api/chat/sms/webhook/0000000000000000", NoCookies: true,
			Body: map[string]any{"event": "inbound"}, Roles: contract.Roles("owner"),
		},
	)
	contract.Group("chat-archive",
		// The daily archive (#519) needs backup.view besides chat.edit, and
		// a step-up from a browser session, so the owner uses temporary API
		// tokens (revoked at once): one without backup.view is refused; the
		// other sets the seeded backup target with the team chats and is
		// refused a target that is none. Only a person moves the archive or
		// turns it off (#2820), so the owner proves the password for that, and
		// signs out at the end: no later group leans on the step-up.
		contract.Case{Name: "archive-before-step-up", Method: "PATCH", Path: "/api/chat/settings", Body: map[string]any{"archive_target_id": "1"}},
		contract.Case{
			Name: "archive-token", Method: "POST", Path: "/api/tokens", StepUp: true, Roles: contract.Roles("owner"),
			Body:    map[string]any{"name": "Chat archive", "permissions": []string{"chat.edit", "backup.view"}},
			Capture: map[string]string{"archive_token_id": "data.item.id"}, CaptureSecret: map[string]string{"archive_token": "data.token"},
		},
		contract.Case{
			Name: "archive-chat-only-token", Method: "POST", Path: "/api/tokens", StepUp: true, Roles: contract.Roles("owner"),
			Body:    map[string]any{"name": "Chat only", "permissions": []string{"chat.edit"}},
			Capture: map[string]string{"chat_token_id": "data.item.id"}, CaptureSecret: map[string]string{"chat_token": "data.token"},
		},
		contract.Case{Name: "archive-without-backup-view", Method: "PATCH", Path: "/api/chat/settings", Roles: contract.Roles("owner"),
			Headers: map[string]string{"Authorization": "Bearer {secret:chat_token}"}, NoCookies: true, Body: map[string]any{"archive_target_id": "1"}},
		contract.Case{Name: "archive-set", Method: "PATCH", Path: "/api/chat/settings", Roles: contract.Roles("owner"), Headers: archive, NoCookies: true,
			Body: map[string]any{"archive_target_id": "1", "archive_team_chats": true}, Volatile: archiveDay},
		// A department's manager reads the archive's state while it is on,
		// never the targets; a failed run's error would read "The last
		// archive run failed." (TestChatRoutesThroughThePipeline,
		// archive-run).
		contract.Case{Name: "archive-manager", Path: "/api/chat/settings", Roles: contract.Roles("owner"), As: "manager", Volatile: archiveDay},
		// Archive without encryption from now on (#519) needs backup.view
		// as the other archive members do; on an archive that is plain
		// already it changes nothing. An archive that falls behind, the
		// days not archived and Admin home's entry need days to pass, which
		// the stack cannot (TestChatArchiveBehindIsOnAdminHome).
		contract.Case{Name: "archive-plain-without-backup-view", Method: "PATCH", Path: "/api/chat/settings", Roles: contract.Roles("owner"),
			Headers: map[string]string{"Authorization": "Bearer {secret:chat_token}"}, NoCookies: true, Body: map[string]any{"archive_without_encryption": true}},
		contract.Case{Name: "archive-plain", Method: "PATCH", Path: "/api/chat/settings", Roles: contract.Roles("owner"), Headers: archive, NoCookies: true,
			Body: map[string]any{"archive_without_encryption": true}, Volatile: archiveDay},
		// A backup target that is off is refused.
		contract.Case{
			Name: "archive-target-off-create", Method: "POST", Path: "/api/backup-targets", StepUp: true, Roles: contract.Roles("owner"),
			Body:    map[string]any{"name": "Chat archive off", "kind": "folder", "path": "/srv/neopbx-chat-off", "enabled": false, "own_disk": true},
			Capture: map[string]string{"off_target": "data.id"},
		},
		contract.Case{Name: "archive-target-off", Method: "PATCH", Path: "/api/chat/settings", Roles: contract.Roles("owner"), Headers: archive, NoCookies: true,
			Body: map[string]any{"archive_target_id": "{off_target}"}},
		contract.Case{Name: "archive-target-off-delete", Method: "DELETE", Path: "/api/backup-targets/{off_target}", Roles: contract.Roles("owner")},
		// The archive's target is not deleted while the archive writes to
		// it (#2296): the archive moves to a spare target, whose delete is
		// refused, and back, after which the spare goes.
		contract.Case{
			Name: "archive-spare-create", Method: "POST", Path: "/api/backup-targets", StepUp: true, Roles: contract.Roles("owner"),
			Body:    map[string]any{"name": "Chat archive spare", "kind": "folder", "path": "/srv/neopbx-chat-spare", "own_disk": true},
			Capture: map[string]string{"spare_target": "data.id"},
		},
		contract.Case{Name: "archive-move-token", Method: "PATCH", Path: "/api/chat/settings", Roles: contract.Roles("owner"), Headers: archive, NoCookies: true,
			Body: map[string]any{"archive_target_id": "{spare_target}"}},
		contract.Case{Name: "archive-step-up", Method: "POST", Path: "/api/auth/step-up", Roles: contract.Roles("owner"),
			Body: map[string]any{"password": "{secret:e2e_password}"}},
		contract.Case{Name: "archive-move", Method: "PATCH", Path: "/api/chat/settings", Roles: contract.Roles("owner"),
			Body: map[string]any{"archive_target_id": "{spare_target}"}, Volatile: archiveDay},
		contract.Case{Name: "archive-target-in-use", Method: "DELETE", Path: "/api/backup-targets/{spare_target}", Roles: contract.Roles("owner")},
		contract.Case{Name: "archive-move-back", Method: "PATCH", Path: "/api/chat/settings", Roles: contract.Roles("owner"),
			Body: map[string]any{"archive_target_id": "1"}, Volatile: archiveDay},
		contract.Case{Name: "archive-spare-delete", Method: "DELETE", Path: "/api/backup-targets/{spare_target}", Roles: contract.Roles("owner")},
		contract.Case{Name: "archive-refused", Method: "PATCH", Path: "/api/chat/settings", Roles: contract.Roles("owner"), Headers: archive, NoCookies: true,
			Body: map[string]any{"archive_target_id": "999999999"}},
		contract.Case{Name: "archive-off", Method: "PATCH", Path: "/api/chat/settings", Roles: contract.Roles("owner"),
			Body: map[string]any{"archive_target_id": "", "archive_team_chats": false}, Volatile: archiveDay},
		contract.Case{Name: "archive-token-revoke", Method: "DELETE", Path: "/api/tokens/{archive_token_id}", Roles: contract.Roles("owner")},
		contract.Case{Name: "archive-chat-only-token-revoke", Method: "DELETE", Path: "/api/tokens/{chat_token_id}", Roles: contract.Roles("owner")},
		contract.Case{Name: "archive-sign-out", Method: "POST", Path: "/api/auth/logout", Roles: contract.Roles("owner")},
	)
}
