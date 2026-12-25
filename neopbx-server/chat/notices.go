package chat

import (
	"context"
	"errors"
	"slices"

	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// PostNotice writes a message of the server into a group of accounts, such
// as the people on site who are told about an emergency call (#2696), and
// answers the group's id for the next one. id is the group the last notice
// went to, 0 for none; one that is gone is made anew. Its members become the
// accounts given. Everybody is notified, also who muted the group.
func (s *Service) PostNotice(ctx context.Context, id int64, title string, accounts []int64, text string) (int64, error) {
	body, err := checkBody(text, MaxBodyRunes)
	if err != nil {
		return id, err
	}
	if body == "" {
		return id, ErrBodyEmpty
	}
	if title, err = checkTitle(title); err != nil {
		return id, err
	}
	if len(accounts) == 0 || len(accounts) > MaxGroupMembers {
		return id, ErrMembersInvalid
	}
	var evs []event
	var conv conversationRow
	err = s.o.DB.InTx(ctx, func(tx *store.Tx) error {
		evs = nil
		now := store.TimeValue(s.now())
		c, err := getConversationRow(ctx, tx, id)
		if errors.Is(err, ErrNotFound) || err == nil && c.Kind != KindGroup {
			id, err = tx.Insert(ctx, `INSERT INTO chat_conversations (kind, title, state, created_at, updated_at) VALUES ('group', ?, 'open', ?, ?)`,
				title, now, now)
			if err != nil {
				return err
			}
			multi, err := access.MultiCompany(ctx, tx)
			if err != nil {
				return err
			}
			if multi {
				if _, err := tx.Exec(ctx, `UPDATE chat_conversations SET company_id = `+groupCompanySQL("?")+` WHERE id = ?`, accounts[0], id); err != nil {
					return err
				}
			}
			c, err = getConversationRow(ctx, tx, id)
			if err != nil {
				return err
			}
		} else if err != nil {
			return err
		}
		had, err := memberIDs(ctx, tx, id)
		if err != nil {
			return err
		}
		for _, a := range had {
			if !slices.Contains(accounts, a) {
				if _, err := tx.Exec(ctx, `DELETE FROM chat_members WHERE conversation_id = ? AND account_id = ?`, id, a); err != nil {
					return err
				}
				evs = append(evs, conversationEventTo(c, []int64{a}))
			}
		}
		for _, a := range accounts {
			if !slices.Contains(had, a) {
				if _, err := tx.Exec(ctx, `INSERT INTO chat_members (conversation_id, account_id, role, joined_at) VALUES (?, ?, 'member', ?)
					ON CONFLICT DO NOTHING`, id, a, now); err != nil {
					return err
				}
			}
		}
		mid, err := tx.Insert(ctx, `INSERT INTO chat_messages (conversation_id, author_kind, author_name, body, created_at)
			VALUES (?, 'system', ?, ?, ?)`, id, title, body, now)
		if err != nil {
			return err
		}
		if err := touch(ctx, tx, &c, mid, s.now()); err != nil {
			return err
		}
		m, err := s.loadMessage(ctx, tx, mid)
		if err != nil {
			return err
		}
		evs = append(evs, conversationEvent(c), messageEvent(c, m))
		conv = c
		return nil
	})
	if err != nil {
		return id, err
	}
	s.publish(ctx, evs)
	s.notify(ctx, conv, accounts, accounts)
	return id, nil
}

// memberIDs are the accounts in a group.
func memberIDs(ctx context.Context, q store.Querier, id int64) ([]int64, error) {
	rows, err := q.Query(ctx, `SELECT account_id FROM chat_members WHERE conversation_id = ? ORDER BY account_id`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []int64
	for rows.Next() {
		var a int64
		if err := rows.Scan(&a); err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}
