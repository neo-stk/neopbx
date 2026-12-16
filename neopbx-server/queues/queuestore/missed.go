package queuestore

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// The ways a follow-up entry gets handled (#309).
const (
	HandledMarked     = "marked"
	HandledCalledBack = "called_back"
)

// MissedCall is an abandoned call of a queue that waits for its team to
// follow it up: the caller hung up while waiting, within the queue's
// FollowupDays, nobody of the team marked it handled or called back, and
// the caller did not get through to the queue later.
type MissedCall struct {
	CallID  string
	QueueID int64
	// StartedAt is when the caller started waiting in the queue.
	StartedAt httpx.Time
	WaitMS    int64
	// Number and Name are empty for a caller who hid their number.
	Number string
	Name   string
}

// maxMissed bounds one read: a follow-up list longer than this is not
// read through by anyone.
const maxMissed = 2000

// Missed lists the follow-up entries of the queues, newest first. A queue
// with FollowupDays 0 has none.
func Missed(ctx context.Context, q store.Querier, list []Queue, now time.Time) ([]MissedCall, error) {
	var conds []string
	var args []any
	for _, x := range list {
		if x.FollowupDays <= 0 {
			continue
		}
		conds = append(conds, `(s.target_id = ? AND s.started_at >= ?)`)
		args = append(args, strconv.FormatInt(x.ID, 10), store.TimeValue(now.AddDate(0, 0, -x.FollowupDays)))
	}
	if len(conds) == 0 {
		return []MissedCall{}, nil
	}
	rows, err := q.Query(ctx, `
		SELECT s.call_id, s.target_id, s.started_at, c.ring_ms, c.from_number, c.from_name, c.anonymous
		FROM call_segments s
		JOIN calls c ON c.id = s.call_id
		WHERE s.target_kind = 'queue' AND s.result = 'abandoned' AND (`+strings.Join(conds, " OR ")+`)
		  AND NOT EXISTS (SELECT 1 FROM queue_missed_handled h WHERE h.call_id = s.call_id)
		  AND NOT (c.anonymous = 0 AND c.from_number <> '' AND EXISTS (
			SELECT 1 FROM calls c2
			JOIN call_segments s2 ON s2.call_id = c2.id AND s2.target_kind = 'queue' AND s2.target_id = s.target_id
			WHERE c2.from_number = c.from_number AND c2.started_at > c.started_at AND c2.answered_at IS NOT NULL))
		ORDER BY s.started_at DESC, s.call_id
		LIMIT `+strconv.Itoa(maxMissed), args...)
	if err != nil {
		return nil, fmt.Errorf("follow-up list: %w", err)
	}
	defer rows.Close()
	out := []MissedCall{}
	for rows.Next() {
		var m MissedCall
		var queueID string
		var anonymous int
		if err := rows.Scan(&m.CallID, &queueID, &m.StartedAt, &m.WaitMS, &m.Number, &m.Name, &anonymous); err != nil {
			return nil, err
		}
		// A call abandoned twice in one queue (a wait and an offer) is one entry
		if slices.ContainsFunc(out, func(x MissedCall) bool { return x.CallID == m.CallID }) {
			continue
		}
		m.QueueID, _ = strconv.ParseInt(queueID, 10, 64)
		if anonymous != 0 {
			m.Number, m.Name = "", ""
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

// MarkHandled records that someone of the team handled a follow-up entry:
// how is HandledMarked or HandledCalledBack. A second mark keeps the first.
func MarkHandled(ctx context.Context, tx *store.Tx, callID string, queueID, accountID int64, how string, now time.Time) error {
	var account any
	if accountID > 0 {
		account = accountID
	}
	_, err := tx.Exec(ctx, `INSERT INTO queue_missed_handled (call_id, queue_id, account_id, how, handled_at)
		VALUES (?, ?, ?, ?, ?) ON CONFLICT (call_id) DO NOTHING`, callID, queueID, account, how, store.TimeValue(now))
	if err != nil {
		return fmt.Errorf("mark handled: %w", err)
	}
	return nil
}
