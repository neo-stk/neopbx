package widget

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
)

// FullWidget is a widget that takes no new chats now (#1069): it holds
// its WaitingChats chats nobody answered, or took its WidgetChatsPerDay
// new chats of the day.
type FullWidget struct {
	Widget Widget
	// Waiting is how many of its chats nobody answered yet.
	Waiting int
	// Since is when it became full, as far as the server knows.
	Since time.Time
}

// FullGap is how long a full widget may have room without starting a
// new stretch of being full. A flood that keeps a widget full refills
// it within seconds each time its unanswered chats end (EndUnanswered),
// so the moments with room do not make it look newly full.
const FullGap = 2 * time.Minute

type fullMark struct{ since, seen time.Time }

// FullWidgets lists the full widgets, oldest stretch first, and notes
// when each became full. The live chat job asks once a minute, so the
// stretches carry over the short moments in which a flooded widget has
// room (FullGap).
//
// When a widget became full is known from stored data where it can be:
// the widget has held WaitingChats chats nobody answered at least since
// the newest of the oldest WaitingChats of them arrived, which also
// holds after a restart of the server. The daily limit counts in memory
// like the other limits, so its stretch is in memory too.
func (s *Service) FullWidgets(ctx context.Context) ([]FullWidget, error) {
	all, err := All(ctx, s.o.DB)
	if err != nil {
		return nil, err
	}
	waiting, err := s.WaitingByWidget(ctx)
	if err != nil {
		return nil, err
	}
	now := s.now()
	var out []FullWidget
	for _, w := range all {
		id, _ := ParseID(w.ID)
		n := waiting[id]
		var since time.Time
		full := false
		if n >= w.Limits.WaitingChats {
			at, err := s.fullOfChatsSince(ctx, w, w.Limits.WaitingChats)
			if err != nil {
				return nil, err
			}
			since, full = at, true
		}
		if at, ok := s.limits.fullSince(widgetChatsKey(w), w.Limits.WidgetChatsPerDay); ok {
			if !full || at.Before(since) {
				since = at
			}
			full = true
		}
		if !full {
			s.mu.Lock()
			if m, ok := s.fullMarks[w.ID]; ok && now.Sub(m.seen) > FullGap {
				delete(s.fullMarks, w.ID)
			}
			s.mu.Unlock()
			continue
		}
		s.mu.Lock()
		m, ok := s.fullMarks[w.ID]
		if !ok || now.Sub(m.seen) > FullGap {
			m.since = now
		}
		if !since.IsZero() && since.Before(m.since) {
			m.since = since
		}
		m.seen = now
		s.fullMarks[w.ID] = m
		s.mu.Unlock()
		out = append(out, FullWidget{Widget: w, Waiting: n, Since: m.since})
	}
	slices.SortStableFunc(out, func(a, b FullWidget) int { return a.Since.Compare(b.Since) })
	return out, nil
}

// fullOfChatsSince is when the widget's limit-th oldest chat nobody
// answered yet arrived: since then it held at least limit of them.
func (s *Service) fullOfChatsSince(ctx context.Context, w Widget, limit int) (time.Time, error) {
	// The chats of every widget of the destination count (P127).
	which, args := `s.widget_id = ?`, []any{}
	if w.Destination != nil && !w.Destination.IsZero() {
		which = `s.widget_id IN (SELECT id FROM chat_widgets WHERE destination_kind = ? AND destination_id = ?)`
		args = append(args, w.Destination.Kind, w.Destination.ID)
	} else {
		id, _ := ParseID(w.ID)
		args = append(args, id)
	}
	var at httpx.Time
	err := s.o.DB.QueryRow(ctx, `SELECT c.created_at FROM chat_conversations c WHERE c.channel = 'web' AND `+unansweredSQL+`
		AND EXISTS (SELECT 1 FROM chat_widget_sessions s WHERE s.conversation_id = c.id AND `+which+` AND s.offline = 0)
		ORDER BY c.created_at, c.id LIMIT 1 OFFSET ?`, append(args, limit-1)...).Scan(&at)
	if errors.Is(err, sql.ErrNoRows) {
		return time.Time{}, nil
	}
	return at.Time, err
}

// WaitingAddresses are the addresses of the visitors whose chats wait on
// the widget: the chats nobody answered yet that its WaitingChats
// counts, in the order they arrived, each address once.
func (s *Service) WaitingAddresses(ctx context.Context, widgetID int64) ([]string, error) {
	rows, err := s.o.DB.Query(ctx, `SELECT s.address FROM chat_widget_sessions s JOIN chat_conversations c ON c.id = s.conversation_id
		WHERE s.widget_id = ? AND s.offline = 0 AND c.channel = 'web' AND `+unansweredSQL+`
		ORDER BY s.id`, widgetID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	seen := map[string]bool{}
	for rows.Next() {
		var a string
		if err := rows.Scan(&a); err != nil {
			return nil, err
		}
		a = strings.TrimSpace(a)
		if a != "" && !seen[a] {
			seen[a] = true
			out = append(out, a)
		}
	}
	return out, rows.Err()
}
