package console

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/widget"
)

// fullWorld is a live chat with the team chat on the server's clock: Ben
// answers the head office's widgets through a ring group.
type fullWorld struct {
	*liveChat
	head, sales string
	ben         *client
	rg, benExt  string
}

func newFullWorld(t *testing.T, db *store.DB) *fullWorld {
	t.Helper()
	setHealthyDisks(t)
	lc := newLiveChatWithChat(t, db)
	f := &fullWorld{liveChat: lc}
	f.head = defaultDepartment(t, lc.owner)
	f.sales = lc.department(lc.owner, "Sales")
	benID := lc.addUser(lc.owner, "ben", f.head, "user")
	ext := lc.owner.do("POST", "/api/extensions", map[string]any{"number": "205", "name": "Ben", "department_id": f.head, "account_id": benID}).
		want(t, 201, "ben's extension").data()["id"].(string)
	f.benExt = ext
	f.rg = lc.owner.do("POST", "/api/ring-groups", map[string]any{"number": "600", "name": "Front desk", "department_id": f.head,
		"member_ids": []string{ext}}).want(t, 201, "ring group").data()["id"].(string)
	f.ben = lc.login("ben", "ben-password", "192.0.2.181")
	return f
}

// fullLimits are limits with waiting waiting chats and the day's chats
// of the widget perDay, answered within answer minutes.
func fullLimits(waiting, answer, perDay int) map[string]any {
	return map[string]any{"sessions_per_hour": 120, "messages_per_minute": 20, "calls_per_hour": 3, "calls_at_once": 5,
		"max_call_seconds": 1800, "waiting_chats": waiting, "answer_minutes": answer, "chats_per_day": 1000,
		"widget_chats_per_day": perDay}
}

func (f *fullWorld) widget(t *testing.T, name string, limits map[string]any) (string, string) {
	t.Helper()
	return f.liveChat.widget(t, map[string]any{"name": name, "destination": map[string]any{"kind": "ring_group", "id": f.rg},
		"limits": limits})
}

// otherTeamWidget makes a widget named name for a ring group of its own
// with Ben in it, so its waiting chats are apart from the front desk's
// (P127).
func (f *fullWorld) otherTeamWidget(t *testing.T, name, number string, limits map[string]any) (string, string) {
	t.Helper()
	rg := f.owner.do("POST", "/api/ring-groups", map[string]any{"number": number, "name": name + " desk", "department_id": f.head,
		"member_ids": []string{f.benExt}}).want(t, 201, "ring group").data()["id"].(string)
	return f.liveChat.widget(t, map[string]any{"name": name, "destination": map[string]any{"kind": "ring_group", "id": rg}, "limits": limits})
}

// chat starts a chat of a visitor from ip named name, with Ben there to
// answer it.
func (f *fullWorld) chat(t *testing.T, ip, key, name string) {
	t.Helper()
	f.ben.do("GET", "/api/chat/conversations?show=waiting", nil).want(t, 200, "ben is there")
	f.session(t, f.visitor(ip), key, map[string]any{"name": name, "text": "Hello"})
}

// take lets Ben take the waiting chat titled title.
func (f *fullWorld) take(t *testing.T, title string) {
	t.Helper()
	for _, it := range f.ben.do("GET", "/api/chat/conversations?show=waiting", nil).want(t, 200, "ben's waiting").items() {
		if c := it.(map[string]any); c["title"] == title {
			f.ben.do("POST", "/api/chat/conversations/"+c["id"].(string)+"/take", nil).want(t, 200, "take "+title)
			return
		}
	}
	t.Fatalf("no waiting chat %q", title)
}

// fullItem is the live chat entry of Needs attention for c, nil without.
func fullItem(t *testing.T, c *client) map[string]any {
	t.Helper()
	return homeAttentionMap(t, c.do("GET", "/api/console/home", nil).want(t, 200, "home").data())["live_chat_widget_full"]
}

func blockedAddresses(t *testing.T, c *client) []string {
	t.Helper()
	var out []string
	for _, it := range c.do("GET", "/api/live-chat/blocks?limit=500", nil).want(t, 200, "blocks").items() {
		out = append(out, it.(map[string]any)["address"].(string))
	}
	return out
}

// Block waiting visitors blocks the address of every chat nobody answered
// on the widget at once, an IPv6 /64 once, and counts the addresses that
// were blocked already; answered chats and other widgets' visitors stay.
// It needs chat.edit in the widget's department and a step-up, and writes
// one audit entry; the blocked addresses are refused afterwards (#1069).
func TestLiveChatBlockWaitingVisitorsBlocksAFullWidgetsChatsAtOnce(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		f := newFullWorld(t, db)
		ctx := context.Background()
		wid, key := f.widget(t, "Website", fullLimits(5, 30, 500))
		_, shopKey := f.otherTeamWidget(t, "Shop", "601", fullLimits(5, 30, 500))
		for i, ip := range []string{"198.51.100.61", "2001:db8:1:1::10", "2001:db8:1:1::20", "198.51.100.62", "198.51.100.63"} {
			f.chat(t, ip, key, fmt.Sprintf("V%d", i))
		}
		f.chat(t, "198.51.100.70", shopKey, "Shopper")
		// Ben answers one; another address was blocked while its chat waited.
		f.take(t, "V4")
		var dept int64
		if err := db.QueryRow(ctx, `SELECT department_id FROM chat_widgets WHERE id = ?`, wid).Scan(&dept); err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec(ctx, `INSERT INTO chat_widget_blocks (department_id, address, created_at, expires_at) VALUES (?, ?, ?, ?)`,
			dept, "198.51.100.62", store.TimeValue(f.clock.Now()), store.TimeValue(f.clock.Now().Add(time.Hour))); err != nil {
			t.Fatal(err)
		}
		path := "/api/live-chat/widgets/" + wid + "/block-waiting"
		body := map[string]any{"hours": 48, "reason": "flood"}

		f.addUser(f.owner, "ulf", f.head, "user")
		// Gina administers Sales and answers the head office's chats:
		// chat.edit, but not in the widget's department.
		ginaID := f.addUser(f.owner, "gina", f.sales, "group_admin")
		if _, err := db.Exec(ctx, `INSERT INTO memberships (account_id, department_id, role, created_at) VALUES (?, ?, 'user', ?)`,
			ginaID, f.head, store.TimeValue(f.clock.Now())); err != nil {
			t.Fatal(err)
		}
		ulf := f.login("ulf", "ulf-password", "192.0.2.182")
		gina := f.login("gina", "gina-password", "192.0.2.183")
		ulf.stepUp("ulf-password")
		gina.stepUp("gina-password")
		if a := ulf.do("POST", path, body); a.status != 403 {
			t.Errorf("an agent without chat.edit: %d %s", a.status, a.raw)
		}
		if a := gina.do("POST", path, body); a.status != 404 {
			t.Errorf("Sales' admin, an agent of the head office, on its widget: %d %s", a.status, a.raw)
		}
		if a := f.owner.do("POST", path, body); a.status != 403 || a.code() != "step_up_required" {
			t.Errorf("without a step-up: %d %s", a.status, a.raw)
		}
		f.owner.stepUp(ownerPassword)
		if a := f.owner.do("POST", path, map[string]any{"hours": 0}); a.status != 400 || a.code() != "widget_block_invalid" {
			t.Errorf("0 hours: %d %s", a.status, a.raw)
		}
		if got := blockedAddresses(t, f.owner); len(got) != 1 {
			t.Fatalf("blocks before: %v", got)
		}
		got := f.owner.do("POST", path, body).want(t, 200, "block waiting").data()
		if got["blocked"] != float64(2) || got["skipped"] != float64(1) {
			t.Errorf("answer %v, want 2 blocked and 1 skipped", got)
		}
		blocks := blockedAddresses(t, f.owner)
		want := "198.51.100.61 198.51.100.62 2001:db8:1:1::/64"
		if have := strings.Join(slices.Sorted(slices.Values(blocks)), " "); have != want {
			t.Errorf("blocks %q, want %q", have, want)
		}
		for _, it := range f.owner.do("GET", "/api/live-chat/blocks?limit=500", nil).items() {
			if b := it.(map[string]any); b["address"] != "198.51.100.62" && (b["reason"] != "flood" || b["created_by_name"] == "") {
				t.Errorf("block %v", b)
			}
		}
		// The blocked visitors' chats ended; the skipped one still waits.
		id, _ := widget.ParseID(wid)
		if n, err := f.svc.Waiting(ctx, id); err != nil || n != 1 {
			t.Errorf("%d chats wait on the widget afterwards (%v), want the skipped one", n, err)
		}
		var entries int
		var details string
		if err := db.QueryRow(ctx, `SELECT COUNT(*), MAX(details) FROM audit_log WHERE action = 'live_chat.waiting_blocked'`).Scan(&entries, &details); err != nil {
			t.Fatal(err)
		}
		if entries != 1 || !strings.Contains(details, `"blocked":2`) || !strings.Contains(details, "2001:db8:1:1::/64") {
			t.Errorf("%d audit entries, details %s", entries, details)
		}
		for _, ip := range []string{"198.51.100.61", "2001:db8:1:1::99"} {
			if a := f.visitor(ip).plain("POST", "/widget/v1/w/"+key+"/sessions", map[string]any{"text": "Hello"}); a.status != 403 || a.code() != "address_blocked" {
				t.Errorf("a new chat from %s: %d %s", ip, a.status, a.raw)
			}
		}
		for _, v := range []struct{ ip, key string }{{"198.51.100.63", key}, {"198.51.100.70", shopKey}, {"198.51.100.70", key}} {
			if a := f.visitor(v.ip).do("GET", "/widget/v1/w/"+v.key+"/config", nil); a.status != 200 {
				t.Errorf("the config for %s: %d %s", v.ip, a.status, a.raw)
			}
		}
		// Nothing waits from new addresses: a second run blocks nothing.
		if again := f.owner.do("POST", path, body).want(t, 200, "again").data(); again["blocked"] != float64(0) || again["skipped"] != float64(1) {
			t.Errorf("a second run: %v", again)
		}
	})
}

// The missed chats of an address that is blocked by now are counted apart
// and can be left out of the visitors and of the closed chats, or listed
// alone; those of other addresses and the blocked visitor's answered chat
// stay (#1069, P128).
func TestLiveChatMissedChatsOfBlockedAddressesAreOneGroup(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		f := newFullWorld(t, db)
		ctx := context.Background()
		wid, key := f.widget(t, "Website", fullLimits(5, 30, 500))
		for _, c := range []struct{ ip, name string }{
			{"2001:db8:1:1::10", "Flood 1"}, {"2001:db8:1:1::20", "Flood 2"}, {"2001:db8:1:1::30", "Taken"},
			{"2001:db8:1:2::10", "Neighbour"}, {"198.51.100.70", "Shopper"},
		} {
			f.chat(t, c.ip, key, c.name)
		}
		f.take(t, "Taken")
		for range 2 {
			f.clock.Add(20 * time.Minute)
			f.owner.do("GET", "/api/me", nil).want(t, 200, "stay signed in")
		}
		if n, err := f.svc.EndUnanswered(ctx); err != nil || n != 4 {
			t.Fatalf("ended %d unanswered chats, %v", n, err)
		}
		type page struct {
			names  []string
			total  int
			missed int
		}
		read := func(path, name string) page {
			t.Helper()
			d := f.owner.do("GET", path, nil).want(t, 200, path).data()
			p := page{total: int(d["total"].(float64)), missed: int(d["blocked_missed"].(float64))}
			for _, it := range d["items"].([]any) {
				p.names = append(p.names, it.(map[string]any)[name].(string))
			}
			slices.Sort(p.names)
			return p
		}
		check := func(what string, got page, missed int, names ...string) {
			t.Helper()
			if got.missed != missed || got.total != len(names) || !slices.Equal(got.names, names) {
				t.Errorf("%s: %+v, want %d missed and %v", what, got, missed, names)
			}
		}
		visitors, closed := "/api/live-chat/visitors?widget_id="+wid, "/api/chat/conversations?show=closed"
		check("visitors before a block", read(visitors+"&blocked=hidden", "name"), 0, "Flood 1", "Flood 2", "Neighbour", "Shopper", "Taken")
		check("closed chats before a block", read(closed+"&blocked=only", "title"), 0)
		var dept int64
		if err := db.QueryRow(ctx, `SELECT department_id FROM chat_widgets WHERE id = ?`, wid).Scan(&dept); err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec(ctx, `INSERT INTO chat_widget_blocks (department_id, address, created_at, expires_at) VALUES (?, ?, ?, ?)`,
			dept, "2001:db8:1:1::/64", store.TimeValue(f.clock.Now()), store.TimeValue(f.clock.Now().Add(20*time.Minute))); err != nil {
			t.Fatal(err)
		}
		check("all visitors", read(visitors, "name"), 2, "Flood 1", "Flood 2", "Neighbour", "Shopper", "Taken")
		check("visitors without them", read(visitors+"&blocked=hidden", "name"), 2, "Neighbour", "Shopper", "Taken")
		check("only them", read(visitors+"&blocked=only", "name"), 2, "Flood 1", "Flood 2")
		check("all closed chats", read(closed, "title"), 2, "Flood 1", "Flood 2", "Neighbour", "Shopper")
		check("closed chats without them", read(closed+"&blocked=hidden", "title"), 2, "Neighbour", "Shopper")
		check("closed chats, only them", read(closed+"&blocked=only", "title"), 2, "Flood 1", "Flood 2")
		check("a search among the closed", read(closed+"&blocked=hidden&search=flood+1", "title"), 1)
		for _, path := range []string{visitors, closed} {
			if a := f.owner.do("GET", path+"&blocked=maybe", nil); a.status != 400 || a.code() != "filter_invalid" {
				t.Errorf("%s with a wrong value: %d %s", path, a.status, a.raw)
			}
		}
		// A block that ran out groups nothing any more
		f.clock.Add(25 * time.Minute)
		check("after the block", read(visitors+"&blocked=hidden", "name"), 0, "Flood 1", "Flood 2", "Neighbour", "Shopper", "Taken")
	})
}

// A widget full for 15 minutes shows under Needs attention for the
// admins of its department, with its name and how long; it goes when the
// widget has room again. A widget over its day's chats shows the same
// way. When it became full is read from the stored chats, so a restart
// keeps it, and a flood that refills the widget each time its unanswered
// chats end keeps one stretch (#1069).
func TestLiveChatAWidgetFullForAWhileShowsUnderNeedsAttention(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		f := newFullWorld(t, db)
		ctx := context.Background()
		f.addUser(f.owner, "gina", f.sales, "group_admin")
		gina := f.login("gina", "gina-password", "192.0.2.183")
		_, key := f.widget(t, "Website", fullLimits(2, 20, 500))
		f.chat(t, "198.51.100.61", key, "VA")
		f.clock.Add(time.Minute)
		f.chat(t, "198.51.100.62", key, "VB")
		full := f.clock.Now()
		if it := fullItem(t, f.owner); it != nil {
			t.Errorf("listed as soon as full: %v", it)
		}
		f.clock.Add(widget.FullGap) // the server notes it now and then
		if it := fullItem(t, f.owner); it != nil {
			t.Errorf("listed after %v: %v", widget.FullGap, it)
		}
		f.clock.Add(full.Add(15*time.Minute - time.Second).Sub(f.clock.Now()))
		if it := fullItem(t, f.owner); it != nil {
			t.Errorf("listed a second before 15 minutes: %v", it)
		}
		f.clock.Add(time.Second)
		it := fullItem(t, f.owner)
		if it == nil {
			t.Fatal("not listed after 15 minutes")
		}
		d := it["details"].(map[string]any)
		if it["count"] != float64(1) || it["href"] != "/admin/messaging/live-chat" || it["severity"] != "warning" || d["name"] != "Website" ||
			d["seconds"] != "900" {
			t.Errorf("entry %v", it)
		}
		if it := fullItem(t, gina); it != nil {
			t.Errorf("Sales' admin sees the head office's widget: %v", it)
		}
		// After a restart the stored chats still say since when.
		fresh := widget.NewService(widget.Options{DB: db, Now: f.clock.Now})
		if got, err := fresh.FullWidgets(ctx); err != nil || len(got) != 1 || got[0].Since.Sub(full).Abs() >= time.Second {
			t.Errorf("full widgets after a restart: %v %v, want since %v", got, err, full)
		}
		// The unanswered chats end and a flood fills the widget again at
		// once: still one stretch.
		f.clock.Add(full.Add(20 * time.Minute).Sub(f.clock.Now()))
		if _, err := f.svc.FullWidgets(ctx); err != nil {
			t.Fatal(err)
		}
		if n, err := f.svc.EndUnanswered(ctx); err != nil || n != 2 {
			t.Fatalf("ended %d (%v)", n, err)
		}
		f.clock.Add(30 * time.Second)
		f.chat(t, "198.51.100.63", key, "VC")
		f.chat(t, "198.51.100.64", key, "VD")
		if it := fullItem(t, f.owner); it == nil || it["details"].(map[string]any)["seconds"] != "1200" {
			t.Errorf("refilled at once: %v", it)
		}
		// Room again: gone at once.
		f.take(t, "VC")
		if it := fullItem(t, f.owner); it != nil {
			t.Errorf("listed with room: %v", it)
		}
		// Full again after a while with room (longer than FullGap, and
		// long enough for the widget's bucket to take a chat): a new
		// stretch.
		f.clock.Add(widget.BucketRefill / 2)
		f.chat(t, "198.51.100.65", key, "VE")
		if it := fullItem(t, f.owner); it != nil {
			t.Errorf("listed when full again after a while with room: %v", it)
		}

		// The day's chats of a widget used up. The shop goes to a team of
		// its own: widgets of one team share their waiting chats (P127).
		_, shopKey := f.otherTeamWidget(t, "Shop", "601", fullLimits(500, 30, 2))
		f.chat(t, "198.51.100.71", shopKey, "SA")
		f.chat(t, "198.51.100.72", shopKey, "SB")
		f.clock.Add(15*time.Minute - time.Second)
		if it := fullItem(t, f.owner); it != nil && strings.Contains(fmt.Sprint(it["details"]), "Shop") {
			t.Errorf("the shop listed before 15 minutes: %v", it)
		}
		f.clock.Add(time.Second)
		it = fullItem(t, f.owner)
		if it == nil || it["count"] != float64(2) || !strings.Contains(it["details"].(map[string]any)["names"].(string), "Shop") {
			t.Errorf("the shop over its day's chats after 15 minutes: %v", it)
		}
	})
}
