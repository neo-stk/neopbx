package chat

import (
	"context"
	"database/sql"
	"errors"
	"strings"

	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// FlowText is a text a call flow sends to a number.
type FlowText struct {
	FlowID int64
	// DepartmentID is the flow's department.
	DepartmentID int64
	// Flow is the flow's name, shown as the message's author.
	Flow string
	// DID is the number the call came in on: the text goes out from it
	// when it is an SMS number in the flow's reach.
	DID string
	// To is the number as the flow has it: E.164 or as a person dials it.
	To   string
	Body string
}

func FlowSMSRecipient(ctx context.Context, query store.Querier, department int64, raw string) (string, error) {
	to, err := smsDestination(ctx, query, raw)
	if err != nil {
		return raw, err
	}
	return to, checkTextNumber(ctx, query, smsSender{flowDepartment: department}, department, to)
}

// TextFromFlow queues a call flow's text: from the number the call came
// in on when it takes SMS, else from the first SMS number of the flow's
// department. It goes into the open conversation with the number, or
// into a closed one, so it waits in nobody's list and an answer opens a
// conversation as any other. Opt-outs, switched-off numbers and the
// channel are respected as for a person's message; the outbox sends it,
// so the call never waits for the provider. Emergency numbers are refused.
func (s *Service) TextFromFlow(ctx context.Context, t FlowText) error {
	body, err := checkBody(t.Body, MaxSMSRunes)
	if err != nil {
		return err
	}
	if body == "" {
		return ErrBodyEmpty
	}
	if ch, ok := s.o.Channels.Get(ChannelSMS); !ok || !ch.Ready(ctx) {
		return ErrChannelOff
	}
	to, err := smsDestination(ctx, s.o.DB, t.To)
	if err != nil {
		return err
	}
	n, err := s.flowNumber(ctx, t.DepartmentID, NormalizeAddress(t.DID))
	if err != nil {
		return err
	}
	var evs []event
	err = s.o.DB.InTx(ctx, func(tx *store.Tx) error {
		now := s.now()
		dept := handlingDepartment(ctx, tx, n)
		contact, err := contactFor(ctx, tx, dept, ChannelSMS, to, "", now)
		if err != nil {
			return err
		}
		var id int64
		err = tx.QueryRow(ctx, `SELECT id FROM chat_conversations WHERE kind = 'external' AND contact_id = ? AND channel_address = ?
			AND state <> 'closed' ORDER BY id DESC LIMIT 1`, contact, n.Number).Scan(&id)
		if errors.Is(err, sql.ErrNoRows) {
			id, err = tx.Insert(ctx, `INSERT INTO chat_conversations (kind, department_id, channel, channel_address, contact_id, state,
				destination_kind, destination_id, created_at, updated_at, closed_at) VALUES ('external', ?, 'sms', ?, ?, 'closed', ?, ?, ?, ?, ?)`,
				dept, n.Number, contact, n.DestinationKind, n.DestinationID, store.TimeValue(now), store.TimeValue(now), store.TimeValue(now))
		}
		if err != nil {
			return err
		}
		c, err := getConversationRow(ctx, tx, id)
		if err != nil {
			return err
		}
		if err := s.checkOutbound(ctx, tx, c, smsSender{flowDepartment: t.DepartmentID}); err != nil {
			return err
		}
		mid, err := tx.Insert(ctx, `INSERT INTO chat_messages (conversation_id, author_kind, author_name, body, direction, delivery, created_at, flow_department_id, flow_id)
			VALUES (?, 'system', ?, ?, 'out', 'queued', ?, ?, ?)`, c.ID, cut(t.Flow, 120), body, store.TimeValue(now), t.DepartmentID, t.FlowID)
		if err != nil {
			return err
		}
		if err := touch(ctx, tx, &c, mid, now); err != nil {
			return err
		}
		m, err := s.loadMessage(ctx, tx, mid)
		if err != nil {
			return err
		}
		evs = append(evs, messageEvent(c, m))
		return auditlog.Write(ctx, tx, auditlog.Actor{Via: auditlog.ViaSystem, Name: cut(t.Flow, 120)}, auditlog.Entry{Action: "chat.message_sent",
			TargetType: "chat_message", TargetID: m.ID, DepartmentID: dept,
			Details: map[string]any{"conversation_id": idText(c.ID), "kind": KindExternal, "files": 0, "call_flow": true}})
	})
	if err != nil {
		return err
	}
	s.publish(ctx, evs)
	s.Wake()
	return nil
}

// flowNumber is the SMS number a flow of a department texts from: the
// number the call came in on when it is an enabled SMS number in the
// flow's reach, else the department's first enabled one by number.
func (s *Service) flowNumber(ctx context.Context, dept int64, did string) (smsNumber, error) {
	multi, err := access.MultiCompany(ctx, s.o.DB)
	if err != nil {
		return smsNumber{}, err
	}
	rows, err := s.o.DB.Query(ctx, `SELECT n.id FROM chat_sms_numbers n JOIN dids d ON d.id = n.did_id WHERE n.enabled = 1 ORDER BY d.number`)
	if err != nil {
		return smsNumber{}, err
	}
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return smsNumber{}, err
		}
		ids = append(ids, id)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return smsNumber{}, err
	}
	var first *smsNumber
	for _, id := range ids {
		n, err := getSMSNumber(ctx, s.o.DB, id)
		if err != nil {
			return smsNumber{}, err
		}
		own := n.DepartmentID == dept || handlingDepartment(ctx, s.o.DB, n) == dept
		if did != "" && n.Number == did && (own || !multi) {
			return n, nil
		}
		if own && first == nil {
			first = &n
		}
	}
	if first == nil {
		return smsNumber{}, ErrSMSNumberNotFound
	}
	return *first, nil
}

// PostFromFlow writes a call flow's message into the team chat of the
// flow's department, with the flow's name as its author. The members are
// told as for any message.
func (s *Service) PostFromFlow(ctx context.Context, dept int64, flow, text string) error {
	body, err := checkBody(text, MaxBodyRunes)
	if err != nil {
		return err
	}
	if body == "" {
		return ErrBodyEmpty
	}
	var evs []event
	var notify []int64
	var conv conversationRow
	err = s.o.DB.InTx(ctx, func(tx *store.Tx) error {
		now := s.now()
		// The conversation is made the first time a member lists theirs;
		// a flow may post before that.
		if _, err := tx.Exec(ctx, `INSERT INTO chat_conversations (kind, department_id, state, created_at, updated_at)
			SELECT 'department', ?, 'open', ?, ? WHERE NOT EXISTS (SELECT 1 FROM chat_conversations WHERE kind = 'department' AND department_id = ?)
			ON CONFLICT DO NOTHING`, dept, store.TimeValue(now), store.TimeValue(now), dept); err != nil {
			return err
		}
		var id int64
		if err := tx.QueryRow(ctx, `SELECT id FROM chat_conversations WHERE kind = 'department' AND department_id = ?`, dept).Scan(&id); err != nil {
			return err
		}
		c, err := getConversationRow(ctx, tx, id)
		if err != nil {
			return err
		}
		name := cut(strings.TrimSpace(flow), 120)
		mid, err := tx.Insert(ctx, `INSERT INTO chat_messages (conversation_id, author_kind, author_name, body, created_at)
			VALUES (?, 'system', ?, ?, ?)`, c.ID, name, body, store.TimeValue(now))
		if err != nil {
			return err
		}
		if err := touch(ctx, tx, &c, mid, now); err != nil {
			return err
		}
		m, err := s.loadMessage(ctx, tx, mid)
		if err != nil {
			return err
		}
		evs = append(evs, messageEvent(c, m))
		if notify, err = s.audience(ctx, tx, c); err != nil {
			return err
		}
		conv = c
		return nil
	})
	if err != nil {
		return err
	}
	s.publish(ctx, evs)
	s.notify(ctx, conv, notify, nil)
	return nil
}
