package chat

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/live"
	"github.com/neodeskapp/neopbx/neopbx-server/queues"
)

// A queue's chat numbers (#523) stand beside its call numbers in the live
// view and the wallboard, never mixed into them. They are worked out from
// the stored conversations and messages, so a restart keeps them:
//
//   - A chat waits for the queue while its conversation does (state
//     waiting, no assignee, the queue as destination), also while it is
//     offered to an agent.
//   - It waits since the conversation started, or since its latest hand on
//     to a destination or reopening when that came later.
//   - A take (Take, or an agent's answer) of a chat that waited for a queue
//     writes the queue and the wait into its "taken" line, as the internal
//     vars _queue_id and _waited_ms, which the API leaves out. So the take
//     counts for the queue it waited in, also after the chat moved on.
//   - So does every other end of the wait: the line of a close (by a
//     person, the idle close, a web chat's end) and of a hand on to a
//     person or a destination. The queue reports read these lines
//     (reports/defs_queues.go).
//
// The SLA share follows the calls': the chats taken within the queue's SLA
// time over the chats taken; a chat that ended untaken is not in it, as a
// caller who hung up is not in the calls'.

// Internal vars of a system line, which the API leaves out.
const (
	varQueueID  = "_queue_id"
	varWaitedMS = "_waited_ms"
)

// QueueChats are a queue's chat numbers, or the sum of several queues'.
type QueueChats struct {
	// Waiting counts the chats that wait for the queue now, also those
	// offered to an agent; LongestWaitingSince is when the one that waits
	// longest started waiting, null while none waits.
	Waiting             int         `json:"waiting"`
	LongestWaitingSince *httpx.Time `json:"longest_waiting_since"`
	// Taken counts the chats agents took since the counters' last reset,
	// TakenInSLA those of them that waited no longer than the SLA time.
	Taken      int `json:"taken"`
	TakenInSLA int `json:"taken_in_sla"`
	// ServiceLevelPercent is TakenInSLA of Taken; null without an SLA time
	// or a chat taken.
	ServiceLevelPercent *int `json:"service_level_percent"`
}

// QueueWindow is what a queue's chat numbers count from: the start of its
// call counters, and its SLA time in seconds (0 for none).
type QueueWindow struct {
	Since      time.Time
	SLASeconds int
}

// Add sums o into c, for a board of several queues. The share is left to
// Share, as only queues with an SLA time count in it.
func (c *QueueChats) Add(o QueueChats) {
	c.Waiting += o.Waiting
	if o.LongestWaitingSince != nil && (c.LongestWaitingSince == nil || o.LongestWaitingSince.Before(c.LongestWaitingSince.Time)) {
		t := *o.LongestWaitingSince
		c.LongestWaitingSince = &t
	}
	c.Taken += o.Taken
	c.TakenInSLA += o.TakenInSLA
}

// Share sets the service level from taken chats and those of them taken
// within the SLA time: a sum's counts only the queues with an SLA time.
func (c *QueueChats) Share(taken, inSLA int) {
	c.ServiceLevelPercent = nil
	if taken > 0 {
		p := inSLA * 100 / taken
		c.ServiceLevelPercent = &p
	}
}

// QueueChatNumbers reads the chat numbers of the queues in windows, by
// queue id. A queue without chats has zeros.
func QueueChatNumbers(ctx context.Context, q store.Querier, windows map[string]QueueWindow) (map[string]QueueChats, error) {
	out := make(map[string]QueueChats, len(windows))
	if len(windows) == 0 {
		return out, nil
	}
	ids := make([]string, 0, len(windows))
	var from time.Time
	for id, w := range windows {
		out[id] = QueueChats{}
		ids = append(ids, id)
		if from.IsZero() || w.Since.Before(from) {
			from = w.Since
		}
	}
	slices.Sort(ids)
	if err := waitingChats(ctx, q, ids, out); err != nil {
		return nil, err
	}
	taken := map[string][2]int{}
	rows, err := q.Query(ctx, `SELECT m.system_vars, m.created_at FROM chat_messages m
		WHERE m.created_at >= ? AND m.author_kind = 'system' AND m.system_code = 'taken'`, store.TimeValue(from))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var raw string
		var at httpx.Time
		if err := rows.Scan(&raw, &at); err != nil {
			return nil, err
		}
		if !strings.Contains(raw, varQueueID) {
			continue
		}
		var vars map[string]string
		if json.Unmarshal([]byte(raw), &vars) != nil {
			continue
		}
		w, ok := windows[vars[varQueueID]]
		if !ok || at.Before(w.Since) {
			continue
		}
		n := taken[vars[varQueueID]]
		n[0]++
		if ms, err := strconv.ParseInt(vars[varWaitedMS], 10, 64); err == nil && w.SLASeconds > 0 && ms <= int64(w.SLASeconds)*1000 {
			n[1]++
		}
		taken[vars[varQueueID]] = n
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for id, n := range taken {
		c := out[id]
		c.Taken, c.TakenInSLA = n[0], n[1]
		out[id] = c
	}
	for id, w := range windows {
		if w.SLASeconds > 0 {
			c := out[id]
			c.Share(c.Taken, c.TakenInSLA)
			out[id] = c
		}
	}
	return out, nil
}

// waitingChats counts the chats that wait for the queues ids into out.
func waitingChats(ctx context.Context, q store.Querier, ids []string, out map[string]QueueChats) error {
	marks := strings.TrimSuffix(strings.Repeat("?, ", len(ids)), ", ")
	args := []any{queues.Kind}
	for _, id := range ids {
		args = append(args, id)
	}
	rows, err := q.Query(ctx, `SELECT c.destination_id, c.created_at, (SELECT m.created_at FROM chat_messages m
			WHERE m.conversation_id = c.id AND m.author_kind = 'system' AND m.system_code IN ('transferred_to_destination', 'reopened')
			ORDER BY m.id DESC LIMIT 1)
		FROM chat_conversations c WHERE c.kind = 'external' AND c.state = 'waiting' AND c.assignee_id IS NULL
		AND c.destination_kind = ? AND c.destination_id IN (`+marks+`)`, args...)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		var created httpx.Time
		var moved *httpx.Time
		if err := rows.Scan(&id, &created, &moved); err != nil {
			return err
		}
		since := created
		if moved != nil && moved.After(since.Time) {
			since = *moved
		}
		c := out[id]
		c.Waiting++
		if c.LongestWaitingSince == nil || since.Before(c.LongestWaitingSince.Time) {
			t := since
			c.LongestWaitingSince = &t
		}
		out[id] = c
	}
	return rows.Err()
}

// waitSince is when a waiting conversation started to wait: when it
// started, or its latest hand on to a destination or reopening.
func waitSince(ctx context.Context, q store.Querier, id int64) (time.Time, error) {
	var created httpx.Time
	if err := q.QueryRow(ctx, `SELECT created_at FROM chat_conversations WHERE id = ?`, id).Scan(&created); err != nil {
		return time.Time{}, err
	}
	var moved httpx.Time
	err := q.QueryRow(ctx, `SELECT created_at FROM chat_messages WHERE conversation_id = ? AND author_kind = 'system'
		AND system_code IN ('transferred_to_destination', 'reopened') ORDER BY id DESC LIMIT 1`, id).Scan(&moved)
	if errors.Is(err, sql.ErrNoRows) {
		return created.Time, nil
	}
	if err != nil {
		return time.Time{}, err
	}
	if moved.After(created.Time) {
		return moved.Time, nil
	}
	return created.Time, nil
}

// waitVars adds to the vars of the line that ends a chat's wait (a take,
// a close, a hand on) the queue the chat waited for and how long, when it
// waited for one.
func (s *Service) waitVars(ctx context.Context, q store.Querier, c conversationRow, vars map[string]string) error {
	if c.Kind != KindExternal || c.State != StateWaiting || c.AssigneeID.Valid || c.DestinationKind != queues.Kind {
		return nil
	}
	since, err := waitSince(ctx, q, c.ID)
	if err != nil {
		return err
	}
	vars[varQueueID] = c.DestinationID
	vars[varWaitedMS] = strconv.FormatInt(max(0, s.now().Sub(since).Milliseconds()), 10)
	return nil
}

// queueChatsChanged tells the call side that a queue's chats changed, so
// the queue's live numbers go out again (queue.changed).
type queueChatsChanged interface {
	ChatsChanged(queueID string)
}

// tellQueues tells the call side about the queues whose chats the events
// change: a chat that starts waiting, is taken, handed on or ends.
func (s *Service) tellQueues(evs []event) {
	tell, ok := s.o.Queues.(queueChatsChanged)
	if !ok {
		return
	}
	var told []string
	once := func(id string) {
		if id != "" && !slices.Contains(told, id) {
			told = append(told, id)
			tell.ChatsChanged(id)
		}
	}
	for _, ev := range evs {
		c := ev.conv
		if ev.typ != live.TypeChatConversation || c.Kind != KindExternal {
			continue
		}
		if c.DestinationKind == queues.Kind {
			once(c.DestinationID)
		}
		once(ev.leftQueue)
	}
}
