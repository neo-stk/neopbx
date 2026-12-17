package chat

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"strconv"

	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// The permissions of external conversations, in the conversation's
// department: chat.view lets an agent be offered one and take it,
// chat.edit lets a supervisor read, take, hand on and close every one.
const (
	PermAgent      = "chat.view"
	PermSupervisor = "chat.edit"
)

// Viewer is who reads or writes: an account with its grants.
type Viewer struct {
	AccountID int64
	Username  string
	Name      string
	Grants    *access.Grants
	// ExtensionID is the account's extension, 0 for none.
	ExtensionID int64
	// Published and MultiCompany decide whom the account may chat with
	// (Grants.Directory).
	Published    []int64
	MultiCompany bool
	// Busy: the account's extension is on a call or in wrap-up, so a
	// queue that offers no chats during calls leaves its ring-all chats
	// out of their list, search and unread count (#523). The service sets
	// it there only: the agent still opens, answers and takes such a chat
	// by its id (#2400).
	Busy bool
}

// ViewerOf reads what decides an account's view of the chat.
func ViewerOf(ctx context.Context, q store.Querier, accountID int64, g *access.Grants) (Viewer, error) {
	v := Viewer{AccountID: accountID, Grants: g}
	var first, last string
	err := q.QueryRow(ctx, `SELECT username, first_name, last_name FROM accounts WHERE id = ?`, accountID).Scan(&v.Username, &first, &last)
	if err != nil {
		return v, err
	}
	v.Name = displayName(v.Username, first, last)
	x, found, err := calling.ExtensionOfAccount(ctx, q, accountID)
	if err != nil {
		return v, err
	}
	if found {
		v.ExtensionID = x.ID
	}
	if v.MultiCompany, err = access.MultiCompany(ctx, q); err != nil {
		return v, err
	}
	if v.Published, err = access.PublishedDepartments(ctx, q); err != nil {
		return v, err
	}
	return v, nil
}

// Reach is the departments whose members the viewer may chat with.
func (v Viewer) Reach() access.Scope { return v.Grants.Directory(v.Published, v.MultiCompany) }

func displayName(username, first, last string) string {
	switch {
	case first != "" && last != "":
		return first + " " + last
	case first != "":
		return first
	case last != "":
		return last
	}
	return username
}

// conversationRow is a conversation as stored.
type conversationRow struct {
	ID              int64
	Kind            string
	DepartmentID    sql.NullInt64
	Title           string
	CreatedBy       sql.NullInt64
	Channel         string
	ChannelAddress  string
	ContactID       sql.NullInt64
	State           string
	AssigneeID      sql.NullInt64
	DestinationKind string
	DestinationID   string
	ClosedAt        sql.NullString
	LastMessageID   int64
	// OfferedTo is the agent a waiting chat of a queue is offered to now
	// (offers.go); OfferedAt is when, or when the last round of offers
	// ended while OfferedTo is not set.
	OfferedTo sql.NullInt64
	OfferedAt *httpx.Time
}

const conversationColumns = `c.id, c.kind, c.department_id, c.title, c.created_by, c.channel, c.channel_address, c.contact_id,
	c.state, c.assignee_id, c.destination_kind, c.destination_id, c.closed_at, c.last_message_id, c.offered_to, c.offered_at`

func scanConversationRow(sc interface{ Scan(...any) error }) (conversationRow, error) {
	var c conversationRow
	err := sc.Scan(&c.ID, &c.Kind, &c.DepartmentID, &c.Title, &c.CreatedBy, &c.Channel, &c.ChannelAddress, &c.ContactID,
		&c.State, &c.AssigneeID, &c.DestinationKind, &c.DestinationID, &c.ClosedAt, &c.LastMessageID, &c.OfferedTo, &c.OfferedAt)
	return c, err
}

func getConversationRow(ctx context.Context, q store.Querier, id int64) (conversationRow, error) {
	c, err := scanConversationRow(q.QueryRow(ctx, `SELECT `+conversationColumns+` FROM chat_conversations c WHERE c.id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return c, ErrNotFound
	}
	return c, err
}

// Access is what one viewer may do with one conversation.
type Access struct {
	Read bool
	// Member: a member of a direct or group conversation, or of the
	// department of a department conversation.
	Member bool
	Role   string
	// Candidate: an agent the waiting conversation is offered to.
	Candidate bool
	// Offered: the agent a queue offers the waiting conversation to
	// alone (offers.go), who may decline it.
	Offered bool
	// Assignee: the agent who took the external conversation.
	Assignee bool
	// Supervisor: chat.edit in the external conversation's department.
	Supervisor bool
}

// accessOf works out what the viewer may do with the conversation.
func accessOf(ctx context.Context, q store.Querier, v Viewer, c conversationRow) (Access, error) {
	var a Access
	switch c.Kind {
	case KindDirect, KindGroup:
		var role string
		err := q.QueryRow(ctx, `SELECT role FROM chat_members WHERE conversation_id = ? AND account_id = ?`, c.ID, v.AccountID).Scan(&role)
		if errors.Is(err, sql.ErrNoRows) {
			return a, nil
		}
		if err != nil {
			return a, err
		}
		a.Read, a.Member, a.Role = true, true, role
	case KindDepartment:
		if c.DepartmentID.Valid && v.Grants.Member(c.DepartmentID.Int64) {
			a.Read, a.Member = true, true
		}
	case KindExternal:
		dept := c.DepartmentID.Int64
		a.Supervisor = v.Grants.HasIn(PermSupervisor, dept)
		a.Assignee = c.AssigneeID.Valid && c.AssigneeID.Int64 == v.AccountID
		if !c.AssigneeID.Valid && c.State == StateWaiting && v.Grants.HasIn(PermAgent, dept) {
			ok, err := isCandidate(ctx, q, v, c.ID)
			if err != nil {
				return a, err
			}
			a.Candidate = ok
			a.Offered = ok && c.DestinationKind == "queue" && c.OfferedTo.Valid && c.OfferedTo.Int64 == v.AccountID
		}
		a.Read = a.Supervisor || a.Assignee || a.Candidate
	}
	return a, nil
}

// destinationSQL is the condition that the extension ? is an agent of a
// waiting conversation c's destination: the extension itself, a member of
// the ring group, or an agent of the queue who is logged in and not on a
// break. It takes the extension id three times. A queue's chat counts as
// waiting for each of its agents, also while it is offered to another.
const destinationSQL = `((c.destination_kind = 'extension' AND c.destination_id = ?)
	OR (c.destination_kind = 'ring_group' AND EXISTS (SELECT 1 FROM ring_group_members m
		WHERE CAST(m.ring_group_id AS TEXT) = c.destination_id AND m.extension_id = ?))
	OR (c.destination_kind = 'queue' AND EXISTS (SELECT 1 FROM queue_agents qa
		WHERE CAST(qa.queue_id AS TEXT) = c.destination_id AND qa.extension_id = ? AND qa.logged_in = 1
		AND NOT EXISTS (SELECT 1 FROM queue_breaks b WHERE b.extension_id = qa.extension_id))))`

// queueAgentSQL is the condition that the extension ? may be offered a
// waiting chat c of a queue: an agent of the queue, logged in, not on a
// break, and its extension enabled. It holds for the agent a chat is
// offered to as for everyone a ring-all queue offers it to, in every read
// and write, so an agent who logs out, goes on a break or whose extension
// is disabled loses the chat at once, before the upkeep moves the offer.
const queueAgentSQL = `EXISTS (SELECT 1 FROM queue_agents qa JOIN extensions qx ON qx.id = qa.extension_id
		WHERE CAST(qa.queue_id AS TEXT) = c.destination_id AND qa.extension_id = ? AND qa.logged_in = 1 AND qx.enabled = 1
		AND NOT EXISTS (SELECT 1 FROM queue_breaks b WHERE b.extension_id = qa.extension_id))`

// candidateSQL is the condition that the viewer is offered a waiting
// conversation c: by its extension or ring group as destinationSQL says;
// a queue's chat only while the viewer may be offered it there
// (queueAgentSQL) and the queue offers it to the viewer now, or offers
// its chats to everyone at once (ring all) and the viewer is under the
// queue's chat limit and free of calls unless the queue offers chats
// during calls (offers.go). chat.view in the department is checked by
// the callers (accessOf, visibleSQL).
func candidateSQL(v Viewer) (string, []any) {
	ext := v.ExtensionID
	cond := `((c.destination_kind = 'extension' AND c.destination_id = ?)
	OR (c.destination_kind = 'ring_group' AND EXISTS (SELECT 1 FROM ring_group_members m
		WHERE CAST(m.ring_group_id AS TEXT) = c.destination_id AND m.extension_id = ?))
	OR (c.destination_kind = 'queue' AND ` + queueAgentSQL + `
		AND (c.offered_to = ? OR EXISTS (SELECT 1 FROM queues q
		WHERE CAST(q.id AS TEXT) = c.destination_id AND q.strategy IN ` + offerAllStrategies + `
		AND (q.chat_during_calls = 1 OR ? = 0)
		AND (q.chat_limit = 0 OR ` + heldSQL + ` < q.chat_limit)))))`
	busy := 0
	if v.Busy {
		busy = 1
	}
	return cond, []any{idText(ext), ext, ext, v.AccountID, busy, v.AccountID}
}

// heldSQL counts the open external conversations the account ? holds.
const heldSQL = `(SELECT COUNT(*) FROM chat_conversations h WHERE h.kind = 'external' AND h.state <> 'closed' AND h.assignee_id = ?)`

func isCandidate(ctx context.Context, q store.Querier, v Viewer, id int64) (bool, error) {
	if v.ExtensionID == 0 {
		return false, nil
	}
	cond, args := candidateSQL(v)
	var n int
	err := q.QueryRow(ctx, `SELECT COUNT(*) FROM chat_conversations c WHERE c.id = ? AND c.destination_kind <> '' AND `+cond,
		append([]any{id}, args...)...).Scan(&n)
	return n > 0, err
}

// visibleSQL is the condition of the conversations c the viewer may read,
// with its arguments.
func visibleSQL(v Viewer) (string, []any) {
	cond := `((c.kind IN ('direct', 'group') AND EXISTS (SELECT 1 FROM chat_members cm WHERE cm.conversation_id = c.id AND cm.account_id = ?))`
	args := []any{v.AccountID}
	var mine []int64
	for d := range v.Grants.Memberships() {
		mine = append(mine, d)
	}
	slices.Sort(mine)
	member := access.Scope{IDs: mine}
	mc, ma := member.SQL("c.department_id")
	cond += ` OR (c.kind = 'department' AND ` + mc + `)`
	args = append(args, ma...)
	sc, sa := v.Grants.Scope(PermSupervisor).SQL("c.department_id")
	ac, aa := v.Grants.Scope(PermAgent).SQL("c.department_id")
	cond += ` OR (c.kind = 'external' AND (c.assignee_id = ? OR ` + sc + ` OR (c.state = 'waiting' AND c.assignee_id IS NULL AND ` + ac
	args = append(args, v.AccountID)
	args = append(args, sa...)
	args = append(args, aa...)
	if v.ExtensionID != 0 {
		cc, ca := candidateSQL(v)
		cond += ` AND ` + cc
		args = append(args, ca...)
	} else {
		cond += ` AND 1=0`
	}
	cond += `))))`
	return cond, args
}

// waitingSQL is the condition of the waiting external conversations c
// that count as waiting for the viewer: every one in the departments it
// supervises, and those of its destinations (destinationSQL), whether or
// not they are offered to it.
func waitingSQL(v Viewer) (string, []any) {
	sc, sa := v.Grants.Scope(PermSupervisor).SQL("c.department_id")
	ac, aa := v.Grants.Scope(PermAgent).SQL("c.department_id")
	cond := `(` + sc + ` OR (` + ac
	args := append(append([]any{}, sa...), aa...)
	if v.ExtensionID != 0 {
		cond += ` AND ` + destinationSQL
		args = append(args, idText(v.ExtensionID), v.ExtensionID, v.ExtensionID)
	} else {
		cond += ` AND 1=0`
	}
	return cond + `))`, args
}

// readable loads a conversation the viewer may read; one it may not read
// answers ErrNotFound, so ids cannot be probed.
func readable(ctx context.Context, q store.Querier, v Viewer, id int64) (conversationRow, Access, error) {
	c, err := getConversationRow(ctx, q, id)
	if err != nil {
		return c, Access{}, err
	}
	a, err := accessOf(ctx, q, v, c)
	if err != nil {
		return c, a, err
	}
	if !a.Read {
		return c, a, ErrNotFound
	}
	return c, a, nil
}

// abilities are what the access lets the viewer do now.
func abilities(c conversationRow, a Access) Abilities {
	var b Abilities
	switch c.Kind {
	case KindDirect:
		b.Write = a.Member
	case KindGroup:
		b.Write = a.Member
		b.Manage = a.Role == RoleOwner || a.Role == RoleAdmin
		b.Delete = a.Role == RoleOwner
		b.Leave = a.Member
	case KindDepartment:
		b.Write = a.Member
	case KindExternal:
		open := c.State != StateClosed
		b.Write = open && (a.Assignee || a.Candidate || a.Supervisor)
		b.Take = open && !a.Assignee && (a.Candidate || a.Supervisor)
		b.Decline = open && !a.Assignee && a.Offered
		b.Transfer = open && (a.Assignee || a.Supervisor)
		b.Close = open && (a.Assignee || a.Supervisor)
		b.Reopen = !open && (a.Assignee || a.Supervisor)
		b.Delete = a.Supervisor
	}
	return b
}

// audience is the accounts that may read the conversation now, for the
// live events, the notifications and the digest. Supervisors of an
// external conversation are not listed: the live events reach them by
// their permission. A waiting chat of a queue reaches the agent it is
// offered to, or with ring all every agent who may take it (offers.go).
func (s *Service) audience(ctx context.Context, q store.Querier, c conversationRow) ([]int64, error) {
	var rows interface {
		Next() bool
		Scan(...any) error
		Close() error
		Err() error
	}
	var err error
	switch c.Kind {
	case KindDirect, KindGroup:
		rows, err = q.Query(ctx, `SELECT account_id FROM chat_members WHERE conversation_id = ? ORDER BY account_id`, c.ID)
	case KindDepartment:
		rows, err = q.Query(ctx, `SELECT m.account_id FROM memberships m JOIN accounts a ON a.id = m.account_id
			WHERE m.department_id = ? AND a.status = 'active' ORDER BY m.account_id`, c.DepartmentID.Int64)
	case KindExternal:
		if c.AssigneeID.Valid {
			return []int64{c.AssigneeID.Int64}, nil
		}
		if c.State != StateWaiting {
			return nil, nil
		}
		if c.DestinationKind == "queue" {
			return s.queueAudience(ctx, q, c)
		}
		return destinationAgents(ctx, q, c)
	default:
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return scanIDs(rows)
}

// destinationAgents are the agents of a waiting external conversation's
// destination (destinationSQL) with chat.view in its department: the
// accounts a chat waits for, whether or not it is offered to them.
func destinationAgents(ctx context.Context, q store.Querier, c conversationRow) ([]int64, error) {
	rows, err := q.Query(ctx, `SELECT DISTINCT x.account_id FROM extensions x
		JOIN (SELECT CAST(? AS TEXT) AS destination_kind, CAST(? AS TEXT) AS destination_id) c ON 1=1
		WHERE x.account_id IS NOT NULL AND x.enabled = 1 AND `+destinationRowsSQL+` ORDER BY x.account_id`,
		c.DestinationKind, c.DestinationID)
	if err != nil {
		return nil, err
	}
	out, err := scanIDs(rows)
	if err != nil {
		return nil, err
	}
	return withAgentPermission(ctx, q, out, c.DepartmentID.Int64)
}

// withAgentPermission keeps the accounts with chat.view in the
// department: an agent is offered a conversation only with it.
func withAgentPermission(ctx context.Context, q store.Querier, accounts []int64, dept int64) ([]int64, error) {
	var agents []int64
	for _, id := range accounts {
		g, err := access.Load(ctx, q, id)
		if err != nil {
			return nil, err
		}
		if g.HasIn(PermAgent, dept) {
			agents = append(agents, id)
		}
	}
	return agents, nil
}

func scanIDs(rows interface {
	Next() bool
	Scan(...any) error
	Close() error
	Err() error
}) ([]int64, error) {
	defer rows.Close()
	var out []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}

// destinationRowsSQL is destinationSQL for every extension x at once.
const destinationRowsSQL = `((c.destination_kind = 'extension' AND c.destination_id = CAST(x.id AS TEXT))
	OR (c.destination_kind = 'ring_group' AND EXISTS (SELECT 1 FROM ring_group_members m
		WHERE CAST(m.ring_group_id AS TEXT) = c.destination_id AND m.extension_id = x.id))
	OR (c.destination_kind = 'queue' AND EXISTS (SELECT 1 FROM queue_agents qa
		WHERE CAST(qa.queue_id AS TEXT) = c.destination_id AND qa.extension_id = x.id AND qa.logged_in = 1
		AND NOT EXISTS (SELECT 1 FROM queue_breaks b WHERE b.extension_id = qa.extension_id))))`

func idText(id int64) string { return strconv.FormatInt(id, 10) }

func parseID(s string) (int64, bool) {
	n, err := strconv.ParseInt(s, 10, 64)
	return n, err == nil && n > 0
}
