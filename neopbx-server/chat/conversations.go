package chat

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// personOf reads an account as chat shows it.
func personOf(ctx context.Context, q store.Querier, id int64) (Person, error) {
	var username, first, last, ext string
	var extID sql.NullInt64
	err := q.QueryRow(ctx, `SELECT a.username, a.first_name, a.last_name, x.id, COALESCE(x.number, '')
		FROM accounts a LEFT JOIN extensions x ON x.account_id = a.id WHERE a.id = ?`, id).
		Scan(&username, &first, &last, &extID, &ext)
	if errors.Is(err, sql.ErrNoRows) {
		return Person{}, ErrPersonNotFound
	}
	p := Person{ID: idText(id), Username: username, Name: displayName(username, first, last), Extension: ext}
	if extID.Valid {
		p.ExtensionID = idText(extID.Int64)
	}
	return p, err
}

// PersonResult is an account one may chat with.
type PersonResult struct {
	Person
	Online      bool   `json:"online"`
	Departments string `json:"departments"`
}

// People lists the active accounts the viewer may chat with: members of
// the departments in its reach, never itself and nobody whose extension is
// hidden in the phonebook.
func (s *Service) People(ctx context.Context, v Viewer, search string, limit, offset int) ([]PersonResult, int, error) {
	cond, args := v.Reach().SQL("m.department_id")
	where := `a.status = 'active' AND a.id <> ? AND EXISTS (SELECT 1 FROM memberships m WHERE m.account_id = a.id AND ` + cond + `) AND COALESCE(x.hide_in_phonebook, 0) = 0`
	all := append([]any{v.AccountID}, args...)
	if search = strings.TrimSpace(search); search != "" {
		like := "%" + store.EscapeLike(strings.ToLower(search)) + "%"
		where += ` AND (LOWER(a.username) LIKE ? ESCAPE '\' OR ` + store.LowerFor("a.first_name || ' ' || a.last_name", search) + ` LIKE ? ESCAPE '\' OR x.number LIKE ? ESCAPE '\')`
		all = append(all, like, like, like)
	}
	from := ` FROM accounts a LEFT JOIN extensions x ON x.account_id = a.id WHERE ` + where
	var total int
	if err := s.o.DB.QueryRow(ctx, `SELECT COUNT(*)`+from, all...).Scan(&total); err != nil {
		return nil, 0, err
	}
	rows, err := s.o.DB.Query(ctx, `SELECT a.id, a.username, a.first_name, a.last_name, x.id, COALESCE(x.number, ''),
		COALESCE((SELECT MIN(d.name) FROM memberships m2 JOIN departments d ON d.id = m2.department_id WHERE m2.account_id = a.id), '')`+
		from+` ORDER BY LOWER(a.first_name), LOWER(a.last_name), a.username LIMIT ? OFFSET ?`, append(all, limit, offset)...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	out := []PersonResult{}
	for rows.Next() {
		var id int64
		var extID sql.NullInt64
		var username, first, last, ext, dept string
		if err := rows.Scan(&id, &username, &first, &last, &extID, &ext, &dept); err != nil {
			return nil, 0, err
		}
		p := Person{ID: idText(id), Username: username, Name: displayName(username, first, last), Extension: ext}
		if extID.Valid {
			p.ExtensionID = idText(extID.Int64)
		}
		out = append(out, PersonResult{Person: p, Online: v.Grants.SeesPresence() && s.online(id), Departments: dept})
	}
	return out, total, rows.Err()
}

func (s *Service) online(account int64) bool {
	return s.o.Notifier != nil && s.o.Notifier.Online(account)
}

// reachable checks that the viewer may chat with the account: it is
// active and in a department of the viewer's reach.
func reachable(ctx context.Context, q store.Querier, v Viewer, account int64) error {
	if account == v.AccountID {
		return ErrSelf
	}
	cond, args := v.Reach().SQL("m.department_id")
	var n int
	err := q.QueryRow(ctx, `SELECT COUNT(*) FROM accounts a WHERE a.id = ? AND a.status = 'active'
		AND EXISTS (SELECT 1 FROM memberships m WHERE m.account_id = a.id AND `+cond+`)`, append([]any{account}, args...)...).Scan(&n)
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrPersonNotFound
	}
	return nil
}

// sameCompany refuses, in multi-company mode, a set of accounts from
// more than one company (access.OneCompany).
func sameCompany(ctx context.Context, q store.Querier, accounts []int64) error {
	one, err := access.OneCompany(ctx, q, accounts)
	if err != nil {
		return err
	}
	if !one {
		return ErrCrossesCompanies
	}
	return nil
}

// Filter narrows the list of conversations.
type Filter struct {
	// Show is "" (team conversations and the open external ones), team,
	// external (open external ones), waiting (not taken yet), mine (taken
	// by the viewer) or closed (external ones that were dealt with).
	Show   string
	Search string
	// Set are conversations List counts apart, and leaves out (SetHidden)
	// or lists alone (SetOnly): the missed chats of blocked website
	// visitors (#1069).
	Set                []int64
	SetHidden, SetOnly bool
}

// The values of Filter.Show.
var shows = []string{"", "team", "external", "waiting", "mine", "closed"}

// ValidShow reports whether s is a value of Filter.Show.
func ValidShow(s string) bool { return slices.Contains(shows, s) }

// ensureDepartments makes the conversation of each department the viewer
// is a member of, once.
func (s *Service) ensureDepartments(ctx context.Context, v Viewer) error {
	for d := range v.Grants.Memberships() {
		var n int
		if err := s.o.DB.QueryRow(ctx, `SELECT COUNT(*) FROM chat_conversations WHERE kind = 'department' AND department_id = ?`, d).Scan(&n); err != nil {
			return err
		}
		if n > 0 {
			continue
		}
		now := store.TimeValue(s.now())
		if _, err := s.o.DB.Exec(ctx, `INSERT INTO chat_conversations (kind, department_id, state, created_at, updated_at)
			VALUES ('department', ?, 'open', ?, ?) ON CONFLICT DO NOTHING`, d, now, now); err != nil {
			return err
		}
	}
	return nil
}

// List lists the conversations the viewer may read, the newest first.
func (s *Service) List(ctx context.Context, v Viewer, f Filter, limit, offset int) ([]Conversation, int, error) {
	items, total, _, err := s.ListSet(ctx, v, f, limit, offset)
	return items, total, err
}

// ListSet is List that also answers how many conversations of f.Set fit
// the rest of the filter, listed or not.
func (s *Service) ListSet(ctx context.Context, v Viewer, f Filter, limit, offset int) (items []Conversation, total, inSet int, err error) {
	s.listed(v.AccountID)
	if err := s.ensureDepartments(ctx, v); err != nil {
		return nil, 0, 0, err
	}
	v = s.withBusy(ctx, v)
	cond, args := visibleSQL(v)
	switch f.Show {
	case "":
		cond += ` AND (c.kind <> 'external' OR c.state <> 'closed')`
	case "team":
		cond += ` AND c.kind <> 'external'`
	case "external":
		cond += ` AND c.kind = 'external' AND c.state <> 'closed'`
	case "waiting":
		cond += ` AND c.kind = 'external' AND c.state = 'waiting' AND c.assignee_id IS NULL`
	case "mine":
		cond += ` AND c.kind = 'external' AND c.state <> 'closed' AND c.assignee_id = ?`
		args = append(args, v.AccountID)
	case "closed":
		cond += ` AND c.kind = 'external' AND c.state = 'closed'`
	}
	if search := strings.TrimSpace(f.Search); search != "" {
		like := "%" + store.EscapeLike(strings.ToLower(search)) + "%"
		cond += ` AND (` + store.LowerFor("c.title", search) + ` LIKE ? ESCAPE '\' OR EXISTS (SELECT 1 FROM chat_contacts ct WHERE ct.id = c.contact_id
			AND (` + store.LowerFor("ct.name", search) + ` LIKE ? ESCAPE '\' OR LOWER(ct.address) LIKE ? ESCAPE '\'))
			OR EXISTS (SELECT 1 FROM departments d WHERE c.kind = 'department' AND d.id = c.department_id AND ` + store.LowerFor("d.name", search) + ` LIKE ? ESCAPE '\')
			OR EXISTS (SELECT 1 FROM chat_members cm2 JOIN accounts a2 ON a2.id = cm2.account_id WHERE c.kind = 'direct'
				AND cm2.conversation_id = c.id AND cm2.account_id <> ? AND (LOWER(a2.username) LIKE ? ESCAPE '\'
				OR ` + store.LowerFor("a2.first_name || ' ' || a2.last_name", search) + ` LIKE ? ESCAPE '\')))`
		args = append(args, like, like, like, like, v.AccountID, like, like)
	}
	if f.Show == "closed" && len(f.Set) > 0 {
		among := store.AmongSQL("c.id", f.Set)
		if err := s.o.DB.QueryRow(ctx, `SELECT COUNT(*) FROM chat_conversations c WHERE `+cond+` AND `+among, args...).Scan(&inSet); err != nil {
			return nil, 0, 0, err
		}
		switch {
		case f.SetOnly:
			cond += ` AND ` + among
		case f.SetHidden:
			cond += ` AND NOT (` + among + `)`
		}
	} else if f.SetOnly {
		return []Conversation{}, 0, 0, nil
	}
	if err := s.o.DB.QueryRow(ctx, `SELECT COUNT(*) FROM chat_conversations c WHERE `+cond, args...).Scan(&total); err != nil {
		return nil, 0, 0, err
	}
	rows, err := s.o.DB.Query(ctx, `SELECT `+conversationColumns+` FROM chat_conversations c WHERE `+cond+`
		ORDER BY COALESCE(c.last_message_at, c.created_at) DESC, c.id DESC LIMIT ? OFFSET ?`, append(args, limit, offset)...)
	if err != nil {
		return nil, 0, 0, err
	}
	var list []conversationRow
	for rows.Next() {
		c, err := scanConversationRow(rows)
		if err != nil {
			rows.Close()
			return nil, 0, 0, err
		}
		list = append(list, c)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, 0, 0, err
	}
	out := make([]Conversation, 0, len(list))
	for _, c := range list {
		a, err := accessOf(ctx, s.o.DB, v, c)
		if err != nil {
			return nil, 0, 0, err
		}
		cv, err := s.view(ctx, s.o.DB, v, c, a)
		if err != nil {
			return nil, 0, 0, err
		}
		out = append(out, cv)
	}
	return out, total, inSet, nil
}

// Get reads one conversation as the viewer sees it. Being busy keeps a
// ring-all chat out of the list, not out of reach: an agent on a call
// opens it by its id as they answer and take it (#2400).
func (s *Service) Get(ctx context.Context, v Viewer, id int64) (Conversation, error) {
	c, a, err := readable(ctx, s.o.DB, v, id)
	if err != nil {
		return Conversation{}, err
	}
	return s.view(ctx, s.o.DB, v, c, a)
}

// view builds what the viewer sees of a conversation.
func (s *Service) view(ctx context.Context, q store.Querier, v Viewer, c conversationRow, a Access) (Conversation, error) {
	cv := Conversation{ID: idText(c.ID), Kind: c.Kind, Title: c.Title, State: c.State, Channel: c.Channel,
		ChannelAddress: c.ChannelAddress, Role: a.Role, Can: abilities(c, a), row: c, access: a}
	if c.DepartmentID.Valid {
		d := idText(c.DepartmentID.Int64)
		cv.DepartmentID = &d
	}
	var created, updated httpx.Time
	var lastAt, closedAt *httpx.Time
	if err := q.QueryRow(ctx, `SELECT created_at, updated_at, last_message_at, closed_at FROM chat_conversations WHERE id = ?`, c.ID).
		Scan(&created, &updated, &lastAt, &closedAt); err != nil {
		return cv, err
	}
	cv.CreatedAt, cv.UpdatedAt, cv.LastMessageAt, cv.ClosedAt = created, updated, lastAt, closedAt
	switch c.Kind {
	case KindDirect:
		var peer int64
		err := q.QueryRow(ctx, `SELECT account_id FROM chat_members WHERE conversation_id = ? AND account_id <> ? ORDER BY account_id LIMIT 1`,
			c.ID, v.AccountID).Scan(&peer)
		if err == nil {
			p, err := personOf(ctx, q, peer)
			if err != nil {
				return cv, err
			}
			cv.Peer, cv.Title = &p, p.Name
		} else if !errors.Is(err, sql.ErrNoRows) {
			return cv, err
		}
		cv.MemberCount = 2
	case KindGroup:
		if err := q.QueryRow(ctx, `SELECT COUNT(*) FROM chat_members WHERE conversation_id = ?`, c.ID).Scan(&cv.MemberCount); err != nil {
			return cv, err
		}
	case KindDepartment:
		if err := q.QueryRow(ctx, `SELECT name FROM departments WHERE id = ?`, c.DepartmentID.Int64).Scan(&cv.Title); err != nil {
			return cv, err
		}
		if err := q.QueryRow(ctx, `SELECT COUNT(*) FROM memberships m JOIN accounts a ON a.id = m.account_id
			WHERE m.department_id = ? AND a.status = 'active'`, c.DepartmentID.Int64).Scan(&cv.MemberCount); err != nil {
			return cv, err
		}
	case KindExternal:
		if c.ContactID.Valid {
			ct, err := contactIn(ctx, q, c)
			if err != nil {
				return cv, err
			}
			cv.Contact = &ct
			// A website visitor who gave no name is the widget's name
			// (the stored title); an SMS sender is their number.
			switch {
			case ct.Name != "":
				cv.Title = ct.Name
			case c.Title == "":
				cv.Title = ct.Address
			}
		}
		if c.AssigneeID.Valid {
			p, err := personOf(ctx, q, c.AssigneeID.Int64)
			if err != nil && err != ErrPersonNotFound {
				return cv, err
			}
			if err == nil {
				cv.Assignee = &p
			}
		}
		if c.OfferedTo.Valid && c.State == StateWaiting && !c.AssigneeID.Valid && (a.Supervisor || c.OfferedTo.Int64 == v.AccountID) {
			p, err := personOf(ctx, q, c.OfferedTo.Int64)
			if err != nil && err != ErrPersonNotFound {
				return cv, err
			}
			if err == nil {
				cv.OfferedTo = &p
			}
			cv.OfferedToMe = c.OfferedTo.Int64 == v.AccountID
		}
		if c.DestinationKind != "" {
			cv.Destination = &calling.Destination{Kind: c.DestinationKind, ID: c.DestinationID}
			cv.DestinationName = destinationName(ctx, q, c.DestinationKind, c.DestinationID)
		}
	}
	var lastRead int64
	var muted int
	err := q.QueryRow(ctx, `SELECT last_read_id, muted FROM chat_reads WHERE conversation_id = ? AND account_id = ?`, c.ID, v.AccountID).
		Scan(&lastRead, &muted)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return cv, err
	}
	cv.LastReadID, cv.Muted = idText(lastRead), muted == 1
	if err := q.QueryRow(ctx, `SELECT COUNT(*) FROM chat_messages WHERE conversation_id = ? AND id > ? AND deleted_at IS NULL
		AND (author_kind <> 'system' OR system_code = '') AND (author_id IS NULL OR author_id <> ?)`, c.ID, lastRead, v.AccountID).Scan(&cv.UnreadCount); err != nil {
		return cv, err
	}
	if c.LastMessageID != 0 {
		p, err := previewOf(ctx, q, c.LastMessageID)
		if err != nil {
			return cv, err
		}
		cv.LastMessage = p
	}
	return cv, nil
}

func previewOf(ctx context.Context, q store.Querier, id int64) (*Preview, error) {
	var p Preview
	var body, code, vars string
	var deleted sql.NullString
	err := q.QueryRow(ctx, `SELECT m.author_name, m.body, m.system_code, m.system_vars, m.deleted_at, m.created_at,
		(SELECT COUNT(*) FROM chat_files f WHERE f.message_id = m.id) FROM chat_messages m WHERE m.id = ?`, id).
		Scan(&p.AuthorName, &body, &code, &vars, &deleted, &p.CreatedAt, &p.Files)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	p.ID = idText(id)
	p.Deleted = deleted.Valid
	if !p.Deleted {
		p.Text = cut(body, PreviewRunes)
		p.System = systemOf(code, vars)
	} else {
		p.Files = 0
	}
	return &p, nil
}

// destinationName names a destination for people: the extension's,
// ring group's or queue's number and name.
func destinationName(ctx context.Context, q store.Querier, kind, id string) string {
	table := map[string]string{calling.KindExtension: "extensions", "ring_group": "ring_groups", "queue": "queues"}[kind]
	n, ok := parseID(id)
	if table == "" || !ok {
		return ""
	}
	var number, name string
	if err := q.QueryRow(ctx, `SELECT number, name FROM `+table+` WHERE id = ?`, n).Scan(&number, &name); err != nil {
		return ""
	}
	return strings.TrimSpace(number + " " + name)
}

// CreateInput makes a conversation.
type CreateInput struct {
	Kind string `json:"kind"`
	// AccountID is the other person of a direct conversation.
	AccountID string `json:"account_id"`
	// Title and AccountIDs make a group.
	Title      string   `json:"title"`
	AccountIDs []string `json:"account_ids"`
	// NumberID, To and Body start an SMS conversation: one of the
	// server's SMS numbers, the person's number, the first message.
	Channel  string `json:"channel"`
	NumberID string `json:"number_id"`
	To       string `json:"to"`
	Body     string `json:"body"`
}

// Create makes a direct conversation (or answers the one that exists),
// or a group with the viewer as its owner. created is false when the
// direct conversation existed.
func (s *Service) Create(ctx context.Context, v Viewer, act auditlog.Actor, in CreateInput) (Conversation, bool, error) {
	switch in.Kind {
	case KindDirect:
		return s.createDirect(ctx, v, act, in)
	case KindGroup:
		cv, err := s.createGroup(ctx, v, act, in)
		return cv, err == nil, err
	case KindExternal:
		cv, err := s.createExternal(ctx, v, act, in)
		return cv, err == nil, err
	}
	return Conversation{}, false, ErrKindInvalid
}

func directKey(a, b int64) string {
	if a > b {
		a, b = b, a
	}
	return idText(a) + ":" + idText(b)
}

func (s *Service) createDirect(ctx context.Context, v Viewer, act auditlog.Actor, in CreateInput) (Conversation, bool, error) {
	other, ok := parseID(in.AccountID)
	if !ok {
		return Conversation{}, false, ErrPersonNotFound
	}
	var id int64
	created := false
	var evs []event
	err := s.o.DB.InTx(ctx, func(tx *store.Tx) error {
		if err := reachable(ctx, tx, v, other); err != nil {
			return err
		}
		if err := sameCompany(ctx, tx, []int64{v.AccountID, other}); err != nil {
			return err
		}
		key := directKey(v.AccountID, other)
		err := tx.QueryRow(ctx, `SELECT id FROM chat_conversations WHERE direct_key = ?`, key).Scan(&id)
		if err == nil {
			return nil
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		now := s.now()
		if id, err = tx.Insert(ctx, `INSERT INTO chat_conversations (kind, direct_key, created_by, state, created_at, updated_at)
			VALUES ('direct', ?, ?, 'open', ?, ?)`, key, v.AccountID, store.TimeValue(now), store.TimeValue(now)); err != nil {
			return err
		}
		for _, a := range []int64{v.AccountID, other} {
			if _, err := tx.Exec(ctx, `INSERT INTO chat_members (conversation_id, account_id, role, joined_at) VALUES (?, ?, 'member', ?)`,
				id, a, store.TimeValue(now)); err != nil {
				return err
			}
		}
		created = true
		c, err := getConversationRow(ctx, tx, id)
		if err != nil {
			return err
		}
		evs = append(evs, conversationEvent(c))
		return auditlog.Write(ctx, tx, act, auditlog.Entry{Action: "chat.conversation_created", TargetType: "chat_conversation",
			TargetID: idText(id), Details: map[string]any{"kind": KindDirect}})
	})
	if err != nil {
		return Conversation{}, false, err
	}
	s.publish(ctx, evs)
	cv, err := s.Get(ctx, v, id)
	return cv, created, err
}

// checkTitle trims and checks a group's title.
func checkTitle(t string) (string, error) {
	t = strings.TrimSpace(t)
	if t == "" || runes(t) > MaxTitleRunes || strings.ContainsAny(t, "\r\n\t") {
		return "", ErrTitleInvalid
	}
	return t, nil
}

// parseIDs reads a list of ids without duplicates.
func parseIDs(list []string) ([]int64, error) {
	var out []int64
	for _, s := range list {
		id, ok := parseID(s)
		if !ok {
			return nil, ErrMembersInvalid
		}
		if !slices.Contains(out, id) {
			out = append(out, id)
		}
	}
	return out, nil
}

func (s *Service) createGroup(ctx context.Context, v Viewer, act auditlog.Actor, in CreateInput) (Conversation, error) {
	title, err := checkTitle(in.Title)
	if err != nil {
		return Conversation{}, err
	}
	ids, err := parseIDs(in.AccountIDs)
	if err != nil {
		return Conversation{}, err
	}
	ids = slices.DeleteFunc(ids, func(id int64) bool { return id == v.AccountID })
	if len(ids)+1 > MaxGroupMembers {
		return Conversation{}, ErrTooManyMembers
	}
	var id int64
	var evs []event
	err = s.o.DB.InTx(ctx, func(tx *store.Tx) error {
		for _, a := range ids {
			if err := reachable(ctx, tx, v, a); err != nil {
				return err
			}
		}
		if err := sameCompany(ctx, tx, append([]int64{v.AccountID}, ids...)); err != nil {
			return err
		}
		now := s.now()
		var err error
		if id, err = tx.Insert(ctx, `INSERT INTO chat_conversations (kind, title, created_by, state, created_at, updated_at)
			VALUES ('group', ?, ?, 'open', ?, ?)`, title, v.AccountID, store.TimeValue(now), store.TimeValue(now)); err != nil {
			return err
		}
		// In multi-company mode the group keeps the company its creator
		// has now (#766)
		if multi, err := access.MultiCompany(ctx, tx); err != nil {
			return err
		} else if multi {
			if _, err := tx.Exec(ctx, `UPDATE chat_conversations SET company_id = `+groupCompanySQL("?")+` WHERE id = ?`, v.AccountID, id); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(ctx, `INSERT INTO chat_members (conversation_id, account_id, role, joined_at) VALUES (?, ?, 'owner', ?)`,
			id, v.AccountID, store.TimeValue(now)); err != nil {
			return err
		}
		for _, a := range ids {
			if _, err := tx.Exec(ctx, `INSERT INTO chat_members (conversation_id, account_id, role, joined_at) VALUES (?, ?, 'member', ?)`,
				id, a, store.TimeValue(now)); err != nil {
				return err
			}
		}
		c, err := getConversationRow(ctx, tx, id)
		if err != nil {
			return err
		}
		m, err := s.systemLine(ctx, tx, c, "group_created", map[string]string{"name": v.Name, "title": title})
		if err != nil {
			return err
		}
		evs = append(evs, conversationEvent(c), messageEvent(c, m))
		return auditlog.Write(ctx, tx, act, auditlog.Entry{Action: "chat.conversation_created", TargetType: "chat_conversation",
			TargetID: idText(id), Details: map[string]any{"kind": KindGroup, "title": title, "members": len(ids) + 1}})
	})
	if err != nil {
		return Conversation{}, err
	}
	s.publish(ctx, evs)
	return s.Get(ctx, v, id)
}

// UpdateInput changes a conversation: the title of a group (owners and
// admins) and the viewer's own mute.
type UpdateInput struct {
	Title *string `json:"title"`
	Muted *bool   `json:"muted"`
}

// Update changes a conversation.
func (s *Service) Update(ctx context.Context, v Viewer, act auditlog.Actor, id int64, in UpdateInput) (Conversation, error) {
	var evs []event
	err := s.o.DB.InTx(ctx, func(tx *store.Tx) error {
		c, a, err := readable(ctx, tx, v, id)
		if err != nil {
			return err
		}
		if in.Title != nil {
			if c.Kind != KindGroup || !abilities(c, a).Manage {
				return ErrForbidden
			}
			title, err := checkTitle(*in.Title)
			if err != nil {
				return err
			}
			if title != c.Title {
				if _, err := tx.Exec(ctx, `UPDATE chat_conversations SET title = ?, updated_at = ? WHERE id = ?`, title, store.TimeValue(s.now()), c.ID); err != nil {
					return err
				}
				c.Title = title
				m, err := s.systemLine(ctx, tx, c, "group_renamed", map[string]string{"name": v.Name, "title": title})
				if err != nil {
					return err
				}
				evs = append(evs, conversationEvent(c), messageEvent(c, m))
				if err := auditlog.Write(ctx, tx, act, auditlog.Entry{Action: "chat.conversation_renamed", TargetType: "chat_conversation",
					TargetID: idText(c.ID), Details: map[string]any{"title": title}}); err != nil {
					return err
				}
			}
		}
		if in.Muted != nil {
			muted := 0
			if *in.Muted {
				muted = 1
			}
			if _, err := tx.Exec(ctx, `INSERT INTO chat_reads (conversation_id, account_id, muted) VALUES (?, ?, ?)
				ON CONFLICT (conversation_id, account_id) DO UPDATE SET muted = excluded.muted`, c.ID, v.AccountID, muted); err != nil {
				return err
			}
			action := "chat.conversation_unmuted"
			if *in.Muted {
				action = "chat.conversation_muted"
			}
			if err := auditlog.Write(ctx, tx, act, auditlog.Entry{Action: action, TargetType: "chat_conversation", TargetID: idText(c.ID)}); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return Conversation{}, err
	}
	s.publish(ctx, evs)
	return s.Get(ctx, v, id)
}

// Delete deletes a group (its owner) or an external conversation (a
// supervisor) with every message and file.
func (s *Service) Delete(ctx context.Context, v Viewer, act auditlog.Actor, id int64) error {
	var tokens []string
	var lost []int64
	var c conversationRow
	err := s.o.DB.InTx(ctx, func(tx *store.Tx) error {
		var a Access
		var err error
		if c, a, err = readable(ctx, tx, v, id); err != nil {
			return err
		}
		if !abilities(c, a).Delete {
			return ErrForbidden
		}
		if lost, err = s.audience(ctx, tx, c); err != nil {
			return err
		}
		if tokens, err = fileTokens(ctx, tx, `SELECT f.token FROM chat_files f JOIN chat_messages m ON m.id = f.message_id WHERE m.conversation_id = ?`, c.ID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM chat_files WHERE message_id IN (SELECT id FROM chat_messages WHERE conversation_id = ?)`, c.ID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM chat_conversations WHERE id = ?`, c.ID); err != nil {
			return err
		}
		var dept int64
		if c.DepartmentID.Valid {
			dept = c.DepartmentID.Int64
		}
		return auditlog.Write(ctx, tx, act, auditlog.Entry{Action: "chat.conversation_deleted", TargetType: "chat_conversation",
			TargetID: idText(c.ID), DepartmentID: dept, Details: map[string]any{"kind": c.Kind, "title": c.Title}})
	})
	if err != nil {
		return err
	}
	s.removeFiles(tokens)
	s.publish(ctx, []event{conversationEventTo(c, lost)})
	s.channelClosed(ctx, c)
	return nil
}

// Members lists the members of a conversation: the accounts of a direct
// or group conversation, the department's of a department conversation,
// the assignee of an external one.
func (s *Service) Members(ctx context.Context, v Viewer, id int64) ([]Member, error) {
	c, _, err := readable(ctx, s.o.DB, v, id)
	if err != nil {
		return nil, err
	}
	var rows *sql.Rows
	switch c.Kind {
	case KindDirect, KindGroup:
		rows, err = s.o.DB.Query(ctx, `SELECT m.account_id, m.role, m.joined_at, COALESCE(r.last_read_id, 0) FROM chat_members m
			LEFT JOIN chat_reads r ON r.conversation_id = m.conversation_id AND r.account_id = m.account_id
			WHERE m.conversation_id = ?`, c.ID)
	case KindDepartment:
		rows, err = s.o.DB.Query(ctx, `SELECT m.account_id, 'member', NULL, COALESCE(r.last_read_id, 0) FROM memberships m
			JOIN accounts a ON a.id = m.account_id
			LEFT JOIN chat_reads r ON r.conversation_id = ? AND r.account_id = m.account_id
			WHERE m.department_id = ? AND a.status = 'active'`, c.ID, c.DepartmentID.Int64)
	default:
		rows, err = s.o.DB.Query(ctx, `SELECT c.assignee_id, 'member', NULL, COALESCE(r.last_read_id, 0) FROM chat_conversations c
			LEFT JOIN chat_reads r ON r.conversation_id = c.id AND r.account_id = c.assignee_id
			WHERE c.id = ? AND c.assignee_id IS NOT NULL`, c.ID)
	}
	if err != nil {
		return nil, err
	}
	type raw struct {
		id       int64
		role     string
		joined   *httpx.Time
		lastRead int64
	}
	var list []raw
	for rows.Next() {
		var r raw
		if err := rows.Scan(&r.id, &r.role, &r.joined, &r.lastRead); err != nil {
			rows.Close()
			return nil, err
		}
		list = append(list, r)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	out := make([]Member, 0, len(list))
	for _, r := range list {
		p, err := personOf(ctx, s.o.DB, r.id)
		if err != nil {
			return nil, err
		}
		out = append(out, Member{Person: p, Role: r.role, Online: v.Grants.SeesPresence() && s.online(r.id), LastReadID: idText(r.lastRead), JoinedAt: r.joined})
	}
	slices.SortFunc(out, func(a, b Member) int { return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)) })
	return out, nil
}

// AddMember adds an account to a group (owners and admins).
func (s *Service) AddMember(ctx context.Context, v Viewer, act auditlog.Actor, id int64, accountID string) ([]Member, error) {
	account, ok := parseID(accountID)
	if !ok {
		return nil, ErrPersonNotFound
	}
	var evs []event
	err := s.o.DB.InTx(ctx, func(tx *store.Tx) error {
		c, a, err := readable(ctx, tx, v, id)
		if err != nil {
			return err
		}
		if c.Kind != KindGroup || !abilities(c, a).Manage {
			return ErrForbidden
		}
		if err := reachable(ctx, tx, v, account); err != nil {
			return err
		}
		members, err := s.audience(ctx, tx, c)
		if err != nil {
			return err
		}
		if slices.Contains(members, account) {
			return nil
		}
		if len(members)+1 > MaxGroupMembers {
			return ErrTooManyMembers
		}
		if err := sameCompany(ctx, tx, append(members, account)); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO chat_members (conversation_id, account_id, role, joined_at) VALUES (?, ?, 'member', ?)`,
			c.ID, account, store.TimeValue(s.now())); err != nil {
			return err
		}
		p, err := personOf(ctx, tx, account)
		if err != nil {
			return err
		}
		m, err := s.systemLine(ctx, tx, c, "member_added", map[string]string{"name": v.Name, "member": p.Name})
		if err != nil {
			return err
		}
		evs = append(evs, conversationEvent(c), messageEvent(c, m))
		return auditlog.Write(ctx, tx, act, auditlog.Entry{Action: "chat.member_added", TargetType: "chat_conversation",
			TargetID: idText(c.ID), Details: map[string]any{"account_id": idText(account), "username": p.Username}})
	})
	if err != nil {
		return nil, err
	}
	s.publish(ctx, evs)
	return s.Members(ctx, v, id)
}

// SetMemberRole makes a member an admin or a member again (the owner
// only), or hands the group to another member (role owner).
func (s *Service) SetMemberRole(ctx context.Context, v Viewer, act auditlog.Actor, id int64, accountID, role string) ([]Member, error) {
	account, ok := parseID(accountID)
	if !ok {
		return nil, ErrPersonNotFound
	}
	if role != RoleOwner && role != RoleAdmin && role != RoleMember {
		return nil, ErrRoleInvalid
	}
	var evs []event
	err := s.o.DB.InTx(ctx, func(tx *store.Tx) error {
		c, a, err := readable(ctx, tx, v, id)
		if err != nil {
			return err
		}
		if c.Kind != KindGroup || a.Role != RoleOwner {
			return ErrForbidden
		}
		if account == v.AccountID {
			return ErrSelf
		}
		var old string
		err = tx.QueryRow(ctx, `SELECT role FROM chat_members WHERE conversation_id = ? AND account_id = ?`, c.ID, account).Scan(&old)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrPersonNotFound
		}
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE chat_members SET role = ? WHERE conversation_id = ? AND account_id = ?`, role, c.ID, account); err != nil {
			return err
		}
		if role == RoleOwner {
			// One owner: the old owner becomes an admin.
			if _, err := tx.Exec(ctx, `UPDATE chat_members SET role = 'admin' WHERE conversation_id = ? AND account_id = ?`, c.ID, v.AccountID); err != nil {
				return err
			}
		}
		p, err := personOf(ctx, tx, account)
		if err != nil {
			return err
		}
		m, err := s.systemLine(ctx, tx, c, "member_role_"+role, map[string]string{"name": v.Name, "member": p.Name})
		if err != nil {
			return err
		}
		evs = append(evs, conversationEvent(c), messageEvent(c, m))
		return auditlog.Write(ctx, tx, act, auditlog.Entry{Action: "chat.member_role_changed", TargetType: "chat_conversation",
			TargetID: idText(c.ID), Details: map[string]any{"account_id": idText(account), "role": role, "old_role": old}})
	})
	if err != nil {
		return nil, err
	}
	s.publish(ctx, evs)
	return s.Members(ctx, v, id)
}

// RemoveMember takes an account out of a group: an owner or admin removes
// a member (an admin only members), and everyone may leave. The owner
// leaves only after handing the group on, unless they are the last one.
func (s *Service) RemoveMember(ctx context.Context, v Viewer, act auditlog.Actor, id int64, accountID string) error {
	account, ok := parseID(accountID)
	if !ok {
		return ErrPersonNotFound
	}
	var evs []event
	err := s.o.DB.InTx(ctx, func(tx *store.Tx) error {
		c, a, err := readable(ctx, tx, v, id)
		if err != nil {
			return err
		}
		if c.Kind != KindGroup {
			return ErrForbidden
		}
		var role string
		err = tx.QueryRow(ctx, `SELECT role FROM chat_members WHERE conversation_id = ? AND account_id = ?`, c.ID, account).Scan(&role)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrPersonNotFound
		}
		if err != nil {
			return err
		}
		leaving := account == v.AccountID
		switch {
		case leaving:
			if role == RoleOwner {
				var n int
				if err := tx.QueryRow(ctx, `SELECT COUNT(*) FROM chat_members WHERE conversation_id = ?`, c.ID).Scan(&n); err != nil {
					return err
				}
				if n > 1 {
					return ErrLastOwner
				}
			}
		case a.Role == RoleOwner:
		case a.Role == RoleAdmin && role == RoleMember:
		default:
			return ErrForbidden
		}
		if _, err := tx.Exec(ctx, `DELETE FROM chat_members WHERE conversation_id = ? AND account_id = ?`, c.ID, account); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM chat_reads WHERE conversation_id = ? AND account_id = ?`, c.ID, account); err != nil {
			return err
		}
		p, err := personOf(ctx, tx, account)
		if err != nil {
			return err
		}
		code, vars := "member_removed", map[string]string{"name": v.Name, "member": p.Name}
		if leaving {
			code, vars = "member_left", map[string]string{"name": v.Name}
		}
		m, err := s.systemLine(ctx, tx, c, code, vars)
		if err != nil {
			return err
		}
		evs = append(evs, conversationEvent(c), messageEvent(c, m), conversationEventTo(c, []int64{account}))
		action := "chat.member_removed"
		if leaving {
			action = "chat.member_left"
		}
		return auditlog.Write(ctx, tx, act, auditlog.Entry{Action: action, TargetType: "chat_conversation",
			TargetID: idText(c.ID), Details: map[string]any{"account_id": idText(account), "username": p.Username}})
	})
	if err != nil {
		return err
	}
	s.publish(ctx, evs)
	return nil
}

// Unread is what the viewer has not read: conversations and messages.
type Unread struct {
	Conversations int `json:"conversations"`
	Messages      int `json:"messages"`
	Waiting       int `json:"waiting"`
}

// UnreadOf counts what the viewer has not read, and the external
// conversations that wait for someone to take them: a queue's chat
// counts for each of its agents, also while it is offered to another.
func (s *Service) UnreadOf(ctx context.Context, v Viewer) (Unread, error) {
	var u Unread
	if err := s.ensureDepartments(ctx, v); err != nil {
		return u, err
	}
	v = s.withBusy(ctx, v)
	cond, args := visibleSQL(v)
	err := s.o.DB.QueryRow(ctx, `SELECT COUNT(DISTINCT m.conversation_id), COUNT(*) FROM chat_messages m
		JOIN chat_conversations c ON c.id = m.conversation_id
		LEFT JOIN chat_reads r ON r.conversation_id = c.id AND r.account_id = ?
		WHERE `+cond+` AND m.id > COALESCE(r.last_read_id, 0) AND m.deleted_at IS NULL AND (m.author_kind <> 'system' OR m.system_code = '')
		AND (m.author_id IS NULL OR m.author_id <> ?) AND c.state <> 'closed'`,
		append(append([]any{v.AccountID}, args...), v.AccountID)...).Scan(&u.Conversations, &u.Messages)
	if err != nil {
		return u, err
	}
	wc, wa := waitingSQL(v)
	err = s.o.DB.QueryRow(ctx, `SELECT COUNT(*) FROM chat_conversations c WHERE c.kind = 'external' AND c.state = 'waiting' AND c.assignee_id IS NULL AND `+wc,
		wa...).Scan(&u.Waiting)
	return u, err
}

// touch moves a conversation to the top of its lists.
func touch(ctx context.Context, tx *store.Tx, c *conversationRow, messageID int64, at time.Time) error {
	c.LastMessageID = messageID
	_, err := tx.Exec(ctx, `UPDATE chat_conversations SET last_message_id = ?, last_message_at = ?, updated_at = ? WHERE id = ?`,
		messageID, store.TimeValue(at), store.TimeValue(at), c.ID)
	return err
}

// grantsOf loads another account's grants.
func grantsOf(ctx context.Context, q store.Querier, account int64) (*access.Grants, error) {
	return access.Load(ctx, q, account)
}
