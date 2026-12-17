package console

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/widget"
)

// newLiveChatOnClock is newLiveChat with the widgets on the server's clock
// the test moves.
func newLiveChatOnClock(t *testing.T, db *store.DB) *liveChat {
	t.Helper()
	lc := &liveChat{inbox: &widget.MemoryInbox{}}
	lc.server = newServerWith(t, db, nil, func(o *Options) {
		lc.svc = widget.NewService(widget.Options{DB: db, Inbox: lc.inbox, Challenge: widget.NewProofOfWork(6),
			PollWait: 300 * time.Millisecond, Now: o.Now})
		o.Widgets = lc.svc
	})
	lc.owner = lc.setup()
	return lc
}

// dayLimits are the default limits with the two daily ones given, and room
// for many sessions and waiting chats.
func dayLimits(perAddress, perWidget int) map[string]any {
	return map[string]any{"sessions_per_hour": 120, "messages_per_minute": 20, "calls_per_hour": 3, "calls_at_once": 5,
		"max_call_seconds": 1800, "waiting_chats": 500, "answer_minutes": 30, "chats_per_day": perAddress,
		"widget_chats_per_day": perWidget}
}

// startChat opens a session with a first message, a new chat, and
// answers what the route said.
func (lc *liveChat) startChat(v *client, key string) answer {
	ch := v.plain("POST", "/widget/v1/w/"+key+"/challenge", map[string]any{}).want(lc.t, 200, "challenge").data()
	return v.plain("POST", "/widget/v1/w/"+key+"/sessions", map[string]any{"name": "V", "text": "Hello", "challenge": ch["token"],
		"answer": widget.SolveProofOfWork(ch["token"].(string), int(ch["bits"].(float64)))})
}

// online is what the widget's config tells a visitor.
func online(t *testing.T, v *client, key string) any {
	t.Helper()
	return v.do("GET", "/widget/v1/w/"+key+"/config", nil).want(t, 200, "config").data()["online"]
}

// One address (an IPv6 address by its /64) starts at most chats_per_day
// new chats on a widget in a day. Over it the widget is offline for that
// address: its config says so, a new chat is refused as offline, and the
// offline form still takes a message. Another /64 and the next day start
// chats again (#1069).
func TestLiveChatAnAddressStartsAtMostItsChatsADay(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		lc := newLiveChatOnClock(t, db)
		_, key := lc.widget(t, map[string]any{"limits": dayLimits(3, 500)})
		first := lc.visitor("2001:db8:1:1::10")
		for i := 0; i < 3; i++ {
			lc.startChat(first, key).want(t, 201, fmt.Sprintf("chat %d of the address", i+1))
		}
		// Another host of the same /64 counts with it.
		neighbour := lc.visitor("2001:db8:1:1:ffff::20")
		if got := online(t, neighbour, key); got != false {
			t.Errorf("the config for the /64 over its chats of the day: online %v", got)
		}
		for _, v := range []*client{first, neighbour} {
			if a := lc.startChat(v, key); a.status != 409 || a.code() != "widget_offline" {
				t.Errorf("a fourth chat of the /64 from %s: %d %s", v.ip, a.status, a.raw)
			}
		}
		lc.offline(t, neighbour, key, "Neighbour").want(t, 201, "an offline message of the /64 over its chats")
		// Another /64 has a count of its own.
		other := lc.visitor("2001:db8:1:2::10")
		if got := online(t, other, key); got != true {
			t.Errorf("the config for another /64: online %v", got)
		}
		lc.startChat(other, key).want(t, 201, "a chat of another /64")
		// Just before the day is over the /64 still waits; then it chats again.
		lc.clock.Add(24*time.Hour - time.Second)
		if a := lc.startChat(first, key); a.status != 409 || a.code() != "widget_offline" {
			t.Errorf("a chat of the /64 a second before the day is over: %d %s", a.status, a.raw)
		}
		lc.clock.Add(time.Second)
		if got := online(t, first, key); got != true {
			t.Errorf("the config for the /64 the next day: online %v", got)
		}
		lc.startChat(neighbour, key).want(t, 201, "a chat of the /64 the next day")
	})
}

// A widget takes at most widget_chats_per_day new chats in a day from
// every address together; over it everybody new gets the offline form
// until the day is over.
func TestLiveChatAWidgetTakesAtMostItsChatsADay(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		lc := newLiveChatOnClock(t, db)
		_, key := lc.widget(t, map[string]any{"limits": dayLimits(10, 4)})
		_, otherKey := lc.widget(t, map[string]any{"name": "Shop", "limits": dayLimits(10, 4)})
		for i := 1; i <= 4; i++ {
			lc.startChat(lc.visitor(fmt.Sprintf("198.51.100.%d", i)), key).want(t, 201, fmt.Sprintf("chat %d of the widget", i))
		}
		late := lc.visitor("198.51.100.50")
		if got := online(t, late, key); got != false {
			t.Errorf("the config of a widget over its chats of the day: online %v", got)
		}
		if a := lc.startChat(late, key); a.status != 409 || a.code() != "widget_offline" {
			t.Errorf("a fifth chat of the widget: %d %s", a.status, a.raw)
		}
		lc.offline(t, late, key, "Late").want(t, 201, "an offline message of a widget over its chats")
		// Another widget counts its own.
		lc.startChat(late, otherKey).want(t, 201, "a chat on another widget")
		lc.clock.Add(24*time.Hour - time.Second)
		if a := lc.startChat(late, key); a.status != 409 || a.code() != "widget_offline" {
			t.Errorf("a chat a second before the day is over: %d %s", a.status, a.raw)
		}
		lc.clock.Add(time.Second)
		lc.startChat(late, key).want(t, 201, "a chat the next day")
	})
}

// A blocked address is refused as blocked before the limits, and its
// refused chats count neither for it nor for the widget.
func TestLiveChatABlockedAddressIsRefusedBeforeTheDailyLimits(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		lc := newLiveChatOnClock(t, db)
		wid, key := lc.widget(t, map[string]any{"limits": dayLimits(1, 2)})
		var dept int64
		if err := db.QueryRow(context.Background(), `SELECT department_id FROM chat_widgets WHERE id = ?`, wid).Scan(&dept); err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec(context.Background(), `INSERT INTO chat_widget_blocks (department_id, address, created_at) VALUES (?, ?, ?)`,
			dept, "198.51.100.9", store.TimeValue(lc.clock.Now())); err != nil {
			t.Fatal(err)
		}
		blocked := lc.visitor("198.51.100.9")
		for i := 0; i < 3; i++ {
			if a := blocked.plain("POST", "/widget/v1/w/"+key+"/sessions", map[string]any{"text": "Hello"}); a.status != 403 || a.code() != "address_blocked" {
				t.Fatalf("a chat of a blocked address: %d %s", a.status, a.raw)
			}
		}
		if _, err := db.Exec(context.Background(), `DELETE FROM chat_widget_blocks`); err != nil {
			t.Fatal(err)
		}
		lc.startChat(blocked, key).want(t, 201, "the first chat of the address once its block is gone")
		lc.startChat(lc.visitor("198.51.100.10"), key).want(t, 201, "the widget's second chat")
	})
}

// A widget stored before the daily limits reads their defaults, and a
// change of the limits without them keeps the defaults; the bounds are
// refused with the limits' own refusal.
func TestLiveChatDailyLimitsHaveDefaultsAndBounds(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		lc := newLiveChatOnClock(t, db)
		wid, _ := lc.widget(t, nil)
		old := `{"sessions_per_hour":10,"messages_per_minute":20,"calls_per_hour":3,"calls_at_once":5,"max_call_seconds":1800,"waiting_chats":20,"answer_minutes":30}`
		if _, err := db.Exec(context.Background(), `UPDATE chat_widgets SET limits = ? WHERE id = ?`, old, wid); err != nil {
			t.Fatal(err)
		}
		check := func(what string, w map[string]any) {
			t.Helper()
			l := w["limits"].(map[string]any)
			if l["chats_per_day"] != float64(widget.DefaultChatsPerDay) || l["widget_chats_per_day"] != float64(widget.DefaultWidgetChatsPerDay) {
				t.Errorf("%s: limits %v", what, l)
			}
		}
		check("a widget stored without the daily limits", lc.owner.do("GET", "/api/live-chat/widgets/"+wid, nil).want(t, 200, "read").data())
		limits := dayLimits(0, 0)
		delete(limits, "chats_per_day")
		delete(limits, "widget_chats_per_day")
		check("a change without the daily limits", lc.owner.do("PATCH", "/api/live-chat/widgets/"+wid, map[string]any{"limits": limits}).
			want(t, 200, "change").data())
		ok := lc.owner.do("PATCH", "/api/live-chat/widgets/"+wid, map[string]any{"limits": dayLimits(widget.MaxChatsPerDay,
			widget.MaxWidgetChatsPerDay)}).want(t, 200, "the largest daily limits").data()["limits"].(map[string]any)
		if ok["chats_per_day"] != float64(widget.MaxChatsPerDay) || ok["widget_chats_per_day"] != float64(widget.MaxWidgetChatsPerDay) {
			t.Errorf("the largest daily limits: %v", ok)
		}
		for _, l := range []map[string]any{dayLimits(-1, 500), dayLimits(widget.MaxChatsPerDay+1, 500), dayLimits(10, -1),
			dayLimits(10, widget.MaxWidgetChatsPerDay+1)} {
			if a := lc.owner.do("PATCH", "/api/live-chat/widgets/"+wid, map[string]any{"limits": l}); a.status != 400 || a.code() != "widget_limits_invalid" {
				t.Errorf("limits %v: %d %s", l, a.status, a.raw)
			}
		}
	})
}
