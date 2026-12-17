package supervisor

import (
	"context"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
)

// A board of several queues shows each queue's chat numbers and their sum;
// the sum's service level counts only the queues with an SLA time, as the
// calls' does (#523).
func TestABoardAddsUpTheQueuesChats(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		ctx := context.Background()
		start := time.Date(2026, 12, 6, 0, 0, 0, 0, time.UTC)
		at := func(min int) any { return store.TimeValue(start.Add(time.Duration(min) * time.Minute)) }
		// Queue 1 has two chats waiting, queue 2 one; queue 1's agents took
		// two chats (one within its SLA time of 30 seconds), queue 2's one
		// (it has no SLA time), and one before queue 1's counters started.
		conv := func(state, queue string, created int) int64 {
			id, err := db.Insert(ctx, `INSERT INTO chat_conversations (kind, channel, state, destination_kind, destination_id, created_at, updated_at)
				VALUES ('external', 'sms', ?, 'queue', ?, ?, ?)`, state, queue, at(created), at(created))
			if err != nil {
				t.Fatal(err)
			}
			return id
		}
		take := func(queue, waitedMS string, min int) {
			id := conv("active", queue, min)
			if _, err := db.Exec(ctx, `INSERT INTO chat_messages (conversation_id, author_kind, system_code, system_vars, created_at)
				VALUES (?, 'system', 'taken', ?, ?)`, id, `{"name":"Ben","_queue_id":"`+queue+`","_waited_ms":"`+waitedMS+`"}`, at(min)); err != nil {
				t.Fatal(err)
			}
		}
		conv("waiting", "1", 50)
		conv("waiting", "1", 40)
		conv("waiting", "2", 30)
		conv("closed", "1", 20)
		take("1", "20000", 60)
		take("1", "45000", 61)
		take("1", "1000", 5)
		take("2", "1000", 62)
		since := httpx.TimeOf(start.Add(10 * time.Minute))
		b := Board{Live: true, Queues: []BoardQueue{
			{ID: "1", SLASeconds: 30, Since: &since},
			{ID: "2", Since: &since},
		}}
		if err := boardChats(ctx, db, &b); err != nil {
			t.Fatal(err)
		}
		one, two, sum := b.Queues[0].Numbers.Chats, b.Queues[1].Numbers.Chats, b.Totals.Chats
		if one.Waiting != 2 || !one.LongestWaitingSince.Equal(start.Add(40*time.Minute)) || one.Taken != 2 || one.TakenInSLA != 1 ||
			one.ServiceLevelPercent == nil || *one.ServiceLevelPercent != 50 {
			t.Errorf("queue 1: %+v", one)
		}
		if two.Waiting != 1 || two.Taken != 1 || two.ServiceLevelPercent != nil {
			t.Errorf("queue 2: %+v", two)
		}
		if sum.Waiting != 3 || !sum.LongestWaitingSince.Equal(start.Add(30*time.Minute)) || sum.Taken != 3 ||
			sum.ServiceLevelPercent == nil || *sum.ServiceLevelPercent != 50 {
			t.Errorf("the sum: %+v, want 3 waiting since 00:30, 3 taken, 50 %% of queue 1's", sum)
		}
	})
}
