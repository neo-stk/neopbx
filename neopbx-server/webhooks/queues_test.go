package webhooks

import (
	"context"
	"encoding/json"
	"strconv"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
	"github.com/neodeskapp/neopbx/neopbx-server/events"
	"github.com/neodeskapp/neopbx/neopbx-server/live"
	"github.com/neodeskapp/neopbx/neopbx-server/queues"
	"github.com/neodeskapp/neopbx/neopbx-server/queues/queuestore"
	"github.com/neodeskapp/neopbx/neopbx-server/supervisor"
)

// #523: a change of only a queue's chats republishes its numbers for the
// pages (the live event queue.changed) but sends no queue.changed
// webhook, as its call numbers did not change; a change of its calls
// sends both.
func TestAChatChangeOfAQueueSendsTheLiveEventButNoWebhook(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		ctx := context.Background()
		r := newRig(t, db)
		hook := newReceiver(t)
		r.create("Queues", hook.URL, []string{TypeQueueChanged}, 1)
		now := store.TimeValue(time.Date(2026, 12, 6, 8, 0, 0, 0, time.UTC))
		id, err := db.Insert(ctx, `INSERT INTO queues (number, department_id, name, strategy, created_at, updated_at)
			VALUES ('880', 1, 'Customer service', 'hunt', ?, ?)`, now, now)
		if err != nil {
			t.Fatal(err)
		}
		queueID := strconv.FormatInt(id, 10)

		bus := events.NewBus()
		pages := bus.SubscribeBuffered(live.BusType, 64)
		t.Cleanup(func() { bus.Unsubscribe(pages) })
		runCtx, cancel := context.WithCancel(ctx)
		bridged, pushed := make(chan struct{}), make(chan struct{})
		go func() { defer close(bridged); r.s.Bridge(runCtx, bus, BridgeOptions{AuditEvery: time.Hour}) }()
		go func() { defer close(pushed); supervisor.PushQueues(runCtx, db, bus) }()
		t.Cleanup(func() { cancel(); <-bridged; <-pushed })
		// Both listen before the first change: the pages, the bridge's
		// three subscriptions and the queues'
		const patience = time.Minute
		for deadline := time.Now().Add(patience); bus.Count() < 5; time.Sleep(time.Millisecond) {
			if time.Now().After(deadline) {
				t.Fatalf("%d of 5 subscriptions", bus.Count())
			}
		}

		// liveEvent waits for the live message of the queue with waiting.
		liveEvent := func(waiting int) bool {
			t.Helper()
			deadline := time.After(patience)
			for {
				select {
				case ev := <-pages.Ch:
					m, ok := ev.Payload.(*live.Message)
					if ok && m.Type == live.TypeQueue && m.Queue != nil && m.Queue.ID == queueID && m.Queue.Waiting == waiting {
						return true
					}
				case <-deadline:
					return false
				}
			}
		}
		// A chat change: the call numbers as before, ChatsOnly.
		bus.Publish(queuestore.ChangedEvent(queues.LiveSummary{QueueID: queueID, Waiting: 1, ChatsOnly: true,
			Agents: map[queues.AgentState]int{queues.AgentAvailable: 1}}))
		if !liveEvent(1) {
			t.Fatal("a chat change sent no live queue.changed to the pages")
		}

		// A call change: both. The bridge takes the changes in their order
		// and queues each event before it reads the next, so once this
		// change's webhook is here, one for the chat change would be too.
		bus.Publish(queuestore.ChangedEvent(queues.LiveSummary{QueueID: queueID, Waiting: 2,
			Agents: map[queues.AgentState]int{queues.AgentAvailable: 1}}))
		if !liveEvent(2) {
			t.Fatal("a call change sent no live queue.changed to the pages")
		}
		for deadline := time.Now().Add(patience); len(hook.requests()) == 0 && time.Now().Before(deadline); time.Sleep(5 * time.Millisecond) {
			r.step()
		}
		var got []Payload
		for _, req := range hook.requests() {
			var p Payload
			if err := json.Unmarshal(req.body, &p); err != nil {
				t.Fatal(err)
			}
			got = append(got, p)
		}
		if len(got) != 1 || got[0].Event.Type != TypeQueueChanged {
			t.Fatalf("a call change sent %+v, want one queue.changed webhook", got)
		}
		var q QueueState
		if err := json.Unmarshal(got[0].Event.Data, &q); err != nil || q.QueueID != queueID || q.Waiting != 2 {
			t.Fatalf("the webhook's queue %+v %v", q, err)
		}
	})
}
