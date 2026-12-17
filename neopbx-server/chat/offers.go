package chat

import (
	"context"
	"database/sql"
	"errors"
	"strconv"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/logging"
	"github.com/neodeskapp/neopbx/neopbx-server/queues"
)

func init() {
	calling.RegisterDestinationRelease(releaseOffers)
}

// releaseOffers ends the offers of the chats of a queue that is deleted:
// ReleaseDestination has cleared their destination, so they wait for the
// supervisors, offered to nobody and counted against nobody's limit.
// Only a chat of a queue has an offer, so every other offer is stale.
func releaseOffers(ctx context.Context, tx *store.Tx, d calling.Destination) (calling.Released, error) {
	if d.Kind != queues.Kind {
		return calling.Released{}, nil
	}
	_, err := tx.Exec(ctx, `UPDATE chat_conversations SET offered_to = NULL, offered_at = NULL
		WHERE destination_kind <> 'queue' AND (offered_to IS NOT NULL OR offered_at IS NOT NULL)`)
	return calling.Released{}, err
}

// A queue offers its waiting chats like its calls (#523): by its
// strategy, to one agent at a time (ring all: to everyone at once), each
// offer for the queue's ring time. An agent may be offered a chat while
// they are logged in to the queue, not on a break, hold fewer open chats
// than the queue's chat limit (offers count too; 0 is no limit) and, when
// the queue offers no chats during calls, are on no call and out of
// wrap-up. When nobody may be offered it, the chat waits; it goes to the
// first agent who may.
//
// The offer is stored on the conversation (offered_to, offered_at), so a
// restart goes on where it was. Which agents were offered a chat in the
// current round is kept in memory: once each had it, the next round
// starts a ring time later. A missed or declined offer leaves the agent
// logged in and off a break.

// offerAllStrategies are the strategies that offer a queue's chat to
// everyone at once (queues.ChatOffersAll), as SQL.
const offerAllStrategies = `('ring_all', 'skills_ring_all')`

// OfferSweep is how often the upkeep moves offers that ran out and offers
// waiting chats to agents who became free.
const OfferSweep = 5 * time.Second

// QueueAgents is what the call side knows of the queues' agents
// (queues.Manager.ChatAgentStates): on a call, in wrap-up, and what the
// strategies order by. Nil counts every agent free.
type QueueAgents interface {
	ChatAgentStates(ctx context.Context, queueID string) (map[string]queues.ChatAgentState, error)
}

// queueChat is what a queue's settings say about its chats.
type queueChat struct {
	ID          int64
	Strategy    queues.Strategy
	Ring        time.Duration
	Limit       int
	DuringCalls bool
}

func readQueueChat(ctx context.Context, q store.Querier, id string) (queueChat, bool, error) {
	n, ok := parseID(id)
	if !ok {
		return queueChat{}, false, nil
	}
	qc := queueChat{ID: n}
	var strategy string
	var ring, during int
	err := q.QueryRow(ctx, `SELECT strategy, ring_seconds, chat_limit, chat_during_calls FROM queues WHERE id = ?`, n).
		Scan(&strategy, &ring, &qc.Limit, &during)
	if errors.Is(err, sql.ErrNoRows) {
		return qc, false, nil
	}
	qc.Strategy, qc.Ring, qc.DuringCalls = queues.Strategy(strategy), time.Duration(ring)*time.Second, during == 1
	return qc, err == nil, err
}

// agentStates asks the call side for the agents' states of a queue (""
// for every queue). Without it, or when it cannot answer, every agent
// counts as free.
func (s *Service) agentStates(ctx context.Context, queueID string) map[string]queues.ChatAgentState {
	if s.o.Queues == nil {
		return nil
	}
	st, err := s.o.Queues.ChatAgentStates(ctx, queueID)
	if err != nil {
		if !errors.Is(err, queues.ErrNotRunning) && !errors.Is(err, queues.ErrUnknownQueue) && ctx.Err() == nil {
			logging.Logf("chat", "the state of the agents of queue %q could not be read, so they count as free: %v", queueID, err)
		}
		return nil
	}
	return st
}

// withBusy sets the viewer's Busy from the call side.
func (s *Service) withBusy(ctx context.Context, v Viewer) Viewer {
	if v.ExtensionID != 0 {
		v.Busy = s.agentStates(ctx, "")[idText(v.ExtensionID)].Busy()
	}
	return v
}

// chatAgent is an agent a queue may offer a chat to now.
type chatAgent struct {
	account int64
	queues.ChatCandidate
}

// eligible answers the agents of the queue the chat c may be offered to
// now, in the queue's list order, and how many agents the list has.
func (s *Service) eligible(ctx context.Context, q store.Querier, qc queueChat, c conversationRow) ([]chatAgent, int, error) {
	rows, err := q.Query(ctx, `SELECT qa.extension_id, qa.skill, qa.logged_in, COALESCE(x.account_id, 0), x.enabled,
		COALESCE(a.status, ''), CASE WHEN EXISTS (SELECT 1 FROM queue_breaks b WHERE b.extension_id = qa.extension_id) THEN 1 ELSE 0 END
		FROM queue_agents qa JOIN extensions x ON x.id = qa.extension_id LEFT JOIN accounts a ON a.id = x.account_id
		WHERE qa.queue_id = ? ORDER BY qa.position, qa.extension_id`, qc.ID)
	if err != nil {
		return nil, 0, err
	}
	var all []chatAgent
	members := 0
	for rows.Next() {
		var ext, account int64
		var skill, loggedIn, enabled, onBreak int
		var status string
		if err := rows.Scan(&ext, &skill, &loggedIn, &account, &enabled, &status, &onBreak); err != nil {
			rows.Close()
			return nil, 0, err
		}
		pos := members
		members++
		if loggedIn != 1 || onBreak == 1 || account == 0 || enabled != 1 || status != "active" {
			continue
		}
		all = append(all, chatAgent{account: account, ChatCandidate: queues.ChatCandidate{ExtensionID: idText(ext), Pos: pos, Skill: skill}})
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, 0, err
	}
	if len(all) == 0 {
		return nil, members, nil
	}
	states := s.agentStates(ctx, strconv.FormatInt(qc.ID, 10))
	var out []chatAgent
	for _, a := range all {
		a.ChatAgentState = states[a.ExtensionID]
		if !qc.DuringCalls && a.Busy() {
			continue
		}
		g, err := grantsOf(ctx, q, a.account)
		if err != nil {
			return nil, 0, err
		}
		if !g.HasIn(PermAgent, c.DepartmentID.Int64) {
			continue
		}
		if qc.Limit > 0 {
			// Open chats the agent holds, and chats offered to them.
			var n int
			if err := q.QueryRow(ctx, `SELECT COUNT(*) FROM chat_conversations h WHERE h.kind = 'external'
				AND ((h.state <> 'closed' AND h.assignee_id = ?) OR (h.state = 'waiting' AND h.assignee_id IS NULL AND h.offered_to = ? AND h.id <> ?))`,
				a.account, a.account, c.ID).Scan(&n); err != nil {
				return nil, 0, err
			}
			if n >= qc.Limit {
				continue
			}
		}
		out = append(out, a)
	}
	return out, members, nil
}

// The reasons an offer is looked at again.
type offerMode int

const (
	// offerFresh: a chat starts waiting for the queue (new, handed on,
	// reopened); an offer it has stays.
	offerFresh offerMode = iota
	// offerSweep: the upkeep; an offer that ran out, or whose agent left
	// the queue or went on a break, moves on.
	offerSweep
	// offerDecline: the agent declined; it moves on at once.
	offerDecline
)

// offerMove is what offerIn changed: the agent who lost the offer and
// the one who got it; changed is set for any change of the stored offer.
type offerMove struct {
	from, to int64
	changed  bool
}

// offerIn offers a waiting chat of a queue to the next agent when it has
// no offer, or moves its offer on as mode says. It changes c to match.
// A chat taken or handed on meanwhile keeps what that left: nothing moves.
func (s *Service) offerIn(ctx context.Context, tx *store.Tx, c *conversationRow, mode offerMode) (offerMove, error) {
	mv, err := s.offer(ctx, tx, tx, c, mode)
	if errors.Is(err, errOfferGone) {
		return offerMove{}, nil
	}
	return mv, err
}

// errOfferGone: the chat no longer waits unassigned where the offer was
// read, because a take or a hand-on in another transaction got there
// first (PostgreSQL reads committed rows, and nothing locks the row
// between the read and the write).
var errOfferGone = errors.New("chat: the offer's chat was taken meanwhile")

// offerDue reports whether the upkeep would change a chat's offer, from
// the readers, so an idle sweep leaves the writer alone.
func (s *Service) offerDue(ctx context.Context, c conversationRow) (bool, error) {
	mv, err := s.offer(ctx, s.o.DB, nil, &c, offerSweep)
	return mv.changed, err
}

// offer is offerIn; with no tx it only works out what would change and
// keeps nothing.
func (s *Service) offer(ctx context.Context, q store.Querier, tx *store.Tx, c *conversationRow, mode offerMode) (offerMove, error) {
	var mv offerMove
	if c.Kind != KindExternal || c.State != StateWaiting || c.AssigneeID.Valid || c.DestinationKind != "queue" {
		return mv, nil
	}
	qc, found, err := readQueueChat(ctx, q, c.DestinationID)
	if err != nil {
		return mv, err
	}
	now := s.now()
	if !found || queues.ChatOffersAll(qc.Strategy) {
		// Ring all offers to everyone who may take it (candidateSQL).
		return mv, s.setOffer(ctx, tx, c, 0, nil, &mv, true)
	}
	tried := s.triedOf(c.ID)
	if c.OfferedTo.Valid {
		cur := c.OfferedTo.Int64
		switch mode {
		case offerFresh:
			return mv, nil
		case offerSweep:
			running := c.OfferedAt != nil && now.Before(c.OfferedAt.Time.Add(qc.Ring))
			stays, err := stillAgent(ctx, q, qc.ID, cur, c.DepartmentID.Int64)
			if err != nil {
				return mv, err
			}
			if running && stays {
				return mv, nil
			}
		}
		tried[cur] = true
		// The round goes on with the next agent; when there is none, the
		// next round starts a ring time from now.
		at := httpx.TimeOf(now)
		if err := s.setOffer(ctx, tx, c, 0, &at, &mv, true); err != nil {
			return mv, err
		}
		mode = offerDecline
	}
	agents, members, err := s.eligible(ctx, q, qc, *c)
	if err != nil {
		return mv, err
	}
	var untried []queues.ChatCandidate
	byExt := map[string]int64{}
	for _, a := range agents {
		byExt[a.ExtensionID] = a.account
		if !tried[a.account] {
			untried = append(untried, a.ChatCandidate)
		}
	}
	if len(untried) == 0 && len(agents) > 0 && mode == offerSweep &&
		(c.OfferedAt == nil || !now.Before(c.OfferedAt.Time.Add(qc.Ring))) {
		// Everyone had it in this round: the next one starts.
		clear(tried)
		for _, a := range agents {
			untried = append(untried, a.ChatCandidate)
		}
	}
	if tx != nil {
		s.keepTried(c.ID, tried)
	}
	if len(untried) == 0 {
		return mv, nil
	}
	order := queues.ChatOrder(qc.Strategy, untried, members, int(c.ID), s.nextRR(qc.ID))
	pick := order[0]
	at := httpx.TimeOf(now)
	if err := s.setOffer(ctx, tx, c, byExt[pick.ExtensionID], &at, &mv, true); err != nil {
		return mv, err
	}
	if tx != nil {
		tried[byExt[pick.ExtensionID]] = true
		s.keepTried(c.ID, tried)
		s.setRR(qc.ID, pick.Pos+1)
	}
	return mv, nil
}

// stillAgent reports an account the queue may still offer a chat of the
// department to: its extension logged in to the queue, enabled and not on
// a break, the account active with chat.view in the department.
func stillAgent(ctx context.Context, q store.Querier, queue, account, dept int64) (bool, error) {
	var n int
	err := q.QueryRow(ctx, `SELECT COUNT(*) FROM queue_agents qa JOIN extensions x ON x.id = qa.extension_id
		JOIN accounts a ON a.id = x.account_id
		WHERE qa.queue_id = ? AND x.account_id = ? AND qa.logged_in = 1 AND x.enabled = 1 AND a.status = 'active'
		AND NOT EXISTS (SELECT 1 FROM queue_breaks b WHERE b.extension_id = qa.extension_id)`, queue, account).Scan(&n)
	if err != nil || n == 0 {
		return false, err
	}
	g, err := grantsOf(ctx, q, account)
	if err != nil {
		return false, err
	}
	return g.HasIn(PermAgent, dept), nil
}

// setOffer stores the offer: to account (0 for none) since at. Without
// a tx it changes only c. With waiting it writes only while the chat
// still waits unassigned, else it answers errOfferGone and changes
// nothing: an offer never lands on a chat someone took meanwhile.
func (s *Service) setOffer(ctx context.Context, tx *store.Tx, c *conversationRow, account int64, at *httpx.Time, mv *offerMove, waiting bool) error {
	same := (c.OfferedTo.Valid && c.OfferedTo.Int64 == account) || (!c.OfferedTo.Valid && account == 0)
	if same && (c.OfferedAt == nil) == (at == nil) && (at == nil || c.OfferedAt.Time.Equal(at.Time)) {
		return nil
	}
	var to, when any
	if account != 0 {
		to = account
	}
	if at != nil {
		when = store.TimeValue(at.Time)
	}
	if tx != nil {
		q := `UPDATE chat_conversations SET offered_to = ?, offered_at = ? WHERE id = ?`
		if waiting {
			q += ` AND state = 'waiting' AND assignee_id IS NULL`
		}
		res, err := tx.Exec(ctx, q, to, when, c.ID)
		if err != nil {
			return err
		}
		if n, err := res.RowsAffected(); err != nil {
			return err
		} else if n == 0 && waiting {
			return errOfferGone
		}
	}
	if c.OfferedTo.Valid && c.OfferedTo.Int64 != account && mv.from == 0 {
		mv.from = c.OfferedTo.Int64
	}
	if account != 0 {
		mv.to = account
	}
	mv.changed = true
	c.OfferedTo = sql.NullInt64{Int64: account, Valid: account != 0}
	c.OfferedAt = at
	return nil
}

// clearOffer drops a chat's offer when it is taken, handed on or closed.
func (s *Service) clearOffer(ctx context.Context, tx *store.Tx, c *conversationRow) error {
	s.keepTried(c.ID, nil)
	if !c.OfferedTo.Valid && c.OfferedAt == nil {
		return nil
	}
	var mv offerMove
	return s.setOffer(ctx, tx, c, 0, nil, &mv, false)
}

// offerEvents are the live events and the push of an offer that moved:
// the agent who lost it sees it go, the one who got it is told.
func offerEvents(c conversationRow, mv offerMove) (evs []event, push []int64) {
	if mv.from != 0 && mv.from != mv.to {
		evs = append(evs, conversationEventTo(c, []int64{mv.from}))
	}
	if mv.to != 0 && mv.to != mv.from {
		evs = append(evs, conversationEvent(c))
		push = []int64{mv.to}
	}
	return evs, push
}

// moveOffer looks at one chat's offer in its own transaction and tells
// whom it concerns. It reports whether the offer moved.
func (s *Service) moveOffer(ctx context.Context, id int64, mode offerMode) (bool, error) {
	var evs []event
	var push []int64
	var conv conversationRow
	err := s.o.DB.InTx(ctx, func(tx *store.Tx) error {
		c, err := getConversationRow(ctx, tx, id)
		if err != nil {
			return err
		}
		mv, err := s.offerIn(ctx, tx, &c, mode)
		if err != nil {
			return err
		}
		evs, push = offerEvents(c, mv)
		conv = c
		return nil
	})
	if errors.Is(err, ErrNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	s.publish(ctx, evs)
	s.notify(ctx, conv, push, nil)
	return len(evs) > 0, nil
}

// SweepOffers moves the offers that ran out, offers waiting chats of
// queues to agents who became free, and tells agents who became free of
// a ring-all queue's chats. It answers how many offers moved. A chat
// that fails is logged and the sweep goes on with the next.
func (s *Service) SweepOffers(ctx context.Context) (int, error) {
	rows, err := s.o.DB.Query(ctx, `SELECT id FROM chat_conversations WHERE kind = 'external' AND state = 'waiting'
		AND assignee_id IS NULL AND destination_kind = 'queue' ORDER BY id`)
	if err != nil {
		return 0, err
	}
	ids, err := scanIDs(rows)
	if err != nil {
		return 0, err
	}
	n := 0
	for _, id := range ids {
		moved, err := s.sweepOffer(ctx, id)
		if err != nil {
			if ctx.Err() != nil {
				return n, ctx.Err()
			}
			logging.Logf("chat", "ERROR: the offer of chat conversation %d: %v", id, err)
			continue
		}
		if moved {
			n++
		}
	}
	s.pruneOffers(ids)
	return n, nil
}

// sweepOffer is SweepOffers for one chat.
func (s *Service) sweepOffer(ctx context.Context, id int64) (bool, error) {
	c, err := getConversationRow(ctx, s.o.DB, id)
	if errors.Is(err, ErrNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	due, err := s.offerDue(ctx, c)
	if err != nil {
		return false, err
	}
	moved := false
	if due {
		if moved, err = s.moveOffer(ctx, id, offerSweep); err != nil {
			return false, err
		}
	}
	return moved, s.tellRingAll(ctx, id)
}

// tellRingAll tells the agents who may now take a ring-all chat they
// were not told of yet: an agent who came off a call, out of wrap-up or
// under the chat limit. The agents of a chat seen for the first time
// count as told.
func (s *Service) tellRingAll(ctx context.Context, id int64) error {
	c, err := getConversationRow(ctx, s.o.DB, id)
	if errors.Is(err, ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	if c.OfferedTo.Valid || c.State != StateWaiting || c.AssigneeID.Valid {
		return nil
	}
	qc, found, err := readQueueChat(ctx, s.o.DB, c.DestinationID)
	if err != nil || !found || !queues.ChatOffersAll(qc.Strategy) {
		return err
	}
	now, err := s.audience(ctx, s.o.DB, c)
	if err != nil {
		return err
	}
	s.mu.Lock()
	if s.told == nil {
		s.told = map[int64]map[int64]bool{}
	}
	seen, known := s.told[id]
	var fresh []int64
	next := map[int64]bool{}
	for _, a := range now {
		next[a] = true
		if known && !seen[a] {
			fresh = append(fresh, a)
		}
	}
	s.told[id] = next
	s.mu.Unlock()
	if len(fresh) == 0 {
		return nil
	}
	s.publish(ctx, []event{{typ: conversationEvent(c).typ, conv: c, accounts: fresh}})
	s.notify(ctx, c, fresh, nil)
	return nil
}

// triedOf answers a copy of the agents a chat was offered to in this
// round.
func (s *Service) triedOf(id int64) map[int64]bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := map[int64]bool{}
	for a := range s.tried[id] {
		out[a] = true
	}
	return out
}

func (s *Service) keepTried(id int64, tried map[int64]bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(tried) == 0 {
		delete(s.tried, id)
		return
	}
	if s.tried == nil {
		s.tried = map[int64]map[int64]bool{}
	}
	s.tried[id] = tried
}

// pruneOffers forgets the rounds of chats that no longer wait.
func (s *Service) pruneOffers(waiting []int64) {
	keep := map[int64]bool{}
	for _, id := range waiting {
		keep[id] = true
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for id := range s.tried {
		if !keep[id] {
			delete(s.tried, id)
		}
	}
	for id := range s.told {
		if !keep[id] {
			delete(s.told, id)
		}
	}
}

func (s *Service) nextRR(queue int64) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.rr[queue]
}

func (s *Service) setRR(queue int64, pos int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.rr == nil {
		s.rr = map[int64]int{}
	}
	s.rr[queue] = pos
}

// queueAudience is who a waiting chat of a queue reaches: the agent it is
// offered to, or with ring all every agent who may take it now; else
// nobody but the supervisors.
func (s *Service) queueAudience(ctx context.Context, q store.Querier, c conversationRow) ([]int64, error) {
	if c.OfferedTo.Valid {
		return []int64{c.OfferedTo.Int64}, nil
	}
	qc, found, err := readQueueChat(ctx, q, c.DestinationID)
	if err != nil || !found || !queues.ChatOffersAll(qc.Strategy) {
		return nil, err
	}
	agents, _, err := s.eligible(ctx, q, qc, c)
	if err != nil {
		return nil, err
	}
	out := make([]int64, 0, len(agents))
	for _, a := range agents {
		out = append(out, a.account)
	}
	return out, nil
}

// Decline hands a chat the queue offers the viewer on to the next agent
// at once. The viewer stays logged in to the queue.
func (s *Service) Decline(ctx context.Context, v Viewer, act auditlog.Actor, id int64) (Conversation, error) {
	var evs []event
	var push []int64
	var conv conversationRow
	stillSees := true
	err := s.o.DB.InTx(ctx, func(tx *store.Tx) error {
		c, a, err := readable(ctx, tx, v, id)
		if err != nil {
			return err
		}
		if c.Kind != KindExternal {
			return ErrNotExternal
		}
		if c.State == StateClosed {
			return ErrClosed
		}
		if !abilities(c, a).Decline {
			return ErrNotOffered
		}
		mv, err := s.offerIn(ctx, tx, &c, offerDecline)
		if err != nil {
			return err
		}
		if !mv.changed {
			// Taken or handed on meanwhile: nothing left to decline.
			return ErrNotOffered
		}
		evs, push = offerEvents(c, mv)
		conv = c
		after, err := accessOf(ctx, tx, v, c)
		if err != nil {
			return err
		}
		stillSees = after.Read
		return auditlog.Write(ctx, tx, act, auditlog.Entry{Action: "chat.conversation_declined", TargetType: "chat_conversation",
			TargetID: idText(c.ID), DepartmentID: c.DepartmentID.Int64})
	})
	if err != nil {
		return Conversation{}, err
	}
	s.publish(ctx, evs)
	s.notify(ctx, conv, push, nil)
	if !stillSees {
		// The agent no longer reads it: only its id, as a transfer answers.
		return s.stub(ctx, id, conv.State)
	}
	return s.Get(ctx, v, id)
}
