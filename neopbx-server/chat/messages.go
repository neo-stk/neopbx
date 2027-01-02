package chat

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/live"
)

const messageColumns = `m.id, m.conversation_id, m.author_kind, m.author_id, m.author_name, m.body, m.reply_to_id, m.system_code,
	m.system_vars, m.client_id, m.direction, m.delivery, m.delivery_error, m.created_at, m.edited_at, m.deleted_at`

type messageRow struct {
	Message
	replyTo sql.NullInt64
	deleted *httpx.Time
}

func scanMessage(sc interface{ Scan(...any) error }) (messageRow, error) {
	var r messageRow
	var id, conv int64
	var authorID sql.NullInt64
	var code, vars string
	err := sc.Scan(&id, &conv, &r.Author.Kind, &authorID, &r.Author.Name, &r.Body, &r.replyTo, &code, &vars, &r.ClientID,
		&r.Direction, &r.Delivery, &r.DeliveryError, &r.CreatedAt, &r.EditedAt, &r.deleted)
	if err != nil {
		return r, err
	}
	r.internal, r.ID, r.ConversationID = id, idText(id), idText(conv)
	if authorID.Valid {
		r.authorID = authorID.Int64
		r.Author.ID = idText(authorID.Int64)
	}
	r.System = systemOf(code, vars)
	r.Deleted = r.deleted != nil
	return r, nil
}

func systemOf(code, vars string) *SystemLine {
	if code == "" {
		return nil
	}
	l := &SystemLine{Code: code, Vars: map[string]string{}}
	if vars != "" {
		_ = json.Unmarshal([]byte(vars), &l.Vars)
	}
	// Vars that start with "_" are the server's own (queuestats.go).
	for k := range l.Vars {
		if strings.HasPrefix(k, "_") {
			delete(l.Vars, k)
		}
	}
	return l
}

// fill adds a message's reply, files and mentions, and when it may still
// be changed.
func (s *Service) fill(ctx context.Context, q store.Querier, r messageRow, editMinutes int) (Message, error) {
	m := r.Message
	sending := m.Delivery == deliverySending
	if sending {
		m.Delivery = DeliveryQueued
	}
	m.Attachments, m.Mentions = []File{}, []Mention{}
	if m.Deleted {
		m.Body, m.System = "", nil
		return m, nil
	}
	if r.replyTo.Valid {
		var ref ReplyRef
		var body string
		var deleted sql.NullString
		err := q.QueryRow(ctx, `SELECT author_name, body, deleted_at, (SELECT name FROM chat_files f WHERE f.message_id = m.id ORDER BY f.id LIMIT 1)
			FROM chat_messages m WHERE m.id = ?`, r.replyTo.Int64).Scan(&ref.AuthorName, &body, &deleted, new(sql.NullString))
		if err == nil {
			ref.ID, ref.Deleted = idText(r.replyTo.Int64), deleted.Valid
			if !ref.Deleted {
				ref.Preview = cut(body, PreviewRunes)
			}
			m.ReplyTo = &ref
		} else if !errors.Is(err, sql.ErrNoRows) {
			return m, err
		}
	}
	files, err := filesOf(ctx, q, r.internal)
	if err != nil {
		return m, err
	}
	m.Attachments = files
	rows, err := q.Query(ctx, `SELECT a.id, a.username FROM chat_mentions x JOIN accounts a ON a.id = x.account_id WHERE x.message_id = ? ORDER BY a.username`, r.internal)
	if err != nil {
		return m, err
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var username string
		if err := rows.Scan(&id, &username); err != nil {
			return m, err
		}
		m.Mentions = append(m.Mentions, Mention{AccountID: idText(id), Username: username})
	}
	if err := rows.Err(); err != nil {
		return m, err
	}
	// Only a person's own message, and on a channel only while it waits to
	// go out, can still be changed.
	if m.Author.Kind == AuthorAccount && (m.Direction == "" || m.Delivery == DeliveryQueued && !sending) {
		until := httpx.TimeOf(m.CreatedAt.Time.Add(time.Duration(editMinutes) * time.Minute))
		m.EditableUntil = &until
	}
	return m, nil
}

func (s *Service) loadMessage(ctx context.Context, q store.Querier, id int64) (Message, error) {
	r, err := scanMessage(q.QueryRow(ctx, `SELECT `+messageColumns+` FROM chat_messages m WHERE m.id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return Message{}, ErrMessageNotFound
	}
	if err != nil {
		return Message{}, err
	}
	st, err := ReadSettings(ctx, q)
	if err != nil {
		return Message{}, err
	}
	return s.fill(ctx, q, r, st.EditMinutes)
}

// MessagePage is a slice of a conversation, oldest first.
type MessagePage struct {
	Items []Message `json:"items"`
	// HasMore says older messages exist before the first one.
	HasMore bool `json:"has_more"`
}

// Messages reads up to limit messages of a conversation: the newest ones,
// those before beforeID, or those after afterID.
func (s *Service) Messages(ctx context.Context, v Viewer, id, beforeID, afterID int64, limit int) (MessagePage, error) {
	c, _, err := readable(ctx, s.o.DB, v, id)
	if err != nil {
		return MessagePage{}, err
	}
	st, err := ReadSettings(ctx, s.o.DB)
	if err != nil {
		return MessagePage{}, err
	}
	query := `SELECT ` + messageColumns + ` FROM chat_messages m WHERE m.conversation_id = ?`
	args := []any{c.ID}
	order := ` ORDER BY m.id DESC`
	switch {
	case afterID > 0:
		query += ` AND m.id > ?`
		args = append(args, afterID)
		order = ` ORDER BY m.id ASC`
	case beforeID > 0:
		query += ` AND m.id < ?`
		args = append(args, beforeID)
	}
	rows, err := s.o.DB.Query(ctx, query+order+` LIMIT ?`, append(args, limit+1)...)
	if err != nil {
		return MessagePage{}, err
	}
	var list []messageRow
	for rows.Next() {
		r, err := scanMessage(rows)
		if err != nil {
			rows.Close()
			return MessagePage{}, err
		}
		list = append(list, r)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return MessagePage{}, err
	}
	page := MessagePage{Items: []Message{}}
	if len(list) > limit {
		list = list[:limit]
		page.HasMore = afterID == 0
	}
	if afterID == 0 {
		slices.Reverse(list)
	}
	for _, r := range list {
		m, err := s.fill(ctx, s.o.DB, r, st.EditMinutes)
		if err != nil {
			return MessagePage{}, err
		}
		page.Items = append(page.Items, m)
	}
	return page, nil
}

// SendInput is a new message.
type SendInput struct {
	Body      string   `json:"body"`
	ReplyToID string   `json:"reply_to_id"`
	FileIDs   []string `json:"file_ids"`
	ClientID  string   `json:"client_id"`
}

var mentionPattern = regexp.MustCompile(`(^|[^\p{L}\p{N}_.@])@([A-Za-z0-9][A-Za-z0-9._-]{0,63})`)

// mentionedNames are the user names a text names with @.
func mentionedNames(body string) []string {
	var out []string
	for _, m := range mentionPattern.FindAllStringSubmatch(body, -1) {
		name := strings.ToLower(strings.TrimRight(m[2], "."))
		if !slices.Contains(out, name) {
			out = append(out, name)
		}
	}
	return out
}

// checkBody trims a message's text and checks its length.
func checkBody(body string, max int) (string, error) {
	body = strings.TrimSpace(strings.ReplaceAll(body, "\r\n", "\n"))
	if runes(body) > max {
		return "", ErrBodyTooLong
	}
	return body, nil
}

// Send writes a message into a conversation. A non-empty client_id is
// deduplicated per (conversation, author): a retry returns the existing
// message without inserting a second row or emitting duplicate events. On
// an external conversation an agent's first message takes it, and the
// message goes out through the conversation's channel.
func (s *Service) Send(ctx context.Context, v Viewer, act auditlog.Actor, id int64, in SendInput) (Message, error) {
	var out Message
	var evs []event
	var notify []int64
	var mentioned []int64
	var conv conversationRow
	outbound := false
	clientID := cut(strings.TrimSpace(in.ClientID), 64)
	err := s.o.DB.InTx(ctx, func(tx *store.Tx) error {
		c, a, err := readable(ctx, tx, v, id)
		if err != nil {
			return err
		}
		ab := abilities(c, a)
		if !ab.Write {
			if c.Kind == KindExternal && c.State == StateClosed {
				return ErrClosed
			}
			return ErrForbidden
		}
		if clientID != "" {
			var existingID int64
			err := tx.QueryRow(ctx, `SELECT id FROM chat_messages WHERE conversation_id = ? AND author_kind = 'account' AND author_id = ? AND client_id = ?`,
				c.ID, v.AccountID, clientID).Scan(&existingID)
			if err == nil {
				out, err = s.loadMessage(ctx, tx, existingID)
				return err
			}
			if !errors.Is(err, sql.ErrNoRows) {
				return err
			}
		}
		max := MaxBodyRunes
		if c.Channel == "sms" {
			max = MaxSMSRunes
		}
		body, err := checkBody(in.Body, max)
		if err != nil {
			return err
		}
		files, err := parseIDs(in.FileIDs)
		if err != nil {
			return ErrAttachmentInvalid
		}
		if len(files) > MaxAttachments {
			return ErrTooManyAttachments
		}
		if c.Kind == KindExternal && len(files) > 0 {
			// The channels carry text only.
			return ErrAttachmentInvalid
		}
		if body == "" && len(files) == 0 {
			return ErrBodyEmpty
		}
		var reply any
		if in.ReplyToID != "" {
			rid, ok := parseID(in.ReplyToID)
			if !ok {
				return ErrReplyInvalid
			}
			var n int
			if err := tx.QueryRow(ctx, `SELECT COUNT(*) FROM chat_messages WHERE id = ? AND conversation_id = ?`, rid, c.ID).Scan(&n); err != nil {
				return err
			}
			if n == 0 {
				return ErrReplyInvalid
			}
			reply = rid
		}
		if c.Kind == KindExternal {
			if err := s.checkOutbound(ctx, tx, c, smsSender{account: v.AccountID}); err != nil {
				return err
			}
			if !c.AssigneeID.Valid {
				// The first agent who answers takes the conversation.
				if err := s.assign(ctx, tx, &c, v, act, &evs, "taken"); err != nil {
					return err
				}
			}
			outbound = true
		}
		now := s.now()
		direction, delivery := "", ""
		if outbound {
			direction, delivery = DirectionOut, DeliveryQueued
		}
		mid, err := tx.Insert(ctx, `INSERT INTO chat_messages (conversation_id, author_kind, author_id, author_name, body, reply_to_id,
			client_id, direction, delivery, created_at) VALUES (?, 'account', ?, ?, ?, ?, ?, ?, ?, ?)`,
			c.ID, v.AccountID, v.Name, body, reply, clientID, direction, delivery, store.TimeValue(now))
		if err != nil {
			return err
		}
		for _, f := range files {
			res, err := tx.Exec(ctx, `UPDATE chat_files SET message_id = ? WHERE id = ? AND uploader_id = ? AND message_id IS NULL`, mid, f, v.AccountID)
			if err != nil {
				return err
			}
			if n, _ := res.RowsAffected(); n != 1 {
				return ErrAttachmentInvalid
			}
		}
		readers, err := s.audience(ctx, tx, c)
		if err != nil {
			return err
		}
		if mentioned, err = s.writeMentions(ctx, tx, mid, body, readers); err != nil {
			return err
		}
		if err := touch(ctx, tx, &c, mid, now); err != nil {
			return err
		}
		if err := markRead(ctx, tx, c.ID, v.AccountID, mid, now); err != nil {
			return err
		}
		if out, err = s.loadMessage(ctx, tx, mid); err != nil {
			return err
		}
		evs = append(evs, messageEvent(c, out))
		for _, r := range readers {
			if r != v.AccountID {
				notify = append(notify, r)
			}
		}
		conv = c
		var dept int64
		if c.DepartmentID.Valid {
			dept = c.DepartmentID.Int64
		}
		return auditlog.Write(ctx, tx, act, auditlog.Entry{Action: "chat.message_sent", TargetType: "chat_message", TargetID: out.ID,
			DepartmentID: dept, Details: map[string]any{"conversation_id": idText(c.ID), "kind": c.Kind, "files": len(files)}})
	})
	if err != nil {
		if clientID != "" {
			if _, isProb := AsProblem(err); !isProb {
				var existingID int64
				if qerr := s.o.DB.QueryRow(ctx, `SELECT id FROM chat_messages WHERE conversation_id = ? AND author_kind = 'account' AND author_id = ? AND client_id = ?`,
					id, v.AccountID, clientID).Scan(&existingID); qerr == nil {
					return s.loadMessage(ctx, s.o.DB, existingID)
				}
			}
		}
		return Message{}, err
	}
	s.publish(ctx, evs)
	s.notify(ctx, conv, notify, mentioned)
	if outbound {
		s.Wake()
	}
	return out, nil
}

// writeMentions stores the readers a text names with @username and
// answers them.
func (s *Service) writeMentions(ctx context.Context, tx *store.Tx, mid int64, body string, readers []int64) ([]int64, error) {
	names := mentionedNames(body)
	if len(names) == 0 || len(readers) == 0 {
		return nil, nil
	}
	var out []int64
	for _, r := range readers {
		var username string
		if err := tx.QueryRow(ctx, `SELECT username FROM accounts WHERE id = ?`, r).Scan(&username); err != nil {
			return nil, err
		}
		if !slices.Contains(names, strings.ToLower(username)) {
			continue
		}
		if _, err := tx.Exec(ctx, `INSERT INTO chat_mentions (message_id, account_id) VALUES (?, ?) ON CONFLICT DO NOTHING`, mid, r); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, nil
}

// notify pushes the message to the recipients without an open tab: those
// who did not mute the conversation, and those it names in any case.
func (s *Service) notify(ctx context.Context, c conversationRow, recipients, mentioned []int64) {
	if s.o.Notifier == nil || len(recipients) == 0 {
		return
	}
	var browser, mobile []int64
	for _, r := range recipients {
		var muted int
		err := s.o.DB.QueryRow(ctx, `SELECT muted FROM chat_reads WHERE conversation_id = ? AND account_id = ?`, c.ID, r).Scan(&muted)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			continue
		}
		if muted == 1 && !slices.Contains(mentioned, r) {
			continue
		}
		mobile = append(mobile, r)
		if !s.o.Notifier.Online(r) {
			browser = append(browser, r)
		}
	}
	if len(mobile) > 0 {
		s.o.Notifier.Push(ctx, browser, mobile, idText(c.ID), s.now())
	}
}

// messageInConversation loads a message with its conversation and the
// viewer's access to it.
func (s *Service) messageInConversation(ctx context.Context, q store.Querier, v Viewer, mid int64) (messageRow, conversationRow, Access, error) {
	r, err := scanMessage(q.QueryRow(ctx, `SELECT `+messageColumns+` FROM chat_messages m WHERE m.id = ?`, mid))
	if errors.Is(err, sql.ErrNoRows) {
		return r, conversationRow{}, Access{}, ErrMessageNotFound
	}
	if err != nil {
		return r, conversationRow{}, Access{}, err
	}
	conv, _ := parseID(r.ConversationID)
	c, a, err := readable(ctx, q, v, conv)
	if errors.Is(err, ErrNotFound) {
		return r, c, a, ErrMessageNotFound
	}
	return r, c, a, err
}

// Edit changes the text of the viewer's own message within the edit
// window. A message a channel already took cannot be changed.
func (s *Service) Edit(ctx context.Context, v Viewer, act auditlog.Actor, mid int64, body string) (Message, error) {
	var out Message
	var evs []event
	err := s.o.DB.InTx(ctx, func(tx *store.Tx) error {
		r, c, a, err := s.messageInConversation(ctx, tx, v, mid)
		if err != nil {
			return err
		}
		if r.Deleted || r.Author.Kind != AuthorAccount || r.authorID != v.AccountID {
			return ErrNotEditable
		}
		if !abilities(c, a).Write {
			return ErrForbidden
		}
		if r.Direction != "" && r.Delivery != DeliveryQueued {
			return ErrNotEditable
		}
		st, err := ReadSettings(ctx, tx)
		if err != nil {
			return err
		}
		now := s.now()
		if now.After(r.CreatedAt.Time.Add(time.Duration(st.EditMinutes) * time.Minute)) {
			return ErrEditWindow
		}
		max := MaxBodyRunes
		if c.Channel == "sms" {
			max = MaxSMSRunes
		}
		text, err := checkBody(body, max)
		if err != nil {
			return err
		}
		var files int
		if err := tx.QueryRow(ctx, `SELECT COUNT(*) FROM chat_files WHERE message_id = ?`, mid).Scan(&files); err != nil {
			return err
		}
		if text == "" && files == 0 {
			return ErrBodyEmpty
		}
		// The outbox may have taken it up since it was read above
		res, err := tx.Exec(ctx, `UPDATE chat_messages SET body = ?, edited_at = ? WHERE id = ? AND delivery = ?`, text, store.TimeValue(now), mid, r.Delivery)
		if err != nil {
			return err
		}
		if n, err := res.RowsAffected(); err != nil {
			return err
		} else if n == 0 {
			return ErrNotEditable
		}
		if _, err := tx.Exec(ctx, `DELETE FROM chat_mentions WHERE message_id = ?`, mid); err != nil {
			return err
		}
		readers, err := s.audience(ctx, tx, c)
		if err != nil {
			return err
		}
		if _, err := s.writeMentions(ctx, tx, mid, text, readers); err != nil {
			return err
		}
		if out, err = s.loadMessage(ctx, tx, mid); err != nil {
			return err
		}
		evs = append(evs, messageEvent(c, out))
		var dept int64
		if c.DepartmentID.Valid {
			dept = c.DepartmentID.Int64
		}
		return auditlog.Write(ctx, tx, act, auditlog.Entry{Action: "chat.message_edited", TargetType: "chat_message", TargetID: out.ID,
			DepartmentID: dept, Details: map[string]any{"conversation_id": idText(c.ID)}})
	})
	if err != nil {
		return Message{}, err
	}
	s.publish(ctx, evs)
	return out, nil
}

// DeleteMessage deletes a message: its author at any time (on a channel
// only while it waits to go out), an owner or admin of a group, and a
// supervisor of an external conversation. The message keeps its place
// without text and files.
func (s *Service) DeleteMessage(ctx context.Context, v Viewer, act auditlog.Actor, mid int64) (Message, error) {
	var out Message
	var evs []event
	var tokens []string
	err := s.o.DB.InTx(ctx, func(tx *store.Tx) error {
		r, c, a, err := s.messageInConversation(ctx, tx, v, mid)
		if err != nil {
			return err
		}
		if r.Deleted {
			out, err = s.loadMessage(ctx, tx, mid)
			return err
		}
		own := r.Author.Kind == AuthorAccount && r.authorID == v.AccountID
		moderator := (c.Kind == KindGroup && (a.Role == RoleOwner || a.Role == RoleAdmin)) || (c.Kind == KindExternal && a.Supervisor)
		switch {
		case r.Author.Kind == AuthorSystem:
			return ErrNotEditable
		case own && r.Direction != "" && r.Delivery != DeliveryQueued:
			// A text the provider took cannot be called back.
			if !moderator {
				return ErrNotEditable
			}
		case own, moderator:
		default:
			return ErrForbidden
		}
		if tokens, err = fileTokens(ctx, tx, `SELECT token FROM chat_files WHERE message_id = ?`, mid); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM chat_files WHERE message_id = ?`, mid); err != nil {
			return err
		}
		delivery := r.Delivery
		if delivery == DeliveryQueued {
			delivery = DeliveryFailed
		}
		res, err := tx.Exec(ctx, `UPDATE chat_messages SET body = '', deleted_at = ?, deleted_by = ?, delivery = ? WHERE id = ? AND delivery = ?`,
			store.TimeValue(s.now()), v.AccountID, delivery, mid, r.Delivery)
		if err != nil {
			return err
		}
		if n, err := res.RowsAffected(); err != nil {
			return err
		} else if n == 0 {
			return ErrNotEditable
		}
		if _, err := tx.Exec(ctx, `DELETE FROM chat_mentions WHERE message_id = ?`, mid); err != nil {
			return err
		}
		if out, err = s.loadMessage(ctx, tx, mid); err != nil {
			return err
		}
		evs = append(evs, messageEvent(c, out))
		var dept int64
		if c.DepartmentID.Valid {
			dept = c.DepartmentID.Int64
		}
		return auditlog.Write(ctx, tx, act, auditlog.Entry{Action: "chat.message_deleted", TargetType: "chat_message", TargetID: out.ID,
			DepartmentID: dept, Details: map[string]any{"conversation_id": idText(c.ID), "own": own}})
	})
	if err != nil {
		return Message{}, err
	}
	s.removeFiles(tokens)
	s.publish(ctx, evs)
	return out, nil
}

// markRead moves an account's read mark forward to mid.
func markRead(ctx context.Context, tx *store.Tx, conv, account, mid int64, now time.Time) error {
	_, err := tx.Exec(ctx, `INSERT INTO chat_reads (conversation_id, account_id, last_read_id, read_at) VALUES (?, ?, ?, ?)
		ON CONFLICT (conversation_id, account_id) DO UPDATE SET last_read_id = excluded.last_read_id, read_at = excluded.read_at
		WHERE chat_reads.last_read_id < excluded.last_read_id`, conv, account, mid, store.TimeValue(now))
	return err
}

// MarkRead moves the viewer's read mark of a conversation forward to
// lastReadID (never back), or to the newest message for 0. Every member
// learns it, for "seen by".
func (s *Service) MarkRead(ctx context.Context, v Viewer, id, lastReadID int64) (string, error) {
	var evs []event
	var mark int64
	err := s.o.DB.InTx(ctx, func(tx *store.Tx) error {
		c, _, err := readable(ctx, tx, v, id)
		if err != nil {
			return err
		}
		if lastReadID <= 0 || lastReadID > c.LastMessageID {
			lastReadID = c.LastMessageID
		}
		if err := markRead(ctx, tx, c.ID, v.AccountID, lastReadID, s.now()); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `SELECT COALESCE(MAX(last_read_id), 0) FROM chat_reads WHERE conversation_id = ? AND account_id = ?`,
			c.ID, v.AccountID).Scan(&mark); err != nil {
			return err
		}
		evs = append(evs, event{typ: live.TypeChatRead, conv: c, chat: live.Chat{AccountID: idText(v.AccountID), LastReadID: idText(mark)}})
		return nil
	})
	if err != nil {
		return "", err
	}
	s.publish(ctx, evs)
	return idText(mark), nil
}

// TypingEvery is how often one account's typing in one conversation goes
// out at most.
const TypingEvery = 3 * time.Second

// Typing tells the other readers of a conversation that the viewer types.
func (s *Service) Typing(ctx context.Context, v Viewer, id int64) error {
	c, a, err := readable(ctx, s.o.DB, v, id)
	if err != nil {
		return err
	}
	if !abilities(c, a).Write {
		return ErrForbidden
	}
	key := idText(c.ID) + ":" + idText(v.AccountID)
	now := s.now()
	s.mu.Lock()
	last, seen := s.typingAt[key]
	if seen && now.Sub(last) < TypingEvery {
		s.mu.Unlock()
		return nil
	}
	s.typingAt[key] = now
	for k, at := range s.typingAt {
		if now.Sub(at) > time.Minute {
			delete(s.typingAt, k)
		}
	}
	s.mu.Unlock()
	s.publish(ctx, []event{{typ: live.TypeChatTyping, conv: c, skip: v.AccountID,
		chat: live.Chat{AccountID: idText(v.AccountID), Name: v.Name}}})
	return nil
}

// systemLine writes a line of the system into a conversation.
func (s *Service) systemLine(ctx context.Context, tx *store.Tx, c conversationRow, code string, vars map[string]string) (Message, error) {
	raw, err := json.Marshal(vars)
	if err != nil {
		return Message{}, err
	}
	now := s.now()
	mid, err := tx.Insert(ctx, `INSERT INTO chat_messages (conversation_id, author_kind, system_code, system_vars, created_at)
		VALUES (?, 'system', ?, ?, ?)`, c.ID, code, string(raw), store.TimeValue(now))
	if err != nil {
		return Message{}, err
	}
	if err := touch(ctx, tx, &c, mid, now); err != nil {
		return Message{}, err
	}
	return s.loadMessage(ctx, tx, mid)
}

// SearchResult is a message search found, with its conversation.
type SearchResult struct {
	Message           Message `json:"message"`
	ConversationTitle string  `json:"conversation_title"`
	ConversationKind  string  `json:"conversation_kind"`
}

// Search finds messages whose text holds q in the conversations the
// viewer may read, the newest first.
func (s *Service) Search(ctx context.Context, v Viewer, q string, limit, offset int) ([]SearchResult, int, error) {
	q = strings.TrimSpace(q)
	if runes(q) < 2 || runes(q) > MaxSearchRunes {
		return nil, 0, ErrSearchInvalid
	}
	cond, args := visibleSQL(s.withBusy(ctx, v))
	like := "%" + store.EscapeLike(strings.ToLower(q)) + "%"
	where := ` FROM chat_messages m JOIN chat_conversations c ON c.id = m.conversation_id WHERE ` + cond +
		` AND m.deleted_at IS NULL AND (m.author_kind <> 'system' OR m.system_code = '') AND ` + store.LowerFor("m.body", q) + ` LIKE ? ESCAPE '\'`
	all := append(args, like)
	var total int
	if err := s.o.DB.QueryRow(ctx, `SELECT COUNT(*)`+where, all...).Scan(&total); err != nil {
		return nil, 0, err
	}
	rows, err := s.o.DB.Query(ctx, `SELECT `+messageColumns+where+` ORDER BY m.id DESC LIMIT ? OFFSET ?`, append(all, limit, offset)...)
	if err != nil {
		return nil, 0, err
	}
	var list []messageRow
	for rows.Next() {
		r, err := scanMessage(rows)
		if err != nil {
			rows.Close()
			return nil, 0, err
		}
		list = append(list, r)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, 0, err
	}
	st, err := ReadSettings(ctx, s.o.DB)
	if err != nil {
		return nil, 0, err
	}
	out := []SearchResult{}
	titles := map[string]Conversation{}
	for _, r := range list {
		m, err := s.fill(ctx, s.o.DB, r, st.EditMinutes)
		if err != nil {
			return nil, 0, err
		}
		cv, ok := titles[m.ConversationID]
		if !ok {
			id, _ := parseID(m.ConversationID)
			if cv, err = s.Get(ctx, v, id); err != nil {
				return nil, 0, err
			}
			titles[m.ConversationID] = cv
		}
		out = append(out, SearchResult{Message: m, ConversationTitle: cv.Title, ConversationKind: cv.Kind})
	}
	return out, total, nil
}

// Page is a page of a conversation's messages, oldest first. Offset
// counts back from the newest message, so offset 0 is the newest page.
type Page struct {
	Items   []Message
	Total   int
	HasMore bool
}

// MessagesPage reads a page of a conversation: limit messages, offset
// back from the newest, oldest first; with beforeID, up to limit messages
// older than beforeID (offset is ignored), oldest first; with afterID,
// the messages after it (offset is ignored), for a page catching up after
// a lost socket.
func (s *Service) MessagesPage(ctx context.Context, v Viewer, id, beforeID, afterID int64, limit, offset int) (Page, error) {
	c, _, err := readable(ctx, s.o.DB, v, id)
	if err != nil {
		return Page{}, err
	}
	var total int
	if err := s.o.DB.QueryRow(ctx, `SELECT COUNT(*) FROM chat_messages WHERE conversation_id = ?`, c.ID).Scan(&total); err != nil {
		return Page{}, err
	}
	if afterID > 0 {
		p, err := s.Messages(ctx, v, id, 0, afterID, limit)
		return Page{Items: p.Items, Total: total, HasMore: false}, err
	}
	if beforeID > 0 {
		p, err := s.Messages(ctx, v, id, beforeID, 0, limit)
		return Page{Items: p.Items, Total: total, HasMore: p.HasMore}, err
	}
	st, err := ReadSettings(ctx, s.o.DB)
	if err != nil {
		return Page{}, err
	}
	rows, err := s.o.DB.Query(ctx, `SELECT `+messageColumns+` FROM chat_messages m WHERE m.conversation_id = ? ORDER BY m.id DESC LIMIT ? OFFSET ?`,
		c.ID, limit, offset)
	if err != nil {
		return Page{}, err
	}
	var list []messageRow
	for rows.Next() {
		r, err := scanMessage(rows)
		if err != nil {
			rows.Close()
			return Page{}, err
		}
		list = append(list, r)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return Page{}, err
	}
	slices.Reverse(list)
	p := Page{Items: []Message{}, Total: total, HasMore: offset+len(list) < total}
	for _, r := range list {
		m, err := s.fill(ctx, s.o.DB, r, st.EditMinutes)
		if err != nil {
			return Page{}, err
		}
		p.Items = append(p.Items, m)
	}
	return p, nil
}
