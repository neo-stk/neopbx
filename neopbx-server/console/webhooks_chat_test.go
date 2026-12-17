package console

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/chat"
	"github.com/neodeskapp/neopbx/neopbx-server/chat/channel"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/webhooks"
	"github.com/neodeskapp/neopbx/neopbx-server/widget"
)

// chatHookEvent is a delivered chat event: its type, department and data.
type chatHookEvent struct {
	ID               int64
	Type, Department string
	Data             map[string]any
	raw              string
}

func chatHookEvents(t *testing.T, recv *hookReceiver) []chatHookEvent {
	t.Helper()
	var out []chatHookEvent
	for _, b := range recv.bodies() {
		var p struct {
			Event struct {
				ID           string         `json:"id"`
				Type         string         `json:"type"`
				DepartmentID string         `json:"department_id"`
				Data         map[string]any `json:"data"`
			} `json:"event"`
		}
		if err := json.Unmarshal([]byte(b), &p); err != nil {
			t.Fatal(err)
		}
		out = append(out, chatHookEvent{ID: mustInt(t, p.Event.ID), Type: p.Event.Type, Department: p.Event.DepartmentID, Data: p.Event.Data, raw: b})
	}
	// the workers deliver side by side: in the order they happened
	slices.SortFunc(out, func(a, b chatHookEvent) int { return int(a.ID - b.ID) })
	return out
}

func chatEventMembers(d map[string]any) []string {
	var keys []string
	for k := range d {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}

// A new SMS conversation, a website visitor's chat and every message from
// outside are webhook events of the conversation's department with only
// the conversation, its channel, the kind of sender, an SMS sender's last
// three digits and the time: never the text, a file's name or who wrote
// it. Team chat and the agents' answers send none, and webhooks of other
// departments or without the types get none (#611).
func TestChatWebhooksCarryNothingOfWhatWasWritten(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		var hooks *webhooks.Service
		lc := &liveChat{}
		lc.server = newServerWith(t, db, nil, func(o *Options) {
			lc.svc = widget.NewService(widget.Options{DB: db, Challenge: widget.NewProofOfWork(6), PollWait: 300 * time.Millisecond, Now: o.Now})
			o.Widgets = lc.svc
			var err error
			if hooks, err = NewWebhooks(o.Store, o.Secret, o.Config); err != nil {
				t.Fatal(err)
			}
			o.Webhooks = hooks
		})
		jobsCtx, cancel := context.WithCancel(context.Background())
		lc.srv.Deps().Jobs.Start(jobsCtx)
		t.Cleanup(func() {
			cancel()
			lc.srv.Deps().Jobs.Stop()
		})
		lc.owner = lc.setup()
		owner, ctx := lc.owner, t.Context()
		lc.srv.Chat().SetDiskSpace(func(string) (int64, int64, error) { return 100 << 30, 50 << 30, nil })
		sales, support := lc.department(owner, "Sales"), lc.department(owner, "Support")
		benID := lc.addUser(owner, "ben", sales, "user")
		lc.addUser(owner, "carl", sales, "user")
		ext := owner.do("POST", "/api/extensions", map[string]any{"number": "205", "name": "Ben", "department_id": sales, "account_id": benID}).
			want(t, 201, "ben's extension").data()["id"].(string)
		ben := lc.login("ben", "ben-password", "192.0.2.181")

		// The SMS number +49 30 23125005 of Sales
		now := store.TimeValue(time.Now())
		if err := db.SetConfig(ctx, calling.KeyAreaCode, "30"); err != nil {
			t.Fatal(err)
		}
		var line int64
		if err := db.InTx(ctx, func(tx *store.Tx) error {
			trunk, err := tx.Insert(ctx, `INSERT INTO trunks (name, created_at, updated_at) VALUES ('Test line', ?, ?)`, now, now)
			if err != nil {
				return err
			}
			did, err := tx.Insert(ctx, `INSERT INTO dids (number, trunk_id, department_id, created_at, updated_at) VALUES ('+493023125005', ?, ?, ?, ?)`,
				trunk, mustInt(t, sales), now, now)
			if err != nil {
				return err
			}
			line, err = tx.Insert(ctx, `INSERT INTO chat_sms_numbers (did_id, department_id, created_at, updated_at) VALUES (?, ?, ?, ?)`,
				did, mustInt(t, sales), now, now)
			return err
		}); err != nil {
			t.Fatal(err)
		}
		if err := db.SetConfig(ctx, "devseed_test_stack", "1"); err != nil {
			t.Fatal(err)
		}
		owner.stepUp(ownerPassword)
		owner.do("PATCH", "/api/chat/sms", map[string]any{"provider": "test"}).want(t, 200, "test provider")
		sms := func(from, text string) {
			t.Helper()
			if err := lc.srv.Chat().Receive(ctx, channel.Inbound{Channel: chat.ChannelSMS, To: "+493023125005",
				From: channel.Identity{Address: from, Name: "Jana Weber"}, Text: text, At: time.Now()}); err != nil {
				t.Fatal(err)
			}
		}
		hook := func(events []string, department string) *hookReceiver {
			t.Helper()
			recv := newHookReceiver(t)
			owner.do("POST", "/api/webhooks", map[string]any{"name": "Chat", "url": recv.URL + "/hook", "events": events,
				"department_id": department, "allowed_networks": []string{"127.0.0.1"}}).want(t, 201, "webhook")
			return recv
		}
		chatTypes := []string{webhooks.TypeChatConversationStarted, webhooks.TypeChatMessageReceived}
		queued := func() int {
			t.Helper()
			var n int
			if err := db.QueryRow(ctx, `SELECT COUNT(*) FROM webhook_events WHERE type LIKE 'chat.%'`).Scan(&n); err != nil {
				t.Fatal(err)
			}
			return n
		}

		// While no webhook wants the types, an SMS queues nothing
		otherType := hook([]string{webhooks.TypeCallRecord}, sales)
		sms("+493023125900", "Nobody listens yet")
		if n := queued(); n != 0 {
			t.Fatalf("%d chat events queued that no webhook wants", n)
		}

		salesHook, everyDept := hook(chatTypes, sales), hook(chatTypes, "")
		supportHook := hook(chatTypes, support)
		onlyStarted := hook([]string{webhooks.TypeChatConversationStarted}, sales)
		// wait for the deliveries a webhook should have by now
		await := func(recv *hookReceiver, n int) []chatHookEvent {
			t.Helper()
			deadline := time.Now().Add(10 * time.Second)
			for len(recv.bodies()) < n && time.Now().Before(deadline) {
				hooks.Step(ctx, nil, nil)
				time.Sleep(20 * time.Millisecond)
			}
			evs := chatHookEvents(t, recv)
			if len(evs) != n {
				t.Fatalf("got %d events, want %d: %v", len(evs), n, recv.bodies())
			}
			return evs
		}
		const marker = "MARKER-7f3a-what-was-written"
		secrets := []string{marker, "Jana", "Weber", "23125831", "+4930", "Pia", "pia@example.com", "router-plan", ".txt", "198.51.100"}
		check := func(what string, ev chatHookEvent, typ, channelName, senderKind, sender string) {
			t.Helper()
			want := []string{"channel", "conversation_id", "conversation_kind", "department_id", "occurred_at", "sender_kind"}
			if typ == webhooks.TypeChatMessageReceived {
				want = append(want, "message_id")
			}
			if sender != "" {
				want = append(want, "sender")
			}
			slices.Sort(want)
			if got := chatEventMembers(ev.Data); !slices.Equal(got, want) {
				t.Errorf("%s: members %v, want %v", what, got, want)
			}
			d := ev.Data
			if ev.Type != typ || ev.Department != sales || d["department_id"] != sales || d["conversation_kind"] != "external" ||
				d["channel"] != channelName || d["sender_kind"] != senderKind || (sender != "" && d["sender"] != sender) ||
				d["conversation_id"] == "" || d["occurred_at"] == "" {
				t.Errorf("%s: %s %s %v", what, ev.Type, ev.Department, d)
			}
			for _, s := range secrets {
				if strings.Contains(ev.raw, s) {
					t.Errorf("%s: the delivery holds %q: %s", what, s, ev.raw)
				}
			}
		}

		// A first SMS starts a conversation; the next one is a message only
		sms("+493023125831", "Hello, "+marker)
		evs := await(salesHook, 2)
		check("the first SMS's conversation", evs[0], webhooks.TypeChatConversationStarted, "sms", "contact", "...831")
		check("the first SMS", evs[1], webhooks.TypeChatMessageReceived, "sms", "contact", "...831")
		conv := evs[0].Data["conversation_id"]
		if evs[1].Data["conversation_id"] != conv || evs[1].Data["message_id"] == "" {
			t.Errorf("the message's conversation %v, want %v", evs[1].Data, conv)
		}
		sms("+493023125831", "And again "+marker)
		evs = await(salesHook, 3)
		check("the second SMS", evs[2], webhooks.TypeChatMessageReceived, "sms", "contact", "...831")
		if evs[2].Data["conversation_id"] != conv || evs[2].Data["message_id"] == evs[1].Data["message_id"] {
			t.Errorf("the second SMS %v", evs[2].Data)
		}

		// An agent's answer and team chat send none
		owner.do("POST", "/api/chat/conversations/"+conv.(string)+"/take", nil).want(t, 200, "the owner takes the SMS")
		owner.do("POST", "/api/chat/conversations/"+conv.(string)+"/messages", map[string]any{"body": "Answer " + marker}).want(t, 201, "the owner answers")
		carlID := ""
		for _, u := range ben.do("GET", "/api/chat/people", nil).want(t, 200, "people").items() {
			if m := u.(map[string]any); m["username"] == "carl" {
				carlID = m["id"].(string)
			}
		}
		if carlID == "" {
			t.Fatal("carl is not in the chat's people")
		}
		direct := ben.do("POST", "/api/chat/conversations", map[string]any{"kind": "direct", "account_id": carlID}).want(t, 201, "a direct chat").data()["id"].(string)
		ben.do("POST", "/api/chat/conversations/"+direct+"/messages", map[string]any{"body": "Team " + marker}).want(t, 201, "a direct message")
		group := ben.do("POST", "/api/chat/conversations", map[string]any{"kind": "group", "title": "Sales team", "account_ids": []string{carlID}}).
			want(t, 201, "a group").data()["id"].(string)
		ben.do("POST", "/api/chat/conversations/"+group+"/messages", map[string]any{"body": "Group " + marker}).want(t, 201, "a group message")

		// An agent who starts an SMS conversation starts one: no number of
		// the person, no text
		started := owner.do("POST", "/api/chat/conversations", map[string]any{"kind": "external", "number_id": idOf(line), "to": "+493023125832"}).
			want(t, 201, "the owner starts an SMS").data()["id"].(string)
		evs = await(salesHook, 4)
		check("an SMS conversation an agent started", evs[3], webhooks.TypeChatConversationStarted, "sms", "account", "")
		if evs[3].Data["conversation_id"] != started {
			t.Errorf("the started conversation %v, want %s", evs[3].Data, started)
		}

		// A visitor's first message starts a conversation; a later one with
		// a file is a message only, without the file's name
		_, key := lc.widget(t, map[string]any{"department_id": sales, "destination": map[string]any{"kind": "extension", "id": ext}})
		v := lc.visitor("198.51.100.61")
		token := lc.session(t, v, key, map[string]any{"name": "Pia", "email": "pia@example.com", "text": "Hi " + marker})
		evs = await(salesHook, 6)
		check("a visitor's chat", evs[4], webhooks.TypeChatConversationStarted, "web", "visitor", "")
		check("a visitor's first message", evs[5], webhooks.TypeChatMessageReceived, "web", "visitor", "")
		web := evs[4].Data["conversation_id"]
		file := v.form("/widget/v1/w/"+key+"/files", tokenPart(token), filePart("router-plan.txt", []byte("Secret plan "+marker))).
			want(t, 201, "the visitor's file").data()["id"].(string)
		v.plain("POST", "/widget/v1/w/"+key+"/messages", map[string]any{"token": token, "text": "See the file " + marker, "files": []string{file}}).
			want(t, 201, "the visitor's message with a file")
		evs = await(salesHook, 7)
		check("a visitor's message with a file", evs[6], webhooks.TypeChatMessageReceived, "web", "visitor", "")
		if evs[6].Data["conversation_id"] != web {
			t.Errorf("the visitor's second message %v, want conversation %v", evs[6].Data, web)
		}

		// Every department's webhook got the same; the others nothing more
		all := await(everyDept, 7)
		for i, ev := range all {
			if ev.Type != evs[i].Type || ev.Data["conversation_id"] != evs[i].Data["conversation_id"] {
				t.Errorf("every department's event %d: %s %v, Sales got %s %v", i, ev.Type, ev.Data, evs[i].Type, evs[i].Data)
			}
		}
		await(onlyStarted, 3)
		for _, ev := range chatHookEvents(t, onlyStarted) {
			if ev.Type != webhooks.TypeChatConversationStarted {
				t.Errorf("a webhook of conversation_started got %s", ev.Type)
			}
		}
		hooks.Step(ctx, nil, nil)
		for name, recv := range map[string]*hookReceiver{"Support's": supportHook, "a call webhook": otherType} {
			if n := len(recv.bodies()); n != 0 {
				t.Errorf("%s webhook got %d: %v", name, n, recv.bodies())
			}
		}
		if n := queued(); n != 7 {
			t.Errorf("%d chat events queued, want 7", n)
		}
	})
}

func mustInt(t *testing.T, id string) int64 {
	t.Helper()
	n, ok := webhooks.ParseID(id)
	if !ok {
		t.Fatalf("not an id: %q", id)
	}
	return n
}
