package console

import (
	"context"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/widget"
)

// offline leaves a message of the offline form.
func (lc *liveChat) offline(t *testing.T, v *client, key, name string) answer {
	t.Helper()
	ch := v.plain("POST", "/widget/v1/w/"+key+"/challenge", map[string]any{}).want(t, 200, "challenge").data()
	return v.plain("POST", "/widget/v1/w/"+key+"/offline", map[string]any{"challenge": ch["token"], "name": name, "email": "v@example.com",
		"text": "Please call me", "answer": widget.SolveProofOfWork(ch["token"].(string), int(ch["bits"].(float64)))})
}

// A widget holds at most its waiting chats: over it a new chat is refused
// as busy, the config says so before the visitor writes, and the staff
// who see the chats see one row for it; an agent who takes a chat makes
// room again. Offline messages have as much room of their own, so they
// cannot make the live chat busy, and a full widget still takes them.
func TestLiveChatAWidgetHoldsAtMostItsWaitingChats(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		lc := newLiveChatWithChat(t, db)
		head := defaultDepartment(t, lc.owner)
		sales := lc.department(lc.owner, "Sales")
		lc.addUser(lc.owner, "ulf", sales, "user")
		benID := lc.addUser(lc.owner, "ben", head, "user")
		ext := lc.owner.do("POST", "/api/extensions", map[string]any{"number": "205", "name": "Ben", "department_id": head, "account_id": benID}).
			want(t, 201, "ben's extension").data()["id"].(string)
		rg := lc.owner.do("POST", "/api/ring-groups", map[string]any{"number": "600", "name": "Front desk", "department_id": head,
			"member_ids": []string{ext}}).want(t, 201, "ring group").data()["id"].(string)
		ben := lc.login("ben", "ben-password", "192.0.2.181")
		ulf := lc.login("ulf", "ulf-password", "192.0.2.182")
		limits := map[string]any{"sessions_per_hour": 10, "messages_per_minute": 20, "calls_per_hour": 3, "calls_at_once": 5,
			"max_call_seconds": 1800, "waiting_chats": 3, "answer_minutes": 30}
		wid, key := lc.widget(t, map[string]any{"destination": map[string]any{"kind": "ring_group", "id": rg}, "limits": limits})
		for i, ip := range []string{"198.51.100.65", "198.51.100.66"} {
			lc.offline(t, lc.visitor(ip), key, "O"+string(rune('A'+i))).want(t, 201, "an offline message")
		}
		for i, ip := range []string{"198.51.100.61", "198.51.100.62"} {
			lc.session(t, lc.visitor(ip), key, map[string]any{"name": "V" + string(rune('A'+i)), "text": "Hello"})
		}
		v := lc.visitor("198.51.100.64")
		if cfg := v.do("GET", "/widget/v1/w/"+key+"/config", nil).want(t, 200, "config").data(); cfg["busy"] != false {
			t.Errorf("offline messages made the live chat busy: %v", cfg)
		}
		lc.session(t, lc.visitor("198.51.100.63"), key, map[string]any{"name": "VC", "text": "Hello"})
		if cfg := v.do("GET", "/widget/v1/w/"+key+"/config", nil).want(t, 200, "config").data(); cfg["busy"] != true {
			t.Errorf("the config of a full widget: %v", cfg)
		}
		ch := v.plain("POST", "/widget/v1/w/"+key+"/challenge", map[string]any{}).want(t, 200, "challenge").data()
		if a := v.plain("POST", "/widget/v1/w/"+key+"/sessions", map[string]any{"name": "Late", "text": "Hi", "challenge": ch["token"],
			"answer": widget.SolveProofOfWork(ch["token"].(string), int(ch["bits"].(float64)))}); a.status != 429 || a.code() != "widget_busy" {
			t.Errorf("a fourth chat: %d %s", a.status, a.raw)
		}
		lc.offline(t, v, key, "Late").want(t, 201, "an offline message while the live chat is full")
		if a := lc.offline(t, lc.visitor("198.51.100.67"), key, "Later"); a.status != 429 || a.code() != "widget_busy" {
			t.Errorf("an offline message over its own limit: %d %s", a.status, a.raw)
		}
		if n := len(ben.do("GET", "/api/chat/conversations?show=waiting", nil).want(t, 200, "ben's waiting").items()); n != 6 {
			t.Errorf("ben has %d waiting chats", n)
		}
		busy := ben.do("GET", "/api/live-chat/busy", nil).want(t, 200, "busy").items()
		if len(busy) != 1 || busy[0].(map[string]any)["widget_id"] != wid || busy[0].(map[string]any)["waiting"] != float64(3) ||
			busy[0].(map[string]any)["waiting_chats"] != float64(3) {
			t.Errorf("ben's busy widgets %v", busy)
		}
		if items := ulf.do("GET", "/api/live-chat/busy", nil).want(t, 200, "ulf's busy").items(); len(items) != 0 {
			t.Errorf("Sales sees the head office's widget: %v", items)
		}
		// Ben takes a chat: room for one more.
		first := ""
		for _, it := range ben.do("GET", "/api/chat/conversations?show=waiting", nil).items() {
			if c := it.(map[string]any); c["title"] == "VA" {
				first = c["id"].(string)
			}
		}
		ben.do("POST", "/api/chat/conversations/"+first+"/take", nil).want(t, 200, "take")
		if items := ben.do("GET", "/api/live-chat/busy", nil).items(); len(items) != 0 {
			t.Errorf("busy after a take: %v", items)
		}
		// The three chats emptied the widget's bucket: it says busy until
		// the bucket has a new chat again.
		if cfg := v.do("GET", "/widget/v1/w/"+key+"/config", nil).want(t, 200, "config").data(); cfg["busy"] != true {
			t.Errorf("the config right after a take, with an empty bucket: %v", cfg)
		}
		lc.clock.Add(widget.BucketRefill / 3)
		if cfg := v.do("GET", "/widget/v1/w/"+key+"/config", nil).want(t, 200, "config").data(); cfg["busy"] != false {
			t.Errorf("the config after a take and a refill: %v", cfg)
		}
	})
}

// Several widgets for one team share its waiting chats (decision P127,
// #1068): chats on either count towards the limit of both, a widget for
// another team keeps its own room.
func TestLiveChatWidgetsForOneTeamShareTheirWaitingChats(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		lc := newLiveChatWithChat(t, db)
		head := defaultDepartment(t, lc.owner)
		benID := lc.addUser(lc.owner, "ben", head, "user")
		ext := lc.owner.do("POST", "/api/extensions", map[string]any{"number": "205", "name": "Ben", "department_id": head, "account_id": benID}).
			want(t, 201, "ben's extension").data()["id"].(string)
		front := lc.owner.do("POST", "/api/ring-groups", map[string]any{"number": "600", "name": "Front desk", "department_id": head,
			"member_ids": []string{ext}}).want(t, 201, "ring group").data()["id"].(string)
		support := lc.owner.do("POST", "/api/ring-groups", map[string]any{"number": "601", "name": "Support", "department_id": head,
			"member_ids": []string{ext}}).want(t, 201, "ring group").data()["id"].(string)
		ben := lc.login("ben", "ben-password", "192.0.2.181")
		limits := map[string]any{"sessions_per_hour": 10, "messages_per_minute": 20, "calls_per_hour": 3, "calls_at_once": 5,
			"max_call_seconds": 1800, "waiting_chats": 3, "answer_minutes": 30}
		widgetOf := func(name, rg string) (string, string) {
			return lc.widget(t, map[string]any{"name": name, "destination": map[string]any{"kind": "ring_group", "id": rg}, "limits": limits})
		}
		aID, a := widgetOf("Shop", front)
		bID, b := widgetOf("Blog", front)
		_, other := widgetOf("Help", support)
		lc.session(t, lc.visitor("198.51.100.61"), a, map[string]any{"name": "VA", "text": "Hello"})
		lc.session(t, lc.visitor("198.51.100.62"), a, map[string]any{"name": "VB", "text": "Hello"})
		lc.session(t, lc.visitor("198.51.100.63"), b, map[string]any{"name": "VC", "text": "Hello"})
		v := lc.visitor("198.51.100.64")
		for _, key := range []string{a, b} {
			if cfg := v.do("GET", "/widget/v1/w/"+key+"/config", nil).want(t, 200, "config").data(); cfg["busy"] != true {
				t.Errorf("widget %s with three chats waiting for its team: %v", key, cfg)
			}
		}
		ch := v.plain("POST", "/widget/v1/w/"+b+"/challenge", map[string]any{}).want(t, 200, "challenge").data()
		if r := v.plain("POST", "/widget/v1/w/"+b+"/sessions", map[string]any{"name": "Late", "text": "Hi", "challenge": ch["token"],
			"answer": widget.SolveProofOfWork(ch["token"].(string), int(ch["bits"].(float64)))}); r.status != 429 || r.code() != "widget_busy" {
			t.Errorf("a fourth chat for the team on the second widget: %d %s", r.status, r.raw)
		}
		if cfg := v.do("GET", "/widget/v1/w/"+other+"/config", nil).want(t, 200, "config").data(); cfg["busy"] != false {
			t.Errorf("the widget of another team: %v", cfg)
		}
		lc.session(t, lc.visitor("198.51.100.65"), other, map[string]any{"name": "VD", "text": "Hello"})
		busy := map[string]float64{}
		for _, it := range ben.do("GET", "/api/live-chat/busy", nil).want(t, 200, "busy").items() {
			busy[it.(map[string]any)["widget_id"].(string)] = it.(map[string]any)["waiting"].(float64)
		}
		if len(busy) != 2 || busy[aID] != 3 || busy[bID] != 3 {
			t.Errorf("busy widgets %v, want both of the front desk with 3", busy)
		}
	})
}

// A chat nobody answers ends after the widget's answer time: the visitor
// is told and offered the offline form, the staff see it as missed.
func TestLiveChatAnUnansweredChatEndsAsMissed(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		lc := newLiveChatWithChat(t, db)
		head := defaultDepartment(t, lc.owner)
		benID := lc.addUser(lc.owner, "ben", head, "user")
		ext := lc.owner.do("POST", "/api/extensions", map[string]any{"number": "205", "name": "Ben", "department_id": head, "account_id": benID}).
			want(t, 201, "ben's extension").data()["id"].(string)
		rg := lc.owner.do("POST", "/api/ring-groups", map[string]any{"number": "600", "name": "Front desk", "department_id": head,
			"member_ids": []string{ext}}).want(t, 201, "ring group").data()["id"].(string)
		ben := lc.login("ben", "ben-password", "192.0.2.181")
		limits := map[string]any{"sessions_per_hour": 10, "messages_per_minute": 20, "calls_per_hour": 3, "calls_at_once": 5,
			"max_call_seconds": 1800, "waiting_chats": 20, "answer_minutes": 5}
		_, key := lc.widget(t, map[string]any{"destination": map[string]any{"kind": "ring_group", "id": rg}, "limits": limits})
		v := lc.visitor("198.51.100.71")
		token := lc.session(t, v, key, map[string]any{"name": "Pia", "text": "Hello?"})
		lc.clock.Add(4 * time.Minute)
		if n, err := lc.svc.EndUnanswered(context.Background()); err != nil || n != 0 {
			t.Fatalf("ended %d chats after four minutes: %v", n, err)
		}
		lc.clock.Add(time.Minute + time.Second)
		if n, err := lc.svc.EndUnanswered(context.Background()); err != nil || n != 1 {
			t.Fatalf("ended %d chats after five minutes: %v", n, err)
		}
		p := v.plain("POST", "/widget/v1/w/"+key+"/poll", map[string]any{"token": token}).want(t, 200, "poll").data()
		msgs := p["messages"].([]any)
		if p["ended"] != true || msgs[len(msgs)-1].(map[string]any)["code"] != widget.CodeMissed {
			t.Errorf("the visitor's chat after it was missed: %v", p)
		}
		if n := len(ben.do("GET", "/api/chat/conversations?show=waiting", nil).items()); n != 0 {
			t.Errorf("%d chats still wait", n)
		}
		// The supervisors find it among the closed ones, as missed.
		closed := lc.owner.do("GET", "/api/chat/conversations?show=closed", nil).want(t, 200, "closed").items()
		if len(closed) != 1 {
			t.Fatalf("closed %v", closed)
		}
		last := closed[0].(map[string]any)["last_message"].(map[string]any)
		if sys, _ := last["system"].(map[string]any); sys == nil || sys["code"] != "visitor_missed" {
			t.Errorf("the missed conversation's last line %v", last)
		}
	})
}

// #1032: agents see who the visitor said they are and the page, a short
// browser name and no address; only who may block (chat.edit) sees the
// address. The full User-Agent is not kept.
func TestLiveChatAgentsSeeNoAddressAndNoFullBrowserString(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		lc := newLiveChatWithChat(t, db)
		head := defaultDepartment(t, lc.owner)
		benID := lc.addUser(lc.owner, "ben", head, "user")
		ext := lc.owner.do("POST", "/api/extensions", map[string]any{"number": "205", "name": "Ben", "department_id": head, "account_id": benID}).
			want(t, 201, "ben's extension").data()["id"].(string)
		ben := lc.login("ben", "ben-password", "192.0.2.181")
		_, key := lc.widget(t, map[string]any{"destination": map[string]any{"kind": "extension", "id": ext}})
		v := lc.visitor("198.51.100.81")
		ua := "Mozilla/5.0 (Windows NT 10.0; Win64; x64; rv:140.0) Gecko/20100101 Firefox/140.0"
		v.headers["User-Agent"] = ua
		lc.session(t, v, key, map[string]any{"name": "Pia", "text": "Hello", "page_url": sitePage + "/pricing"})
		id := ben.do("GET", "/api/chat/conversations?show=mine", nil).want(t, 200, "chats").items()[0].(map[string]any)["id"].(string)
		facts := ben.do("GET", "/api/live-chat/conversations/"+id+"/visitor", nil).want(t, 200, "ben's view").data()
		if facts["address"] != "" || facts["browser"] != "Firefox, Windows" || facts["name"] != "Pia" || facts["page_url"] != sitePage+"/pricing" {
			t.Errorf("what ben sees %v", facts)
		}
		if _, there := facts["user_agent"]; there {
			t.Error("the answer still has the user agent")
		}
		if owner := lc.owner.do("GET", "/api/live-chat/conversations/"+id+"/visitor", nil).want(t, 200, "owner's view").data(); owner["address"] != "198.51.100.81" {
			t.Errorf("what the owner sees %v", owner)
		}
		if list := ben.do("GET", "/api/live-chat/visitors", nil).want(t, 200, "visitors").items(); list[0].(map[string]any)["address"] != "" {
			t.Errorf("ben's visitor list shows the address: %v", list[0])
		}
		var stored string
		if err := db.QueryRow(context.Background(), `SELECT user_agent FROM chat_widget_sessions`).Scan(&stored); err != nil || stored != "Firefox, Windows" {
			t.Errorf("stored %q: %v", stored, err)
		}
		// A session kept before only the short form was kept loses the full
		// string to the hourly clean-up.
		if _, err := db.Exec(context.Background(), `UPDATE chat_widget_sessions SET user_agent = ?`, ua); err != nil {
			t.Fatal(err)
		}
		if n, err := widget.ShortenBrowsers(context.Background(), db); err != nil || n != 1 {
			t.Errorf("shortened %d: %v", n, err)
		}
		if err := db.QueryRow(context.Background(), `SELECT user_agent FROM chat_widget_sessions`).Scan(&stored); err != nil || stored != "Firefox, Windows" {
			t.Errorf("stored after the clean-up %q: %v", stored, err)
		}
	})
}
