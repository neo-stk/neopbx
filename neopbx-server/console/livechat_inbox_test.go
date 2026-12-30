package console

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/chat"
	"github.com/neodeskapp/neopbx/neopbx-server/console/routes/livechat"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/serverzone"
	"github.com/neodeskapp/neopbx/neopbx-server/widget"
)

// newLiveChatWithChat is a server whose widgets reach the real team chat
// (#614): the widget service has no inbox of its own, so the server
// connects it, and the jobs run, so the chat's outbox hands answers to
// the widget at once.
func newLiveChatWithChat(t *testing.T, db *store.DB) *liveChat {
	t.Helper()
	lc := &liveChat{}
	lc.server = newServerWith(t, db, nil, func(o *Options) {
		// The server's clock, as the chat and the sessions have it.
		lc.svc = widget.NewService(widget.Options{DB: db, Challenge: widget.NewProofOfWork(6), PollWait: 300 * time.Millisecond, Now: o.Now})
		o.Widgets = lc.svc
	})
	ctx, cancel := context.WithCancel(context.Background())
	lc.srv.Deps().Jobs.Start(ctx)
	t.Cleanup(func() {
		cancel()
		lc.srv.Deps().Jobs.Stop()
	})
	lc.owner = lc.setup()
	return lc
}

// A visitor's chat reaches the agent of the widget's destination in the
// team chat, and only them; their answer reaches the visitor, and their
// close ends the visitor's chat.
func TestLiveChatVisitorsChatWithTheAgentsInTheTeamChat(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		lc := newLiveChatWithChat(t, db)
		head := defaultDepartment(t, lc.owner)
		sales := lc.department(lc.owner, "Sales")
		benID := lc.addUser(lc.owner, "ben", head, "user")
		ulfID := lc.addUser(lc.owner, "ulf", sales, "user")
		lc.addUser(lc.owner, "gina", sales, "group_admin")
		ext := lc.owner.do("POST", "/api/extensions", map[string]any{"number": "205", "name": "Ben", "department_id": head, "account_id": benID}).
			want(t, 201, "ben's extension").data()["id"].(string)
		lc.owner.do("POST", "/api/extensions", map[string]any{"number": "401", "name": "Ulf", "department_id": sales, "account_id": ulfID}).
			want(t, 201, "ulf's extension")
		ben := lc.login("ben", "ben-password", "192.0.2.181")
		ulf := lc.login("ulf", "ulf-password", "192.0.2.182")
		gina := lc.login("gina", "gina-password", "192.0.2.183")
		_, key := lc.widget(t, map[string]any{"destination": map[string]any{"kind": "extension", "id": ext}, "prechat": map[string]any{
			"name": "optional", "email": "optional", "phone": "off"}})
		v := lc.visitor("198.51.100.40")
		if cfg := v.do("GET", "/widget/v1/w/"+key+"/config", nil).want(t, 200, "config").data(); cfg["online"] != true {
			t.Fatalf("a widget with a destination and the chat is not online: %v", cfg)
		}
		token := lc.session(t, v, key, map[string]any{"name": "Pia", "email": "pia@example.com", "text": "Is my backup running?",
			"page_url": sitePage + "/backup"})
		convs := ben.do("GET", "/api/chat/conversations?show=mine", nil).want(t, 200, "ben's chats").items()
		if len(convs) != 1 {
			t.Fatalf("ben's conversations %v", convs)
		}
		c := convs[0].(map[string]any)
		id := c["id"].(string)
		if c["channel"] != "web" || c["title"] != "Pia" || c["state"] != "active" {
			t.Errorf("the visitor's conversation %v", c)
		}
		// The agent sees who they chat with; someone of another department
		// sees neither the conversation nor the visitor.
		facts := ben.do("GET", "/api/live-chat/conversations/"+id+"/visitor", nil).want(t, 200, "visitor").data()
		if facts["name"] != "Pia" || facts["email"] != "pia@example.com" || facts["page_url"] != sitePage+"/backup" || facts["page_on_site"] != true {
			t.Errorf("the visitor's facts %v", facts)
		}
		for name, who := range map[string]*client{"ulf": ulf, "gina": gina} {
			if a := who.do("GET", "/api/chat/conversations/"+id, nil); a.status != 404 {
				t.Errorf("%s reads the conversation: %d %s", name, a.status, a.raw)
			}
			if a := who.do("GET", "/api/live-chat/conversations/"+id+"/visitor", nil); a.status != 404 {
				t.Errorf("%s reads the visitor: %d %s", name, a.status, a.raw)
			}
			if items := who.do("GET", "/api/chat/conversations", nil).items(); len(items) > 1 {
				t.Errorf("%s lists %v", name, items)
			}
		}
		// Ben opened and read it without writing: the chat still waits,
		// so the widget may still offer a call (#516).
		ben.do("POST", "/api/chat/conversations/"+id+"/read", nil).want(t, 200, "read")
		if a := v.plain("POST", "/widget/v1/w/"+key+"/poll", map[string]any{"token": token}).want(t, 200, "poll").data(); a["waiting"] != true {
			t.Errorf("a chat an agent read but did not answer: %v", a)
		}
		// The answer reaches the visitor live, and the chat waits no more.
		ben.do("POST", "/api/chat/conversations/"+id+"/messages", map[string]any{"body": "Yes, it ran at two."}).want(t, 201, "answer")
		var got []any
		var waiting any
		waitFor(t, func() bool {
			a := v.plain("POST", "/widget/v1/w/"+key+"/poll", map[string]any{"token": token}).want(t, 200, "poll").data()
			got, waiting = a["messages"].([]any), a["waiting"]
			return len(got) == 2
		})
		if waiting != false {
			t.Errorf("an answered chat still waits")
		}
		if m := got[1].(map[string]any); m["direction"] != "out" || m["text"] != "Yes, it ran at two." || m["author"] != "ben" {
			t.Errorf("the visitor got %v", m)
		}
		// The visitor's next message goes into the same conversation.
		v.plain("POST", "/widget/v1/w/"+key+"/messages", map[string]any{"token": token, "text": "Thanks"}).want(t, 201, "second")
		page := ben.do("GET", "/api/chat/conversations/"+id+"/messages", nil).want(t, 200, "messages").items()
		if last := page[len(page)-1].(map[string]any); last["body"] != "Thanks" || last["direction"] != "in" {
			t.Errorf("the last message %v", last)
		}
		// Ben closes it: the visitor's chat ends.
		ben.do("POST", "/api/chat/conversations/"+id+"/close", nil).want(t, 200, "close")
		if a := v.plain("POST", "/widget/v1/w/"+key+"/poll", map[string]any{"token": token}).want(t, 200, "poll"); a.data()["ended"] != true {
			t.Errorf("after the close the visitor's chat %v", a.data())
		}
		if a := v.plain("POST", "/widget/v1/w/"+key+"/messages", map[string]any{"token": token, "text": "Hello?"}); a.code() != "widget_session_ended" {
			t.Errorf("a message after the close: %d %s", a.status, a.raw)
		}
	})
}

// The visitor's own end closes the conversation for the agent, and an
// answer after it is refused at once.
func TestLiveChatTheVisitorsEndClosesTheConversation(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		lc := newLiveChatWithChat(t, db)
		head := defaultDepartment(t, lc.owner)
		benID := lc.addUser(lc.owner, "ben", head, "user")
		ext := lc.owner.do("POST", "/api/extensions", map[string]any{"number": "205", "name": "Ben", "department_id": head, "account_id": benID}).
			want(t, 201, "ben's extension").data()["id"].(string)
		ben := lc.login("ben", "ben-password", "192.0.2.181")
		_, key := lc.widget(t, map[string]any{"destination": map[string]any{"kind": "extension", "id": ext}})
		v := lc.visitor("198.51.100.41")
		token := lc.session(t, v, key, map[string]any{"text": "Quick question"})
		convs := ben.do("GET", "/api/chat/conversations?show=mine", nil).want(t, 200, "ben's chats").items()
		if len(convs) != 1 || convs[0].(map[string]any)["title"] != "Website" {
			t.Fatalf("a visitor without a name: %v", convs)
		}
		id := convs[0].(map[string]any)["id"].(string)
		v.plain("POST", "/widget/v1/w/"+key+"/end", map[string]any{"token": token}).want(t, 200, "end")
		if c := ben.do("GET", "/api/chat/conversations/"+id, nil).want(t, 200, "read").data(); c["state"] != "closed" {
			t.Errorf("after the visitor left %v", c)
		}
		if a := ben.do("POST", "/api/chat/conversations/"+id+"/messages", map[string]any{"body": "Hi?"}); a.status < 400 {
			t.Errorf("an answer after the visitor left: %d %s", a.status, a.raw)
		}
	})
}

// Nobody who could take the chat: the widget shows its offline form,
// and its messages wait in the chat for the supervisors.
func TestLiveChatWithNobodyToAnswerOffersTheOfflineForm(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		lc := newLiveChatWithChat(t, db)
		_, key := lc.widget(t, nil) // the extension "Desk" has no account
		v := lc.visitor("198.51.100.42")
		if cfg := v.do("GET", "/widget/v1/w/"+key+"/config", nil).want(t, 200, "config").data(); cfg["online"] != false {
			t.Errorf("a widget nobody answers is online: %v", cfg)
		}
		ch := v.plain("POST", "/widget/v1/w/"+key+"/challenge", map[string]any{}).want(t, 200, "challenge").data()
		if a := v.plain("POST", "/widget/v1/w/"+key+"/sessions", map[string]any{"challenge": ch["token"], "text": "Hi",
			"answer": widget.SolveProofOfWork(ch["token"].(string), int(ch["bits"].(float64)))}); a.code() != "widget_offline" {
			t.Errorf("a chat nobody answers: %d %s", a.status, a.raw)
		}
		ch = v.plain("POST", "/widget/v1/w/"+key+"/challenge", map[string]any{}).want(t, 200, "challenge").data()
		v.plain("POST", "/widget/v1/w/"+key+"/offline", map[string]any{"challenge": ch["token"], "name": "Ida", "email": "ida@example.com",
			"text": "Please call me", "answer": widget.SolveProofOfWork(ch["token"].(string), int(ch["bits"].(float64)))}).want(t, 201, "offline")
		convs := lc.owner.do("GET", "/api/chat/conversations?show=waiting", nil).want(t, 200, "owner's waiting").items()
		if len(convs) != 1 || convs[0].(map[string]any)["title"] != "Ida" || convs[0].(map[string]any)["channel"] != "web" {
			t.Fatalf("the offline message in the chat: %v", convs)
		}
	})
}

// #742: chat.edit in one department and only chat.view in another does
// not tell which widget ids exist in the other one.
func TestLiveChatWidgetsOfADepartmentWithoutChatEditAreMissing(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		lc := newLiveChat(t, db)
		head := defaultDepartment(t, lc.owner)
		sales := lc.department(lc.owner, "Sales")
		ginaID := lc.addUser(lc.owner, "gina", sales, "group_admin")
		// gina is also a plain user (chat.view) in the head office.
		if _, err := db.Exec(context.Background(), `INSERT INTO memberships (account_id, department_id, role, created_at) VALUES (?, ?, 'user', ?)`,
			ginaID, head, store.TimeValue(time.Now())); err != nil {
			t.Fatal(err)
		}
		gina := lc.login("gina", "gina-password", "192.0.2.191")
		id, _ := lc.widget(t, nil)
		for _, p := range []string{"/api/live-chat/widgets/" + id, "/api/live-chat/widgets/" + id + "/embed", "/api/live-chat/widgets/999999"} {
			if a := gina.do("GET", p, nil); a.status != 404 || a.code() != "widget_not_found" {
				t.Errorf("GET %s: %d %s", p, a.status, a.raw)
			}
		}
		for _, m := range []string{"PATCH", "DELETE"} {
			if a := gina.do(m, "/api/live-chat/widgets/"+id, map[string]any{}); a.status != 404 {
				t.Errorf("%s: %d %s", m, a.status, a.raw)
			}
		}
		if a := gina.do("POST", "/api/live-chat/widgets/"+id+"/key", nil); a.status != 404 {
			t.Errorf("a new key: %d %s", a.status, a.raw)
		}
	})
}

// A widget of the head office whose chats go to an agent in Sales: the
// agent and Sales' supervisor read the conversation and the visitor, the
// head office's plain user lists the visitor (chat.view in the widget's
// department) but not the conversation, and Sales' other user neither.
func TestLiveChatTheAnsweringDepartmentSeesTheVisitor(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		lc := newLiveChatWithChat(t, db)
		head := defaultDepartment(t, lc.owner)
		sales := lc.department(lc.owner, "Sales")
		ulfID := lc.addUser(lc.owner, "ulf", sales, "user")
		lc.addUser(lc.owner, "una", sales, "user")
		lc.addUser(lc.owner, "gina", sales, "group_admin")
		lc.addUser(lc.owner, "ben", head, "user")
		ext := lc.owner.do("POST", "/api/extensions", map[string]any{"number": "401", "name": "Ulf", "department_id": sales, "account_id": ulfID}).
			want(t, 201, "ulf's extension").data()["id"].(string)
		_, key := lc.widget(t, map[string]any{"destination": map[string]any{"kind": "extension", "id": ext}})
		// ulf is signed in, so the widget is online (#1030).
		ulf := lc.login("ulf", "ulf-password", "192.0.2.184")
		v := lc.visitor("198.51.100.43")
		lc.session(t, v, key, map[string]any{"name": "Max", "text": "Price list?"})
		convs := ulf.do("GET", "/api/chat/conversations?show=mine", nil).want(t, 200, "ulf's chats").items()
		if len(convs) != 1 || convs[0].(map[string]any)["department_id"] != sales {
			t.Fatalf("ulf's conversations %v", convs)
		}
		id := convs[0].(map[string]any)["id"].(string)
		for name, want := range map[string]int{"ulf": 200, "gina": 200, "ben": 200, "una": 404} {
			who := lc.login(name, name+"-password", "192.0.2.185")
			if a := who.do("GET", "/api/live-chat/conversations/"+id+"/visitor", nil); a.status != want {
				t.Errorf("%s reads the visitor: %d %s, want %d", name, a.status, a.raw, want)
			}
		}
		ben := lc.login("ben", "ben-password", "192.0.2.186")
		if a := ben.do("GET", "/api/chat/conversations/"+id, nil); a.status != 404 {
			t.Errorf("ben reads Sales' conversation: %d %s", a.status, a.raw)
		}
	})
}

// #627: deleting a widget's call destination turns its calls off, so the
// widget can still be changed.
func TestLiveChatCallsGoOffWithTheirDestination(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		lc := newLiveChat(t, db)
		rg := lc.owner.do("POST", "/api/ring-groups", map[string]any{"number": "600", "name": "Front desk"}).want(t, 201, "ring group").data()["id"].(string)
		id, _ := lc.widget(t, map[string]any{"call_enabled": true, "call_destination": map[string]any{"kind": "ring_group", "id": rg}})
		lc.owner.do("DELETE", "/api/ring-groups/"+rg, nil).want(t, 200, "delete the ring group")
		w := lc.owner.do("GET", "/api/live-chat/widgets/"+id, nil).want(t, 200, "read").data()
		if w["call_enabled"] != false || w["call_destination"] != nil {
			t.Errorf("after its call destination went: %v", w)
		}
		lc.owner.do("PATCH", "/api/live-chat/widgets/"+id, map[string]any{"name": "Shop"}).want(t, 200, "a change after the delete")
	})
}

// #628: a visitor's session, its messages and the chat with them go after
// the visitor retention; nothing else does.
func TestLiveChatVisitorsAreDeletedAfterTheRetention(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		lc := newLiveChatWithChat(t, db)
		head := defaultDepartment(t, lc.owner)
		benID := lc.addUser(lc.owner, "ben", head, "user")
		ext := lc.owner.do("POST", "/api/extensions", map[string]any{"number": "205", "name": "Ben", "department_id": head, "account_id": benID}).
			want(t, 201, "ben's extension").data()["id"].(string)
		ben := lc.login("ben", "ben-password", "192.0.2.181")
		_, key := lc.widget(t, map[string]any{"destination": map[string]any{"kind": "extension", "id": ext}})
		lc.session(t, lc.visitor("198.51.100.44"), key, map[string]any{"name": "Old", "text": "Hello"})
		convs := ben.do("GET", "/api/chat/conversations?show=mine", nil).want(t, 200, "ben's chats").items()
		if len(convs) != 1 {
			t.Fatalf("ben's conversations %v", convs)
		}
		id := convs[0].(map[string]any)["id"].(string)
		team := ben.do("POST", "/api/chat/conversations", map[string]any{"kind": "direct", "account_id": lc.userID(lc.owner, "olivia")}).
			want(t, 201, "a team conversation").data()["id"].(string)
		if s := lc.owner.do("GET", "/api/chat/settings", nil).want(t, 200, "settings").data(); s["visitor_retention_days"] != float64(30) {
			t.Errorf("the default retention %v", s["visitor_retention_days"])
		}
		svc := chat.New(chat.Options{DB: db})
		count := func(q string) int {
			var n int
			if err := db.QueryRow(context.Background(), q).Scan(&n); err != nil {
				t.Fatal(err)
			}
			return n
		}
		purge := func(days int) int {
			n, err := livechat.PurgeVisitors(context.Background(), db, svc, lc.clock.Now().Add(time.Duration(days)*24*time.Hour))
			if err != nil {
				t.Fatal(err)
			}
			return n
		}
		// An SMS contact of the same department stays, even with the
		// visitor's address.
		var sid int64
		if err := db.QueryRow(context.Background(), `SELECT id FROM chat_widget_sessions`).Scan(&sid); err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec(context.Background(), `INSERT INTO chat_contacts (department_id, channel, address, created_at, updated_at)
			VALUES (?, 'sms', ?, ?, ?)`, head, fmt.Sprintf("session-%d", sid), store.TimeValue(time.Now()), store.TimeValue(time.Now())); err != nil {
			t.Fatal(err)
		}
		// A visitor of a widget that is deleted: the session goes with it,
		// the chat's conversation with the retention.
		lc.owner.stepUp(ownerPassword)
		gone, goneKey := lc.widget(t, map[string]any{"name": "Old site", "destination": map[string]any{"kind": "extension", "id": ext}})
		lc.session(t, lc.visitor("198.51.100.45"), goneKey, map[string]any{"name": "Gone", "text": "Anyone?"})
		lc.owner.do("DELETE", "/api/live-chat/widgets/"+gone, nil).want(t, 200, "delete the widget")
		if n := purge(29); n != 0 {
			t.Errorf("29 days later %d visitors went", n)
		}
		if n := count(`SELECT COUNT(*) FROM chat_contacts WHERE channel = 'web'`); n != 2 {
			t.Errorf("29 days later %d visitors are left in the chat", n)
		}
		if n := count(`SELECT COUNT(*) FROM audit_log WHERE action = 'live_chat.visitors_deleted'`); n != 0 {
			t.Errorf("%d audit entries before anything went", n)
		}
		if a := lc.owner.do("PATCH", "/api/chat/settings", map[string]any{"visitor_retention_days": 0}); a.status != 400 {
			t.Errorf("a retention of 0 days: %d %s", a.status, a.raw)
		}
		lc.owner.do("PATCH", "/api/chat/settings", map[string]any{"visitor_retention_days": 60}).want(t, 200, "60 days")
		if n := purge(31); n != 0 {
			t.Errorf("31 days later with 60 days kept %d visitors went", n)
		}
		lc.owner.do("PATCH", "/api/chat/settings", map[string]any{"visitor_retention_days": 30}).want(t, 200, "30 days")
		if n := purge(31); n != 1 {
			t.Errorf("31 days later %d visitors went", n)
		}
		if n := count(`SELECT COUNT(*) FROM chat_widget_sessions`) + count(`SELECT COUNT(*) FROM chat_widget_messages`); n != 0 {
			t.Errorf("%d visitor rows are left", n)
		}
		if a := ben.do("GET", "/api/chat/conversations/"+id, nil); a.status != 404 {
			t.Errorf("the visitor's conversation is left: %d %s", a.status, a.raw)
		}
		if n := count(`SELECT COUNT(*) FROM chat_contacts WHERE channel = 'sms'`); n != 1 {
			t.Errorf("SMS contacts left: %d", n)
		}
		if n := count(`SELECT COUNT(*) FROM chat_contacts WHERE channel = 'web'`) + count(`SELECT COUNT(*) FROM chat_messages m JOIN chat_conversations c ON c.id = m.conversation_id WHERE c.channel = 'web'`); n != 0 {
			t.Errorf("%d rows of the visitor are left in the chat", n)
		}
		if a := ben.do("GET", "/api/chat/conversations/"+team, nil); a.status != 200 {
			t.Errorf("a team conversation went with the visitors: %d", a.status)
		}
		// The audit log says how many went, not who or what they wrote.
		var details string
		if err := db.QueryRow(context.Background(), `SELECT details FROM audit_log WHERE action = 'live_chat.visitors_deleted'`).Scan(&details); err != nil {
			t.Fatalf("the audit entry: %v", err)
		}
		if !strings.Contains(details, `"sessions":1`) || !strings.Contains(details, `"chat_contacts":2`) ||
			strings.Contains(details, "Old") || strings.Contains(details, "Hello") || strings.Contains(details, "198.51.100") {
			t.Errorf("the audit entry %s", details)
		}
	})
}

// #519: while the chat archive is on, a website visitor whose chat it has
// not written yet stays past the visitor retention, also one whose widget
// is gone; once the archive wrote their day, they go.
func TestLiveChatVisitorsWaitForTheChatArchive(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		ctx := context.Background()
		lc := newLiveChatWithChat(t, db)
		head := defaultDepartment(t, lc.owner)
		benID := lc.addUser(lc.owner, "ben", head, "user")
		ext := lc.owner.do("POST", "/api/extensions", map[string]any{"number": "205", "name": "Ben", "department_id": head, "account_id": benID}).
			want(t, 201, "ben's extension").data()["id"].(string)
		ben := lc.login("ben", "ben-password", "192.0.2.181")
		ben.do("GET", "/api/chat/conversations?show=waiting", nil).want(t, 200, "ben is there")
		lc.owner.stepUp(ownerPassword)
		tgt := lc.owner.do("POST", "/api/backup-targets", map[string]any{"name": "Chat archive", "kind": "folder", "path": t.TempDir(), "own_disk": true}).
			want(t, 201, "target").data()["id"].(string)
		lc.owner.do("PATCH", "/api/chat/settings", map[string]any{"archive_target_id": tgt}).want(t, 200, "archive on")
		_, key := lc.widget(t, map[string]any{"destination": map[string]any{"kind": "extension", "id": ext}})
		lc.session(t, lc.visitor("198.51.100.44"), key, map[string]any{"name": "Kept", "text": "Hello"})
		gone, goneKey := lc.widget(t, map[string]any{"name": "Old site", "destination": map[string]any{"kind": "extension", "id": ext}})
		lc.session(t, lc.visitor("198.51.100.45"), goneKey, map[string]any{"name": "Gone", "text": "Anyone?"})
		lc.owner.do("DELETE", "/api/live-chat/widgets/"+gone, nil).want(t, 200, "delete the widget")
		svc := chat.New(chat.Options{DB: db})
		web := func() int {
			var n int
			if err := db.QueryRow(ctx, `SELECT COUNT(*) FROM chat_contacts WHERE channel = 'web'`).Scan(&n); err != nil {
				t.Fatal(err)
			}
			return n
		}
		purge := func() int {
			n, err := livechat.PurgeVisitors(ctx, db, svc, lc.clock.Now().Add(31*24*time.Hour))
			if err != nil {
				t.Fatal(err)
			}
			return n
		}
		if n := purge(); n != 0 || web() != 2 {
			t.Errorf("with their day not archived %d sessions went and %d visitors are left, want 0 and 2", n, web())
		}
		// The archive wrote their day.
		day := lc.clock.Now().In(serverzone.Location()).Format("2006-01-02")
		if _, err := db.Exec(ctx, `UPDATE server_config SET value = ? WHERE key = 'chat.archive_through'`, day); err != nil {
			t.Fatal(err)
		}
		if n := purge(); n != 1 || web() != 0 {
			t.Errorf("with their day archived %d sessions went and %d visitors are left, want 1 and 0", n, web())
		}
	})
}
