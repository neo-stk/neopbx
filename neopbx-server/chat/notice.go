package chat

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"strconv"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/logging"
	"github.com/neodeskapp/neopbx/neopbx-server/numbering"
)

// The supervisor notice (#516): an SMS number with supervisor_notice_minutes
// set tells the supervisors of a conversation's destination by mail when it
// waits that long with nobody taking or answering it.
//
// A waiting stretch is worked out from the stored messages, never kept in
// memory, so a restart neither loses nor repeats one. The conversation is
// waiting (state waiting, no assignee) and has a message of the contact that
// no agent answered: an inbound message after the last message an account
// sent. The stretch starts at the first such message, or at the latest hand
// on to a destination or reopening when that came later, since the
// conversation waits for its new destination from then. The id of the
// message that starts it goes into chat_conversations.supervisor_notice_id
// with the mail, so each stretch is told once; a new message of the contact
// after an answer starts a new one.

// NoticeAccount is a supervisor who gets a notice.
type NoticeAccount struct {
	ID       int64
	Name     string
	Email    string
	Language string
	// TimeZone, Formats and Clock are the account's preferences for times.
	TimeZone, Formats, Clock string
}

// WaitNotice is what a notice says. It carries no text of the messages and
// only the last three digits of the sender's number.
type WaitNotice struct {
	ConversationID string
	// Number is the SMS number the conversation came in on, E.164.
	Number string
	// Sender is the contact's number, masked ("...831").
	Sender string
	// Destination is the name of the extension, ring group or queue the
	// conversation waits for, "" for none (only supervisors see it).
	Destination string
	// Since is when the stretch started, Waited how long it has waited.
	Since  time.Time
	Waited time.Duration
}

// NoticeMailer queues a notice mail in the transaction that records it.
type NoticeMailer interface {
	Ready(ctx context.Context, q store.Querier) bool
	QueueWaitNotice(ctx context.Context, tx *store.Tx, a NoticeAccount, n WaitNotice) error
	Wake()
}

// waiting is a conversation that waits on a number with a notice.
type waiting struct {
	id, dept, noticeID int64
	address, number    string
	kind, dest         string
	minutes            int
}

// NotifyWaiting mails the supervisors about every SMS conversation whose
// waiting stretch is as long as its number's supervisor notice and was not
// told yet. It answers how many conversations were told.
func (s *Service) NotifyWaiting(ctx context.Context, m NoticeMailer) (int, error) {
	if m == nil || !m.Ready(ctx, s.o.DB) {
		return 0, nil
	}
	rows, err := s.o.DB.Query(ctx, `SELECT c.id, c.department_id, c.supervisor_notice_id, ct.address, c.channel_address,
		c.destination_kind, c.destination_id, n.supervisor_notice_minutes
		FROM chat_conversations c JOIN chat_contacts ct ON ct.id = c.contact_id
		JOIN dids d ON d.number = c.channel_address JOIN chat_sms_numbers n ON n.did_id = d.id
		WHERE c.kind = 'external' AND c.channel = 'sms' AND c.state = 'waiting' AND c.assignee_id IS NULL
		AND n.enabled = 1 AND n.supervisor_notice_minutes > 0 ORDER BY c.id`)
	if err != nil {
		return 0, err
	}
	var list []waiting
	for rows.Next() {
		var w waiting
		var dept sql.NullInt64
		if err := rows.Scan(&w.id, &dept, &w.noticeID, &w.address, &w.number, &w.kind, &w.dest, &w.minutes); err != nil {
			rows.Close()
			return 0, err
		}
		w.dept = dept.Int64
		list = append(list, w)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return 0, err
	}
	now := s.now()
	told := 0
	for _, w := range list {
		ok, err := s.notifyOne(ctx, m, w, now)
		if err != nil {
			logging.Logf("chat", "ERROR: the supervisor notice of conversation %d: %v", w.id, err)
			continue
		}
		if ok {
			told++
		}
	}
	if told > 0 {
		m.Wake()
	}
	return told, nil
}

// stretchStart is the message that starts the conversation's waiting
// stretch and when it was written; ok is false when nothing waits for an
// answer.
func stretchStart(ctx context.Context, q store.Querier, conversation int64) (id int64, at time.Time, ok bool, err error) {
	var answered int64
	if err := q.QueryRow(ctx, `SELECT COALESCE(MAX(id), 0) FROM chat_messages WHERE conversation_id = ? AND author_kind = 'account'
		AND direction = 'out'`, conversation).Scan(&answered); err != nil {
		return 0, at, false, err
	}
	var first httpx.Time
	err = q.QueryRow(ctx, `SELECT id, created_at FROM chat_messages WHERE conversation_id = ? AND direction = 'in' AND id > ?
		AND deleted_at IS NULL ORDER BY id LIMIT 1`, conversation, answered).Scan(&id, &first)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, at, false, nil
	}
	if err != nil {
		return 0, at, false, err
	}
	at = first.Time
	var moved int64
	var movedAt httpx.Time
	err = q.QueryRow(ctx, `SELECT id, created_at FROM chat_messages WHERE conversation_id = ? AND author_kind = 'system'
		AND system_code IN ('transferred_to_destination', 'reopened') ORDER BY id DESC LIMIT 1`, conversation).Scan(&moved, &movedAt)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return 0, at, false, err
	}
	if moved > id {
		id, at = moved, movedAt.Time
	}
	return id, at, true, nil
}

func (s *Service) notifyOne(ctx context.Context, m NoticeMailer, w waiting, now time.Time) (bool, error) {
	start, since, ok, err := stretchStart(ctx, s.o.DB, w.id)
	if err != nil || !ok || start == w.noticeID {
		return false, err
	}
	if now.Sub(since) < time.Duration(w.minutes)*time.Minute {
		return false, nil
	}
	to, err := s.noticeAccounts(ctx, w)
	if err != nil {
		return false, err
	}
	n := WaitNotice{ConversationID: idText(w.id), Number: w.number, Sender: numbering.Mask(w.address),
		Destination: destinationName(ctx, s.o.DB, w.kind, w.dest), Since: since, Waited: now.Sub(since)}
	told := false
	err = s.o.DB.InTx(ctx, func(tx *store.Tx) error {
		// The mark first: a second server's sweep that marked it meanwhile
		// leaves the mails to that one.
		res, err := tx.Exec(ctx, `UPDATE chat_conversations SET supervisor_notice_id = ? WHERE id = ? AND supervisor_notice_id = ?
			AND state = 'waiting' AND assignee_id IS NULL`, start, w.id, w.noticeID)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n != 1 {
			return nil
		}
		for _, a := range to {
			if err := m.QueueWaitNotice(ctx, tx, a, n); err != nil {
				return err
			}
		}
		told = len(to) > 0
		return nil
	})
	return told, err
}

// noticeAccounts are who a notice goes to: the supervisors of the queue the
// conversation waits for who supervise the chat of its department
// (chat.edit there, so they can open it), else, for a ring group, an
// extension, no destination or a queue without such a supervisor, everyone
// who supervises the chat of its department. Each is active, has a mail
// address and did not turn the chat's mails off (Chat, Notifications).
func (s *Service) noticeAccounts(ctx context.Context, w waiting) ([]NoticeAccount, error) {
	rows, err := s.o.DB.Query(ctx, `SELECT a.id, a.username, a.first_name, a.last_name, a.email, a.language, a.time_zone, a.formats, a.clock
		FROM accounts a LEFT JOIN chat_preferences p ON p.account_id = a.id
		WHERE a.status = 'active' AND a.email <> '' AND COALESCE(p.digest_mail, 1) = 1 ORDER BY a.id`)
	if err != nil {
		return nil, err
	}
	var all []NoticeAccount
	for rows.Next() {
		var a NoticeAccount
		var username, first, last string
		if err := rows.Scan(&a.ID, &username, &first, &last, &a.Email, &a.Language, &a.TimeZone, &a.Formats, &a.Clock); err != nil {
			rows.Close()
			return nil, err
		}
		a.Name = displayName(username, first, last)
		all = append(all, a)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	var chatSupervisors []NoticeAccount
	for _, a := range all {
		g, err := access.Load(ctx, s.o.DB, a.ID)
		if err != nil {
			if errors.Is(err, access.ErrNoAccount) {
				continue
			}
			return nil, err
		}
		if g.HasIn(PermSupervisor, w.dept) {
			chatSupervisors = append(chatSupervisors, a)
		}
	}
	if w.kind != "queue" {
		return chatSupervisors, nil
	}
	queue, err := strconv.ParseInt(w.dest, 10, 64)
	if err != nil {
		return chatSupervisors, nil
	}
	qrows, err := s.o.DB.Query(ctx, `SELECT DISTINCT e.account_id FROM queue_supervisors s JOIN queues x ON x.id = s.queue_id
		JOIN extensions e ON e.id = s.extension_id
		WHERE s.queue_id = ? AND e.account_id IS NOT NULL AND `+access.ExtensionInCompanySQL("e.id", "x.department_id"), queue)
	if err != nil {
		return nil, err
	}
	var ofQueue []int64
	for qrows.Next() {
		var id int64
		if err := qrows.Scan(&id); err != nil {
			qrows.Close()
			return nil, err
		}
		ofQueue = append(ofQueue, id)
	}
	qrows.Close()
	if err := qrows.Err(); err != nil {
		return nil, err
	}
	var out []NoticeAccount
	for _, a := range chatSupervisors {
		if slices.Contains(ofQueue, a.ID) {
			out = append(out, a)
		}
	}
	if len(out) == 0 {
		return chatSupervisors, nil
	}
	return out, nil
}
