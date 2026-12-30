package console

import (
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// While an admin is signed in as somebody, that person's voicemail messages
// and chats are closed, and where those messages are mailed; their status,
// forwarding, voicemail PIN and greetings are not (#3206).
func TestSignedInAsSomebodyTheirMessagesAndChatsAreClosed(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		main := defaultDepartment(t, owner)
		mara := s.addUser(owner, "mara", main, "manager")
		ben := s.addUser(owner, "ben", main, "user")
		ext := owner.do("POST", "/api/extensions", map[string]any{"number": "201", "name": "Mara", "account_id": mara}).
			want(t, 201, "extension").data()["id"].(string)
		benExt := owner.do("POST", "/api/extensions", map[string]any{"number": "202", "name": "Ben", "account_id": ben}).
			want(t, 201, "extension").data()["id"].(string)
		person := s.login("mara", "mara-password", "192.0.2.31")
		box := person.do("GET", "/api/voicemail/my-boxes", nil).want(t, 200, "boxes").items()[0].(map[string]any)["id"].(string)
		const number = "+493023125418"
		if _, err := db.Exec(t.Context(), `INSERT INTO voicemail_messages (box_id, call_id, caller_number, caller_name, received_at, duration_ms, size_bytes, file)
			VALUES (?, 'c1', ?, '', ?, 24000, 10, 'c1.wav')`, box, number, store.TimeValue(time.Now())); err != nil {
			t.Fatal(err)
		}
		messages := "/api/voicemail/boxes/" + box + "/messages"
		message := person.do("GET", messages, nil).want(t, 200, "messages").items()[0].(map[string]any)["id"].(string)
		chat := person.do("POST", "/api/chat/conversations", map[string]any{"kind": "direct", "account_id": ben}).
			want(t, 201, "chat").data()["id"].(string)
		person.do("POST", "/api/chat/conversations/"+chat+"/messages", map[string]any{"body": "At my desk until five"}).want(t, 201, "write")

		history := func(c *client, query string) int {
			t.Helper()
			return len(c.do("GET", "/api/me/history?"+query, nil).want(t, 200, "history").items())
		}
		chatEntry := func(c *client) bool {
			t.Helper()
			return strings.Contains(string(c.do("GET", "/api/console/bootstrap", nil).want(t, 200, "bootstrap").raw), `"phone-chat"`)
		}
		// What the person has, and has again once the admin has stopped
		theirs := func() {
			t.Helper()
			person.do("GET", "/api/voicemail/messages/"+message, nil).want(t, 200, "their message")
			person.do("GET", "/api/chat/conversations/"+chat+"/messages", nil).want(t, 200, "their chat")
			if v, c := history(person, "number=%2B"+strings.TrimPrefix(number, "+")), history(person, "extension_id="+benExt); v != 1 || c != 1 || !chatEntry(person) {
				t.Errorf("the person's own history: %d with the caller, %d with ben", v, c)
			}
		}
		theirs()

		owner.stepUp(ownerPassword)
		owner.do("POST", "/api/impersonation/start", map[string]any{"user_id": mara, "reason": "Ticket 42"}).want(t, 200, "start")
		owner.headers["X-NeoPBX-Viewing-As"] = "1"

		// Every route of the two is closed, unless it stands here
		open := []string{
			"GET /api/voicemail/my-boxes", "GET /api/voicemail/forward-targets", "GET /api/voicemail/boxes", "POST /api/voicemail/boxes",
			"GET /api/voicemail/boxes/{id}", "PATCH /api/voicemail/boxes/{id}",
			"PUT /api/voicemail/boxes/{id}/pin", "POST /api/voicemail/boxes/{id}/unlock", "GET /api/voicemail/boxes/{id}/greetings",
			"PUT /api/voicemail/boxes/{id}/greetings/{kind}", "DELETE /api/voicemail/boxes/{id}/greetings/{kind}",
			"GET /api/voicemail/boxes/{id}/greetings/{kind}/audio", "POST /api/voicemail/boxes/{id}/greetings/{kind}/record",
			"POST /api/voicemail/purge", "GET /api/voicemail/settings", "PATCH /api/voicemail/settings", "GET /api/voicemail/usage",
			"GET /api/chat/preferences", "PATCH /api/chat/preferences", "GET /api/chat/quick-replies", "POST /api/chat/quick-replies",
			"PATCH /api/chat/quick-replies/{id}", "DELETE /api/chat/quick-replies/{id}", "GET /api/chat/settings", "PATCH /api/chat/settings",
			"GET /api/chat/sms", "PATCH /api/chat/sms", "GET /api/chat/sms/numbers", "POST /api/chat/sms/numbers",
			"PATCH /api/chat/sms/numbers/{id}", "DELETE /api/chat/sms/numbers/{id}", "POST /api/chat/sms/webhook/{token}",
			"GET /api/live-chat/widgets", "POST /api/live-chat/widgets", "GET /api/live-chat/widgets/{id}", "PATCH /api/live-chat/widgets/{id}",
			"DELETE /api/live-chat/widgets/{id}", "POST /api/live-chat/widgets/{id}/key", "GET /api/live-chat/widgets/{id}/embed",
			"GET /api/live-chat/widgets/{id}/icon", "PUT /api/live-chat/widgets/{id}/icon", "DELETE /api/live-chat/widgets/{id}/icon",
			"GET /api/live-chat/busy", "POST /api/live-chat/visitors/{id}/block", "POST /api/live-chat/widgets/{id}/block-waiting",
			"GET /api/live-chat/blocks", "DELETE /api/live-chat/blocks/{id}",
		}
		closed := 0
		for _, rt := range s.srv.Deps().Router.Routes() {
			name := rt.Method + " " + rt.Path
			if !slices.ContainsFunc([]string{"/api/voicemail/", "/api/chat/", "/api/live-chat/", "/api/speech/voicemail/"}, func(p string) bool {
				return strings.HasPrefix(rt.Path, p)
			}) || slices.Contains(open, name) {
				continue
			}
			closed++
			id := message
			if strings.Contains(rt.Path, "conversations") {
				id = chat
			} else if strings.Contains(rt.Path, "boxes") {
				id = box
			}
			path := strings.NewReplacer("{id}", id, "{account_id}", ben).Replace(rt.Path)
			if a := owner.do(rt.Method, path, map[string]any{}); a.status != http.StatusForbidden || a.code() != "not_while_impersonating" {
				t.Errorf("%s answers %d %s", name, a.status, a.raw)
			}
		}
		if closed < 35 {
			t.Errorf("only %d routes were asked", closed)
		}
		if a := owner.do("GET", "/api/speech/search?q=invoice&source=voicemail", nil); a.code() != "not_while_impersonating" {
			t.Errorf("the search in the messages: %d %s", a.status, a.raw)
		}
		owner.do("GET", "/api/speech/search?q=invoice", nil).want(t, 200, "the search in the recordings")
		if v, c := history(owner, "number=%2B"+strings.TrimPrefix(number, "+")), history(owner, "extension_id="+benExt); v != 0 || c != 0 || chatEntry(owner) {
			t.Errorf("signed in as the person: %d with the caller, %d with ben, chat in the menu %v", v, c, chatEntry(owner))
		}

		// Nor how many messages a mailbox has
		counts := func(c *client) (out []float64) {
			t.Helper()
			for _, path := range []string{"/api/voicemail/my-boxes", "/api/voicemail/boxes"} {
				for _, it := range c.do("GET", path, nil).want(t, 200, path).items() {
					if b := it.(map[string]any); b["id"] == box {
						out = append(out, b["new_messages"].(float64), b["total_messages"].(float64), b["size_bytes"].(float64))
					}
				}
			}
			for _, query := range []string{"", "?messages_revision=true"} {
				b := c.do("GET", "/api/voicemail/boxes/"+box+query, nil).want(t, 200, "mailbox").data()
				out = append(out, b["new_messages"].(float64), b["total_messages"].(float64), b["size_bytes"].(float64))
			}
			return out
		}
		if got := counts(person); !slices.Equal(got, slices.Repeat([]float64{1, 1, 10}, 4)) {
			t.Errorf("the person's counts: %v", got)
		}
		if got := counts(owner); !slices.Equal(got, make([]float64, 12)) {
			t.Errorf("signed in as the person, the counts: %v", got)
		}

		// The person's own things
		owner.do("PUT", "/api/extensions/"+ext+"/status", map[string]any{"status": "away"}).want(t, 200, "status")
		owner.do("PATCH", "/api/extensions/"+ext+"/forwarding", map[string]any{}).want(t, 200, "forwarding")
		owner.do("PUT", "/api/voicemail/boxes/"+box+"/pin", map[string]any{"pin": "481516"}).want(t, 200, "PIN")
		owner.do("GET", "/api/voicemail/boxes/"+box+"/greetings", nil).want(t, 200, "greetings")
		owner.do("PATCH", "/api/voicemail/boxes/"+box, map[string]any{"play_caller_id": true}).want(t, 200, "a setting of the mailbox")
		// Where the messages are mailed is closed like the messages, and nothing else of such a change is saved
		for _, change := range []map[string]any{{"mail_address": "ada@example.com"}, {"delivery": "attach"}, {"mail_address": ""},
			{"delivery": "attach", "play_caller_id": false}} {
			if a := owner.do("PATCH", "/api/voicemail/boxes/"+box, change); a.status != http.StatusForbidden || a.code() != "not_while_impersonating" {
				t.Errorf("the mails of the mailbox, %v: %d %s", change, a.status, a.raw)
			}
		}
		if b := person.do("GET", "/api/voicemail/boxes/"+box, nil).want(t, 200, "mailbox").data(); b["mail_address"] != "" || b["play_caller_id"] != true {
			t.Errorf("the mailbox now: %v", b)
		}
		theirs()

		owner.do("POST", "/api/impersonation/stop", nil).want(t, 200, "stop")
		delete(owner.headers, "X-NeoPBX-Viewing-As")
		owner.do("GET", "/api/chat/conversations", nil).want(t, 200, "the admin's own chats")
		// From their own account, as far as their rights go
		owner.do("PATCH", "/api/voicemail/boxes/"+box, map[string]any{"mail_address": "ada@example.com"}).want(t, 200, "the mail address")
		person.do("PATCH", "/api/voicemail/boxes/"+box, map[string]any{"mail_address": "", "delivery": "none"}).want(t, 200, "the person's own change")
		theirs()
	})
}
