package chat

import (
	"context"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/events"
	"github.com/neodeskapp/neopbx/neopbx-server/logging"
)

// DigestItem is one conversation in a digest mail: its title, how many
// messages wait and who wrote the newest one. A digest holds no text of
// the messages.
type DigestItem struct {
	ConversationID string
	Title          string
	Unread         int
	LastAuthor     string
}

// DigestAccount is who gets a digest.
type DigestAccount struct {
	ID       int64
	Username string
	Name     string
	Email    string
	Language string
}

// DigestMailer queues a digest mail in the transaction that records it.
type DigestMailer interface {
	Ready(ctx context.Context, q store.Querier) bool
	QueueDigest(ctx context.Context, tx *store.Tx, a DigestAccount, items []DigestItem) error
	Wake()
}

// SendDigests mails each account the messages it has not read for the
// settings' DigestMinutes, once per message, when it has an address and
// did not turn digests off. It answers how many mails it queued.
func (s *Service) SendDigests(ctx context.Context, m DigestMailer) (int, error) {
	st, err := ReadSettings(ctx, s.o.DB)
	if err != nil || st.DigestMinutes <= 0 || m == nil || !m.Ready(ctx, s.o.DB) {
		return 0, err
	}
	before := store.TimeValue(s.now().Add(-time.Duration(st.DigestMinutes) * time.Minute))
	rows, err := s.o.DB.Query(ctx, `SELECT a.id, a.username, a.first_name, a.last_name, a.email, a.language FROM accounts a
		LEFT JOIN chat_preferences p ON p.account_id = a.id
		WHERE a.status = 'active' AND a.email <> '' AND COALESCE(p.digest_mail, 1) = 1 ORDER BY a.id`)
	if err != nil {
		return 0, err
	}
	var accounts []DigestAccount
	for rows.Next() {
		var a DigestAccount
		var first, last string
		if err := rows.Scan(&a.ID, &a.Username, &first, &last, &a.Email, &a.Language); err != nil {
			rows.Close()
			return 0, err
		}
		a.Name = displayName(a.Username, first, last)
		accounts = append(accounts, a)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return 0, err
	}
	sent := 0
	for _, a := range accounts {
		ok, err := s.digestOne(ctx, m, a, before)
		if err != nil {
			logging.Logf("chat", "ERROR: the digest of account %d: %v", a.ID, err)
			continue
		}
		if ok {
			sent++
		}
	}
	if sent > 0 {
		m.Wake()
	}
	return sent, nil
}

func (s *Service) digestOne(ctx context.Context, m DigestMailer, a DigestAccount, before any) (bool, error) {
	g, err := access.Load(ctx, s.o.DB, a.ID)
	if err != nil {
		return false, err
	}
	v, err := ViewerOf(ctx, s.o.DB, a.ID, g)
	if err != nil {
		return false, err
	}
	cond, args := visibleSQL(v)
	rows, err := s.o.DB.Query(ctx, `SELECT c.id, COUNT(m.id), MAX(m.id) FROM chat_conversations c
		JOIN chat_messages m ON m.conversation_id = c.id
		LEFT JOIN chat_reads r ON r.conversation_id = c.id AND r.account_id = ?
		WHERE `+cond+` AND c.state <> 'closed' AND m.deleted_at IS NULL AND (m.author_kind <> 'system' OR m.system_code = '')
		AND (m.author_id IS NULL OR m.author_id <> ?) AND COALESCE(r.muted, 0) = 0
		AND m.id > COALESCE(r.last_read_id, 0) AND m.id > COALESCE(r.digest_sent_id, 0) AND m.created_at < ?
		GROUP BY c.id ORDER BY MAX(m.id) DESC LIMIT 20`, append(append(append([]any{a.ID}, args...), a.ID), before)...)
	if err != nil {
		return false, err
	}
	type hit struct {
		conv, newest int64
		count        int
	}
	var hits []hit
	for rows.Next() {
		var h hit
		if err := rows.Scan(&h.conv, &h.count, &h.newest); err != nil {
			rows.Close()
			return false, err
		}
		hits = append(hits, h)
	}
	rows.Close()
	if err := rows.Err(); err != nil || len(hits) == 0 {
		return false, err
	}
	var items []DigestItem
	for _, h := range hits {
		cv, err := s.Get(ctx, v, h.conv)
		if err != nil {
			return false, err
		}
		var author string
		if err := s.o.DB.QueryRow(ctx, `SELECT author_name FROM chat_messages WHERE id = ?`, h.newest).Scan(&author); err != nil {
			return false, err
		}
		items = append(items, DigestItem{ConversationID: cv.ID, Title: cv.Title, Unread: h.count, LastAuthor: author})
	}
	err = s.o.DB.InTx(ctx, func(tx *store.Tx) error {
		if err := m.QueueDigest(ctx, tx, a, items); err != nil {
			return err
		}
		for _, h := range hits {
			if _, err := tx.Exec(ctx, `INSERT INTO chat_reads (conversation_id, account_id, digest_sent_id) VALUES (?, ?, ?)
				ON CONFLICT (conversation_id, account_id) DO UPDATE SET digest_sent_id = excluded.digest_sent_id`, h.conv, a.ID, h.newest); err != nil {
				return err
			}
		}
		return nil
	})
	return err == nil, err
}

// Mailer queues the chat's mails: digests and supervisor notices.
type Mailer interface {
	DigestMailer
	NoticeMailer
}

// RunUpkeep runs the chat's periodic work until ctx ends: the offers of
// queue chats every OfferSweep, conversations whose assignee may not hold
// them any more every minute and when access changes, supervisor notices every
// minute, digests and sweeping unused files every five minutes (a visitor's
// upload waits 30 minutes), closing idle conversations every hour.
func (s *Service) RunUpkeep(ctx context.Context, m Mailer) {
	offers := time.NewTicker(OfferSweep)
	notice := time.NewTicker(time.Minute)
	digest := time.NewTicker(5 * time.Minute)
	hourly := time.NewTicker(time.Hour)
	defer offers.Stop()
	defer notice.Stop()
	defer digest.Stop()
	defer hourly.Stop()
	var access <-chan events.Event
	if s.o.Bus != nil {
		sub := s.o.Bus.Subscribe(events.TypeAccessChanged)
		defer s.o.Bus.Unsubscribe(sub)
		access = sub.Ch
	}
	release := func() {
		if _, err := s.ReleaseHeld(ctx); err != nil && ctx.Err() == nil {
			logging.Logf("chat", "ERROR: conversations whose agent may not hold them any more: %v", err)
		}
	}
	for {
		select {
		case <-ctx.Done():
			return
		case <-access:
			// One look for all the changes so far
			for len(access) > 0 {
				<-access
			}
			release()
		case <-offers.C:
			if _, err := s.SweepOffers(ctx); err != nil && ctx.Err() == nil {
				logging.Logf("chat", "ERROR: the offers of queue chats: %v", err)
			}
		case <-notice.C:
			release()
			if _, err := s.NotifyWaiting(ctx, m); err != nil && ctx.Err() == nil {
				logging.Logf("chat", "ERROR: the supervisor notices: %v", err)
			}
		case <-digest.C:
			if _, err := s.SendDigests(ctx, m); err != nil && ctx.Err() == nil {
				logging.Logf("chat", "ERROR: the digests: %v", err)
			}
			if _, err := s.SweepFiles(ctx); err != nil && ctx.Err() == nil {
				logging.Logf("chat", "ERROR: sweep chat files: %v", err)
			}
		case <-hourly.C:
			if _, err := s.CloseIdle(ctx); err != nil && ctx.Err() == nil {
				logging.Logf("chat", "ERROR: close idle conversations: %v", err)
			}
		}
	}
}
