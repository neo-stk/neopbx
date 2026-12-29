package voicemail

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/mail"
	"strconv"
	"strings"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

func idText(id int64) string { return strconv.FormatInt(id, 10) }

func parseID(s string) (int64, bool) {
	id, err := strconv.ParseInt(s, 10, 64)
	return id, err == nil && id > 0
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

func isNoRows(err error) bool { return errors.Is(err, sql.ErrNoRows) }

func timePtr(t httpx.Time) *httpx.Time {
	if t.IsZero() {
		return nil
	}
	return &t
}

func nullTime(t *httpx.Time) any {
	if t == nil || t.IsZero() {
		return nil
	}
	return store.TimeValue(t.Time)
}

// LoadSettings reads the settings; a server that saved none has the
// defaults, and a field that is missing keeps its default.
func LoadSettings(ctx context.Context, q store.Querier) (Settings, error) {
	s := DefaultSettings()
	var raw string
	err := q.QueryRow(ctx, `SELECT value FROM server_config WHERE key = ?`, SettingsKey).Scan(&raw)
	if isNoRows(err) {
		return s, nil
	}
	if err != nil {
		return s, err
	}
	if err := json.Unmarshal([]byte(raw), &s); err != nil {
		return DefaultSettings(), nil
	}
	if c, err := s.Check(); err == nil {
		return c, nil
	}
	return DefaultSettings(), nil
}

// SaveSettings saves checked settings in the transaction.
func SaveSettings(ctx context.Context, tx *store.Tx, s Settings, now time.Time) error {
	raw, err := json.Marshal(s)
	if err != nil {
		return err
	}
	err = store.PutConfig(ctx, tx, SettingsKey, string(raw), now)
	return err
}

// EnsureBoxes makes the box of every extension that has none, in the
// order of the extensions' ids, with the server's default delivery, and keeps the department of each extension's
// box the extension's. It reports whether it changed anything.
func EnsureBoxes(ctx context.Context, q store.Querier, delivery string, now time.Time) (bool, error) {
	ts := store.TimeValue(now)
	if err := releaseLeftBoxes(ctx, q, 0); err != nil {
		return false, err
	}
	res, err := q.Exec(ctx, `UPDATE voicemail_boxes SET extension_id = NULL
		WHERE extension_id IS NOT NULL AND NOT EXISTS (SELECT 1 FROM extensions e
			WHERE e.id = voicemail_boxes.extension_id AND e.account_id IS NOT DISTINCT FROM voicemail_boxes.account_id)`)
	if err != nil {
		return false, err
	}
	detached, _ := res.RowsAffected()
	res, err = q.Exec(ctx, `UPDATE voicemail_boxes SET extension_id = (SELECT e.id FROM extensions e WHERE e.account_id = voicemail_boxes.account_id)
		WHERE extension_id IS NULL AND account_id IS NOT NULL AND EXISTS (SELECT 1 FROM extensions e WHERE e.account_id = voicemail_boxes.account_id)`)
	if err != nil {
		return false, err
	}
	attached, _ := res.RowsAffected()
	res, err = q.Exec(ctx, `INSERT INTO voicemail_boxes (kind, department_id, extension_id, account_id, delivery, created_at, updated_at)
		SELECT 'extension', e.department_id, e.id, e.account_id, ?, ?, ? FROM extensions e
		WHERE NOT EXISTS (SELECT 1 FROM voicemail_boxes b WHERE b.extension_id = e.id) ORDER BY e.id ON CONFLICT DO NOTHING`, delivery, ts, ts)
	if err != nil {
		return false, err
	}
	made, _ := res.RowsAffected()
	res, err = q.Exec(ctx, `UPDATE voicemail_boxes SET department_id = (SELECT e.department_id FROM extensions e WHERE e.id = voicemail_boxes.extension_id)
		WHERE extension_id IS NOT NULL AND department_id <> (SELECT e.department_id FROM extensions e WHERE e.id = voicemail_boxes.extension_id)`)
	if err != nil {
		return false, err
	}
	moved, _ := res.RowsAffected()
	return detached+attached+made+moved > 0, nil
}

// EnsureBox makes the box of one extension when it has none, as
// EnsureBoxes would, and returns its id. It touches no other box, so a
// transaction that adds an extension does not wait for, or run into, the
// boxes another transaction makes for other extensions at the same moment
// (#895).
func EnsureBox(ctx context.Context, q store.Querier, extensionID int64, delivery string, now time.Time) (int64, error) {
	ts := store.TimeValue(now)
	if _, err := q.Exec(ctx, `INSERT INTO voicemail_boxes (kind, department_id, extension_id, account_id, delivery, created_at, updated_at)
		SELECT 'extension', e.department_id, e.id, e.account_id, ?, ?, ? FROM extensions e
		WHERE e.id = ? AND NOT EXISTS (SELECT 1 FROM voicemail_boxes b WHERE b.extension_id = e.id) ON CONFLICT DO NOTHING`,
		delivery, ts, ts, extensionID); err != nil {
		return 0, err
	}
	var id int64
	err := q.QueryRow(ctx, `SELECT id FROM voicemail_boxes WHERE extension_id = ?`, extensionID).Scan(&id)
	return id, err
}

const boxName = `CASE WHEN b.kind = 'extension' THEN COALESCE(e.name,
	(SELECT COALESCE(NULLIF(TRIM(TRIM(a.first_name) || ' ' || TRIM(a.last_name)), ''), a.username)
		FROM accounts a WHERE a.id = b.account_id), '') ELSE b.name END`

// boxColumns are the columns scanBox reads; the counts come from the
// messages and the number from the extension or the number space.
const boxColumns = `b.id, b.kind, b.department_id, COALESCE(b.account_id, 0), b.extension_id,
	COALESCE(e.number, n.number, ''), ` + boxName + `,
	b.enabled, b.take_unanswered, b.pin_hash, b.pin_failures, b.locked_until, b.skip_pin_own_device, b.play_caller_id, b.play_received_at,
	b.language, b.temporary_greeting, b.temporary_until, b.delivery, b.mail_address,
	b.operator_kind, b.operator_id, b.max_messages, b.dial_out, b.transcripts, b.created_at, b.updated_at,
	(SELECT COUNT(*) FROM voicemail_messages m WHERE m.box_id = b.id AND m.heard_at IS NULL),
	(SELECT COUNT(*) FROM voicemail_messages m WHERE m.box_id = b.id),
	(SELECT COALESCE(SUM(m.size_bytes), 0) FROM voicemail_messages m WHERE m.box_id = b.id)`

const boxFrom = ` FROM voicemail_boxes b
	LEFT JOIN extensions e ON e.id = b.extension_id
	LEFT JOIN numbers n ON n.kind = 'voicemail' AND n.owner_id = b.id`

func scanBox(s interface{ Scan(...any) error }) (Box, error) {
	var b Box
	var ext *int64
	var enabled, take, skip, playCaller, playAt, temp, dialOut int
	var locked, until httpx.Time
	err := s.Scan(&b.ID, &b.Kind, &b.DepartmentID, &b.AccountID, &ext, &b.Number, &b.Name, &enabled, &take, &b.pinHash, &b.failures, &locked,
		&skip, &playCaller, &playAt, &b.Language, &temp, &until, &b.Delivery, &b.MailAddress,
		&b.Operator.Kind, &b.Operator.ID, &b.MaxMessages, &dialOut, &b.Transcripts, &b.CreatedAt, &b.UpdatedAt,
		&b.NewMessages, &b.TotalMessages, &b.SizeBytes)
	b.ExtensionID = ext
	b.TakeUnanswered, b.DialOut = take == 1, dialOut == 1
	b.Enabled, b.SkipPINOwnDevice, b.PlayCallerID, b.PlayReceivedAt, b.TemporaryGreeting = enabled == 1, skip == 1, playCaller == 1, playAt == 1, temp == 1
	b.LockedUntil, b.TemporaryUntil = timePtr(locked), timePtr(until)
	b.PINSet = b.pinHash != ""
	b.Members, b.Greetings = []string{}, []string{}
	return b, err
}

// fillBoxes adds the members and the greetings to boxes.
func fillBoxes(ctx context.Context, q store.Querier, boxes []Box) error {
	if len(boxes) == 0 {
		return nil
	}
	at := map[int64]int{}
	ids := make([]string, 0, len(boxes))
	for i, b := range boxes {
		at[b.ID] = i
		ids = append(ids, idText(b.ID))
	}
	in := strings.Join(ids, ",")
	rows, err := q.Query(ctx, `SELECT m.box_id, m.extension_id, CASE WHEN `+access.ExtensionInCompanySQL("m.extension_id", "b.department_id")+` THEN 1 ELSE 0 END
		FROM voicemail_box_members m JOIN voicemail_boxes b ON b.id = m.box_id WHERE m.box_id IN (`+in+`) ORDER BY m.box_id, m.extension_id`)
	if err != nil {
		return err
	}
	for rows.Next() {
		var box, ext int64
		var listens int
		if err := rows.Scan(&box, &ext, &listens); err != nil {
			rows.Close()
			return err
		}
		b := &boxes[at[box]]
		b.Members = append(b.Members, idText(ext))
		if listens == 1 {
			b.Listeners = append(b.Listeners, idText(ext))
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	rows, err = q.Query(ctx, `SELECT box_id, kind FROM voicemail_greetings WHERE box_id IN (`+in+`)`)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var box int64
		var kind string
		if err := rows.Scan(&box, &kind); err != nil {
			return err
		}
		boxes[at[box]].Greetings = append(boxes[at[box]].Greetings, kind)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	for i := range boxes {
		sortGreetings(boxes[i].Greetings)
	}
	return nil
}

func sortGreetings(list []string) {
	rank := map[string]int{}
	for i, k := range GreetingKinds {
		rank[k] = i
	}
	for i := 1; i < len(list); i++ {
		for j := i; j > 0 && rank[list[j]] < rank[list[j-1]]; j-- {
			list[j], list[j-1] = list[j-1], list[j]
		}
	}
}

// BoxFilter narrows a list of boxes.
type BoxFilter struct {
	Kind         string
	DepartmentID int64
	// Search matches the number or the name.
	Search    string
	AccountID int64
}

// ownBoxSQL keeps an account's own box and the shared boxes its extension is
// a member of; it takes the account's id twice.
var ownBoxSQL = `(b.account_id = ? OR (b.kind = 'shared' AND EXISTS (SELECT 1 FROM voicemail_box_members x
	JOIN extensions member ON member.id = x.extension_id WHERE x.box_id = b.id AND member.account_id = ?
	AND ` + access.ExtensionInCompanySQL("x.extension_id", "b.department_id") + `)))`

// ListBoxes lists the boxes in scope, by number.
func ListBoxes(ctx context.Context, q store.Querier, scope access.Scope, f BoxFilter, limit, offset int) ([]Box, int, error) {
	scoped, args := scope.SQL("b.department_id")
	cond := "(b.extension_id IS NOT NULL OR b.account_id IS NOT NULL OR b.kind = 'shared') AND " + scoped
	if f.AccountID != 0 {
		cond = scoped + ` AND ` + ownBoxSQL
		args = append(args, f.AccountID, f.AccountID)
	}
	if f.Kind != "" {
		cond += ` AND b.kind = ?`
		args = append(args, f.Kind)
	}
	if f.DepartmentID != 0 {
		cond += ` AND b.department_id = ?`
		args = append(args, f.DepartmentID)
	}
	if f.Search != "" {
		like := "%" + store.EscapeLike(strings.ToLower(f.Search)) + "%"
		cond += ` AND (COALESCE(e.number, n.number, '') LIKE ? ESCAPE '\' OR ` + store.LowerFor(boxName, f.Search) + ` LIKE ? ESCAPE '\')`
		args = append(args, like, like)
	}
	var total int
	if err := q.QueryRow(ctx, `SELECT COUNT(*)`+boxFrom+` WHERE `+cond, args...).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("count boxes: %w", err)
	}
	rows, err := q.Query(ctx, `SELECT `+boxColumns+boxFrom+` WHERE `+cond+`
		ORDER BY length(COALESCE(e.number, n.number, '')), COALESCE(e.number, n.number, ''), b.id LIMIT ? OFFSET ?`, append(args, limit, offset)...)
	if err != nil {
		return nil, 0, fmt.Errorf("list boxes: %w", err)
	}
	out := []Box{}
	for rows.Next() {
		b, err := scanBox(rows)
		if err != nil {
			rows.Close()
			return nil, 0, err
		}
		out = append(out, b)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, 0, err
	}
	return out, total, fillBoxes(ctx, q, out)
}

// SeesBox reports whether an account reads a box: one of the departments in
// scope, its own, or a shared one its extension is a member of. accountID 0
// has the scope alone.
func SeesBox(ctx context.Context, q store.Querier, scope access.Scope, accountID, id int64) (bool, error) {
	scoped, args := scope.SQL("b.department_id")
	if accountID != 0 {
		scoped = `(` + scoped + ` OR ` + ownBoxSQL + `)`
		args = append(args, accountID, accountID)
	}
	var n int
	err := q.QueryRow(ctx, `SELECT COUNT(*) FROM voicemail_boxes b WHERE b.id = ? AND `+scoped, append([]any{id}, args...)...).Scan(&n)
	return n > 0, err
}

// ForwardTarget is a minimal view of an enabled mailbox that a caller may
// forward a voicemail message to without needing voicemail.view.
type ForwardTarget struct {
	ID     int64  `json:"id,string"`
	Number string `json:"number"`
	Name   string `json:"name"`
	Kind   string `json:"kind"`
}

// ListForwardTargets lists enabled mailboxes within scope (plus, when
// ownExtensionID > 0, that extension's own mailbox and, outside
// multi-company mode, the specific shared mailboxes it is a member of),
// ordered by number.
func ListForwardTargets(ctx context.Context, q store.Querier, scope access.Scope, ownExtensionID int64, multiCompany bool, source *Box, search string, limit, offset int) ([]ForwardTarget, int, error) {
	cond, args := forwardTargetCond(scope, ownExtensionID, multiCompany, source)
	if search != "" {
		like := "%" + store.EscapeLike(strings.ToLower(search)) + "%"
		cond += ` AND (COALESCE(e.number, n.number, '') LIKE ? ESCAPE '\' OR ` + store.LowerFor("CASE WHEN b.kind = 'extension' THEN COALESCE(e.name, '') ELSE b.name END", search) + ` LIKE ? ESCAPE '\')`
		args = append(args, like, like)
	}
	var total int
	if err := q.QueryRow(ctx, `SELECT COUNT(*)`+boxFrom+` WHERE `+cond, args...).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("count forward targets: %w", err)
	}
	rows, err := q.Query(ctx,
		`SELECT b.id, COALESCE(e.number, n.number, ''), CASE WHEN b.kind = 'extension' THEN COALESCE(e.name, '') ELSE b.name END, b.kind`+
			boxFrom+` WHERE `+cond+`
		ORDER BY length(COALESCE(e.number, n.number, '')), COALESCE(e.number, n.number, ''), b.id LIMIT ? OFFSET ?`,
		append(args, limit, offset)...)
	if err != nil {
		return nil, 0, fmt.Errorf("list forward targets: %w", err)
	}
	defer rows.Close()
	out := []ForwardTarget{}
	for rows.Next() {
		var t ForwardTarget
		if err := rows.Scan(&t.ID, &t.Number, &t.Name, &t.Kind); err != nil {
			return nil, 0, err
		}
		out = append(out, t)
	}
	return out, total, rows.Err()
}

// IsForwardTarget reports whether ListForwardTargets lists the box for the
// same scope, extension and source.
func IsForwardTarget(ctx context.Context, q store.Querier, scope access.Scope, ownExtensionID int64, multiCompany bool, source *Box, box int64) (bool, error) {
	cond, args := forwardTargetCond(scope, ownExtensionID, multiCompany, source)
	var n int
	if err := q.QueryRow(ctx, `SELECT COUNT(*)`+boxFrom+` WHERE `+cond+` AND b.id = ?`, append(args, box)...).Scan(&n); err != nil {
		return false, fmt.Errorf("check a forward target: %w", err)
	}
	return n > 0, nil
}

// forwardTargetCond is the condition on the boxes ListForwardTargets lists.
func forwardTargetCond(scope access.Scope, ownExtensionID int64, multiCompany bool, source *Box) (string, []any) {
	scoped, args := scope.SQL("b.department_id")
	if !scope.All && ownExtensionID > 0 {
		if multiCompany {
			scoped = "(" + scoped + " OR b.extension_id = ?)"
			args = append(args, ownExtensionID)
		} else {
			scoped = "(" + scoped + " OR b.extension_id = ? OR EXISTS (SELECT 1 FROM voicemail_box_members m WHERE m.box_id = b.id AND m.extension_id = ?))"
			args = append(args, ownExtensionID, ownExtensionID)
		}
	}
	cond := "b.enabled = 1 AND (b.extension_id IS NOT NULL OR b.kind = 'shared') AND COALESCE(e.hide_in_phonebook, 0) = 0 AND " + scoped
	if source != nil {
		cond += " AND b.id <> ?"
		args = append(args, source.ID)
		if multiCompany {
			cond += " AND b.department_id = ?"
			args = append(args, source.DepartmentID)
		}
	}
	return cond, args
}

// GetBox reads one box.
func GetBox(ctx context.Context, q store.Querier, id int64) (Box, error) {
	b, err := scanBox(q.QueryRow(ctx, `SELECT `+boxColumns+boxFrom+` WHERE b.id = ?`, id))
	if isNoRows(err) {
		return b, ErrBoxNotFound
	}
	if err != nil {
		return b, err
	}
	list := []Box{b}
	if err := fillBoxes(ctx, q, list); err != nil {
		return b, err
	}
	return list[0], nil
}

// BoxOfExtension reads the box of an extension; ErrNoBox when it has none
// yet.
func BoxOfExtension(ctx context.Context, q store.Querier, extensionID int64) (Box, error) {
	var id int64
	err := q.QueryRow(ctx, `SELECT id FROM voicemail_boxes WHERE extension_id = ?`, extensionID).Scan(&id)
	if isNoRows(err) {
		return Box{}, ErrNoBox
	}
	if err != nil {
		return Box{}, err
	}
	return GetBox(ctx, q, id)
}

// allBoxes reads every box with an owner, for the engine's snapshot.
func allBoxes(ctx context.Context, q store.Querier) ([]Box, error) {
	rows, err := q.Query(ctx, `SELECT `+boxColumns+boxFrom+` WHERE b.extension_id IS NOT NULL OR b.kind = 'shared' ORDER BY b.id`)
	if err != nil {
		return nil, err
	}
	var out []Box
	for rows.Next() {
		b, err := scanBox(rows)
		if err != nil {
			rows.Close()
			return nil, err
		}
		out = append(out, b)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return out, fillBoxes(ctx, q, out)
}

// SharedInput is a new shared box.
type SharedInput struct {
	Number       string
	Name         string
	DepartmentID int64
	Delivery     string
}

// CreateShared makes a shared box with its number in the number space.
func CreateShared(ctx context.Context, tx *store.Tx, in SharedInput, now time.Time) (int64, error) {
	name, err := cleanName(in.Name)
	if err != nil {
		return 0, err
	}
	if !validDelivery(in.Delivery) {
		return 0, ErrDelivery
	}
	if err := calling.CheckInternalNumber(ctx, tx, in.Number, in.DepartmentID); err != nil {
		return 0, err
	}
	ts := store.TimeValue(now)
	id, err := tx.Insert(ctx, `INSERT INTO voicemail_boxes (kind, department_id, name, delivery, skip_pin_own_device, created_at, updated_at)
		VALUES ('shared', ?, ?, ?, 0, ?, ?)`, in.DepartmentID, name, in.Delivery, ts, ts)
	if err != nil {
		return 0, err
	}
	if err := calling.Reserve(ctx, tx, in.Number, NumberKind, id, in.DepartmentID, func() time.Time { return now }); err != nil {
		return 0, err
	}
	return id, nil
}

// Patch changes a box; nil fields stay.
type Patch struct {
	Name              *string
	Number            *string
	Enabled           *bool
	TakeUnanswered    *bool
	SkipPINOwnDevice  *bool
	PlayCallerID      *bool
	PlayReceivedAt    *bool
	Language          *string
	TemporaryGreeting *bool
	// TemporaryUntil sets the end of the temporary greeting; a zero time
	// clears it.
	TemporaryUntil *httpx.Time
	Delivery       *string
	MailAddress    *string
	Operator       *calling.Destination
	MaxMessages    *int
	DialOut        *bool
	Members        *[]int64
}

// Empty reports a patch that changes nothing.
func (p Patch) Empty() bool {
	return p.Name == nil && p.Number == nil && p.Enabled == nil && p.TakeUnanswered == nil && p.SkipPINOwnDevice == nil && p.PlayCallerID == nil &&
		p.PlayReceivedAt == nil && p.Language == nil && p.TemporaryGreeting == nil && p.TemporaryUntil == nil &&
		p.Delivery == nil && p.MailAddress == nil && p.Operator == nil && p.MaxMessages == nil && p.DialOut == nil && p.Members == nil
}

// UpdateBox applies a patch. languages lists the language codes a box may
// take.
func UpdateBox(ctx context.Context, tx *store.Tx, b Box, p Patch, languages []string, now time.Time) error {
	if p.Name != nil || p.Number != nil || p.Members != nil {
		if b.Kind != BoxShared {
			return invalid("voicemail_shared_only")
		}
	}
	if p.DialOut != nil && *p.DialOut && b.Kind != BoxExtension {
		return ErrDialOutShared
	}
	if p.Name != nil {
		n, err := cleanName(*p.Name)
		if err != nil {
			return err
		}
		b.Name = n
	}
	if p.Number != nil && *p.Number != b.Number {
		if err := calling.CheckInternalNumber(ctx, tx, *p.Number, b.DepartmentID); err != nil {
			return err
		}
		if err := calling.Move(ctx, tx, NumberKind, b.ID, *p.Number, b.DepartmentID); err != nil {
			return err
		}
	}
	set := func(dst *bool, v *bool) {
		if v != nil {
			*dst = *v
		}
	}
	set(&b.Enabled, p.Enabled)
	set(&b.TakeUnanswered, p.TakeUnanswered)
	set(&b.SkipPINOwnDevice, p.SkipPINOwnDevice)
	set(&b.PlayCallerID, p.PlayCallerID)
	set(&b.PlayReceivedAt, p.PlayReceivedAt)
	set(&b.TemporaryGreeting, p.TemporaryGreeting)
	set(&b.DialOut, p.DialOut)
	if p.Language != nil {
		if *p.Language != "" && !contains(languages, *p.Language) {
			return ErrLanguage
		}
		b.Language = *p.Language
	}
	if p.TemporaryGreeting != nil && *p.TemporaryGreeting && b.TemporaryUntil != nil && !b.TemporaryUntil.After(now) {
		// Switched on again after its time was over, it starts without one
		b.TemporaryUntil = nil
	}
	if p.TemporaryUntil != nil {
		if p.TemporaryUntil.IsZero() {
			b.TemporaryUntil = nil
		} else {
			if !p.TemporaryUntil.After(now) {
				return ErrTemporaryUntil
			}
			b.TemporaryUntil = p.TemporaryUntil
		}
	}
	if p.Delivery != nil {
		if !validDelivery(*p.Delivery) {
			return ErrDelivery
		}
		b.Delivery = *p.Delivery
	}
	if p.MailAddress != nil {
		a := strings.TrimSpace(*p.MailAddress)
		if a != "" {
			parsed, err := mail.ParseAddress(a)
			if err != nil || parsed.Address != a || len(a) > 254 {
				return ErrMailAddress
			}
		}
		b.MailAddress = a
	}
	if p.Operator != nil {
		if !p.Operator.IsZero() {
			if err := checkDestinationIn(ctx, tx, *p.Operator, b.DepartmentID); err != nil {
				return err
			}
		}
		b.Operator = *p.Operator
	}
	if p.MaxMessages != nil {
		if *p.MaxMessages < 0 || *p.MaxMessages > 10000 {
			return ErrMaxMessages
		}
		b.MaxMessages = *p.MaxMessages
	}
	if p.Members != nil {
		if err := setMembers(ctx, tx, b, *p.Members); err != nil {
			return err
		}
	}
	_, err := tx.Exec(ctx, `UPDATE voicemail_boxes SET name = ?, enabled = ?, take_unanswered = ?, skip_pin_own_device = ?, play_caller_id = ?, play_received_at = ?,
		language = ?, temporary_greeting = ?, temporary_until = ?, delivery = ?, mail_address = ?, operator_kind = ?,
		operator_id = ?, max_messages = ?, dial_out = ?, updated_at = ? WHERE id = ?`,
		b.Name, boolInt(b.Enabled), boolInt(b.TakeUnanswered), boolInt(b.SkipPINOwnDevice), boolInt(b.PlayCallerID), boolInt(b.PlayReceivedAt), b.Language,
		boolInt(b.TemporaryGreeting), nullTime(b.TemporaryUntil), b.Delivery, b.MailAddress, b.Operator.Kind, b.Operator.ID,
		b.MaxMessages, boolInt(b.DialOut), store.TimeValue(now), b.ID)
	return err
}

// SetTranscripts changes whether the messages of a box get a transcript and
// returns the value before. UpdateBox leaves it alone, so a save that does
// not name it never brings an old value back. may is asked before a change.
func SetTranscripts(ctx context.Context, tx *store.Tx, boxID int64, value string, may func() error, now time.Time) (string, error) {
	if !contains(calling.TranscriptChoices, value) {
		return "", calling.ErrVoicemailTranscriptsInvalid
	}
	var before string
	err := tx.QueryRow(ctx, `SELECT transcripts FROM voicemail_boxes WHERE id = ?`, boxID).Scan(&before)
	if isNoRows(err) {
		return "", ErrBoxNotFound
	}
	if err != nil || before == value {
		return before, err
	}
	if err := may(); err != nil {
		return before, err
	}
	_, err = tx.Exec(ctx, `UPDATE voicemail_boxes SET transcripts = ?, updated_at = ? WHERE id = ?`, value, store.TimeValue(now), boxID)
	return before, err
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

// checkDestinationIn checks that a destination exists, and in multi-company
// mode that it lies in the box's department.
func checkDestinationIn(ctx context.Context, q store.Querier, d calling.Destination, departmentID int64) error {
	dept, err := calling.DestinationDepartment(ctx, q, d)
	if err != nil {
		return err
	}
	multi, err := access.MultiCompany(ctx, q)
	if err != nil {
		return err
	}
	if multi && dept != departmentID {
		return calling.ErrDestinationInvalid
	}
	return nil
}

// setMembers replaces the members of a shared box. Every member must be
// an extension; in multi-company mode one of the box's department.
func setMembers(ctx context.Context, tx *store.Tx, b Box, ids []int64) error {
	multi, err := access.MultiCompany(ctx, tx)
	if err != nil {
		return err
	}
	seen := map[int64]bool{}
	for _, id := range ids {
		if seen[id] {
			continue
		}
		seen[id] = true
		x, err := calling.GetExtension(ctx, tx, id)
		if err != nil {
			if errors.Is(err, calling.ErrExtensionNotFound) {
				return ErrMember
			}
			return err
		}
		if multi && x.DepartmentID != b.DepartmentID {
			return ErrMember
		}
	}
	if _, err := tx.Exec(ctx, `DELETE FROM voicemail_box_members WHERE box_id = ?`, b.ID); err != nil {
		return err
	}
	for id := range seen {
		if _, err := tx.Exec(ctx, `INSERT INTO voicemail_box_members (box_id, extension_id) VALUES (?, ?)`, b.ID, id); err != nil {
			return err
		}
	}
	return nil
}

// deleteBox removes a box's rows, its number and every reference to it,
// and returns the files to remove once the transaction is committed.
func deleteBox(ctx context.Context, tx *store.Tx, id int64) ([]string, calling.Released, error) {
	rel, err := calling.ReleaseDestination(ctx, tx, calling.Destination{Kind: KindVoicemail, ID: idText(id)})
	if err != nil {
		return nil, rel, err
	}
	if err := dropCopies(ctx, tx, `x.box_id = ?`, id); err != nil {
		return nil, rel, err
	}
	var files []string
	rows, err := tx.Query(ctx, `SELECT file FROM voicemail_messages WHERE box_id = ?`, id)
	if err != nil {
		return nil, rel, err
	}
	for rows.Next() {
		var f string
		if err := rows.Scan(&f); err != nil {
			rows.Close()
			return nil, rel, err
		}
		files = append(files, f)
	}
	rows.Close()
	rows, err = tx.Query(ctx, `SELECT folder FROM voicemail_greetings WHERE box_id = ?`, id)
	if err != nil {
		return nil, rel, err
	}
	for rows.Next() {
		var f string
		if err := rows.Scan(&f); err != nil {
			rows.Close()
			return nil, rel, err
		}
		files = append(files, f)
	}
	rows.Close()
	if err := calling.Release(ctx, tx, NumberKind, id); err != nil {
		return nil, rel, err
	}
	if _, err := tx.Exec(ctx, `UPDATE voicemail_messages SET forwarded_from_box_id = NULL WHERE forwarded_from_box_id = ?`, id); err != nil {
		return nil, rel, err
	}
	for _, t := range []string{"voicemail_messages", "voicemail_greetings", "voicemail_box_members"} {
		if _, err := tx.Exec(ctx, `DELETE FROM `+t+` WHERE box_id = ?`, id); err != nil {
			return nil, rel, err
		}
	}
	res, err := tx.Exec(ctx, `DELETE FROM voicemail_boxes WHERE id = ?`, id)
	if err != nil {
		return nil, rel, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return nil, rel, ErrBoxNotFound
	}
	return files, rel, nil
}

// releaseLeftBoxes lets go, in multi-company mode, of the box a person
// kept of an extension they held in a company they no longer belong to
// (#766): the box and its messages are the old company's and do not follow
// them. It loses its person, so housekeeping deletes it as an orphan, as
// it does the box of a deleted account. account limits it to one person, 0
// is everyone.
func releaseLeftBoxes(ctx context.Context, q store.Querier, account int64) error {
	query := `SELECT b.id, b.department_id, b.account_id FROM voicemail_boxes b
		WHERE b.kind = 'extension' AND b.extension_id IS NULL AND b.account_id IS NOT NULL
		AND NOT ` + access.AccountInCompanySQL("b.account_id", "b.department_id")
	var args []any
	if account != 0 {
		query += ` AND b.account_id = ?`
		args = append(args, account)
	}
	rows, err := q.Query(ctx, query, args...)
	if err != nil {
		return err
	}
	type left struct{ id, dept, account int64 }
	var list []left
	for rows.Next() {
		var l left
		if err := rows.Scan(&l.id, &l.dept, &l.account); err != nil {
			rows.Close()
			return err
		}
		list = append(list, l)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	for _, l := range list {
		if _, err := q.Exec(ctx, `UPDATE voicemail_boxes SET account_id = NULL WHERE id = ?`, l.id); err != nil {
			return err
		}
		if err := auditlog.Write(ctx, q, auditlog.Actor{Via: auditlog.ViaSystem}, auditlog.Entry{Action: "voicemail.box_released",
			TargetType: "voicemail_box", TargetID: idText(l.id), DepartmentID: l.dept,
			Details: map[string]any{"reason": "left_company", "account_id": idText(l.account)}}); err != nil {
			return err
		}
	}
	return nil
}

// orphanBoxes lists extension boxes with neither an extension nor an account.
func orphanBoxes(ctx context.Context, q store.Querier) ([]int64, error) {
	rows, err := q.Query(ctx, `SELECT id FROM voicemail_boxes WHERE kind = 'extension' AND extension_id IS NULL AND account_id IS NULL`)
	if err != nil {
		return nil, err
	}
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

// setPIN stores a PIN hash and clears the lockout.
func setPIN(ctx context.Context, q store.Querier, boxID int64, hash string, now time.Time) error {
	_, err := q.Exec(ctx, `UPDATE voicemail_boxes SET pin_hash = ?, pin_failures = 0, pin_lockouts = 0, locked_until = NULL WHERE id = ?`,
		hash, boxID)
	return err
}

// pinState is a box's PIN and lockout as the menu checks it.
type pinState struct {
	hash string
	// off says that the box is an extension's whose person's account is
	// disabled: no PIN opens it
	off      bool
	failures int
	locked   time.Time
}

func readPIN(ctx context.Context, q store.Querier, boxID int64) (pinState, error) {
	var p pinState
	var locked httpx.Time
	var off int
	err := q.QueryRow(ctx, `SELECT b.pin_hash, b.pin_failures, b.locked_until,
		(SELECT COUNT(*) FROM extensions x JOIN accounts a ON a.id = x.account_id WHERE x.id = b.extension_id AND a.status = 'disabled')
		FROM voicemail_boxes b WHERE b.id = ?`, boxID).Scan(&p.hash, &p.failures, &locked, &off)
	if isNoRows(err) {
		return p, ErrBoxNotFound
	}
	p.locked, p.off = locked.Time, off > 0
	return p, err
}

// takeTry counts a try before the PIN is compared, and reports false when
// the box has none left. The database counts, so calls that try at the same
// moment share the max tries and none is compared beyond them. A right PIN
// gives the tries back (pinPassed).
func takeTry(ctx context.Context, q store.Querier, boxID int64, max int, now time.Time) (bool, error) {
	res, err := q.Exec(ctx, `UPDATE voicemail_boxes SET pin_failures = pin_failures + 1
		WHERE id = ? AND pin_failures < ? AND (locked_until IS NULL OR locked_until <= ?)`, boxID, max, store.TimeValue(now))
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n > 0, err
}

// maxLockout is the longest a box stays locked after wrong PINs, unless
// the setting is longer.
const maxLockout = 24 * time.Hour

// lockoutAfter is how long a box is locked that was locked before times
// since its PIN was last entered right: twice as long each time. Whoever
// tries PINs day and night then gets one lockout a day, some thousand tries
// a year, instead of hundreds of tries a day.
func lockoutAfter(first time.Duration, before int) time.Duration {
	d := first
	for ; before > 0 && d < maxLockout; before-- {
		d *= 2
	}
	return max(first, min(d, maxLockout))
}

// lockSpent locks a box whose tries are used up, and reports whether this
// call locked it.
func lockSpent(ctx context.Context, q store.Querier, boxID int64, max int, lockout time.Duration, now time.Time) (bool, error) {
	var before int
	if err := q.QueryRow(ctx, `SELECT pin_lockouts FROM voicemail_boxes WHERE id = ?`, boxID).Scan(&before); err != nil {
		return false, err
	}
	res, err := q.Exec(ctx, `UPDATE voicemail_boxes SET pin_failures = 0, pin_lockouts = pin_lockouts + 1, locked_until = ? WHERE id = ? AND pin_failures >= ?`,
		store.TimeValue(now.Add(lockoutAfter(lockout, before))), boxID, max)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n > 0, err
}

// alarmLockouts is how many lockouts in a row, without the right PIN in
// between, are more than a person who forgot theirs.
const alarmLockouts = 3

// WrongPINs names the boxes in scope that are locked now after several
// lockouts in a row, as "name (number)".
func WrongPINs(ctx context.Context, q store.Querier, scope access.Scope, now time.Time) ([]string, error) {
	cond, args := scope.SQL("b.department_id")
	rows, err := q.Query(ctx, `SELECT COALESCE(e.number, n.number, ''), `+boxName+boxFrom+`
		WHERE b.pin_lockouts >= ? AND b.locked_until > ? AND `+cond+` ORDER BY b.id`,
		append([]any{alarmLockouts, store.TimeValue(now)}, args...)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var number, name string
		if err := rows.Scan(&number, &name); err != nil {
			return nil, err
		}
		switch {
		case name == "":
			name = number
		case number != "":
			name += " (" + number + ")"
		}
		out = append(out, name)
	}
	return out, rows.Err()
}

func pinPassed(ctx context.Context, q store.Querier, boxID int64) error {
	_, err := q.Exec(ctx, `UPDATE voicemail_boxes SET pin_failures = 0, pin_lockouts = 0, locked_until = NULL
		WHERE id = ? AND (pin_failures <> 0 OR pin_lockouts <> 0 OR locked_until IS NOT NULL)`, boxID)
	return err
}

// Unlock ends a box's lockout.
func Unlock(ctx context.Context, q store.Querier, boxID int64, now time.Time) error {
	_, err := q.Exec(ctx, `UPDATE voicemail_boxes SET pin_failures = 0, pin_lockouts = 0, locked_until = NULL WHERE id = ?`, boxID)
	return err
}

// messageColumns are the columns scanMessage reads.
const messageColumns = `m.id, m.box_id, m.call_id, m.caller_number, m.caller_name, m.caller_extension_id, m.received_at,
	m.duration_ms, m.size_bytes, m.file, m.heard_at, m.forwarded_from_box_id, COALESCE(m.transcript, ''), m.transcript_status,
	m.no_transcript, m.transcript_auto`

func scanMessage(s interface{ Scan(...any) error }) (Message, error) {
	var m Message
	var heard httpx.Time
	var never, auto int
	err := s.Scan(&m.ID, &m.BoxID, &m.CallID, &m.CallerNumber, &m.CallerName, &m.CallerExtensionID, &m.ReceivedAt,
		&m.DurationMS, &m.SizeBytes, &m.file, &heard, &m.ForwardedFromBoxID, &m.Transcript, &m.TranscriptStatus,
		&never, &auto)
	m.NoTranscript, m.TranscriptAuto = never == 1, auto == 1
	m.HeardAt = timePtr(heard)
	m.Heard = m.HeardAt != nil
	return m, err
}

// MessageFilter narrows a list of messages.
type MessageFilter struct {
	// Heard is "new", "heard" or "" for both.
	Heard string
	// Oldest lists the oldest first; else the newest first.
	Oldest bool
}

// ListMessages lists a box's messages.
func ListMessages(ctx context.Context, q store.Querier, boxID int64, f MessageFilter, limit, offset int) ([]Message, int, error) {
	cond := `m.box_id = ?`
	args := []any{boxID}
	switch f.Heard {
	case "new":
		cond += ` AND m.heard_at IS NULL`
	case "heard":
		cond += ` AND m.heard_at IS NOT NULL`
	}
	var total int
	if err := q.QueryRow(ctx, `SELECT COUNT(*) FROM voicemail_messages m WHERE `+cond, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	order := "DESC"
	if f.Oldest {
		order = "ASC"
	}
	rows, err := q.Query(ctx, `SELECT `+messageColumns+` FROM voicemail_messages m WHERE `+cond+
		` ORDER BY m.received_at `+order+`, m.id `+order+` LIMIT ? OFFSET ?`, append(args, limit, offset)...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	out := []Message{}
	for rows.Next() {
		m, err := scanMessage(rows)
		if err != nil {
			return nil, 0, err
		}
		out = append(out, m)
	}
	return out, total, rows.Err()
}

// MessagesWith lists what somebody left in the boxes an account reads
// itself, its own and the shared ones it is a member of, the newest first.
func MessagesWith(ctx context.Context, q store.Querier, account int64, with calling.With, limit int) ([]Message, int, error) {
	if account == 0 || with.None() {
		return nil, 0, nil
	}
	who, args := with.SQL("m.caller_number", "m.caller_extension_id", false)
	from := ` FROM voicemail_messages m WHERE ` + who + ` AND m.box_id IN (SELECT b.id` + boxFrom + ` WHERE ` + ownBoxSQL + `)`
	args = append(args, account, account)
	var total int
	if err := q.QueryRow(ctx, `SELECT COUNT(*)`+from, args...).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("count messages with somebody: %w", err)
	}
	rows, err := q.Query(ctx, `SELECT `+messageColumns+from+` ORDER BY m.received_at DESC, m.id DESC LIMIT ?`, append(args, limit)...)
	if err != nil {
		return nil, 0, fmt.Errorf("list messages with somebody: %w", err)
	}
	defer rows.Close()
	var out []Message
	for rows.Next() {
		m, err := scanMessage(rows)
		if err != nil {
			return nil, 0, err
		}
		out = append(out, m)
	}
	return out, total, rows.Err()
}

// GetMessage reads one message.
func GetMessage(ctx context.Context, q store.Querier, id int64) (Message, error) {
	m, err := scanMessage(q.QueryRow(ctx, `SELECT `+messageColumns+` FROM voicemail_messages m WHERE m.id = ?`, id))
	if isNoRows(err) {
		return m, ErrMessageNotFound
	}
	return m, err
}

// insertMessage stores a new message.
func insertMessage(ctx context.Context, q store.Querier, m Message) (int64, error) {
	var ext, from any
	if m.CallerExtensionID != nil {
		ext = *m.CallerExtensionID
	}
	if m.ForwardedFromBoxID != nil {
		from = *m.ForwardedFromBoxID
	}
	return q.Insert(ctx, `INSERT INTO voicemail_messages (box_id, call_id, caller_number, caller_name, caller_extension_id, received_at,
		duration_ms, size_bytes, file, forwarded_from_box_id, transcript_status, mail_waits, no_transcript, transcript_auto)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		m.BoxID, m.CallID, m.CallerNumber, m.CallerName, ext, store.TimeValue(m.ReceivedAt.Time), m.DurationMS, m.SizeBytes,
		m.file, from, m.TranscriptStatus, boolInt(m.mailWaits), boolInt(m.NoTranscript), boolInt(m.TranscriptAuto))
}

// setHeard marks a message heard or new.
func setHeard(ctx context.Context, q store.Querier, id int64, heard bool, by int64, now time.Time) error {
	if !heard {
		_, err := q.Exec(ctx, `UPDATE voicemail_messages SET heard_at = NULL, heard_by = NULL WHERE id = ?`, id)
		return err
	}
	var account any
	if by != 0 {
		account = by
	}
	_, err := q.Exec(ctx, `UPDATE voicemail_messages SET heard_at = ?, heard_by = ? WHERE id = ? AND heard_at IS NULL`, store.TimeValue(now), account, id)
	return err
}

// deleteMessage removes a message's row and returns its file.
func deleteMessage(ctx context.Context, q store.Querier, id int64) (string, error) {
	if err := dropCopies(ctx, q, `x.id = ?`, id); err != nil {
		return "", err
	}
	return deleteRow(ctx, q, id)
}

// deleteKeeping deletes a message and leaves its copy in the archive.
func deleteKeeping(ctx context.Context, q store.Querier, id int64) (string, error) {
	if err := archive.Keep(ctx, q, `x.id = ?`, id); err != nil {
		return "", err
	}
	return deleteRow(ctx, q, id)
}

// deleteRow deletes a message's row and returns its file.
func deleteRow(ctx context.Context, q store.Querier, id int64) (string, error) {
	var file string
	err := q.QueryRow(ctx, `SELECT file FROM voicemail_messages WHERE id = ?`, id).Scan(&file)
	if isNoRows(err) {
		return "", ErrMessageNotFound
	}
	if err != nil {
		return "", err
	}
	_, err = q.Exec(ctx, `DELETE FROM voicemail_messages WHERE id = ?`, id)
	return file, err
}

// greetingRow reads a greeting.
func greetingRow(ctx context.Context, q store.Querier, boxID int64, kind string) (Greeting, error) {
	var g Greeting
	err := q.QueryRow(ctx, `SELECT box_id, kind, source, duration_ms, created_at, folder, original FROM voicemail_greetings WHERE box_id = ? AND kind = ?`,
		boxID, kind).Scan(&g.BoxID, &g.Kind, &g.Source, &g.DurationMS, &g.CreatedAt, &g.folder, &g.original)
	if isNoRows(err) {
		return g, ErrGreetingNotFound
	}
	return g, err
}

// Greetings lists a box's greetings in the console's order.
func Greetings(ctx context.Context, q store.Querier, boxID int64) ([]Greeting, error) {
	rows, err := q.Query(ctx, `SELECT box_id, kind, source, duration_ms, created_at, folder, original FROM voicemail_greetings WHERE box_id = ?`, boxID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	byKind := map[string]Greeting{}
	for rows.Next() {
		var g Greeting
		if err := rows.Scan(&g.BoxID, &g.Kind, &g.Source, &g.DurationMS, &g.CreatedAt, &g.folder, &g.original); err != nil {
			return nil, err
		}
		byKind[g.Kind] = g
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	out := []Greeting{}
	for _, k := range GreetingKinds {
		if g, ok := byKind[k]; ok {
			out = append(out, g)
		}
	}
	return out, nil
}

// putGreeting stores a greeting and returns the folder of the one it
// replaced, "" when there was none.
func putGreeting(ctx context.Context, q store.Querier, g Greeting, by int64) (string, error) {
	old, err := greetingRow(ctx, q, g.BoxID, g.Kind)
	switch {
	case err == nil:
		if _, err := q.Exec(ctx, `DELETE FROM voicemail_greetings WHERE box_id = ? AND kind = ?`, g.BoxID, g.Kind); err != nil {
			return "", err
		}
	case errors.Is(err, ErrGreetingNotFound):
	default:
		return "", err
	}
	var account any
	if by != 0 {
		account = by
	}
	_, err = q.Exec(ctx, `INSERT INTO voicemail_greetings (box_id, kind, folder, original, source, duration_ms, created_by, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)`, g.BoxID, g.Kind, g.folder, g.original, g.Source, g.DurationMS, account, store.TimeValue(g.CreatedAt.Time))
	return old.folder, err
}

// deleteGreeting removes a greeting and returns its folder.
func deleteGreeting(ctx context.Context, q store.Querier, boxID int64, kind string) (string, error) {
	g, err := greetingRow(ctx, q, boxID, kind)
	if err != nil {
		return "", err
	}
	_, err = q.Exec(ctx, `DELETE FROM voicemail_greetings WHERE box_id = ? AND kind = ?`, boxID, kind)
	return g.folder, err
}

// usage is how much voicemail the server holds.
func usage(ctx context.Context, q store.Querier) (int64, int, error) {
	var bytes int64
	var n int
	err := q.QueryRow(ctx, `SELECT COALESCE(SUM(size_bytes), 0), COUNT(*) FROM voicemail_messages`).Scan(&bytes, &n)
	return bytes, n, err
}
