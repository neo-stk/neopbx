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
		time.Sleep(50 * time.Millisecond)

		// liveEvent waits for the live message of the queue with waiting.
		liveEvent := func(waiting int) bool {
			t.Helper()
			deadline := time.After(3 * time.Second)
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
		// delivered steps the deliveries for a while and answers what the
		// webhook got.
		delivered := func(want int) []Payload {
			t.Helper()
			deadline := time.Now().Add(time.Second)
			for time.Now().Before(deadline) && len(hook.requests()) < want+1 {
				r.step()
				time.Sleep(20 * time.Millisecond)
			}
			var out []Payload
			for _, req := range hook.requests() {
				var p Payload
				if err := json.Unmarshal(req.body, &p); err != nil {
					t.Fatal(err)
				}
				out = append(out, p)
			}
			return out
		}

		// A chat change: the call numbers as before, ChatsOnly.
		bus.Publish(queuestore.ChangedEvent(queues.LiveSummary{QueueID: queueID, Waiting: 1, ChatsOnly: true,
			Agents: map[queues.AgentState]int{queues.AgentAvailable: 1}}))
		if !liveEvent(1) {
			t.Fatal("a chat change sent no live queue.changed to the pages")
		}
		if got := delivered(0); len(got) != 0 {
			t.Fatalf("a chat change sent the queue.changed webhook: %+v", got)
		}

		// A call change: both.
		bus.Publish(queuestore.ChangedEvent(queues.LiveSummary{QueueID: queueID, Waiting: 2,
			Agents: map[queues.AgentState]int{queues.AgentAvailable: 1}}))
		if !liveEvent(2) {
			t.Fatal("a call change sent no live queue.changed to the pages")
		}
		got := delivered(1)
		if len(got) != 1 || got[0].Event.Type != TypeQueueChanged {
			t.Fatalf("a call change sent %+v, want one queue.changed webhook", got)
		}
		var q QueueState
		if err := json.Unmarshal(got[0].Event.Data, &q); err != nil || q.QueueID != queueID || q.Waiting != 2 {
			t.Fatalf("the webhook's queue %+v %v", q, err)
		}
	})
}
