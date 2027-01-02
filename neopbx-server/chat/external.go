package chat

import (
	"context"
	"database/sql"
	"errors"
	"maps"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/chat/channel"
	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/logging"
	"github.com/neodeskapp/neopbx/neopbx-server/numbering"
	"github.com/neodeskapp/neopbx/neopbx-server/queues"
	"github.com/neodeskapp/neopbx/neopbx-server/security"
	"golang.org/x/text/width"
)

// MaxSMSRunes is the longest text an SMS conversation takes: ten parts.
const MaxSMSRunes = 1530

// ChannelSMS is the name of the SMS channel.
const ChannelSMS = "sms"

// The words that end and restart the messages to a contact. They are
// compared with the whole text, without case and space.
var (
	optOutWords = []string{"stop", "stopp", "abmelden", "abbestellen", "ende", "unsubscribe", "cancel", "end", "quit"}
	optInWords  = []string{"start", "anmelden", "unstop", "subscribe"}
)

func keyword(text string) string {
	return strings.ToLower(strings.Trim(strings.TrimSpace(text), ".!"))
}

// IsOptOut and IsOptIn report whether a text is a word that ends or
// restarts the messages.
func IsOptOut(text string) bool { return slices.Contains(optOutWords, keyword(text)) }
func IsOptIn(text string) bool  { return slices.Contains(optInWords, keyword(text)) }

// NormalizeAddress turns a sender as a provider writes it into E.164 when
// it is a number ("4930..." or "004930..." become "+4930..."); an
// alphanumeric sender stays as it is.
func NormalizeAddress(s string) string {
	s = strings.TrimSpace(s)
	digits := strings.TrimPrefix(s, "+")
	if digits == "" || strings.Trim(digits, "0123456789") != "" {
		return s
	}
	digits = strings.TrimPrefix(digits, "00")
	if strings.HasPrefix(digits, "0") {
		return s
	}
	return "+" + digits
}

func smsRecipient(raw string) string {
	return strings.Map(func(char rune) rune {
		if char > unicode.MaxASCII {
			if narrow := width.LookupRune(char).Narrow(); narrow != 0 {
				char = narrow
			}
		}
		switch {
		case char >= '0' && char <= '9':
			return char
		case unicode.IsDigit(char):
			first := char
			for unicode.IsDigit(first - 1) {
				first--
			}
			return '0' + (char-first)%10
		case unicode.IsSpace(char), unicode.In(char, unicode.Cc, unicode.Cf, unicode.Mn, unicode.Me, unicode.Other_Default_Ignorable_Code_Point),
			unicode.Is(unicode.Pd, char), strings.ContainsRune("./()[]−⁄∕", char):
			return -1
		}
		return char
	}, raw)
}

// contactNumbers are our SMS numbers a contact (ct) has conversations on,
// or, with no SMS conversation left, every SMS number of its department
// (as migration 0096 keeps such a contact's opt-out).
const contactNumbers = `SELECT c.channel_address FROM chat_conversations c WHERE c.contact_id = ct.id AND c.channel = 'sms'
	UNION SELECT d.number FROM chat_sms_numbers n JOIN dids d ON d.id = n.did_id WHERE n.department_id = ct.department_id
	AND NOT EXISTS (SELECT 1 FROM chat_conversations c2 WHERE c2.contact_id = ct.id AND c2.channel = 'sms')`

// A contact (ct) counts as opted out, since the earliest one, while an
// opt-out of its address holds on one of its numbers. A conversation
// shows the opt-out of its own number (contactIn).
const contactColumns = `ct.id, ct.department_id, ct.channel, ct.address, ct.name,
	(SELECT MIN(o.opted_out_at) FROM chat_sms_opt_outs o WHERE o.address = ct.address AND o.number IN (` + contactNumbers + `)),
	ct.created_at, ct.updated_at`

func scanContact(sc interface{ Scan(...any) error }) (Contact, error) {
	var c Contact
	var id, dept int64
	err := sc.Scan(&id, &dept, &c.Channel, &c.Address, &c.Name, &c.OptedOutAt, &c.CreatedAt, &c.UpdatedAt)
	c.ID, c.DepartmentID, c.OptedOut = idText(id), idText(dept), c.OptedOutAt != nil
	return c, err
}

func getContact(ctx context.Context, q store.Querier, id int64) (Contact, error) {
	c, err := scanContact(q.QueryRow(ctx, `SELECT `+contactColumns+` FROM chat_contacts ct WHERE ct.id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return c, ErrContactNotFound
	}
	return c, err
}

// contactFor finds or makes the contact of an address in a department.
func contactFor(ctx context.Context, tx *store.Tx, dept int64, channelName, address, name string, now time.Time) (int64, error) {
	var id int64
	err := tx.QueryRow(ctx, `SELECT id FROM chat_contacts WHERE channel = ? AND address = ? AND department_id = ?`, channelName, address, dept).Scan(&id)
	if err == nil {
		return id, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return 0, err
	}
	return tx.Insert(ctx, `INSERT INTO chat_contacts (department_id, channel, address, name, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?)`,
		dept, channelName, address, cut(strings.TrimSpace(name), 120), store.TimeValue(now), store.TimeValue(now))
}

// mayText answers whether our SMS number may text a person: nil, or
// ErrOptedOut while the person's STOP to that number holds (#2231). An
// opt-out belongs to the two numbers, not to a department's contact, so it
// holds in every department and after the number's destination changes.
// Every SMS that goes out asks it, by hand or automatic: an agent's answer
// and a new conversation, a call flow's text, the outbox before it hands a
// text to the provider, and any automatic text built later.
func mayText(ctx context.Context, q store.Querier, number, address string) error {
	at, err := optedOutAt(ctx, q, number, address)
	if err != nil {
		return err
	}
	if at != nil {
		return ErrOptedOut
	}
	return nil
}

// optedOutAt is when a person opted out of our number's texts, nil while
// they get them.
func optedOutAt(ctx context.Context, q store.Querier, number, address string) (*httpx.Time, error) {
	var at httpx.Time
	err := q.QueryRow(ctx, `SELECT opted_out_at FROM chat_sms_opt_outs WHERE number = ? AND address = ?`, number, address).Scan(&at)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &at, nil
}

// setOptOut starts (at set) or ends (at nil) a person's opt-out of our
// numbers' texts.
func setOptOut(ctx context.Context, tx *store.Tx, numbers []string, address string, at *time.Time) error {
	for _, number := range numbers {
		var err error
		if at != nil {
			_, err = tx.Exec(ctx, `INSERT INTO chat_sms_opt_outs (number, address, opted_out_at) VALUES (?, ?, ?) ON CONFLICT DO NOTHING`,
				number, address, store.TimeValue(*at))
		} else {
			_, err = tx.Exec(ctx, `DELETE FROM chat_sms_opt_outs WHERE number = ? AND address = ?`, number, address)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// contactIn is a conversation's contact with the opt-out of the
// conversation's number.
func contactIn(ctx context.Context, q store.Querier, c conversationRow) (Contact, error) {
	ct, err := getContact(ctx, q, c.ContactID.Int64)
	if err != nil || c.Channel != ChannelSMS {
		return ct, err
	}
	ct.OptedOutAt, err = optedOutAt(ctx, q, c.ChannelAddress, ct.Address)
	ct.OptedOut = ct.OptedOutAt != nil
	return ct, err
}

// checkOutbound refuses a message that cannot go out to the contact.
func (s *Service) checkOutbound(ctx context.Context, q store.Querier, c conversationRow, sender smsSender) error {
	ch, ok := s.o.Channels.Get(c.Channel)
	if !ok || !ch.Ready(ctx) {
		return ErrChannelOff
	}
	if !c.ContactID.Valid {
		return ErrNotReachable
	}
	ct, err := getContact(ctx, q, c.ContactID.Int64)
	if err != nil {
		return err
	}
	if c.Channel == ChannelSMS {
		if err := mayText(ctx, q, c.ChannelAddress, ct.Address); err != nil {
			return err
		}
	}
	if r, ok := ch.(channel.Reacher); ok && !r.Reachable(ctx, c.ID) {
		return ErrNotReachable
	}
	if c.Channel == ChannelSMS {
		// The number the conversation runs on must still take SMS: one an
		// admin turned off or removed sends nothing more.
		n, err := smsNumberOf(ctx, q, c.ChannelAddress)
		if errors.Is(err, ErrSMSNumberNotFound) || (err == nil && !n.Enabled) {
			return ErrChannelOff
		}
		if err != nil {
			return err
		}
		department := c.DepartmentID.Int64
		if sender.flowDepartment != 0 {
			department = handlingDepartment(ctx, q, n)
		}
		return checkTextNumber(ctx, q, sender, department, smsRecipient(ct.Address))
	}
	return nil
}

type smsSender struct {
	account, flowDepartment int64
}

func checkTextNumber(ctx context.Context, q store.Querier, sender smsSender, department int64, to string) error {
	plan, err := calling.Plan(ctx, q)
	if err != nil {
		return err
	}
	if _, emergency := plan.Emergency(to); emergency {
		return ErrSMSCallInstead
	}
	if !numbering.ValidE164(to) {
		return ErrNotReachable
	}
	if (sender.account == 0) == (sender.flowDepartment == 0) || department == 0 {
		return ErrSMSNotAllowed
	}
	if sender.account != 0 {
		ext, found, err := calling.ExtensionOfAccount(ctx, q, sender.account)
		if err != nil {
			return err
		}
		if found && (ext.OutboundCalls == calling.OutboundInternal || ext.OutboundCalls == calling.OutboundNational && !plan.Domestic(to)) {
			return ErrSMSNotAllowed
		}
	} else if sender.flowDepartment != department {
		if err := checkTextDepartment(ctx, q, sender.flowDepartment, to, plan); err != nil {
			return err
		}
	}
	return checkTextDepartment(ctx, q, department, to, plan)
}

func checkTextDepartment(ctx context.Context, q store.Querier, department int64, to string, plan *numbering.Plan) error {
	if !plan.Domestic(to) {
		limits, err := security.ServerLimits(ctx, q)
		if err != nil {
			return err
		}
		overrides, err := security.GetDepartmentLimits(ctx, q, department)
		if err != nil {
			return err
		}
		if !limits.Merge(overrides).CountryAllowed(plan, to) {
			return ErrSMSNotAllowed
		}
	}
	rows, err := q.Query(ctx, `SELECT pattern FROM blocked_numbers WHERE (department_id IS NULL OR department_id = ?)
		AND direction IN ('both', 'outbound')`, department)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var pattern string
		if err := rows.Scan(&pattern); err != nil {
			return err
		}
		if plan.MatchAnyForm(pattern, to) {
			return ErrSMSNotAllowed
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	rows.Close()
	list, _, err := calling.ListRefusedRanges(ctx, q, 100000, 0)
	if err != nil {
		return err
	}
	var ranges, allowed []string
	for _, r := range list {
		if r.Allowed {
			allowed = append(allowed, r.Prefix)
		} else {
			ranges = append(ranges, r.Prefix)
		}
	}
	if plan.Refuses(ranges, allowed, to) {
		return ErrSMSNotAllowed
	}
	return nil
}

// assign gives an external conversation to the viewer and writes the
// line that says so (code: taken or transferred_to).
func (s *Service) assign(ctx context.Context, tx *store.Tx, c *conversationRow, v Viewer, act auditlog.Actor, evs *[]event, code string) error {
	before, err := s.audience(ctx, tx, *c)
	if err != nil {
		return err
	}
	vars := map[string]string{"name": v.Name}
	if err := s.waitVars(ctx, tx, *c, vars); err != nil {
		return err
	}
	now := s.now()
	if _, err := tx.Exec(ctx, `UPDATE chat_conversations SET assignee_id = ?, state = 'active', updated_at = ? WHERE id = ?`,
		v.AccountID, store.TimeValue(now), c.ID); err != nil {
		return err
	}
	c.AssigneeID, c.State = sql.NullInt64{Int64: v.AccountID, Valid: true}, StateActive
	if err := s.clearOffer(ctx, tx, c); err != nil {
		return err
	}
	m, err := s.systemLine(ctx, tx, *c, code, vars)
	if err != nil {
		return err
	}
	c.LastMessageID = mustID(m.ID)
	// The other agents it was offered to lose it.
	var lost []int64
	for _, a := range before {
		if a != v.AccountID {
			lost = append(lost, a)
		}
	}
	*evs = append(*evs, conversationEvent(*c), messageEvent(*c, m), conversationEventTo(*c, lost))
	return auditlog.Write(ctx, tx, act, auditlog.Entry{Action: "chat.conversation_taken", TargetType: "chat_conversation",
		TargetID: idText(c.ID), DepartmentID: c.DepartmentID.Int64})
}

func mustID(s string) int64 {
	id, _ := parseID(s)
	return id
}

// Take gives a waiting or active external conversation to the viewer: an
// agent it is offered to, or a supervisor.
func (s *Service) Take(ctx context.Context, v Viewer, act auditlog.Actor, id int64) (Conversation, error) {
	var evs []event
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
		if a.Assignee {
			return nil
		}
		if !abilities(c, a).Take {
			return ErrForbidden
		}
		return s.assign(ctx, tx, &c, v, act, &evs, "taken")
	})
	if err != nil {
		return Conversation{}, err
	}
	s.publish(ctx, evs)
	return s.Get(ctx, v, id)
}

// TransferInput hands an external conversation on: to an account that
// may take conversations of its department, or to a destination where
// it waits again.
type TransferInput struct {
	AccountID   string               `json:"account_id"`
	Destination *calling.Destination `json:"destination"`
}

// Transfer hands an external conversation on (its assignee or a
// supervisor).
func (s *Service) Transfer(ctx context.Context, v Viewer, act auditlog.Actor, id int64, in TransferInput) (Conversation, error) {
	if (in.AccountID == "") == (in.Destination == nil) {
		return Conversation{}, ErrTransferTarget
	}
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
		if !abilities(c, a).Transfer {
			return ErrForbidden
		}
		before, err := s.audience(ctx, tx, c)
		if err != nil {
			return err
		}
		left := ""
		if c.DestinationKind == queues.Kind {
			left = c.DestinationID
		}
		now := s.now()
		dept := c.DepartmentID.Int64
		var code string
		vars := map[string]string{"name": v.Name}
		if err := s.waitVars(ctx, tx, c, vars); err != nil {
			return err
		}
		details := map[string]any{}
		if in.AccountID != "" {
			to, ok := parseID(in.AccountID)
			if !ok {
				return ErrTransferTarget
			}
			var status string
			if err := tx.QueryRow(ctx, `SELECT status FROM accounts WHERE id = ?`, to).Scan(&status); err != nil || status != "active" {
				return ErrTransferTarget
			}
			g, err := grantsOf(ctx, tx, to)
			if err != nil {
				return err
			}
			if !g.HasIn(PermAgent, dept) {
				return ErrTransferTarget
			}
			p, err := personOf(ctx, tx, to)
			if err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `UPDATE chat_conversations SET assignee_id = ?, state = 'active', updated_at = ? WHERE id = ?`,
				to, store.TimeValue(now), c.ID); err != nil {
				return err
			}
			c.AssigneeID, c.State = sql.NullInt64{Int64: to, Valid: true}, StateActive
			if err := s.clearOffer(ctx, tx, &c); err != nil {
				return err
			}
			code, vars["to"] = "transferred_to_person", p.Name
			details["account_id"] = idText(to)
		} else {
			d := *in.Destination
			if !slices.Contains(destinationKinds, d.Kind) {
				return ErrDestinationInvalid
			}
			if err := calling.CheckDestination(ctx, tx, &d, dept); err != nil {
				return ErrDestinationInvalid
			}
			// The conversation moves to the department that answers it.
			dd, err := calling.DestinationDepartment(ctx, tx, d)
			if err != nil {
				return ErrDestinationInvalid
			}
			if _, err := tx.Exec(ctx, `UPDATE chat_conversations SET assignee_id = NULL, state = 'waiting', destination_kind = ?,
				destination_id = ?, department_id = ?, updated_at = ? WHERE id = ?`, d.Kind, d.ID, dd, store.TimeValue(now), c.ID); err != nil {
				return err
			}
			c.AssigneeID, c.State, c.DestinationKind, c.DestinationID = sql.NullInt64{}, StateWaiting, d.Kind, d.ID
			c.DepartmentID = sql.NullInt64{Int64: dd, Valid: true}
			// A queue offers it anew by its strategy.
			if err := s.clearOffer(ctx, tx, &c); err != nil {
				return err
			}
			mv, err := s.offerIn(ctx, tx, &c, offerFresh)
			if err != nil {
				return err
			}
			if mv.to != 0 {
				push = []int64{mv.to}
			}
			code, vars["to"] = "transferred_to_destination", destinationName(ctx, tx, d.Kind, d.ID)
			details["destination_kind"], details["destination_id"] = d.Kind, d.ID
		}
		m, err := s.systemLine(ctx, tx, c, code, vars)
		if err != nil {
			return err
		}
		c.LastMessageID = mustID(m.ID)
		moved := conversationEvent(c)
		moved.leftQueue = left
		evs = append(evs, moved, messageEvent(c, m), conversationEventTo(c, before))
		after, err := accessOf(ctx, tx, v, c)
		if err != nil {
			return err
		}
		stillSees = after.Read
		conv = c
		return auditlog.Write(ctx, tx, act, auditlog.Entry{Action: "chat.conversation_transferred", TargetType: "chat_conversation",
			TargetID: idText(c.ID), DepartmentID: dept, Details: details})
	})
	if err != nil {
		return Conversation{}, err
	}
	s.publish(ctx, evs)
	s.notify(ctx, conv, push, nil)
	if !stillSees {
		return s.stub(ctx, id, StateActive)
	}
	return s.Get(ctx, v, id)
}

// stub is the answer about a conversation the viewer no longer reads
// after handing it on: its id, kind, state and times, nothing else.
func (s *Service) stub(ctx context.Context, id int64, state string) (Conversation, error) {
	cv := Conversation{ID: idText(id), Kind: KindExternal, State: state}
	err := s.o.DB.QueryRow(ctx, `SELECT created_at, updated_at FROM chat_conversations WHERE id = ?`, id).Scan(&cv.CreatedAt, &cv.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return Conversation{}, ErrNotFound
	}
	return cv, err
}

// Close marks an external conversation dealt with: it leaves the open
// lists and stays readable for its assignee and the supervisors.
func (s *Service) Close(ctx context.Context, v Viewer, act auditlog.Actor, id int64) (Conversation, error) {
	var evs []event
	var closedNow conversationRow
	err := s.o.DB.InTx(ctx, func(tx *store.Tx) error {
		c, a, err := readable(ctx, tx, v, id)
		if err != nil {
			return err
		}
		if c.Kind != KindExternal {
			return ErrNotExternal
		}
		if c.State == StateClosed {
			return nil
		}
		if !abilities(c, a).Close {
			return ErrForbidden
		}
		before, err := s.audience(ctx, tx, c)
		if err != nil {
			return err
		}
		if err := s.closeRow(ctx, tx, &c, v.AccountID, "closed", map[string]string{"name": v.Name}, &evs); err != nil {
			return err
		}
		evs = append(evs, conversationEventTo(c, before))
		closedNow = c
		return auditlog.Write(ctx, tx, act, auditlog.Entry{Action: "chat.conversation_closed", TargetType: "chat_conversation",
			TargetID: idText(c.ID), DepartmentID: c.DepartmentID.Int64})
	})
	if err != nil {
		return Conversation{}, err
	}
	s.publish(ctx, evs)
	s.channelClosed(ctx, closedNow)
	return s.Get(ctx, v, id)
}

func (s *Service) closeRow(ctx context.Context, tx *store.Tx, c *conversationRow, by int64, code string, vars map[string]string, evs *[]event) error {
	if err := s.waitVars(ctx, tx, *c, vars); err != nil {
		return err
	}
	now := s.now()
	var closer any
	if by != 0 {
		closer = by
	}
	if _, err := tx.Exec(ctx, `UPDATE chat_conversations SET state = 'closed', closed_at = ?, closed_by = ?, updated_at = ? WHERE id = ?`,
		store.TimeValue(now), closer, store.TimeValue(now), c.ID); err != nil {
		return err
	}
	c.State = StateClosed
	if err := s.clearOffer(ctx, tx, c); err != nil {
		return err
	}
	m, err := s.systemLine(ctx, tx, *c, code, vars)
	if err != nil {
		return err
	}
	c.LastMessageID = mustID(m.ID)
	*evs = append(*evs, conversationEvent(*c), messageEvent(*c, m))
	return nil
}

// Reopen opens a closed external conversation again: with its assignee
// when it had one, else waiting for its destination.
func (s *Service) Reopen(ctx context.Context, v Viewer, act auditlog.Actor, id int64) (Conversation, error) {
	var evs []event
	var push []int64
	var conv conversationRow
	err := s.o.DB.InTx(ctx, func(tx *store.Tx) error {
		c, a, err := readable(ctx, tx, v, id)
		if err != nil {
			return err
		}
		if c.Kind != KindExternal {
			return ErrNotExternal
		}
		if c.State != StateClosed {
			return ErrNotClosed
		}
		if !abilities(c, a).Reopen {
			return ErrForbidden
		}
		state := StateWaiting
		if c.AssigneeID.Valid {
			state = StateActive
		}
		if push, err = s.reopenRow(ctx, tx, &c, state, "reopened", map[string]string{"name": v.Name}, &evs); err != nil {
			return err
		}
		conv = c
		return auditlog.Write(ctx, tx, act, auditlog.Entry{Action: "chat.conversation_reopened", TargetType: "chat_conversation",
			TargetID: idText(c.ID), DepartmentID: c.DepartmentID.Int64})
	})
	if err != nil {
		return Conversation{}, err
	}
	s.publish(ctx, evs)
	s.notify(ctx, conv, push, nil)
	return s.Get(ctx, v, id)
}

// reopenRow opens a closed conversation again. It answers whom to push:
// the agent a queue offers the chat to anew, as for a new chat.
func (s *Service) reopenRow(ctx context.Context, tx *store.Tx, c *conversationRow, state, code string, vars map[string]string, evs *[]event) ([]int64, error) {
	if _, err := tx.Exec(ctx, `UPDATE chat_conversations SET state = ?, closed_at = NULL, closed_by = NULL, updated_at = ? WHERE id = ?`,
		state, store.TimeValue(s.now()), c.ID); err != nil {
		return nil, err
	}
	c.State = state
	// A chat that waits for a queue again is offered anew.
	mv, err := s.offerIn(ctx, tx, c, offerFresh)
	if err != nil {
		return nil, err
	}
	var push []int64
	if mv.to != 0 {
		push = []int64{mv.to}
	}
	m, err := s.systemLine(ctx, tx, *c, code, vars)
	if err != nil {
		return nil, err
	}
	c.LastMessageID = mustID(m.ID)
	*evs = append(*evs, conversationEvent(*c), messageEvent(*c, m))
	return push, nil
}

// smsNumber is an SMS number with its DID.
type smsNumber struct {
	ID              int64
	DIDID           int64
	Number          string
	DepartmentID    int64
	DestinationKind string
	DestinationID   string
	Enabled         bool
	// ScheduleID names the office hours the number follows, "" for none;
	// ClosedKind and ClosedID are where a new conversation waits while
	// they are not open, "" for the destination.
	ScheduleID           string
	ClosedKind, ClosedID string
	// ClosedReply is the auto reply sent while the office hours are not
	// open (autoReply), "" for none.
	ClosedReply string
}

// closed is the closed destination, nil for none.
func (n smsNumber) closed() *calling.Destination {
	if n.ClosedKind == "" {
		return nil
	}
	return &calling.Destination{Kind: n.ClosedKind, ID: n.ClosedID}
}

// routed is the number as a new conversation on it starts now: while its
// office hours are not open (closed, a break or a holiday, also by an
// override) with the closed destination as its destination, else as it
// is. A schedule that cannot be read counts as open, as the live chat
// widget's does, so a broken schedule never sends the messages away.
func (s *Service) routed(ctx context.Context, n smsNumber) smsNumber {
	if n.ScheduleID == "" || n.ClosedKind == "" || s.o.Hours == nil {
		return n
	}
	state, err := s.o.Hours(ctx, n.ScheduleID, s.now())
	if err != nil {
		logging.Logf("chat", "the office hours %s of the SMS number %s could not be read, so they count as open: %v", n.ScheduleID, n.Number, err)
		return n
	}
	if state == engine.HoursOpen {
		return n
	}
	n.DestinationKind, n.DestinationID = n.ClosedKind, n.ClosedID
	return n
}

func smsDestination(ctx context.Context, query store.Querier, raw string) (string, error) {
	plan, err := calling.Plan(ctx, query)
	if err != nil {
		return "", err
	}
	recipient := smsRecipient(raw)
	if _, emergency := plan.Emergency(recipient); emergency {
		return "", ErrSMSCallInstead
	}
	settings, err := calling.GetEmergency(ctx, query)
	if err != nil {
		return "", err
	}
	to, err := plan.Dialled(recipient, settings.AreaCode)
	if err != nil {
		return "", ErrNumberInvalid
	}
	return to, nil
}

func (s *Service) createExternal(ctx context.Context, v Viewer, act auditlog.Actor, in CreateInput) (Conversation, error) {
	if in.Channel != "" && in.Channel != ChannelSMS {
		return Conversation{}, ErrKindInvalid
	}
	nid, ok := parseID(in.NumberID)
	if !ok {
		return Conversation{}, ErrSMSNumberNotFound
	}
	to, err := smsDestination(ctx, s.o.DB, in.To)
	if err != nil {
		return Conversation{}, err
	}
	body, err := checkBody(in.Body, MaxSMSRunes)
	if err != nil {
		return Conversation{}, err
	}
	var id int64
	var evs []event
	var hooks []hookEvent
	err = s.o.DB.InTx(ctx, func(tx *store.Tx) error {
		n, err := getSMSNumber(ctx, tx, nid)
		if err != nil {
			return err
		}
		dept := handlingDepartment(ctx, tx, n)
		if !v.Grants.HasIn(PermAgent, n.DepartmentID) && !v.Grants.HasIn(PermAgent, dept) {
			return ErrSMSNumberNotFound
		}
		if !n.Enabled {
			return ErrChannelOff
		}
		if !v.Grants.HasIn(PermAgent, dept) {
			dept = n.DepartmentID
		}
		if err := checkTextNumber(ctx, tx, smsSender{account: v.AccountID}, dept, to); err != nil {
			return err
		}
		if err := mayText(ctx, tx, n.Number, to); err != nil {
			return err
		}
		now := s.now()
		contact, err := contactFor(ctx, tx, dept, ChannelSMS, to, "", now)
		if err != nil {
			return err
		}
		err = tx.QueryRow(ctx, `SELECT id FROM chat_conversations WHERE kind = 'external' AND contact_id = ? AND channel_address = ?
			AND state <> 'closed' ORDER BY id DESC LIMIT 1`, contact, n.Number).Scan(&id)
		if err == nil {
			return nil
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		if id, err = tx.Insert(ctx, `INSERT INTO chat_conversations (kind, department_id, created_by, channel, channel_address, contact_id,
			state, assignee_id, destination_kind, destination_id, created_at, updated_at)
			VALUES ('external', ?, ?, 'sms', ?, ?, 'active', ?, ?, ?, ?, ?)`, dept, v.AccountID, n.Number, contact, v.AccountID,
			n.DestinationKind, n.DestinationID, store.TimeValue(now), store.TimeValue(now)); err != nil {
			return err
		}
		c, err := getConversationRow(ctx, tx, id)
		if err != nil {
			return err
		}
		if body != "" {
			// A message that cannot go out leaves no empty conversation
			if err := s.checkOutbound(ctx, tx, c, smsSender{account: v.AccountID}); err != nil {
				return err
			}
		}
		evs = append(evs, conversationEvent(c))
		hooks = externalHooks(c, true, 0, SenderAccount, "", now)
		return auditlog.Write(ctx, tx, act, auditlog.Entry{Action: "chat.conversation_created", TargetType: "chat_conversation",
			TargetID: idText(id), DepartmentID: dept, Details: map[string]any{"kind": KindExternal, "channel": ChannelSMS}})
	})
	if err != nil {
		return Conversation{}, err
	}
	s.publish(ctx, evs)
	s.emitHooks(ctx, hooks)
	if body != "" {
		if _, err := s.Send(ctx, v, act, id, SendInput{Body: body}); err != nil {
			return Conversation{}, err
		}
	}
	return s.Get(ctx, v, id)
}

// Receive takes a message that came in through a channel: it finds the
// number it was sent to and its destination, the contact, and the open
// conversation with that contact, or opens one. A message to a number
// without SMS routing is dropped with a log line, and one whose provider
// id the number already received (a webhook the provider sent again) is
// skipped.
func (s *Service) Receive(ctx context.Context, in channel.Inbound) error {
	to := NormalizeAddress(in.To)
	from := NormalizeAddress(in.From.Address)
	if from == "" {
		return nil
	}
	n, err := smsNumberOf(ctx, s.o.DB, to)
	if errors.Is(err, ErrSMSNumberNotFound) || (err == nil && !n.Enabled) {
		logging.Logf("chat", "an SMS to %s, a number without SMS, was dropped", to)
		return nil
	}
	if err != nil {
		return err
	}
	text := strings.TrimSpace(in.Text)
	if runes(text) > MaxSMSRunes*2 {
		text = cut(text, MaxSMSRunes*2)
	}
	var evs []event
	var hooks []hookEvent
	var notify []int64
	var conv conversationRow
	replied := false
	providerID := cut(in.ProviderID, 120)
	err = s.o.DB.InTx(ctx, func(tx *store.Tx) error {
		if providerID != "" {
			var one int
			err := tx.QueryRow(ctx, `SELECT 1 FROM chat_messages m JOIN chat_conversations c ON c.id = m.conversation_id
				WHERE m.provider_id = ? AND m.direction = 'in' AND c.channel = 'sms' AND c.channel_address = ? LIMIT 1`,
				providerID, n.Number).Scan(&one)
			if err == nil {
				return errAlreadyReceived
			}
			if !errors.Is(err, sql.ErrNoRows) {
				return err
			}
		}
		now := s.now()
		// The person's open conversation on the number takes the message
		// wherever it waits: one that started outside the office hours
		// stays with the closed destination when they open (#517).
		depts := []int64{handlingDepartment(ctx, tx, n)}
		if closed := n.closed(); closed != nil {
			depts = append(depts, handlingDepartment(ctx, tx, smsNumber{DepartmentID: n.DepartmentID, DestinationKind: closed.Kind, DestinationID: closed.ID}))
		}
		var id, contact int64
		err := tx.QueryRow(ctx, `SELECT c.id, c.contact_id FROM chat_conversations c JOIN chat_contacts ct ON ct.id = c.contact_id
			WHERE c.kind = 'external' AND c.channel_address = ? AND c.state <> 'closed' AND ct.channel = ? AND ct.address = ?
			AND ct.department_id IN (?, ?) ORDER BY c.id DESC LIMIT 1`, n.Number, ChannelSMS, from, depts[0], depts[len(depts)-1]).Scan(&id, &contact)
		started := errors.Is(err, sql.ErrNoRows)
		if started {
			// A new conversation waits where the number sends it now.
			r := s.routed(ctx, n)
			dept := handlingDepartment(ctx, tx, r)
			if contact, err = contactFor(ctx, tx, dept, ChannelSMS, from, in.From.Name, now); err != nil {
				return err
			}
			state, assignee := StateWaiting, any(nil)
			// A number that goes to one person's extension gives them the
			// conversation at once.
			if r.DestinationKind == calling.KindExtension {
				if acc, ok := s.extensionAgent(ctx, tx, r.DestinationID, dept); ok {
					state, assignee = StateActive, acc
				}
			}
			id, err = tx.Insert(ctx, `INSERT INTO chat_conversations (kind, department_id, channel, channel_address, contact_id, state,
				assignee_id, destination_kind, destination_id, created_at, updated_at) VALUES ('external', ?, 'sms', ?, ?, ?, ?, ?, ?, ?, ?)`,
				dept, n.Number, contact, state, assignee, r.DestinationKind, r.DestinationID, store.TimeValue(now), store.TimeValue(now))
		}
		if err != nil {
			return err
		}
		c, err := getConversationRow(ctx, tx, id)
		if err != nil {
			return err
		}
		// A queue offers a new chat by its strategy (offers.go).
		if _, err := s.offerIn(ctx, tx, &c, offerFresh); err != nil {
			return err
		}
		ct, err := contactIn(ctx, tx, c)
		if err != nil {
			return err
		}
		dept, _ := parseID(ct.DepartmentID)
		name := ct.Name
		if name == "" {
			name = ct.Address
		}
		mid, err := tx.Insert(ctx, `INSERT INTO chat_messages (conversation_id, author_kind, author_name, body, direction, provider_id, created_at)
			VALUES (?, 'contact', ?, ?, 'in', ?, ?)`, c.ID, name, text, providerID, store.TimeValue(now))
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
		evs = append(evs, conversationEvent(c), messageEvent(c, m))
		hooks = externalHooks(c, started, mid, SenderContact, from, now)
		switch {
		case IsOptOut(text) && !ct.OptedOut:
			if err := setOptOut(ctx, tx, []string{n.Number}, ct.Address, &now); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `UPDATE chat_contacts SET updated_at = ? WHERE id = ?`, store.TimeValue(now), contact); err != nil {
				return err
			}
			l, err := s.systemLine(ctx, tx, c, "contact_opted_out", map[string]string{"name": name})
			if err != nil {
				return err
			}
			evs = append(evs, messageEvent(c, l))
			if err := auditlog.Write(ctx, tx, auditlog.Actor{Via: "system"}, auditlog.Entry{Action: "chat.contact_opted_out", TargetType: "chat_contact",
				TargetID: idText(contact), DepartmentID: dept, Details: map[string]any{"channel": ChannelSMS, "number": n.Number}}); err != nil {
				return err
			}
		case IsOptIn(text) && ct.OptedOut:
			if err := setOptOut(ctx, tx, []string{n.Number}, ct.Address, nil); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `UPDATE chat_contacts SET updated_at = ? WHERE id = ?`, store.TimeValue(now), contact); err != nil {
				return err
			}
			l, err := s.systemLine(ctx, tx, c, "contact_opted_in", map[string]string{"name": name})
			if err != nil {
				return err
			}
			evs = append(evs, messageEvent(c, l))
			if err := auditlog.Write(ctx, tx, auditlog.Actor{Via: "system"}, auditlog.Entry{Action: "chat.contact_opted_in", TargetType: "chat_contact",
				TargetID: idText(contact), DepartmentID: dept, Details: map[string]any{"channel": ChannelSMS, "number": n.Number}}); err != nil {
				return err
			}
		}
		if notify, err = s.audience(ctx, tx, c); err != nil {
			return err
		}
		reply, err := s.autoReply(ctx, tx, n, &c, from, text, now)
		if err != nil {
			return err
		}
		if reply != nil {
			evs = append(evs, conversationEvent(c), messageEvent(c, *reply))
			replied = true
		}
		conv = c
		return nil
	})
	if errors.Is(err, errAlreadyReceived) {
		logging.Logf("chat", "an SMS to %s that was already received came again and was skipped", to)
		return nil
	}
	if err != nil {
		return err
	}
	s.publish(ctx, evs)
	s.emitHooks(ctx, hooks)
	s.notify(ctx, conv, notify, nil)
	if replied {
		s.Wake()
	}
	return nil
}

// MinNumberDigits is how many digits a number at least has that the auto
// reply answers: the shortest E.164 numbers in use have seven, short codes
// three to six.
const MinNumberDigits = 7

// AutoRepliesPerHour is how many auto replies one SMS number sends in an
// hour at most, to however many senders: each costs like any SMS.
const AutoRepliesPerHour = 60

// answerable reports whether a sender as Receive has it is a person's
// number the auto reply may answer: E.164 with at least MinNumberDigits
// digits. An alphanumeric sender ("Fernhill") and a short code
// ("+33333", which NormalizeAddress makes of "33333") are not.
func answerable(address string) bool {
	return numbering.ValidE164(address) && len(address)-1 >= MinNumberDigits
}

// logCapped says once an hour per SMS number that its auto replies are
// held back.
func (s *Service) logCapped(number string, now time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.capLogged == nil {
		s.capLogged = map[string]time.Time{}
	}
	if at, ok := s.capLogged[number]; ok && now.Sub(at) < time.Hour {
		return
	}
	s.capLogged[number] = now
	logging.Logf("chat", "the SMS number %s sent %d auto replies in the last hour, so it holds further ones back", number, AutoRepliesPerHour)
}

// autoReply queues an SMS number's auto reply (#517) to a message that came
// in while the number's office hours are not open (closed, a break, a
// holiday, also by an override: the state routed asks for), and answers
// it, nil for none. A person gets one per closed stretch: the time of the
// last one is stored per our number and theirs (chat_sms_auto_replies),
// and another goes out only once the hours were open at some minute since
// (Options.OpenBetween), so a restart changes nothing. None goes to an
// alphanumeric sender or a short code (answerable), one of our own SMS
// numbers, or a person who opted out, and a STOP or START never gets one.
// Delivery reports never come here: the providers hand them over as a
// Status. Neither provider marks an incoming SMS as an auto reply, and an
// SMS carries no header that would, so there is no test for one; the one
// reply per closed stretch keeps two auto replies from talking on.
//
// The reply is a message of the conversation as a call flow's text is:
// written by the system with the office hours' name as its author, queued
// for the outbox, which asks mayText again before it sends. It is no
// agent's answer, so the conversation keeps waiting, also for the
// supervisor notice (stretchStart counts messages of accounts only). A
// reply the rules for texts refuse (checkOutbound: the opt-out, a
// switched-off number or channel, a refused country or number) is left
// out with a log line. A number sends at most AutoRepliesPerHour of them in
// an hour, to however many senders.
func (s *Service) autoReply(ctx context.Context, tx *store.Tx, n smsNumber, c *conversationRow, from, text string, now time.Time) (*Message, error) {
	if n.ClosedReply == "" || n.ScheduleID == "" || s.o.Hours == nil || s.o.OpenBetween == nil ||
		IsOptOut(text) || IsOptIn(text) || !answerable(from) {
		return nil, nil
	}
	if _, err := smsNumberOf(ctx, tx, from); err == nil {
		return nil, nil
	} else if !errors.Is(err, ErrSMSNumberNotFound) {
		return nil, err
	}
	state, err := s.o.Hours(ctx, n.ScheduleID, now)
	if err != nil {
		logging.Logf("chat", "the office hours %s of the SMS number %s could not be read, so no auto reply went out: %v", n.ScheduleID, n.Number, err)
		return nil, nil
	}
	if state == engine.HoursOpen {
		return nil, nil
	}
	if err := s.checkOutbound(ctx, tx, *c, smsSender{flowDepartment: n.DepartmentID}); err != nil {
		if p, refused := AsProblem(err); refused {
			if p != ErrOptedOut {
				logging.Logf("chat", "the auto reply of %s to %s was not sent: %s", n.Number, numbering.Mask(from), p.Code)
			}
			return nil, nil
		}
		return nil, err
	}
	var sent int
	if err := tx.QueryRow(ctx, `SELECT COUNT(*) FROM chat_sms_auto_replies WHERE number = ? AND replied_at > ?`,
		n.Number, store.TimeValue(now.Add(-time.Hour))).Scan(&sent); err != nil {
		return nil, err
	}
	if sent >= AutoRepliesPerHour {
		s.logCapped(n.Number, now)
		return nil, nil
	}
	var last httpx.Time
	var res sql.Result
	err = tx.QueryRow(ctx, `SELECT replied_at FROM chat_sms_auto_replies WHERE number = ? AND address = ?`, n.Number, from).Scan(&last)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		res, err = tx.Exec(ctx, `INSERT INTO chat_sms_auto_replies (number, address, replied_at) VALUES (?, ?, ?) ON CONFLICT DO NOTHING`,
			n.Number, from, store.TimeValue(now))
	case err != nil:
		return nil, err
	default:
		open, err := s.o.OpenBetween(ctx, n.ScheduleID, last.Time, now)
		if err != nil {
			logging.Logf("chat", "the office hours %s of the SMS number %s could not be read, so no auto reply went out: %v", n.ScheduleID, n.Number, err)
			return nil, nil
		}
		if !open {
			return nil, nil
		}
		// Only where the mark is still the one read: a second server that
		// took the message's twin meanwhile sends that one's reply.
		res, err = tx.Exec(ctx, `UPDATE chat_sms_auto_replies SET replied_at = ? WHERE number = ? AND address = ? AND replied_at = ?`,
			store.TimeValue(now), n.Number, from, store.TimeValue(last.Time))
	}
	if err != nil {
		return nil, err
	}
	if marked, _ := res.RowsAffected(); marked != 1 {
		return nil, nil
	}
	var author string
	if id, ok := parseID(n.ScheduleID); ok {
		if err := tx.QueryRow(ctx, `SELECT name FROM schedules WHERE id = ?`, id).Scan(&author); err != nil && !errors.Is(err, sql.ErrNoRows) {
			return nil, err
		}
	}
	author = cut(author, 120)
	mid, err := tx.Insert(ctx, `INSERT INTO chat_messages (conversation_id, author_kind, author_name, body, direction, delivery, created_at, flow_department_id)
		VALUES (?, 'system', ?, ?, 'out', 'queued', ?, ?)`, c.ID, author, n.ClosedReply, store.TimeValue(now), n.DepartmentID)
	if err != nil {
		return nil, err
	}
	if err := touch(ctx, tx, c, mid, now); err != nil {
		return nil, err
	}
	m, err := s.loadMessage(ctx, tx, mid)
	if err != nil {
		return nil, err
	}
	err = auditlog.Write(ctx, tx, auditlog.Actor{Via: auditlog.ViaSystem, Name: author}, auditlog.Entry{Action: "chat.message_sent",
		TargetType: "chat_message", TargetID: m.ID, DepartmentID: c.DepartmentID.Int64,
		Details: map[string]any{"conversation_id": idText(c.ID), "kind": KindExternal, "files": 0, "auto_reply": true}})
	return &m, err
}

// errAlreadyReceived ends Receive's transaction for a message whose
// provider id is stored already.
var errAlreadyReceived = errors.New("chat: the message was received already")

// extensionAgent is the account of an extension when it may take
// conversations of the department.
func (s *Service) extensionAgent(ctx context.Context, q store.Querier, extensionID string, dept int64) (int64, bool) {
	xid, ok := parseID(extensionID)
	if !ok {
		return 0, false
	}
	var account sql.NullInt64
	if err := q.QueryRow(ctx, `SELECT x.account_id FROM extensions x JOIN accounts a ON a.id = x.account_id
		WHERE x.id = ? AND x.enabled = 1 AND a.status = 'active'`, xid).Scan(&account); err != nil || !account.Valid {
		return 0, false
	}
	g, err := grantsOf(ctx, q, account.Int64)
	if err != nil || !g.HasIn(PermAgent, dept) {
		return 0, false
	}
	return account.Int64, true
}

// Status takes a change of a sent message's delivery.
func (s *Service) Status(ctx context.Context, st channel.Status) error {
	if st.ProviderID == "" {
		return nil
	}
	state := string(st.State)
	switch st.State {
	case channel.Sent, channel.Delivered, channel.Failed:
	default:
		return nil
	}
	var evs []event
	err := s.o.DB.InTx(ctx, func(tx *store.Tx) error {
		rows, err := tx.Query(ctx, `SELECT m.id, m.conversation_id FROM chat_messages m JOIN chat_conversations c ON c.id = m.conversation_id
			WHERE m.provider_id = ? AND m.direction = 'out' AND c.channel = ?`, st.ProviderID, st.Channel)
		if err != nil {
			return err
		}
		type hit struct{ id, conv int64 }
		var hits []hit
		for rows.Next() {
			var h hit
			if err := rows.Scan(&h.id, &h.conv); err != nil {
				rows.Close()
				return err
			}
			hits = append(hits, h)
		}
		rows.Close()
		for _, h := range hits {
			// Reports may come late and out of order: a delivered message stays
			// delivered, and a failed one is not sent again by a late "sent".
			res, err := tx.Exec(ctx, `UPDATE chat_messages SET delivery = ?, delivery_error = ? WHERE id = ? AND delivery <> 'delivered'
				AND NOT (delivery = 'failed' AND ? = 'sent')`, state, cut(st.Reason, 200), h.id, state)
			if err != nil {
				return err
			}
			if n, err := res.RowsAffected(); err != nil {
				return err
			} else if n == 0 {
				continue
			}
			c, err := getConversationRow(ctx, tx, h.conv)
			if err != nil {
				return err
			}
			m, err := s.loadMessage(ctx, tx, h.id)
			if err != nil {
				return err
			}
			evs = append(evs, messageEvent(c, m))
		}
		return nil
	})
	if err != nil {
		return err
	}
	s.publish(ctx, evs)
	return nil
}

// MaxAttempts is how often the outbox tries to hand a message to its
// channel before it marks it failed.
const MaxAttempts = 5

// stopGrace is how long the server waits, once it stops, for the provider's
// answer to the message that is on its way.
const stopGrace = 5 * time.Second

// RunOutbox sends the queued messages of external conversations through
// their channels until ctx ends: at once after Wake, and every interval.
func (s *Service) RunOutbox(ctx context.Context, interval time.Duration) {
	t := time.NewTicker(interval)
	defer t.Stop()
	started := false
	for {
		var err error
		if !started {
			err = s.giveUpHalfSent(ctx)
			started = err == nil
		}
		if err == nil {
			_, err = s.SendQueued(ctx)
		}
		if err != nil && ctx.Err() == nil {
			logging.Logf("chat", "ERROR: the outbox: %v", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-s.wake:
		case <-t.C:
		}
	}
}

// giveUpHalfSent ends the messages the server was handing over when it last
// stopped. Whether they went out is not known, so they are not sent again.
func (s *Service) giveUpHalfSent(ctx context.Context) error {
	res, err := s.o.DB.Exec(ctx, `UPDATE chat_messages SET delivery = ?, delivery_error = ? WHERE delivery = ?`,
		DeliveryFailed, DeliveryUnknown, deliverySending)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err == nil && n > 0 {
		logging.Logf("chat", "WARN: the server stopped while %d messages were going out: whether they did is not known", n)
	}
	return nil
}

// SendQueued hands every queued message to its channel once and answers
// how many went out. A message that has to wait holds the later ones of its
// conversation, so they arrive in order.
func (s *Service) SendQueued(ctx context.Context) (int, error) {
	if err := s.saveOutcomes(); err != nil {
		return 0, err
	}
	rows, err := s.o.DB.Query(ctx, `SELECT id, conversation_id, delivery FROM chat_messages
		WHERE direction = 'out' AND (delivery = ? AND deleted_at IS NULL OR delivery = ?) ORDER BY id LIMIT 1000`, DeliveryQueued, deliverySending)
	if err != nil {
		return 0, err
	}
	type waiting struct {
		id, conv int64
		delivery string
	}
	var list []waiting
	for rows.Next() {
		var w waiting
		if err := rows.Scan(&w.id, &w.conv, &w.delivery); err != nil {
			rows.Close()
			return 0, err
		}
		list = append(list, w)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return 0, err
	}
	sent := 0
	held := map[int64]bool{}
	for _, w := range list {
		if held[w.conv] {
			continue
		}
		if ctx.Err() != nil {
			return sent, ctx.Err()
		}
		if w.delivery == deliverySending {
			held[w.conv] = true
			continue
		}
		o, err := s.handOver(ctx, w.id)
		if o.delivery == DeliverySent {
			sent++
		}
		if err != nil {
			return sent, err
		}
		held[w.conv] = o.delivery == DeliveryQueued
	}
	return sent, nil
}

// outcome is what became of a message the outbox took up; delivery is empty
// for one that was deleted meanwhile.
type outcome struct {
	delivery, reason, providerID string
	// tried says that a try counts which the claim has not counted
	tried bool
}

// outboxJob is a queued message as it is right now.
type outboxJob struct {
	id, conv, account, department    int64
	flowDepartment, flowID           int64
	body, author, ch, from, to, name string
	attempts                         int
}

// handOver gives one queued message to its channel. It is read, checked and
// claimed anew here, not with the list: whoever wrote it may change or
// delete it until the claim.
func (s *Service) handOver(ctx context.Context, id int64) (outcome, error) {
	for {
		var j outboxJob
		err := s.o.DB.QueryRow(ctx, `SELECT m.id, m.body, m.author_name, m.attempts, c.id, c.channel, c.channel_address, COALESCE(ct.address, ''), COALESCE(ct.name, ''),
			COALESCE(m.author_id, 0), COALESCE(c.department_id, 0), COALESCE(m.flow_department_id, 0), COALESCE(m.flow_id, 0)
			FROM chat_messages m JOIN chat_conversations c ON c.id = m.conversation_id LEFT JOIN chat_contacts ct ON ct.id = c.contact_id
			WHERE m.id = ? AND m.delivery = 'queued' AND m.deleted_at IS NULL`, id).
			Scan(&j.id, &j.body, &j.author, &j.attempts, &j.conv, &j.ch, &j.from, &j.to, &j.name, &j.account, &j.department, &j.flowDepartment, &j.flowID)
		if errors.Is(err, sql.ErrNoRows) {
			return outcome{}, nil
		}
		if err != nil {
			return outcome{}, err
		}
		ch, refused, err := s.mayGoOut(ctx, &j)
		if err != nil {
			return outcome{}, err
		}
		if refused != "" {
			o := outcome{delivery: DeliveryFailed, reason: refused, tried: true}
			return o, s.saveOutcome(id, o)
		}
		res, err := s.o.DB.Exec(ctx, `UPDATE chat_messages SET delivery = ?, attempts = attempts + 1
			WHERE id = ? AND delivery = 'queued' AND deleted_at IS NULL AND body = ?`, deliverySending, id, j.body)
		if err != nil {
			return outcome{}, err
		}
		if n, err := res.RowsAffected(); err != nil {
			return outcome{}, err
		} else if n == 0 {
			continue
		}
		o := s.send(ctx, ch, j)
		return o, s.saveOutcome(id, o)
	}
}

// send hands a claimed message to its channel. The server's stop does not
// cut it off at once: the answer says whether it went out.
func (s *Service) send(ctx context.Context, ch channel.Channel, j outboxJob) outcome {
	sendCtx, cancel := context.WithCancel(context.WithoutCancel(ctx))
	defer cancel()
	defer context.AfterFunc(ctx, func() { time.AfterFunc(stopGrace, cancel) })()
	pid, err := ch.Send(sendCtx, channel.Outbound{MessageID: j.id, Channel: j.ch, ConversationID: j.conv, AuthorName: j.author, From: j.from,
		To: channel.Identity{Channel: j.ch, Address: j.to, Name: j.name}, Text: j.body})
	attempts := j.attempts + 1
	switch {
	case err == nil:
		return outcome{delivery: DeliverySent, providerID: pid}
	case channel.IsUnknown(err):
		logging.Logf("chat", "WARN: whether message %d went out is not known, it is not sent again: %v", j.id, err)
		return outcome{delivery: DeliveryFailed, reason: DeliveryUnknown}
	case channel.IsPermanent(err) || attempts >= MaxAttempts:
		return outcome{delivery: DeliveryFailed, reason: err.Error()}
	}
	logging.Logf("chat", "WARN: message %d did not go out (try %d of %d): %v", j.id, attempts, MaxAttempts, err)
	return outcome{delivery: DeliveryQueued, reason: err.Error()}
}

// mayGoOut answers the channel of a message, or why it may not go out. A
// STOP that came after the message was queued holds too.
func (s *Service) mayGoOut(ctx context.Context, j *outboxJob) (ch channel.Channel, refused string, err error) {
	ch, ok := s.o.Channels.Get(j.ch)
	if !ok || !ch.Ready(ctx) {
		return nil, "channel_off", nil
	}
	if j.ch != ChannelSMS {
		return ch, "", nil
	}
	if err = mayText(ctx, s.o.DB, j.from, j.to); err == nil {
		j.to = smsRecipient(j.to)
		err = s.mayTextNow(ctx, j)
	}
	if problem, ok := AsProblem(err); ok {
		return nil, problem.Code, nil
	}
	return ch, "", err
}

// mayTextNow checks who sends a text and where it goes, by the rules that
// hold now. A flow's text goes by its flow's department and its number's.
func (s *Service) mayTextNow(ctx context.Context, j *outboxJob) error {
	if j.flowDepartment != 0 {
		if j.flowID != 0 {
			err := s.o.DB.QueryRow(ctx, `SELECT department_id FROM call_flows WHERE id = ?`, j.flowID).Scan(&j.flowDepartment)
			if err != nil && !errors.Is(err, sql.ErrNoRows) {
				return err
			}
		}
		number, err := smsNumberOf(ctx, s.o.DB, j.from)
		if err != nil {
			return err
		}
		if !number.Enabled {
			return ErrChannelOff
		}
		j.department = handlingDepartment(ctx, s.o.DB, number)
	}
	return checkTextNumber(ctx, s.o.DB, smsSender{account: j.account, flowDepartment: j.flowDepartment}, j.department, j.to)
}

// saveOutcome stores what became of a message and says so live. What the
// database does not take now waits in memory for the next pass; the message
// stays claimed until then, so it is not sent again.
func (s *Service) saveOutcome(id int64, o outcome) error {
	ctx, cancel := context.WithTimeout(context.Background(), stopGrace)
	defer cancel()
	tried := 0
	if o.tried {
		tried = 1
	}
	var evs []event
	err := s.o.DB.InTx(ctx, func(tx *store.Tx) error {
		evs = nil
		res, err := tx.Exec(ctx, `UPDATE chat_messages SET delivery = ?, delivery_error = ?, provider_id = ?, attempts = attempts + ? WHERE id = ? AND delivery IN (?, ?)`,
			o.delivery, cut(o.reason, 200), o.providerID, tried, id, DeliveryQueued, deliverySending)
		if err != nil {
			return err
		}
		if n, err := res.RowsAffected(); err != nil || n == 0 {
			// Its conversation was deleted meanwhile
			return err
		}
		m, err := s.loadMessage(ctx, tx, id)
		if err != nil {
			return err
		}
		c, err := getConversationRow(ctx, tx, mustID(m.ConversationID))
		if err != nil {
			return err
		}
		evs = append(evs, messageEvent(c, m))
		return nil
	})
	s.mu.Lock()
	if err != nil {
		if s.outcomes == nil {
			s.outcomes = map[int64]outcome{}
		}
		s.outcomes[id] = o
	} else {
		delete(s.outcomes, id)
	}
	s.mu.Unlock()
	if err != nil {
		return err
	}
	s.publish(ctx, evs)
	return nil
}

// saveOutcomes stores what the database did not take before.
func (s *Service) saveOutcomes() error {
	s.mu.Lock()
	left := maps.Clone(s.outcomes)
	s.mu.Unlock()
	for id, o := range left {
		if err := s.saveOutcome(id, o); err != nil {
			return err
		}
	}
	return nil
}

// CloseIdle closes external conversations without a message for the
// settings' CloseAfterDays and answers how many.
func (s *Service) CloseIdle(ctx context.Context) (int, error) {
	st, err := ReadSettings(ctx, s.o.DB)
	if err != nil || st.CloseAfterDays <= 0 {
		return 0, err
	}
	before := s.now().Add(-time.Duration(st.CloseAfterDays) * 24 * time.Hour)
	rows, err := s.o.DB.Query(ctx, `SELECT id FROM chat_conversations WHERE kind = 'external' AND state <> 'closed'
		AND COALESCE(last_message_at, created_at) < ? ORDER BY id LIMIT 500`, store.TimeValue(before))
	if err != nil {
		return 0, err
	}
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return 0, err
		}
		ids = append(ids, id)
	}
	rows.Close()
	n := 0
	for _, id := range ids {
		var evs []event
		var closedNow conversationRow
		err := s.o.DB.InTx(ctx, func(tx *store.Tx) error {
			c, err := getConversationRow(ctx, tx, id)
			if err != nil {
				return err
			}
			before, err := s.audience(ctx, tx, c)
			if err != nil {
				return err
			}
			if err := s.closeRow(ctx, tx, &c, 0, "closed_idle", map[string]string{"days": idText(int64(st.CloseAfterDays))}, &evs); err != nil {
				return err
			}
			evs = append(evs, conversationEventTo(c, before))
			closedNow = c
			return auditlog.Write(ctx, tx, auditlog.Actor{Via: "system"}, auditlog.Entry{Action: "chat.conversation_closed", TargetType: "chat_conversation",
				TargetID: idText(c.ID), DepartmentID: c.DepartmentID.Int64, Details: map[string]any{"reason": "idle", "days": st.CloseAfterDays}})
		})
		if err != nil {
			return n, err
		}
		s.publish(ctx, evs)
		s.channelClosed(ctx, closedNow)
		n++
	}
	return n, nil
}

// channelClosed tells the channel of an external conversation that an
// agent (or the idle rule) closed or deleted it.
func (s *Service) channelClosed(ctx context.Context, c conversationRow) {
	if c.ID == 0 || c.Kind != KindExternal || c.Channel == "" {
		return
	}
	if ch, ok := s.o.Channels.Get(c.Channel); ok {
		if cl, ok := ch.(channel.Closer); ok {
			cl.Closed(ctx, c.ID)
		}
	}
}

// Contacts lists the contacts of the departments where the viewer
// supervises conversations.
func (s *Service) Contacts(ctx context.Context, v Viewer, search string, optedOut bool, limit, offset int) ([]Contact, int, error) {
	cond, args := v.Grants.Scope(PermSupervisor).SQL("ct.department_id")
	// A website visitor is a contact of one session, not someone to
	// keep in a list (docs/live-chat.md).
	cond += ` AND ct.channel <> 'web'`
	if optedOut {
		cond += ` AND EXISTS (SELECT 1 FROM chat_sms_opt_outs o WHERE o.address = ct.address AND o.number IN (` + contactNumbers + `))`
	}
	if search = strings.TrimSpace(search); search != "" {
		like := "%" + store.EscapeLike(strings.ToLower(search)) + "%"
		cond += ` AND (` + store.LowerFor("ct.name", search) + ` LIKE ? ESCAPE '\' OR LOWER(ct.address) LIKE ? ESCAPE '\')`
		args = append(args, like, like)
	}
	var total int
	if err := s.o.DB.QueryRow(ctx, `SELECT COUNT(*) FROM chat_contacts ct WHERE `+cond, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	rows, err := s.o.DB.Query(ctx, `SELECT `+contactColumns+` FROM chat_contacts ct WHERE `+cond+` ORDER BY ct.updated_at DESC, ct.id DESC LIMIT ? OFFSET ?`,
		append(args, limit, offset)...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	out := []Contact{}
	for rows.Next() {
		c, err := scanContact(rows)
		if err != nil {
			return nil, 0, err
		}
		out = append(out, c)
	}
	return out, total, rows.Err()
}

// ContactInput changes a contact: its name, and lifting an opt-out the
// person asked for in another way.
type ContactInput struct {
	Name     *string `json:"name"`
	OptedOut *bool   `json:"opted_out"`
}

// UpdateContact changes a contact (a supervisor of its department).
func (s *Service) UpdateContact(ctx context.Context, v Viewer, act auditlog.Actor, id int64, in ContactInput) (Contact, error) {
	var out Contact
	err := s.o.DB.InTx(ctx, func(tx *store.Tx) error {
		c, err := getContact(ctx, tx, id)
		if err != nil {
			return err
		}
		dept, _ := parseID(c.DepartmentID)
		if !v.Grants.HasIn(PermSupervisor, dept) || c.Channel == ChannelWeb {
			return ErrContactNotFound
		}
		now := s.now()
		details := map[string]any{}
		if in.Name != nil {
			name := strings.TrimSpace(*in.Name)
			if runes(name) > 120 || strings.ContainsAny(name, "\r\n") {
				return ErrTitleInvalid
			}
			if _, err := tx.Exec(ctx, `UPDATE chat_contacts SET name = ?, updated_at = ? WHERE id = ?`, name, store.TimeValue(now), id); err != nil {
				return err
			}
			details["name"] = name
		}
		if in.OptedOut != nil {
			// The opt-out starts or ends for every number the contact has
			// conversations on, in every department.
			numbers, err := contactNumbersOf(ctx, tx, id)
			if err != nil {
				return err
			}
			if *in.OptedOut && len(numbers) == 0 {
				return ErrNoNumber
			}
			var at *time.Time
			if *in.OptedOut {
				at = &now
			}
			if err := setOptOut(ctx, tx, numbers, c.Address, at); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `UPDATE chat_contacts SET updated_at = ? WHERE id = ?`, store.TimeValue(now), id); err != nil {
				return err
			}
			details["opted_out"], details["numbers"] = *in.OptedOut, numbers
		}
		if out, err = getContact(ctx, tx, id); err != nil {
			return err
		}
		return auditlog.Write(ctx, tx, act, auditlog.Entry{Action: "chat.contact_updated", TargetType: "chat_contact",
			TargetID: idText(id), DepartmentID: dept, Details: details})
	})
	return out, err
}

// contactNumbersOf are our SMS numbers a contact has conversations on, or
// every SMS number of its department while it has none (contactNumbers).
func contactNumbersOf(ctx context.Context, q store.Querier, contact int64) ([]string, error) {
	rows, err := q.Query(ctx, `SELECT DISTINCT c.channel_address FROM chat_conversations c WHERE c.contact_id = ? AND c.channel = 'sms'
		UNION SELECT d.number FROM chat_contacts ct JOIN chat_sms_numbers n ON n.department_id = ct.department_id JOIN dids d ON d.id = n.did_id
		WHERE ct.id = ? AND NOT EXISTS (SELECT 1 FROM chat_conversations c2 WHERE c2.contact_id = ct.id AND c2.channel = 'sms')
		ORDER BY 1`, contact, contact)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	numbers := []string{}
	for rows.Next() {
		var n string
		if err := rows.Scan(&n); err != nil {
			return nil, err
		}
		numbers = append(numbers, n)
	}
	return numbers, rows.Err()
}

// SMSNumber is a number that takes SMS, as the API answers it.
type SMSNumber struct {
	ID              string               `json:"id"`
	DIDID           string               `json:"did_id"`
	Number          string               `json:"number"`
	DIDName         string               `json:"did_name"`
	DepartmentID    string               `json:"department_id"`
	Destination     *calling.Destination `json:"destination"`
	DestinationName string               `json:"destination_name"`
	Enabled         bool                 `json:"enabled"`
	// SupervisorNoticeMinutes is how long an SMS conversation on the
	// number waits with nobody taking or answering it before its
	// supervisors get a mail (notice.go); 0 sends none.
	SupervisorNoticeMinutes int `json:"supervisor_notice_minutes"`
	// ScheduleID names the office hours the number follows (#517), ""
	// for none (always open); ClosedDestination is where a conversation
	// that starts while they are not open waits, nil for the destination.
	ScheduleID        string               `json:"schedule_id"`
	ClosedDestination *calling.Destination `json:"closed_destination"`
	// ClosedReply is the auto reply a person who writes while the office
	// hours are not open gets, once per closed stretch; "" sends none.
	ClosedReply string     `json:"closed_reply"`
	CreatedAt   httpx.Time `json:"created_at"`
	UpdatedAt   httpx.Time `json:"updated_at"`
}

const smsNumberColumns = `n.id, n.did_id, d.number, d.name, n.department_id, n.destination_kind, n.destination_id, n.enabled,
	n.supervisor_notice_minutes, n.schedule_id, n.closed_kind, n.closed_id, n.closed_reply, n.created_at, n.updated_at`

func scanSMSNumber(sc interface{ Scan(...any) error }) (SMSNumber, error) {
	var n SMSNumber
	var id, did, dept int64
	var kind, dest, closedKind, closedID string
	var enabled int
	if err := sc.Scan(&id, &did, &n.Number, &n.DIDName, &dept, &kind, &dest, &enabled, &n.SupervisorNoticeMinutes, &n.ScheduleID,
		&closedKind, &closedID, &n.ClosedReply, &n.CreatedAt, &n.UpdatedAt); err != nil {
		return n, err
	}
	n.ID, n.DIDID, n.DepartmentID, n.Enabled = idText(id), idText(did), idText(dept), enabled == 1
	if kind != "" {
		n.Destination = &calling.Destination{Kind: kind, ID: dest}
	}
	if closedKind != "" {
		n.ClosedDestination = &calling.Destination{Kind: closedKind, ID: closedID}
	}
	return n, nil
}

func getSMSNumber(ctx context.Context, q store.Querier, id int64) (smsNumber, error) {
	var n smsNumber
	var enabled int
	err := q.QueryRow(ctx, `SELECT n.id, n.did_id, d.number, n.department_id, n.destination_kind, n.destination_id, n.enabled,
		n.schedule_id, n.closed_kind, n.closed_id, n.closed_reply FROM chat_sms_numbers n JOIN dids d ON d.id = n.did_id WHERE n.id = ?`, id).
		Scan(&n.ID, &n.DIDID, &n.Number, &n.DepartmentID, &n.DestinationKind, &n.DestinationID, &enabled, &n.ScheduleID, &n.ClosedKind, &n.ClosedID,
			&n.ClosedReply)
	if errors.Is(err, sql.ErrNoRows) {
		return n, ErrSMSNumberNotFound
	}
	n.Enabled = enabled == 1
	return n, err
}

func smsNumberOf(ctx context.Context, q store.Querier, number string) (smsNumber, error) {
	var id int64
	err := q.QueryRow(ctx, `SELECT n.id FROM chat_sms_numbers n JOIN dids d ON d.id = n.did_id WHERE d.number = ?`, number).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return smsNumber{}, ErrSMSNumberNotFound
	}
	if err != nil {
		return smsNumber{}, err
	}
	return getSMSNumber(ctx, q, id)
}

// SMSNumbers lists the SMS numbers the viewer may text from or answer
// on: those of a department, or with a destination in a department,
// where it holds chat.view. They are few, so they are read whole.
func (s *Service) SMSNumbers(ctx context.Context, v Viewer, limit, offset int) ([]SMSNumber, int, error) {
	rows, err := s.o.DB.Query(ctx, `SELECT `+smsNumberColumns+` FROM chat_sms_numbers n JOIN dids d ON d.id = n.did_id ORDER BY d.number`)
	if err != nil {
		return nil, 0, err
	}
	var all []SMSNumber
	for rows.Next() {
		n, err := scanSMSNumber(rows)
		if err != nil {
			rows.Close()
			return nil, 0, err
		}
		all = append(all, n)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, 0, err
	}
	list := []SMSNumber{}
	for _, n := range all {
		dept, _ := parseID(n.DepartmentID)
		ok := v.Grants.HasIn(PermAgent, dept)
		if !ok && n.Destination != nil {
			if dd, err := calling.DestinationDepartment(ctx, s.o.DB, *n.Destination); err == nil {
				ok = v.Grants.HasIn(PermAgent, dd)
			}
		}
		if ok {
			if n.Destination != nil {
				n.DestinationName = destinationName(ctx, s.o.DB, n.Destination.Kind, n.Destination.ID)
			}
			list = append(list, n)
		}
	}
	total := len(list)
	if offset >= len(list) {
		return []SMSNumber{}, total, nil
	}
	list = list[offset:]
	if len(list) > limit {
		list = list[:limit]
	}
	return list, total, nil
}

// SMSNumberInput makes or changes an SMS number.
type SMSNumberInput struct {
	DIDID *string `json:"did_id"`
	// Destination changes when it is there; null clears it, and only
	// supervisors see the number's messages then.
	Destination             calling.DestPatch `json:"destination"`
	Enabled                 *bool             `json:"enabled"`
	SupervisorNoticeMinutes *int              `json:"supervisor_notice_minutes"`
	// ScheduleID and ClosedDestination are the office hours (#517): a
	// member that is there changes, null clears the closed destination,
	// and an empty schedule_id clears it too, as on a DID.
	ScheduleID        *string           `json:"schedule_id"`
	ClosedDestination calling.DestPatch `json:"closed_destination"`
	// ClosedReply is the auto reply: a member that is there changes it,
	// "" turns it off, and an empty schedule_id clears it too.
	ClosedReply *string `json:"closed_reply"`
}

// smsHours are an SMS number's office hours: the schedule, the closed
// destination and the auto reply.
type smsHours struct {
	schedule string
	closed   *calling.Destination
	reply    string
}

// hours applies the office hours of in to a number's.
func (in SMSNumberInput) hours(h smsHours) smsHours {
	if in.ScheduleID != nil {
		h.schedule = *in.ScheduleID
		if h.schedule == "" {
			h.closed, h.reply = nil, ""
		}
	}
	if in.ClosedDestination.Set {
		h.closed = in.ClosedDestination.Value
	}
	if h.closed != nil && h.closed.IsZero() {
		h.closed = nil
	}
	if in.ClosedReply != nil {
		h.reply = *in.ClosedReply
	}
	return h
}

// checkSMSHours checks the office hours of a number of a department as a
// DID's are checked: the schedule exists (and lies in the department in
// multi-company mode), and a closed destination comes only with a
// schedule and is one a conversation can wait for. The auto reply comes
// only with a schedule too, is trimmed, and is at most as long as an SMS
// conversation's text (MaxSMSRunes).
func checkSMSHours(ctx context.Context, q store.Querier, h *smsHours, dept int64) error {
	reply, err := checkBody(h.reply, MaxSMSRunes)
	if err != nil {
		return err
	}
	h.reply = reply
	schedule, closed := h.schedule, h.closed
	if schedule == "" {
		if closed != nil || reply != "" {
			return ErrScheduleInvalid
		}
		return nil
	}
	if err := (calling.OfficeHours{ScheduleID: schedule}).Check(ctx, q, dept); err != nil {
		if errors.Is(err, calling.ErrScheduleInvalid) {
			return ErrScheduleInvalid
		}
		return err
	}
	return checkSMSDestination(ctx, q, closed, dept)
}

func destParts(d *calling.Destination) (string, string) {
	if d == nil {
		return "", ""
	}
	return d.Kind, d.ID
}

// The bounds of an SMS number's supervisor notice, in minutes; 0 is off.
const (
	MinSupervisorNoticeMinutes = 1
	MaxSupervisorNoticeMinutes = 1440
)

// checkNoticeMinutes refuses a supervisor notice out of its bounds.
func checkNoticeMinutes(m *int) error {
	if m != nil && *m != 0 && (*m < MinSupervisorNoticeMinutes || *m > MaxSupervisorNoticeMinutes) {
		return ErrSettingsInvalid
	}
	return nil
}

func checkSMSDestination(ctx context.Context, q store.Querier, d *calling.Destination, dept int64) error {
	if d == nil || d.IsZero() {
		return nil
	}
	if !slices.Contains(destinationKinds, d.Kind) {
		return ErrDestinationInvalid
	}
	// In multi-company mode the destination lies in the number's company.
	if err := calling.CheckDestination(ctx, q, d, dept); err != nil {
		return ErrDestinationInvalid
	}
	return nil
}

// handlingDepartment is the department of the conversations of an SMS
// number: its destination's (the team that answers them), else the
// number's own.
func handlingDepartment(ctx context.Context, q store.Querier, n smsNumber) int64 {
	if n.DestinationKind == "" {
		return n.DepartmentID
	}
	d, err := calling.DestinationDepartment(ctx, q, calling.Destination{Kind: n.DestinationKind, ID: n.DestinationID})
	if err != nil {
		return n.DepartmentID
	}
	return d
}

func (s *Service) readSMSNumber(ctx context.Context, q store.Querier, id int64) (SMSNumber, error) {
	n, err := scanSMSNumber(q.QueryRow(ctx, `SELECT `+smsNumberColumns+` FROM chat_sms_numbers n JOIN dids d ON d.id = n.did_id WHERE n.id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return n, ErrSMSNumberNotFound
	}
	if err == nil && n.Destination != nil {
		n.DestinationName = destinationName(ctx, q, n.Destination.Kind, n.Destination.ID)
	}
	return n, err
}

// CreateSMSNumber lets a DID take SMS (chat.edit in its department).
func (s *Service) CreateSMSNumber(ctx context.Context, v Viewer, act auditlog.Actor, in SMSNumberInput) (SMSNumber, error) {
	if in.DIDID == nil {
		return SMSNumber{}, ErrDIDNotFound
	}
	did, ok := parseID(*in.DIDID)
	if !ok {
		return SMSNumber{}, ErrDIDNotFound
	}
	if err := checkNoticeMinutes(in.SupervisorNoticeMinutes); err != nil {
		return SMSNumber{}, err
	}
	var out SMSNumber
	err := s.o.DB.InTx(ctx, func(tx *store.Tx) error {
		var dept int64
		var number string
		err := tx.QueryRow(ctx, `SELECT department_id, number FROM dids WHERE id = ?`, did).Scan(&dept, &number)
		if errors.Is(err, sql.ErrNoRows) || (err == nil && !v.Grants.HasIn(PermSupervisor, dept)) {
			return ErrDIDNotFound
		}
		if err != nil {
			return err
		}
		var n int
		if err := tx.QueryRow(ctx, `SELECT COUNT(*) FROM chat_sms_numbers WHERE did_id = ?`, did).Scan(&n); err != nil {
			return err
		}
		if n > 0 {
			return ErrSMSNumberTaken
		}
		if err := checkSMSDestination(ctx, tx, in.Destination.Value, dept); err != nil {
			return err
		}
		kind, dest := destParts(in.Destination.Value)
		enabled := 1
		if in.Enabled != nil && !*in.Enabled {
			enabled = 0
		}
		notice := 0
		if in.SupervisorNoticeMinutes != nil {
			notice = *in.SupervisorNoticeMinutes
		}
		h := in.hours(smsHours{})
		if err := checkSMSHours(ctx, tx, &h, dept); err != nil {
			return err
		}
		closedKind, closedID := destParts(h.closed)
		now := store.TimeValue(s.now())
		id, err := tx.Insert(ctx, `INSERT INTO chat_sms_numbers (did_id, department_id, destination_kind, destination_id, enabled,
			supervisor_notice_minutes, schedule_id, closed_kind, closed_id, closed_reply, created_at, updated_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			did, dept, kind, dest, enabled, notice, h.schedule, closedKind, closedID, h.reply, now, now)
		if err != nil {
			return err
		}
		if out, err = s.readSMSNumber(ctx, tx, id); err != nil {
			return err
		}
		return auditlog.Write(ctx, tx, act, auditlog.Entry{Action: "chat.sms_number_created", TargetType: "chat_sms_number",
			TargetID: out.ID, DepartmentID: dept, Details: map[string]any{"number": number, "destination_kind": kind, "destination_id": dest,
				"supervisor_notice_minutes": notice, "schedule_id": h.schedule, "closed_destination_kind": closedKind,
				"closed_destination_id": closedID, "closed_reply": h.reply}})
	})
	return out, err
}

// UpdateSMSNumber changes where an SMS number's messages go, its
// supervisor notice or its office hours, or turns it off.
func (s *Service) UpdateSMSNumber(ctx context.Context, v Viewer, act auditlog.Actor, id int64, in SMSNumberInput) (SMSNumber, error) {
	var out SMSNumber
	err := s.o.DB.InTx(ctx, func(tx *store.Tx) error {
		n, err := getSMSNumber(ctx, tx, id)
		if err != nil {
			return err
		}
		if !v.Grants.HasIn(PermSupervisor, n.DepartmentID) {
			return ErrSMSNumberNotFound
		}
		if in.DIDID != nil && *in.DIDID != idText(n.DIDID) {
			return ErrDIDNotFound
		}
		if err := checkNoticeMinutes(in.SupervisorNoticeMinutes); err != nil {
			return err
		}
		details := map[string]any{}
		if in.Destination.Set {
			if err := checkSMSDestination(ctx, tx, in.Destination.Value, n.DepartmentID); err != nil {
				return err
			}
			kind, dest := destParts(in.Destination.Value)
			if _, err := tx.Exec(ctx, `UPDATE chat_sms_numbers SET destination_kind = ?, destination_id = ? WHERE id = ?`, kind, dest, id); err != nil {
				return err
			}
			details["destination_kind"], details["destination_id"] = kind, dest
		}
		if in.Enabled != nil {
			enabled := 0
			if *in.Enabled {
				enabled = 1
			}
			if _, err := tx.Exec(ctx, `UPDATE chat_sms_numbers SET enabled = ? WHERE id = ?`, enabled, id); err != nil {
				return err
			}
			details["enabled"] = *in.Enabled
		}
		if in.SupervisorNoticeMinutes != nil {
			if _, err := tx.Exec(ctx, `UPDATE chat_sms_numbers SET supervisor_notice_minutes = ? WHERE id = ?`, *in.SupervisorNoticeMinutes, id); err != nil {
				return err
			}
			details["supervisor_notice_minutes"] = *in.SupervisorNoticeMinutes
		}
		if in.ScheduleID != nil || in.ClosedDestination.Set || in.ClosedReply != nil {
			h := in.hours(smsHours{schedule: n.ScheduleID, closed: n.closed(), reply: n.ClosedReply})
			if err := checkSMSHours(ctx, tx, &h, n.DepartmentID); err != nil {
				return err
			}
			closedKind, closedID := destParts(h.closed)
			if _, err := tx.Exec(ctx, `UPDATE chat_sms_numbers SET schedule_id = ?, closed_kind = ?, closed_id = ?, closed_reply = ? WHERE id = ?`,
				h.schedule, closedKind, closedID, h.reply, id); err != nil {
				return err
			}
			details["schedule_id"], details["closed_destination_kind"], details["closed_destination_id"] = h.schedule, closedKind, closedID
			details["closed_reply"] = h.reply
		}
		if _, err := tx.Exec(ctx, `UPDATE chat_sms_numbers SET updated_at = ? WHERE id = ?`, store.TimeValue(s.now()), id); err != nil {
			return err
		}
		if out, err = s.readSMSNumber(ctx, tx, id); err != nil {
			return err
		}
		details["number"] = out.Number
		return auditlog.Write(ctx, tx, act, auditlog.Entry{Action: "chat.sms_number_updated", TargetType: "chat_sms_number",
			TargetID: out.ID, DepartmentID: n.DepartmentID, Details: details})
	})
	return out, err
}

// DeleteSMSNumber stops a DID taking SMS. Its conversations stay.
func (s *Service) DeleteSMSNumber(ctx context.Context, v Viewer, act auditlog.Actor, id int64) error {
	return s.o.DB.InTx(ctx, func(tx *store.Tx) error {
		n, err := getSMSNumber(ctx, tx, id)
		if err != nil {
			return err
		}
		if !v.Grants.HasIn(PermSupervisor, n.DepartmentID) {
			return ErrSMSNumberNotFound
		}
		if _, err := tx.Exec(ctx, `DELETE FROM chat_sms_numbers WHERE id = ?`, id); err != nil {
			return err
		}
		return auditlog.Write(ctx, tx, act, auditlog.Entry{Action: "chat.sms_number_deleted", TargetType: "chat_sms_number",
			TargetID: idText(id), DepartmentID: n.DepartmentID, Details: map[string]any{"number": n.Number}})
	})
}
