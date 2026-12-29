package chat

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
)

// Said is one message between an account and somebody else, as the page of
// that person lists it.
type Said struct {
	ID, ConversationID string
	At                 time.Time
	// Mine: the account's side wrote it; else the other one.
	Mine bool
	// Body is the text, or the name of the first file of a message without.
	Body string
}

// MessagesWith lists the messages between the viewer and somebody, the
// newest first: the direct conversation with an account (0 for none) and
// the SMS conversations with the addresses. Only conversations the viewer
// may read count, as in the list of conversations and the search: a chat a
// queue rings is not there for an agent on a call.
func (s *Service) MessagesWith(ctx context.Context, v Viewer, account int64, addresses []string, limit int) ([]Said, int, error) {
	if account == 0 && len(addresses) == 0 {
		return nil, 0, nil
	}
	q := s.o.DB
	cond, args := visibleSQL(s.withBusy(ctx, v))
	who := "1=0"
	if account != 0 {
		who = "(c.kind = 'direct' AND c.direct_key = ?)"
		args = append(args, directKey(v.AccountID, account))
	}
	if len(addresses) > 0 {
		who += ` OR (c.kind = 'external' AND c.contact_id IN (SELECT p.id FROM chat_contacts p WHERE p.channel = 'sms'
			AND p.address IN (?` + strings.Repeat(", ?", len(addresses)-1) + `)))`
		for _, a := range addresses {
			args = append(args, a)
		}
	}
	from := ` FROM chat_messages m JOIN chat_conversations c ON c.id = m.conversation_id WHERE ` + cond + ` AND (` + who + `)
		AND m.deleted_at IS NULL AND m.author_kind <> 'system'`
	var total int
	if err := q.QueryRow(ctx, `SELECT COUNT(*)`+from, args...).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("count messages with somebody: %w", err)
	}
	rows, err := q.Query(ctx, `SELECT m.id, m.conversation_id, m.author_kind, m.author_id, m.direction, m.created_at,
		CASE WHEN m.body <> '' THEN m.body ELSE COALESCE((SELECT f.name FROM chat_files f WHERE f.message_id = m.id ORDER BY f.id LIMIT 1), '') END`+
		from+` ORDER BY m.id DESC LIMIT ?`, append(args, limit)...)
	if err != nil {
		return nil, 0, fmt.Errorf("list messages with somebody: %w", err)
	}
	defer rows.Close()
	var out []Said
	for rows.Next() {
		var m Said
		var id, conversation int64
		var kind, direction string
		var author sql.NullInt64
		var at httpx.Time
		if err := rows.Scan(&id, &conversation, &kind, &author, &direction, &at, &m.Body); err != nil {
			return nil, 0, err
		}
		m.ID, m.ConversationID, m.At = idText(id), idText(conversation), at.Time
		// To a contact whoever of the team answers writes for the account's side
		m.Mine = direction == "out" || (direction == "" && author.Valid && author.Int64 == v.AccountID)
		out = append(out, m)
	}
	return out, total, rows.Err()
}
