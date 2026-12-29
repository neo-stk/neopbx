package chat

import (
	"context"
	"database/sql"
	"errors"
	"slices"

	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/branding"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/logging"
)

// ReleaseHeld lets the open conversations with people outside wait again
// whose assignee may not hold them any more (mayHold): they lost the
// permission, the department or the company, or their account is disabled.
// Each waits where it waited before it was taken, and the supervisors of
// its department see it there; they get a push when nobody can be offered it
// (supervisorsOf). It answers how many it released. One that fails is logged
// and looked at again the next time.
func (s *Service) ReleaseHeld(ctx context.Context) (int, error) {
	rows, err := s.o.DB.Query(ctx, `SELECT id, assignee_id, department_id FROM chat_conversations
		WHERE kind = 'external' AND state <> 'closed' AND assignee_id IS NOT NULL ORDER BY assignee_id, id`)
	if err != nil {
		return 0, err
	}
	type held struct{ id, account, dept int64 }
	var list []held
	var accounts []int64
	for rows.Next() {
		var h held
		var dept sql.NullInt64
		if err := rows.Scan(&h.id, &h.account, &dept); err != nil {
			rows.Close()
			return 0, err
		}
		h.dept = dept.Int64
		list = append(list, h)
		if n := len(accounts); n == 0 || accounts[n-1] != h.account {
			accounts = append(accounts, h.account)
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return 0, err
	}
	grants, err := access.LoadMany(ctx, s.o.DB, accounts)
	if err != nil {
		return 0, err
	}
	// Read once for each department of the run
	known := map[int64][]int64{}
	supervisors := func(dept int64) ([]int64, error) {
		ids, ok := known[dept]
		if !ok {
			var err error
			if ids, err = supervisorsOf(ctx, s.o.DB, dept); err != nil {
				return nil, err
			}
			known[dept] = ids
		}
		return ids, nil
	}
	n := 0
	for _, h := range list {
		if g := grants[h.account]; g == nil || mayHold(g, h.dept) {
			continue
		}
		released, err := s.releaseOne(ctx, h.id, h.account, supervisors)
		if err != nil {
			if ctx.Err() != nil {
				return n, ctx.Err()
			}
			logging.Logf("chat", "ERROR: let conversation %d wait again: %v", h.id, err)
			continue
		}
		if released {
			n++
		}
	}
	return n, nil
}

// releaseOne lets one conversation wait again, unless the account holds it
// no longer or may hold it again meanwhile. supervisors reads whom to tell in
// a department when nobody can be offered it.
func (s *Service) releaseOne(ctx context.Context, id, account int64, supervisors func(dept int64) ([]int64, error)) (released bool, err error) {
	var evs []event
	var push []int64
	nobody := false
	var conv conversationRow
	err = s.o.DB.InTx(ctx, func(tx *store.Tx) error {
		c, err := getConversationRow(ctx, tx, id)
		if errors.Is(err, ErrNotFound) {
			return nil
		}
		if err != nil {
			return err
		}
		g, err := access.Load(ctx, tx, account)
		if err != nil {
			return err
		}
		if mayHold(g, c.DepartmentID.Int64) {
			return nil
		}
		res, err := tx.Exec(ctx, `UPDATE chat_conversations SET assignee_id = NULL, state = 'waiting', updated_at = ?
			WHERE id = ? AND assignee_id = ? AND state <> 'closed'`, store.TimeValue(s.now()), id, account)
		if err != nil {
			return err
		}
		if n, err := res.RowsAffected(); err != nil || n == 0 {
			return err
		}
		c.AssigneeID, c.State = sql.NullInt64{}, StateWaiting
		// A queue offers it anew by its strategy
		if err := s.clearOffer(ctx, tx, &c); err != nil {
			return err
		}
		mv, err := s.offerIn(ctx, tx, &c, offerFresh)
		if err != nil {
			return err
		}
		if mv.to != 0 {
			push = []int64{mv.to}
		} else if agents, err := destinationAgents(ctx, tx, c); err != nil {
			return err
		} else if len(agents) == 0 {
			nobody = true
		}
		// The line of a hand on, by the server: reports and the waiting
		// time read it as one, and every app has its text
		to := destinationName(ctx, tx, c.DestinationKind, c.DestinationID)
		if to == "" {
			err := tx.QueryRow(ctx, `SELECT name FROM departments WHERE id = ?`, c.DepartmentID.Int64).Scan(&to)
			if err != nil && !errors.Is(err, sql.ErrNoRows) {
				return err
			}
		}
		brand, err := branding.ReadSettings(ctx, tx)
		if err != nil {
			return err
		}
		m, err := s.systemLine(ctx, tx, c, "transferred_to_destination", map[string]string{"name": brand.ShownAppName(), "to": to})
		if err != nil {
			return err
		}
		c.LastMessageID = mustID(m.ID)
		evs = append(evs, conversationEvent(c), messageEvent(c, m), conversationEventTo(c, []int64{account}))
		conv, released = c, true
		return auditlog.Write(ctx, tx, auditlog.Actor{Via: auditlog.ViaSystem}, auditlog.Entry{Action: "chat.conversation_transferred",
			TargetType: "chat_conversation", TargetID: idText(id), DepartmentID: c.DepartmentID.Int64,
			Details: map[string]any{"reason": "assignee_without_permission", "previous_account_id": idText(account),
				"destination_kind": c.DestinationKind, "destination_id": c.DestinationID}})
	})
	if err != nil {
		return false, err
	}
	if !released {
		return false, nil
	}
	s.publish(ctx, evs)
	if nobody {
		if push, err = supervisors(conv.DepartmentID.Int64); err != nil {
			logging.Logf("chat", "ERROR: tell the supervisors of conversation %d: %v", id, err)
		}
	}
	s.notify(ctx, conv, push, nil)
	return true, nil
}

// supervisorsOf are the active accounts with chat.edit in the department.
func supervisorsOf(ctx context.Context, q store.Querier, dept int64) ([]int64, error) {
	rows, err := q.Query(ctx, `SELECT id FROM accounts WHERE status = 'active' ORDER BY id`)
	if err != nil {
		return nil, err
	}
	ids, err := scanIDs(rows)
	if err != nil {
		return nil, err
	}
	grants, err := access.LoadMany(ctx, q, ids)
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc(ids, func(id int64) bool { return !grants[id].HasIn(PermSupervisor, dept) }), nil
}
