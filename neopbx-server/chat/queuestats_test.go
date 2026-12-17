package chat

import (
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
	"github.com/neodeskapp/neopbx/neopbx-server/reports"
)

// toldAgents is the call side that also hears which queues' chats changed.
type toldAgents struct {
	*fakeAgents
	mu   sync.Mutex
	told []string
}

func (a *toldAgents) ChatsChanged(queueID string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.told = append(a.told, queueID)
}

func (a *toldAgents) take() []string {
	a.mu.Lock()
	defer a.mu.Unlock()
	out := a.told
	a.told = nil
	return out
}

// numbers reads the chat numbers of the queues, counted from since.
func (w *queueWorld) numbers(since time.Time, sla int, queues ...int64) map[string]QueueChats {
	w.t.Helper()
	windows := map[string]QueueWindow{}
	for _, q := range queues {
		windows[idText(q)] = QueueWindow{Since: since, SLASeconds: sla}
	}
	out, err := QueueChatNumbers(w.ctx, w.db, windows)
	if err != nil {
		w.t.Fatal(err)
	}
	return out
}

func (w *queueWorld) secondQueue() int64 {
	w.t.Helper()
	var id int64
	w.tx(func(tx *store.Tx) error {
		now := store.TimeValue(w.clock.now())
		var err error
		if id, err = tx.Insert(w.ctx, `INSERT INTO queues (number, department_id, name, strategy, ring_seconds, created_at, updated_at)
			VALUES ('701', ?, 'Sales', 'hunt', 20, ?, ?)`, w.main, now, now); err != nil {
			return err
		}
		_, err = tx.Exec(w.ctx, `INSERT INTO queue_agents (queue_id, extension_id, position, logged_in) VALUES (?, ?, 0, 1)`, id, w.danExt)
		return err
	})
	return id
}

func percent(p *int) any {
	if p == nil {
		return nil
	}
	return *p
}

// A queue's chat numbers (#523): the chats that wait, also an offered one,
// the longest wait, the chats taken since the counters' reset and the
// share taken within the SLA time, from the stored rows.
func TestAQueueCountsItsChats(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		w := newQueueWorld(t, db, "hunt", 3, false)
		since := w.clock.now()
		w.clock.add(time.Minute)
		started := w.clock.now()
		a := w.chat()
		w.clock.add(10 * time.Second)
		b := w.chat()
		w.want("the first chat", a, w.ben)
		w.want("the second chat", b, w.ben)

		n := w.numbers(since, 30, w.queue)[idText(w.queue)]
		if n.Waiting != 2 || n.LongestWaitingSince == nil || !n.LongestWaitingSince.Equal(started) {
			t.Fatalf("two offered chats: %+v, want 2 waiting since %v", n, started)
		}
		if n.Taken != 0 || n.ServiceLevelPercent != nil {
			t.Errorf("nothing taken yet: %+v", n)
		}

		// Ben takes the first after 20 seconds, within the SLA time of 30.
		w.clock.add(10 * time.Second)
		must(w.s.Take(w.ctx, w.viewer(w.ben), act, a))
		n = w.numbers(since, 30, w.queue)[idText(w.queue)]
		if n.Waiting != 1 || !n.LongestWaitingSince.Equal(started.Add(10*time.Second)) || n.Taken != 1 || n.TakenInSLA != 1 || percent(n.ServiceLevelPercent) != 100 {
			t.Fatalf("one taken within the SLA time: %+v", n)
		}
		// He answers the second after 50 seconds: taken, over the SLA time.
		w.clock.add(30 * time.Second)
		must(w.s.Send(w.ctx, w.viewer(w.ben), act, b, SendInput{Body: "Hello, how can I help?"}))
		n = w.numbers(since, 30, w.queue)[idText(w.queue)]
		if n.Waiting != 0 || n.LongestWaitingSince != nil || n.Taken != 2 || n.TakenInSLA != 1 || percent(n.ServiceLevelPercent) != 50 {
			t.Fatalf("one of two within the SLA time: %+v", n)
		}
		// Exactly the SLA time counts within it.
		c := w.chat()
		w.clock.add(30 * time.Second)
		must(w.s.Take(w.ctx, w.viewer(w.ben), act, c))
		if n = w.numbers(since, 30, w.queue)[idText(w.queue)]; n.Taken != 3 || n.TakenInSLA != 2 {
			t.Fatalf("taken at the SLA time: %+v", n)
		}

		// A chat that ends untaken leaves the waiting ones and is not in the
		// share, as a caller who hangs up is not in the calls'.
		d := w.chat()
		w.clock.add(5 * time.Minute)
		must(w.s.Close(w.ctx, w.viewer(w.mia), act, d))
		if n = w.numbers(since, 30, w.queue)[idText(w.queue)]; n.Waiting != 0 || n.Taken != 3 || n.TakenInSLA != 2 || percent(n.ServiceLevelPercent) != 66 {
			t.Fatalf("after a chat closed untaken: %+v", n)
		}

		// Without an SLA time there is no share.
		if n = w.numbers(since, 0, w.queue)[idText(w.queue)]; n.Taken != 3 || n.TakenInSLA != 0 || n.ServiceLevelPercent != nil {
			t.Errorf("without an SLA time: %+v", n)
		}
		// The take's line keeps the queue to itself: the API shows only the
		// name.
		page := must(w.s.Messages(w.ctx, w.viewer(w.ben), a, 0, 0, 50))
		seen := false
		for _, m := range page.Items {
			if m.System != nil && m.System.Code == "taken" {
				seen = true
				if len(m.System.Vars) != 1 || m.System.Vars["name"] == "" {
					t.Errorf("the taken line's vars %v", m.System.Vars)
				}
			}
		}
		if !seen {
			t.Error("no taken line")
		}
	})
}

// Each queue counts its own chats; a chat handed on to another queue waits
// there from the hand on and counts where it is taken.
func TestAQueueCountsOnlyItsOwnChats(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		w := newQueueWorld(t, db, "hunt", 3, false)
		sales := w.secondQueue()
		since := w.clock.now()
		a := w.chat()
		w.clock.add(2 * time.Minute)
		moved := w.clock.now()
		must(w.s.Transfer(w.ctx, w.viewer(w.mia), act, a, TransferInput{Destination: &calling.Destination{Kind: "queue", ID: idText(sales)}}))
		b := w.chat()
		all := w.numbers(since, 60, w.queue, sales)
		own, other := all[idText(w.queue)], all[idText(sales)]
		if own.Waiting != 1 || !own.LongestWaitingSince.Equal(moved) {
			t.Errorf("support after the hand on: %+v, want the one chat since %v", own, moved)
		}
		if other.Waiting != 1 || !other.LongestWaitingSince.Equal(moved) {
			t.Errorf("sales waits since the hand on: %+v, want since %v", other, moved)
		}
		w.clock.add(10 * time.Second)
		must(w.s.Take(w.ctx, w.viewer(w.mia), act, a))
		must(w.s.Take(w.ctx, w.viewer(w.ben), act, b))
		all = w.numbers(since, 60, w.queue, sales)
		if n := all[idText(sales)]; n.Taken != 1 || n.TakenInSLA != 1 || n.Waiting != 0 {
			t.Errorf("sales: %+v, want its one chat taken within 60 seconds of the hand on", n)
		}
		if n := all[idText(w.queue)]; n.Taken != 1 || n.Waiting != 0 {
			t.Errorf("support: %+v, want only its own chat", n)
		}
	})
}

// The chat numbers count from the call counters' start: at midnight, or
// a reset, the chats taken before leave them.
func TestQueueChatsStartAgainWithTheCounters(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		w := newQueueWorld(t, db, "hunt", 3, false)
		since := w.clock.now()
		a := w.chat()
		must(w.s.Take(w.ctx, w.viewer(w.ben), act, a))
		b := w.chat()
		midnight := time.Date(2026, 12, 7, 0, 0, 0, 0, time.UTC)
		w.clock.add(midnight.Sub(w.clock.now()) + time.Minute)
		if n := w.numbers(since, 30, w.queue)[idText(w.queue)]; n.Taken != 1 {
			t.Fatalf("yesterday: %+v", n)
		}
		n := w.numbers(midnight, 30, w.queue)[idText(w.queue)]
		if n.Taken != 0 || n.ServiceLevelPercent != nil || n.Waiting != 1 {
			t.Fatalf("after midnight: %+v, want nothing taken and the chat from yesterday still waiting", n)
		}
		must(w.s.Take(w.ctx, w.viewer(w.ben), act, b))
		if n = w.numbers(midnight, 30, w.queue)[idText(w.queue)]; n.Taken != 1 || n.TakenInSLA != 0 {
			t.Fatalf("taken after midnight, after a wait over the SLA time: %+v", n)
		}
	})
}

// A chat that starts waiting, is taken, handed on or ends tells the call
// side, which publishes the queue's numbers again (queue.changed).
func TestQueueChatChangesTellTheQueue(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		w := newQueueWorld(t, db, "hunt", 3, false)
		sales := w.secondQueue()
		told := &toldAgents{fakeAgents: w.agents}
		w.s.o.Queues = told
		support := idText(w.queue)
		a := w.chat()
		if got := told.take(); !slices.Contains(got, support) {
			t.Errorf("a new chat told %v", got)
		}
		must(w.s.Take(w.ctx, w.viewer(w.ben), act, a))
		if got := told.take(); !slices.Contains(got, support) {
			t.Errorf("a take told %v", got)
		}
		b := w.chat()
		told.take()
		must(w.s.Transfer(w.ctx, w.viewer(w.mia), act, b, TransferInput{Destination: &calling.Destination{Kind: "queue", ID: idText(sales)}}))
		if got := told.take(); !slices.Contains(got, support) || !slices.Contains(got, idText(sales)) {
			t.Errorf("a hand on told %v, want both queues", got)
		}
		must(w.s.Close(w.ctx, w.viewer(w.mia), act, b))
		if got := told.take(); !slices.Contains(got, idText(sales)) {
			t.Errorf("a close told %v", got)
		}
	})
}

// Every end of a chat's wait for a queue keeps the queue and the wait in
// its line, which the queue chats report reads (#523): a take, a close
// and a hand on. A close of a chat that no longer waited keeps nothing,
// and the API shows none of it.
func TestTheEndOfAChatsWaitFeedsTheQueueChatsReport(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		w := newQueueWorld(t, db, "hunt", 3, false)
		sales := w.secondQueue()
		a := w.chat()
		w.clock.add(10 * time.Second)
		must(w.s.Take(w.ctx, w.viewer(w.ben), act, a))
		b := w.chat()
		w.clock.add(40 * time.Second)
		must(w.s.Close(w.ctx, w.viewer(w.mia), act, b))
		c := w.chat()
		w.clock.add(30 * time.Second)
		must(w.s.Transfer(w.ctx, w.viewer(w.mia), act, c, TransferInput{Destination: &calling.Destination{Kind: "queue", ID: idText(sales)}}))
		w.clock.add(5 * time.Second)
		must(w.s.Take(w.ctx, w.viewer(w.mia), act, c))
		d := w.chat()
		w.clock.add(25 * time.Second)
		must(w.s.Take(w.ctx, w.viewer(w.ben), act, d))
		w.clock.add(time.Minute)
		must(w.s.Close(w.ctx, w.viewer(w.ben), act, d))

		lines := map[string]string{}
		rows, err := db.Query(w.ctx, `SELECT conversation_id, system_code, system_vars FROM chat_messages WHERE author_kind = 'system' ORDER BY id`)
		if err != nil {
			t.Fatal(err)
		}
		for rows.Next() {
			var id int64
			var code, vars string
			if err := rows.Scan(&id, &code, &vars); err != nil {
				t.Fatal(err)
			}
			lines[idText(id)+" "+code] += vars
		}
		rows.Close()
		support := `"_queue_id":"` + idText(w.queue) + `"`
		for key, want := range map[string][]string{
			idText(b) + " closed":                     {support, `"_waited_ms":"40000"`},
			idText(c) + " transferred_to_destination": {support, `"_waited_ms":"30000"`},
			idText(c) + " taken":                      {`"_queue_id":"` + idText(sales) + `"`, `"_waited_ms":"5000"`},
		} {
			for _, part := range want {
				if !strings.Contains(lines[key], part) {
					t.Errorf("%s: %s, want %s", key, lines[key], part)
				}
			}
		}
		if l := lines[idText(d)+" closed"]; l == "" || strings.Contains(l, "_queue_id") {
			t.Errorf("the close of a taken chat: %q, want no queue", l)
		}
		page := must(w.s.Messages(w.ctx, w.viewer(w.mia), b, 0, 0, 50))
		for _, m := range page.Items {
			if m.System != nil && m.System.Code == "closed" && (len(m.System.Vars) != 1 || m.System.Vars["name"] == "") {
				t.Errorf("the closed line's vars %v", m.System.Vars)
			}
		}

		def, _ := reports.Get("queue_chats")
		day := w.clock.now().Format("2006-01-02")
		p, err := reports.Parse(def, func(k string) string { return map[string]string{"from": day, "to": day}[k] }, w.clock.now(), time.UTC)
		if err != nil {
			t.Fatal(err)
		}
		res, err := reports.Run(w.ctx, db, def, p, access.Scope{All: true}, 100, 0, w.clock.now())
		if err != nil {
			t.Fatal(err)
		}
		got := map[string]string{}
		for _, r := range res.Rows {
			got[r["queue"].(string)] = fmt.Sprint(r["chats"], r["chats_taken"], r["chats_not_taken"], r["chats_taken_in_sla"], r["wait_ms_avg"], r["wait_ms_max"])
		}
		if got["700"] != "4 2 2 1 17500 40000" || got["701"] != "1 1 0 1 5000 5000" {
			t.Errorf("queue chats: %v, want 700 with two taken (one within the 20 s default SLA) and two not, 701 with the one handed on", got)
		}
	})
}
