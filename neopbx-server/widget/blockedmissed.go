package widget

import (
	"context"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// Blocked says what a list does with the missed chats of blocked
// addresses: a flood leaves hundreds of them among the real ones (#1069).
type Blocked string

const (
	// BlockedShown lists them like every other chat.
	BlockedShown Blocked = ""
	// BlockedHidden leaves them out.
	BlockedHidden Blocked = "hidden"
	// BlockedOnly lists nothing else.
	BlockedOnly Blocked = "only"
)

// ParseBlocked reads a list's blocked parameter.
func ParseBlocked(s string) (Blocked, bool) {
	b := Blocked(s)
	return b, b == BlockedShown || b == BlockedHidden || b == BlockedOnly
}

// BlockedMissed are the chats that ended as missed and whose visitor's
// address is blocked now in the widget's department.
type BlockedMissed struct {
	Sessions, Conversations []int64
}

// ReadBlockedMissed reads them. The addresses are compared here and not by
// the database, since a block of an IPv6 address is its /64.
func ReadBlockedMissed(ctx context.Context, q store.Querier, now time.Time) (BlockedMissed, error) {
	var out BlockedMissed
	type key struct {
		dept    int64
		address string
	}
	blocked := map[key]bool{}
	rows, err := q.Query(ctx, `SELECT department_id, address FROM chat_widget_blocks WHERE expires_at IS NULL OR expires_at > ?`, store.TimeValue(now))
	if err != nil {
		return out, err
	}
	for rows.Next() {
		var k key
		if err := rows.Scan(&k.dept, &k.address); err != nil {
			rows.Close()
			return out, err
		}
		blocked[k] = true
	}
	rows.Close()
	if err := rows.Err(); err != nil || len(blocked) == 0 {
		return out, err
	}
	rows, err = q.Query(ctx, `SELECT s.id, COALESCE(s.conversation_id, 0), s.address, w.department_id FROM chat_widget_sessions s
		JOIN chat_widgets w ON w.id = s.widget_id WHERE s.ended_by = ?
		AND w.department_id IN (SELECT department_id FROM chat_widget_blocks)`, EndedMissed)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		var session, conversation, dept int64
		var raw string
		if err := rows.Scan(&session, &conversation, &raw, &dept); err != nil {
			return out, err
		}
		if address, ok := BlockAddress(raw); !ok || !blocked[key{dept, address}] {
			continue
		}
		out.Sessions = append(out.Sessions, session)
		if conversation != 0 {
			out.Conversations = append(out.Conversations, conversation)
		}
	}
	return out, rows.Err()
}
