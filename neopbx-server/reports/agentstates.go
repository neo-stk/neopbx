package reports

import (
	"context"
	"strconv"
	"sync"
	"time"

	"github.com/neo-stk/neopbx/neopbx-server/console/store"
	"github.com/neo-stk/neopbx/neopbx-server/events"
	"github.com/neo-stk/neopbx/neopbx-server/logging"
	"github.com/neo-stk/neopbx/neopbx-server/queues"
	"github.com/neo-stk/neopbx/neopbx-server/queues/queuestore"
)

// StateTracker keeps how long queue agents spend in each state: it reads
// the queues' live summaries (the bus event queue_changed, or Observe)
// and writes a row of queue_agent_states for each stretch an agent of a
// queue spends in one state. A logged-out agent has no row.
//
// The queues publish a summary after each change they make (an offer, an
// answer, the end of a wrap-up, a login, a break). A call of an agent
// that does not come from the queue shows as busy from the next change of
// that queue on.
type StateTracker struct {
	db *store.DB

	mu   sync.Mutex
	last map[stateKey]queues.AgentState
}

type stateKey struct{ queue, ext int64 }

// NewStateTracker returns a tracker on the store.
func NewStateTracker(db *store.DB) *StateTracker {
	return &StateTracker{db: db, last: map[stateKey]queues.AgentState{}}
}

// Start ends the stretches a previous run of the server left open, at now:
// nothing is known of the time the server was down.
func (t *StateTracker) Start(ctx context.Context, now time.Time) error {
	_, err := t.db.Exec(ctx, `UPDATE queue_agent_states SET ended_at = ? WHERE ended_at IS NULL`, store.TimeValue(now))
	return err
}

// Run follows the bus until ctx ends.
func (t *StateTracker) Run(ctx context.Context, bus *events.Bus) {
	sub := bus.SubscribeBuffered(queuestore.EventQueueChanged, 1024)
	defer bus.Unsubscribe(sub)
	for {
		select {
		case <-ctx.Done():
			// The server stops: the stretches end now.
			stop, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			if err := t.Start(stop, time.Now()); err != nil {
				logging.Logf("reports", "WARN: could not end the agent states: %v", err)
			}
			cancel()
			return
		case ev := <-sub.Ch:
			if s, ok := ev.Payload.(queues.LiveSummary); ok {
				if err := t.Observe(ctx, s); err != nil {
					logging.Logf("reports", "WARN: could not keep an agent state: %v", err)
				}
			}
		}
	}
}

// Observe writes the changes a summary shows.
func (t *StateTracker) Observe(ctx context.Context, s queues.LiveSummary) error {
	queueID, err := strconv.ParseInt(s.QueueID, 10, 64)
	if err != nil {
		return nil
	}
	at := s.At
	if at.IsZero() {
		at = time.Now()
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	type change struct {
		key  stateKey
		next queues.AgentState
	}
	var changes []change
	seen := map[int64]bool{}
	for ext, st := range s.Members {
		e, err := strconv.ParseInt(ext, 10, 64)
		if err != nil {
			continue
		}
		seen[e] = true
		k := stateKey{queueID, e}
		prev, known := t.last[k]
		if known && prev == st {
			continue
		}
		if !known && st == queues.AgentLoggedOut {
			t.last[k] = st
			continue
		}
		changes = append(changes, change{k, st})
	}
	// Agents no longer in the queue end their stretch.
	for k, st := range t.last {
		if k.queue == queueID && !seen[k.ext] && st != queues.AgentLoggedOut {
			changes = append(changes, change{k, queues.AgentLoggedOut})
		}
	}
	if len(changes) == 0 {
		return nil
	}
	err = t.db.InTx(ctx, func(tx *store.Tx) error {
		for _, c := range changes {
			if _, err := tx.Exec(ctx, `UPDATE queue_agent_states SET ended_at = ? WHERE queue_id = ? AND extension_id = ? AND ended_at IS NULL`,
				store.TimeValue(at), c.key.queue, c.key.ext); err != nil {
				return err
			}
			if c.next == queues.AgentLoggedOut {
				continue
			}
			if _, err := tx.Exec(ctx, `INSERT INTO queue_agent_states (queue_id, extension_id, state, started_at) VALUES (?, ?, ?, ?)`,
				c.key.queue, c.key.ext, string(c.next), store.TimeValue(at)); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	for _, c := range changes {
		if c.next == queues.AgentLoggedOut && !seenIn(s, c.key.ext) {
			delete(t.last, c.key)
			continue
		}
		t.last[c.key] = c.next
	}
	return nil
}

func seenIn(s queues.LiveSummary, ext int64) bool {
	_, ok := s.Members[strconv.FormatInt(ext, 10)]
	return ok
}
