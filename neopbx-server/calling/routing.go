package calling

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"unicode/utf8"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/astconf"
	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/numbering"
)

// DIDs.

var didColumns = `d.id, d.number, d.trunk_id, d.department_id, d.name, d.show_name, d.destination_kind, d.destination_id, ` +
	hoursColumns("d") + `, d.created_at, d.updated_at`

func scanDID(s interface{ Scan(...any) error }) (DID, error) {
	var d DID
	var kind, dest string
	var h hoursScan
	err := s.Scan(append(append([]any{&d.ID, &d.Number, &d.TrunkID, &d.DepartmentID, &d.Name, &d.ShowName, &kind, &dest}, h.targets()...),
		&d.CreatedAt, &d.UpdatedAt)...)
	if kind != "" {
		d.Destination = &Destination{Kind: kind, ID: dest}
	}
	d.OfficeHours = h.hours()
	return d, err
}

// ListDIDs lists the DIDs in scope by number, of one trunk when trunkID
// is not 0.
func ListDIDs(ctx context.Context, q store.Querier, scope access.Scope, trunkID int64, limit, offset int) ([]DID, int, error) {
	cond, args := scope.SQL("d.department_id")
	if trunkID != 0 {
		cond += ` AND d.trunk_id = ?`
		args = append(args, trunkID)
	}
	total, err := count(ctx, q, `SELECT COUNT(*) FROM dids d WHERE `+cond, args...)
	if err != nil {
		return nil, 0, fmt.Errorf("count dids: %w", err)
	}
	rows, err := q.Query(ctx, `SELECT `+didColumns+` FROM dids d WHERE `+cond+` ORDER BY d.number LIMIT ? OFFSET ?`, append(args, limit, offset)...)
	if err != nil {
		return nil, 0, fmt.Errorf("list dids: %w", err)
	}
	defer rows.Close()
	out := []DID{}
	for rows.Next() {
		d, err := scanDID(rows)
		if err != nil {
			return nil, 0, err
		}
		out = append(out, d)
	}
	return out, total, rows.Err()
}

// GetDID reads one DID.
func GetDID(ctx context.Context, q store.Querier, id int64) (DID, error) {
	d, err := scanDID(q.QueryRow(ctx, `SELECT `+didColumns+` FROM dids d WHERE d.id = ?`, id))
	if isNoRows(err) {
		return d, ErrDIDNotFound
	}
	return d, err
}

// showName is a ShowName as it is stored: "" is off.
func showName(s string) string {
	if s == "" {
		return string(engine.ShowNameOff)
	}
	return s
}

func checkDID(ctx context.Context, q store.Querier, d DID) error {
	if !numbering.ValidE164(d.Number) {
		return ErrPhoneNumberInvalid
	}
	if d.Name != "" {
		if err := checkName(d.Name); err != nil {
			return err
		}
	}
	if !slices.Contains(engine.ShowNames, engine.ShowName(showName(d.ShowName))) {
		return ErrShowNameInvalid
	}
	if err := checkDepartment(ctx, q, d.DepartmentID); err != nil {
		return err
	}
	if _, err := GetTrunk(ctx, q, d.TrunkID); err != nil {
		return err
	}
	n, err := count(ctx, q, `SELECT COUNT(*) FROM dids WHERE number = ? AND id <> ?`, d.Number, d.ID)
	if err != nil {
		return err
	}
	if n > 0 {
		return ErrDIDTaken
	}
	if err := d.OfficeHours.Check(ctx, q, d.DepartmentID); err != nil {
		return err
	}
	return checkDestinationIn(ctx, q, d.Destination, d.DepartmentID)
}

func destParts(d *Destination) (string, string) {
	if d == nil {
		return "", ""
	}
	return d.Kind, d.ID
}

// CreateDID adds a DID.
func (s *Store) CreateDID(ctx context.Context, tx *store.Tx, d DID) (int64, error) {
	id, err := s.insertDID(ctx, tx, d)
	if err != nil {
		return 0, err
	}
	d.ID = id
	return id, s.didsCreated(ctx, tx, []DID{d})
}

// insertDID checks and writes a DID, without the OnDIDsCreated hooks.
func (s *Store) insertDID(ctx context.Context, tx *store.Tx, d DID) (int64, error) {
	if err := checkDID(ctx, tx, d); err != nil {
		return 0, err
	}
	kind, dest := destParts(d.Destination)
	now := store.TimeValue(s.now())
	args := append([]any{d.Number, d.TrunkID, d.DepartmentID, d.Name, showName(d.ShowName), kind, dest}, d.OfficeHours.values()...)
	id, err := tx.Insert(ctx, `INSERT INTO dids (number, trunk_id, department_id, name, show_name, destination_kind, destination_id,
		schedule_id, closed_kind, closed_id, break_kind, break_id, holiday_kind, holiday_id, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`, append(args, now, now)...)
	if err != nil {
		return 0, err
	}
	return id, nil
}

// UpdateDID saves a DID.
func (s *Store) UpdateDID(ctx context.Context, tx *store.Tx, d DID) error {
	if err := checkDID(ctx, tx, d); err != nil {
		return err
	}
	kind, dest := destParts(d.Destination)
	args := append([]any{d.Number, d.TrunkID, d.DepartmentID, d.Name, showName(d.ShowName), kind, dest}, d.OfficeHours.values()...)
	_, err := tx.Exec(ctx, `UPDATE dids SET number = ?, trunk_id = ?, department_id = ?, name = ?, show_name = ?, destination_kind = ?,
		destination_id = ?, schedule_id = ?, closed_kind = ?, closed_id = ?, break_kind = ?, break_id = ?, holiday_kind = ?,
		holiday_id = ?, updated_at = ? WHERE id = ?`, append(args, store.TimeValue(s.now()), d.ID)...)
	if err != nil {
		return err
	}
	return s.directoryWritten(ctx, tx)
}

// DeleteDID removes a DID with its inbound rules.
func (s *Store) DeleteDID(ctx context.Context, tx *store.Tx, id int64) error {
	if _, err := tx.Exec(ctx, `DELETE FROM inbound_rules WHERE did_id = ?`, id); err != nil {
		return err
	}
	res, err := tx.Exec(ctx, `DELETE FROM dids WHERE id = ?`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrDIDNotFound
	}
	return nil
}

// Inbound rules.

var inboundColumns = `r.id, r.did_id, r.department_id, r.position, r.name, r.caller_pattern,
	r.destination_kind, r.destination_id, ` + hoursColumns("r") + `, r.created_at, r.updated_at`

func scanInbound(s interface{ Scan(...any) error }) (InboundRule, error) {
	var r InboundRule
	var h hoursScan
	err := s.Scan(append(append([]any{&r.ID, &r.DIDID, &r.DepartmentID, &r.Position, &r.Name, &r.CallerPattern,
		&r.Destination.Kind, &r.Destination.ID}, h.targets()...), &r.CreatedAt, &r.UpdatedAt)...)
	r.OfficeHours = h.hours()
	return r, err
}

// ListInboundRules lists the inbound rules in scope, of one DID when didID
// is not 0, by DID and position.
func ListInboundRules(ctx context.Context, q store.Querier, scope access.Scope, didID int64, limit, offset int) ([]InboundRule, int, error) {
	cond, args := scope.SQL("r.department_id")
	if didID != 0 {
		cond += ` AND r.did_id = ?`
		args = append(args, didID)
	}
	total, err := count(ctx, q, `SELECT COUNT(*) FROM inbound_rules r WHERE `+cond, args...)
	if err != nil {
		return nil, 0, fmt.Errorf("count inbound rules: %w", err)
	}
	rows, err := q.Query(ctx, `SELECT `+inboundColumns+` FROM inbound_rules r WHERE `+cond+
		` ORDER BY r.did_id, r.position, r.id LIMIT ? OFFSET ?`, append(args, limit, offset)...)
	if err != nil {
		return nil, 0, fmt.Errorf("list inbound rules: %w", err)
	}
	defer rows.Close()
	out := []InboundRule{}
	for rows.Next() {
		r, err := scanInbound(rows)
		if err != nil {
			return nil, 0, err
		}
		out = append(out, r)
	}
	return out, total, rows.Err()
}

// GetInboundRule reads one inbound rule.
func GetInboundRule(ctx context.Context, q store.Querier, id int64) (InboundRule, error) {
	r, err := scanInbound(q.QueryRow(ctx, `SELECT `+inboundColumns+` FROM inbound_rules r WHERE r.id = ?`, id))
	if isNoRows(err) {
		return r, ErrRuleNotFound
	}
	return r, err
}

func checkInbound(ctx context.Context, q store.Querier, r *InboundRule) error {
	if r.Name != "" {
		if err := checkName(r.Name); err != nil {
			return err
		}
	}
	if !numbering.ValidPattern(r.CallerPattern) {
		return ErrPatternInvalid
	}
	if r.Position < 0 || r.Position > 10000 {
		return ErrRuleInvalid
	}
	d, err := GetDID(ctx, q, r.DIDID)
	if err != nil {
		return err
	}
	r.DepartmentID = d.DepartmentID
	if err := r.OfficeHours.Check(ctx, q, d.DepartmentID); err != nil {
		return err
	}
	return checkDestinationIn(ctx, q, &r.Destination, d.DepartmentID)
}

// CreateInboundRule adds an inbound rule. Its department is its DID's.
func (s *Store) CreateInboundRule(ctx context.Context, tx *store.Tx, r InboundRule) (int64, error) {
	if err := checkInbound(ctx, tx, &r); err != nil {
		return 0, err
	}
	now := store.TimeValue(s.now())
	args := append([]any{r.DIDID, r.DepartmentID, r.Position, r.Name, r.CallerPattern, r.Destination.Kind, r.Destination.ID},
		r.OfficeHours.values()...)
	return tx.Insert(ctx, `INSERT INTO inbound_rules (did_id, department_id, position, name, caller_pattern,
		destination_kind, destination_id, schedule_id, closed_kind, closed_id, break_kind, break_id, holiday_kind, holiday_id,
		created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`, append(args, now, now)...)
}

// UpdateInboundRule saves an inbound rule.
func (s *Store) UpdateInboundRule(ctx context.Context, tx *store.Tx, r InboundRule) error {
	if err := checkInbound(ctx, tx, &r); err != nil {
		return err
	}
	args := append([]any{r.DIDID, r.DepartmentID, r.Position, r.Name, r.CallerPattern, r.Destination.Kind, r.Destination.ID},
		r.OfficeHours.values()...)
	_, err := tx.Exec(ctx, `UPDATE inbound_rules SET did_id = ?, department_id = ?, position = ?, name = ?, caller_pattern = ?,
		destination_kind = ?, destination_id = ?, schedule_id = ?, closed_kind = ?, closed_id = ?, break_kind = ?, break_id = ?,
		holiday_kind = ?, holiday_id = ?, updated_at = ? WHERE id = ?`, append(args, store.TimeValue(s.now()), r.ID)...)
	return err
}

// DeleteInboundRule removes an inbound rule.
func (s *Store) DeleteInboundRule(ctx context.Context, tx *store.Tx, id int64) error {
	res, err := tx.Exec(ctx, `DELETE FROM inbound_rules WHERE id = ?`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrRuleNotFound
	}
	return nil
}

// Outbound rules.

const outboundColumns = `r.id, r.department_id, r.position, r.name, r.prefix, r.min_length, r.max_length, r.extensions,
	r.strip_digits, r.prepend, r.trunk_ids, r.shown, r.caller_id, r.created_at, r.updated_at`

func scanOutbound(s interface{ Scan(...any) error }) (OutboundRule, error) {
	var r OutboundRule
	var dept *int64
	var trunks, shown string
	err := s.Scan(&r.ID, &dept, &r.Position, &r.Name, &r.Prefix, &r.MinLength, &r.MaxLength, &r.Extensions,
		&r.StripDigits, &r.Prepend, &trunks, &shown, &r.CallerID, &r.CreatedAt, &r.UpdatedAt)
	if err != nil {
		return r, err
	}
	r.DepartmentID, r.Shows = dept, shown
	if r.Shows == "" {
		r.Shows = ShowsExtension
	}
	if err := json.Unmarshal([]byte(trunks), &r.TrunkIDs); err != nil {
		return r, fmt.Errorf("outbound rule %d trunks: %w", r.ID, err)
	}
	if r.TrunkIDs == nil {
		r.TrunkIDs = []string{}
	}
	return r, nil
}

// outboundScope is the condition for the outbound rules a scope sees:
// the server's rules, which apply to every department, and the rules of
// its departments.
func outboundScope(scope access.Scope) (string, []any) {
	if scope.All {
		return "1=1", nil
	}
	cond, args := scope.SQL("r.department_id")
	if scope.None() {
		return "1=0", nil
	}
	return "(r.department_id IS NULL OR " + cond + ")", args
}

func listOutboundRules(ctx context.Context, q store.Querier, scope access.Scope) ([]OutboundRule, error) {
	list, _, err := ListOutboundRules(ctx, q, scope, 100000, 0)
	return list, err
}

// ListOutboundRules lists the outbound rules a scope sees, in the order
// they are tried.
func ListOutboundRules(ctx context.Context, q store.Querier, scope access.Scope, limit, offset int) ([]OutboundRule, int, error) {
	cond, args := outboundScope(scope)
	total, err := count(ctx, q, `SELECT COUNT(*) FROM outbound_rules r WHERE `+cond, args...)
	if err != nil {
		return nil, 0, fmt.Errorf("count outbound rules: %w", err)
	}
	rows, err := q.Query(ctx, `SELECT `+outboundColumns+` FROM outbound_rules r WHERE `+cond+
		` ORDER BY r.position, r.id LIMIT ? OFFSET ?`, append(args, limit, offset)...)
	if err != nil {
		return nil, 0, fmt.Errorf("list outbound rules: %w", err)
	}
	defer rows.Close()
	out := []OutboundRule{}
	for rows.Next() {
		r, err := scanOutbound(rows)
		if err != nil {
			return nil, 0, err
		}
		out = append(out, r)
	}
	return out, total, rows.Err()
}

// GetOutboundRule reads one outbound rule.
func GetOutboundRule(ctx context.Context, q store.Querier, id int64) (OutboundRule, error) {
	r, err := scanOutbound(q.QueryRow(ctx, `SELECT `+outboundColumns+` FROM outbound_rules r WHERE r.id = ?`, id))
	if isNoRows(err) {
		return r, ErrRuleNotFound
	}
	return r, err
}

var (
	reDialPrefix  = regexp.MustCompile(`^[0-9*#+]{0,20}$`)
	reExtRanges   = regexp.MustCompile(`^[0-9]{1,8}(-[0-9]{1,8})?(,[0-9]{1,8}(-[0-9]{1,8})?)*$`)
	reDialPrepend = regexp.MustCompile(`^[0-9+]{0,20}$`)
)

func checkOutbound(ctx context.Context, q store.Querier, r OutboundRule) error {
	if err := checkName(r.Name); err != nil {
		return err
	}
	if !reDialPrefix.MatchString(r.Prefix) || !reDialPrepend.MatchString(r.Prepend) ||
		(r.Extensions != "" && !reExtRanges.MatchString(r.Extensions)) {
		return ErrRuleInvalid
	}
	if r.MinLength < 0 || r.MaxLength < 0 || r.MaxLength > 32 || (r.MaxLength != 0 && r.MaxLength < r.MinLength) ||
		r.StripDigits < 0 || r.StripDigits > 20 || r.Position < 0 || r.Position > 10000 {
		return ErrRuleInvalid
	}
	if len(r.TrunkIDs) == 0 || len(r.TrunkIDs) > 5 {
		return ErrRuleInvalid
	}
	seen := map[string]bool{}
	var trunks []Trunk
	multi, err := access.MultiCompany(ctx, q)
	if err != nil {
		return err
	}
	for _, id := range r.TrunkIDs {
		if seen[id] {
			return ErrRuleInvalid
		}
		seen[id] = true
		if bridge, is := strings.CutPrefix(id, "b"); is {
			if err := checkBridgeRoute(ctx, q, bridge, r.DepartmentID, multi); err != nil {
				return err
			}
			continue
		}
		n, ok := parseID(id)
		if !ok {
			return ErrRuleInvalid
		}
		t, err := GetTrunk(ctx, q, n)
		if err != nil {
			return err
		}
		if r.DepartmentID != nil && !TrunkOpenTo(t, *r.DepartmentID, multi) {
			// A department's rule may only use trunks the department may use.
			return ErrTrunkNotAssigned
		}
		trunks = append(trunks, t)
	}
	if err := checkShown(ctx, q, r, trunks, multi); err != nil {
		return err
	}
	if r.DepartmentID != nil {
		return checkDepartment(ctx, q, *r.DepartmentID)
	}
	return nil
}

// checkBridgeRoute checks a bridge an outbound rule names as "b<id>"
// (#443): it exists, and a department's rule names only one its people may
// call across.
func checkBridgeRoute(ctx context.Context, q store.Querier, id string, dept *int64, multi bool) error {
	n, ok := parseID(id)
	if !ok {
		return ErrRuleInvalid
	}
	var own *int64
	err := q.QueryRow(ctx, `SELECT department_id FROM bridges WHERE id = ?`, n).Scan(&own)
	if isNoRows(err) {
		return ErrTrunkNotFound
	}
	if err != nil {
		return err
	}
	if dept != nil && (own == nil && multi || own != nil && *own != *dept) {
		return ErrTrunkNotAssigned
	}
	return nil
}

// engineShown is what the rule shows as the engine and the store name it.
func (r OutboundRule) engineShown() string {
	if r.Shows == ShowsExtension {
		return engine.ShownExtension
	}
	return r.Shows
}

// checkShown refuses a caller ID the rule's lines cannot show: a number is
// one of a line of the rule (its main number or a DID on it), and for a
// department's rule none of another department's, nor in multi-company mode
// one the engine would not take for the company's (engine.Routing's
// ownsNumber), so no rule shows a number its people do not own (#346).
func checkShown(ctx context.Context, q store.Querier, r OutboundRule, trunks []Trunk, multi bool) error {
	switch r.Shows {
	case ShowsExtension, ShowsMain:
		if r.CallerID != "" {
			return ErrRuleCallerID
		}
		return nil
	case ShowsNumber:
	default:
		return ErrRuleInvalid
	}
	for _, t := range trunks {
		var dept *int64
		err := q.QueryRow(ctx, `SELECT department_id FROM dids WHERE number = ? AND trunk_id = ?`, r.CallerID, t.ID).Scan(&dept)
		if err != nil && !isNoRows(err) {
			return err
		}
		if err != nil && (r.CallerID == "" || r.CallerID != t.MainNumber) {
			continue
		}
		switch {
		case r.DepartmentID == nil:
			// The engine asks whose number it is for each caller
			return nil
		case dept != nil:
			if *dept == *r.DepartmentID {
				return nil
			}
		case !multi, len(t.Departments) == 1 && t.Departments[0].DepartmentID == *r.DepartmentID:
			return nil
		}
	}
	return ErrRuleCallerID
}

func (s *Store) writeOutbound(ctx context.Context, tx *store.Tx, r OutboundRule, insert bool) (int64, error) {
	if r.Shows == "" {
		r.Shows = ShowsExtension
	}
	if err := checkOutbound(ctx, tx, r); err != nil {
		return 0, err
	}
	if err := checkOutsideLine(ctx, tx, r, insert); err != nil {
		return 0, err
	}
	trunks, err := json.Marshal(r.TrunkIDs)
	if err != nil {
		return 0, err
	}
	now := store.TimeValue(s.now())
	if insert {
		return tx.Insert(ctx, `INSERT INTO outbound_rules (department_id, position, name, prefix, min_length, max_length,
			extensions, strip_digits, prepend, trunk_ids, shown, caller_id, created_at, updated_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			r.DepartmentID, r.Position, r.Name, r.Prefix, r.MinLength, r.MaxLength, r.Extensions, r.StripDigits, r.Prepend,
			string(trunks), r.engineShown(), r.CallerID, now, now)
	}
	_, err = tx.Exec(ctx, `UPDATE outbound_rules SET department_id = ?, position = ?, name = ?, prefix = ?, min_length = ?,
		max_length = ?, extensions = ?, strip_digits = ?, prepend = ?, trunk_ids = ?, shown = ?, caller_id = ?,
		updated_at = ? WHERE id = ?`,
		r.DepartmentID, r.Position, r.Name, r.Prefix, r.MinLength, r.MaxLength, r.Extensions, r.StripDigits, r.Prepend,
		string(trunks), r.engineShown(), r.CallerID, now, r.ID)
	return r.ID, err
}

// checkOutsideLine refuses a rule whose outside line would make internal
// numbers read as emergency numbers that did not before (P153): the
// refusal names them.
func checkOutsideLine(ctx context.Context, tx *store.Tx, r OutboundRule, insert bool) error {
	if err := lockNumbering(ctx, tx); err != nil {
		return err
	}
	before, err := outsideRules(ctx, tx)
	if err != nil {
		return err
	}
	after := slices.DeleteFunc(slices.Clone(before), func(o engine.OutboundRule) bool { return !insert && o.ID == idText(r.ID) })
	if r.StripDigits > 0 {
		er := engine.OutboundRule{ID: idText(r.ID), Prefix: r.Prefix, StripDigits: r.StripDigits, Prepend: r.Prepend}
		if r.DepartmentID != nil {
			er.DepartmentID = idText(*r.DepartmentID)
		}
		after = append(after, er)
	}
	// The failsafe holds one step per different outside line (P153a).
	if n := outsideLineCount(after); n > astconf.MaxOutsideLines && n > outsideLineCount(before) {
		return ErrTooManyOutsideLines
	}
	b, err := newNumberReader(ctx, tx, nil, before)
	if err != nil {
		return err
	}
	a, err := newNumberReader(ctx, tx, b.plan, after)
	if err != nil {
		return err
	}
	// In multi-company mode a company's rule names its own numbers only.
	var own *int64
	if multi, err := access.MultiCompany(ctx, tx); err != nil {
		return err
	} else if multi {
		own = r.DepartmentID
	}
	return newClashes(ctx, tx, b, a, "rule_numbers_emergency", own, true)
}

// CreateOutboundRule adds an outbound rule.
func (s *Store) CreateOutboundRule(ctx context.Context, tx *store.Tx, r OutboundRule) (int64, error) {
	return s.writeOutbound(ctx, tx, r, true)
}

// UpdateOutboundRule saves an outbound rule.
func (s *Store) UpdateOutboundRule(ctx context.Context, tx *store.Tx, r OutboundRule) error {
	_, err := s.writeOutbound(ctx, tx, r, false)
	return err
}

// DeleteOutboundRule removes an outbound rule.
func (s *Store) DeleteOutboundRule(ctx context.Context, tx *store.Tx, id int64) error {
	res, err := tx.Exec(ctx, `DELETE FROM outbound_rules WHERE id = ?`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrRuleNotFound
	}
	return nil
}

// Blocked numbers.

// ListBlockedNumbers lists the blocked numbers a scope sees: the server's
// and those of its departments.
func ListBlockedNumbers(ctx context.Context, q store.Querier, scope access.Scope, limit, offset int) ([]BlockedNumber, int, error) {
	cond, args := outboundScope(scope)
	total, err := count(ctx, q, `SELECT COUNT(*) FROM blocked_numbers r WHERE `+cond, args...)
	if err != nil {
		return nil, 0, err
	}
	rows, err := q.Query(ctx, `SELECT r.id, r.department_id, r.pattern, r.direction, r.note, r.created_at FROM blocked_numbers r
		WHERE `+cond+` ORDER BY r.pattern, r.id LIMIT ? OFFSET ?`, append(args, limit, offset)...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	out := []BlockedNumber{}
	for rows.Next() {
		var b BlockedNumber
		if err := rows.Scan(&b.ID, &b.DepartmentID, &b.Pattern, &b.Direction, &b.Note, &b.CreatedAt); err != nil {
			return nil, 0, err
		}
		out = append(out, b)
	}
	return out, total, rows.Err()
}

// GetBlockedNumber reads one blocked number.
func GetBlockedNumber(ctx context.Context, q store.Querier, id int64) (BlockedNumber, error) {
	var b BlockedNumber
	err := q.QueryRow(ctx, `SELECT id, department_id, pattern, direction, note, created_at FROM blocked_numbers WHERE id = ?`, id).
		Scan(&b.ID, &b.DepartmentID, &b.Pattern, &b.Direction, &b.Note, &b.CreatedAt)
	if isNoRows(err) {
		return b, ErrBlockNotFound
	}
	return b, err
}

// CreateBlockedNumber adds a blocked number or pattern.
func (s *Store) CreateBlockedNumber(ctx context.Context, tx *store.Tx, b BlockedNumber) (int64, error) {
	if !numbering.ValidPattern(b.Pattern) || b.Pattern == "*" {
		return 0, ErrPatternInvalid
	}
	switch b.Direction {
	case BlockInbound, BlockOutbound, BlockBoth:
	default:
		return 0, ErrRuleInvalid
	}
	if utf8.RuneCountInString(b.Note) > 200 || strings.ContainsFunc(b.Note, func(r rune) bool { return r < 0x20 }) {
		return 0, ErrRuleInvalid
	}
	if b.DepartmentID != nil {
		if err := checkDepartment(ctx, tx, *b.DepartmentID); err != nil {
			return 0, err
		}
	}
	return tx.Insert(ctx, `INSERT INTO blocked_numbers (department_id, pattern, direction, note, created_at) VALUES (?, ?, ?, ?, ?)`,
		b.DepartmentID, b.Pattern, b.Direction, b.Note, store.TimeValue(s.now()))
}

// DeleteBlockedNumber removes a blocked number.
func (s *Store) DeleteBlockedNumber(ctx context.Context, tx *store.Tx, id int64) error {
	res, err := tx.Exec(ctx, `DELETE FROM blocked_numbers WHERE id = ?`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrBlockNotFound
	}
	return nil
}

// Refused ranges.

// ListRefusedRanges lists the refused ranges by prefix.
func ListRefusedRanges(ctx context.Context, q store.Querier, limit, offset int) ([]RefusedRange, int, error) {
	total, err := count(ctx, q, `SELECT COUNT(*) FROM refused_ranges`)
	if err != nil {
		return nil, 0, err
	}
	rows, err := q.Query(ctx, `SELECT id, prefix, allowed, note, created_at FROM refused_ranges ORDER BY prefix LIMIT ? OFFSET ?`, limit, offset)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	out := []RefusedRange{}
	for rows.Next() {
		var r RefusedRange
		var allowed int
		if err := rows.Scan(&r.ID, &r.Prefix, &allowed, &r.Note, &r.CreatedAt); err != nil {
			return nil, 0, err
		}
		r.Allowed = allowed != 0
		out = append(out, r)
	}
	return out, total, rows.Err()
}

// CreateRefusedRange adds a refused range or, with Allowed, one whole
// number that stays reachable inside the ranges.
func (s *Store) CreateRefusedRange(ctx context.Context, tx *store.Tx, r RefusedRange) (int64, error) {
	if r.Allowed {
		plan, err := Plan(ctx, tx)
		if err != nil {
			return 0, err
		}
		if !plan.WholeNumber(r.Prefix) {
			return 0, ErrPhoneNumberInvalid
		}
	} else if r.Prefix = strings.ToLower(r.Prefix); !numbering.ValidRange(r.Prefix) {
		return 0, ErrPhoneNumberInvalid
	}
	if utf8.RuneCountInString(r.Note) > 200 || strings.ContainsFunc(r.Note, func(c rune) bool { return c < 0x20 }) {
		return 0, ErrRuleInvalid
	}
	n, err := count(ctx, tx, `SELECT COUNT(*) FROM refused_ranges WHERE prefix = ?`, r.Prefix)
	if err != nil {
		return 0, err
	}
	if n > 0 {
		return 0, ErrRangeTaken
	}
	return tx.Insert(ctx, `INSERT INTO refused_ranges (prefix, allowed, note, created_at) VALUES (?, ?, ?, ?)`, r.Prefix, boolInt(r.Allowed), r.Note, store.TimeValue(s.now()))
}

// GetRefusedRange reads a refused range or an always allowed number.
func GetRefusedRange(ctx context.Context, q store.Querier, id int64) (RefusedRange, error) {
	r := RefusedRange{ID: id}
	var allowed int
	err := q.QueryRow(ctx, `SELECT prefix, allowed, note, created_at FROM refused_ranges WHERE id = ?`, id).
		Scan(&r.Prefix, &allowed, &r.Note, &r.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return r, ErrRangeNotFound
	}
	r.Allowed = allowed != 0
	return r, err
}

// DeleteRefusedRange removes a refused range or an always allowed number.
func (s *Store) DeleteRefusedRange(ctx context.Context, tx *store.Tx, id int64) error {
	res, err := tx.Exec(ctx, `DELETE FROM refused_ranges WHERE id = ?`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrRangeNotFound
	}
	return nil
}

// SeedRefusedRanges adds the country's default refused ranges once per
// server and country. It runs at the start and when the server's country
// changes; an admin may remove them afterwards and they do not come back.
// What it adds goes into the audit log.
func (s *Store) SeedRefusedRanges(ctx context.Context) error {
	return s.db.InTx(ctx, func(tx *store.Tx) error {
		plan, err := Plan(ctx, tx)
		if err != nil {
			return err
		}
		added, err := s.seedCountryRanges(ctx, tx, plan)
		if err != nil || len(added.Refused)+len(added.Allowed) == 0 {
			return err
		}
		details := map[string]any{"country": plan.Country, "prefixes": added.Refused}
		if len(added.Allowed) > 0 {
			details["always_allowed"] = added.Allowed
		}
		return auditlog.Write(ctx, tx, auditlog.Actor{Via: auditlog.ViaSystem}, auditlog.Entry{Action: "refused_range.created",
			TargetType: "refused_range", Details: details})
	})
}

// SeedRefusedRangesIn is SeedRefusedRanges in a transaction of the
// caller's, without the audit entry.
func (s *Store) SeedRefusedRangesIn(ctx context.Context, tx *store.Tx) error {
	plan, err := Plan(ctx, tx)
	if err != nil {
		return err
	}
	_, err = s.seedCountryRanges(ctx, tx, plan)
	return err
}

// SeededRanges are the refused ranges and always allowed numbers a country
// added.
type SeededRanges struct{ Refused, Allowed []string }

// seedCountryRanges adds a country's default refused ranges and the numbers
// it allows inside them unless this server had them before, and returns
// what it added. KeyRangesSeeded lists the countries it had.
func (s *Store) seedCountryRanges(ctx context.Context, tx *store.Tx, plan *numbering.Plan) (SeededRanges, error) {
	var added SeededRanges
	done, err := config(ctx, tx, KeyRangesSeeded)
	if err != nil {
		return added, err
	}
	seeded := strings.FieldsFunc(done, func(r rune) bool { return r == ',' })
	if slices.Contains(seeded, plan.Country) {
		return added, nil
	}
	// A range an earlier country brought too (+881 is in every plan) is
	// there or was removed on purpose
	had := map[string]bool{}
	for _, c := range seeded {
		if p, err := numbering.Get(c); err == nil {
			for _, r := range slices.Concat(p.RefusedByDefault, p.AllowedByDefault) {
				had[r.Prefix] = true
			}
		}
	}
	add := func(ranges []numbering.Range, allowed bool) ([]string, error) {
		var out []string
		for _, r := range ranges {
			if had[r.Prefix] {
				continue
			}
			n, err := count(ctx, tx, `SELECT COUNT(*) FROM refused_ranges WHERE prefix = ?`, r.Prefix)
			if err != nil {
				return nil, err
			}
			if n > 0 {
				continue
			}
			if _, err := tx.Exec(ctx, `INSERT INTO refused_ranges (prefix, allowed, note, created_at) VALUES (?, ?, ?, ?)`,
				r.Prefix, boolInt(allowed), r.Note, store.TimeValue(s.now())); err != nil {
				return nil, err
			}
			out = append(out, r.Prefix)
		}
		return out, nil
	}
	if added.Refused, err = add(plan.RefusedByDefault, false); err != nil {
		return added, err
	}
	if added.Allowed, err = add(plan.AllowedByDefault, true); err != nil {
		return added, err
	}
	return added, setConfig(ctx, tx, KeyRangesSeeded, strings.Join(append(seeded, plan.Country), ","), s.now())
}

// Emergency settings.

// GetEmergency reads the server's and the departments' emergency
// settings.
func GetEmergency(ctx context.Context, q store.Querier) (EmergencySettings, error) {
	var e EmergencySettings
	plan, err := Plan(ctx, q)
	if err != nil {
		return e, err
	}
	e.Country = plan.Country
	e.Numbers = slices.Clone(plan.EmergencyPlan.Numbers)
	if e.AreaCode, err = config(ctx, q, KeyAreaCode); err != nil {
		return e, err
	}
	if e.TrunkID, err = config(ctx, q, KeyEmergencyTrunk); err != nil {
		return e, err
	}
	if e.CallerID, err = config(ctx, q, KeyEmergencyCallerID); err != nil {
		return e, err
	}
	if e.RingSeconds, err = emergencyRing(ctx, q); err != nil {
		return e, err
	}
	rows, err := q.Query(ctx, `SELECT department_id, trunk_id, caller_id FROM department_emergency ORDER BY department_id`)
	if err != nil {
		return e, err
	}
	defer rows.Close()
	e.Departments = []DepartmentEmergency{}
	for rows.Next() {
		var d DepartmentEmergency
		var trunk *int64
		if err := rows.Scan(&d.DepartmentID, &trunk, &d.CallerID); err != nil {
			return e, err
		}
		if trunk != nil {
			d.TrunkID = idText(*trunk)
		}
		e.Departments = append(e.Departments, d)
	}
	return e, rows.Err()
}

// emergencyRingDefault is NEOPBX_EMERGENCY_RING_SECONDS as the server
// read it at the start (SetEmergencyRingDefault).
var emergencyRingDefault atomic.Int64

// SetEmergencyRingDefault sets the ring time per line of emergency calls
// that holds while none is saved: NEOPBX_EMERGENCY_RING_SECONDS. A value
// outside astconf's bounds leaves astconf's default.
func SetEmergencyRingDefault(seconds int) {
	if seconds < astconf.MinEmergencyRingSeconds || seconds > astconf.MaxEmergencyRingSeconds {
		seconds = 0
	}
	emergencyRingDefault.Store(int64(seconds))
}

// emergencyRing is the ring time per line of emergency calls: the saved
// value, else the server's setting, else astconf's default.
func emergencyRing(ctx context.Context, q store.Querier) (int, error) {
	v, err := config(ctx, q, KeyEmergencyRing)
	if err != nil {
		return 0, err
	}
	if n, err := strconv.Atoi(strings.TrimSpace(v)); err == nil && n >= astconf.MinEmergencyRingSeconds && n <= astconf.MaxEmergencyRingSeconds {
		return n, nil
	}
	if n := int(emergencyRingDefault.Load()); n > 0 {
		return n, nil
	}
	return astconf.DefaultEmergencyRingSeconds, nil
}

// SetEmergencyRing saves the ring time per line of emergency calls,
// refused outside astconf's bounds: a time too short to put a call
// through would leave lines that work (#2264).
func (s *Store) SetEmergencyRing(ctx context.Context, tx *store.Tx, seconds int) error {
	if seconds < astconf.MinEmergencyRingSeconds || seconds > astconf.MaxEmergencyRingSeconds {
		return ErrEmergencyRingInvalid
	}
	return setConfig(ctx, tx, KeyEmergencyRing, strconv.Itoa(seconds), s.now())
}

// SetServerEmergency saves the server's country, area code, emergency
// trunk and caller ID.
func (s *Store) SetServerEmergency(ctx context.Context, tx *store.Tx, country, areaCode, trunkID, callerID string) error {
	_, err := s.ChangeServerCountry(ctx, tx, country, areaCode, trunkID, callerID)
	return err
}

// ChangeServerCountry is SetServerEmergency that also returns the refused
// ranges a new country added, for the audit log.
func (s *Store) ChangeServerCountry(ctx context.Context, tx *store.Tx, country, areaCode, trunkID, callerID string) (SeededRanges, error) {
	plan, err := numbering.Get(country)
	if err != nil {
		return SeededRanges{}, ErrCountryUnknown
	}
	if err := checkCountryChange(ctx, tx, plan); err != nil {
		return SeededRanges{}, err
	}
	if areaCode != "" && !reAreaCode.MatchString(areaCode) {
		return SeededRanges{}, ErrPhoneNumberInvalid
	}
	if err := checkE164(callerID); err != nil {
		return SeededRanges{}, err
	}
	if trunkID != "" {
		id, ok := parseID(trunkID)
		if !ok {
			return SeededRanges{}, ErrTrunkNotFound
		}
		t, err := GetTrunk(ctx, tx, id)
		if err != nil {
			return SeededRanges{}, err
		}
		// Only a new choice is refused: a line chosen before the check
		// keeps its place, and other settings still save (P42a)
		cur, err := config(ctx, tx, KeyEmergencyTrunk)
		if err != nil {
			return SeededRanges{}, err
		}
		if cur != trunkID && !carriesCallerID(t) {
			return SeededRanges{}, ErrEmergencyLineHidesCallerID
		}
		if callerID == "" {
			return SeededRanges{}, ErrPhoneNumberInvalid
		}
	}
	now := s.now()
	for k, v := range map[string]string{KeyCountry: country, KeyAreaCode: areaCode, KeyEmergencyTrunk: trunkID, KeyEmergencyCallerID: callerID} {
		if err := setConfig(ctx, tx, k, v, now); err != nil {
			return SeededRanges{}, err
		}
	}
	return s.seedCountryRanges(ctx, tx, plan)
}

// checkCountryChange refuses a new country while an internal number is
// one of its emergency numbers: the engine sends an emergency number to
// the emergency services before it looks for an extension, so a colleague
// at 144 would turn into a call for an ambulance.
func checkCountryChange(ctx context.Context, tx *store.Tx, plan *numbering.Plan) error {
	cur, err := config(ctx, tx, KeyCountry)
	if err != nil {
		return err
	}
	if cur == "" {
		cur = DefaultCountry
	}
	if cur == plan.Country {
		return nil
	}
	if err := lockNumbering(ctx, tx); err != nil {
		return err
	}
	// No internal number may read as one of the new country's emergency
	// numbers, also behind an outside line of a rule (P153); the refusal
	// names them. A clash the server holds already does not block it.
	old, err := numbering.Get(cur)
	if err != nil {
		return err
	}
	before, err := newNumberReader(ctx, tx, old, nil)
	if err != nil {
		return err
	}
	after, err := newNumberReader(ctx, tx, plan, before.rules)
	if err != nil {
		return err
	}
	if err := newClashes(ctx, tx, before, after, "country_numbers_taken", nil, false); err != nil {
		return err
	}
	// The new country may bring no dial code into a clash with its
	// emergency numbers: the engine would read them first, and such a
	// code never runs as itself. A clash the server holds already stays
	// listed and does not block the change.
	was, err := FeatureCodeClashes(ctx, tx, old)
	if err != nil {
		return err
	}
	clash, err := FeatureCodeClashes(ctx, tx, plan)
	if err != nil {
		return err
	}
	for _, c := range clash {
		if !slices.Contains(was, c) {
			return ErrCountryFeatureCodes
		}
	}
	for _, c := range countryChecks {
		if err := c(ctx, tx, old, plan); err != nil {
			return err
		}
	}
	return nil
}

// CountryCheck refuses a change of the server's country from old to plan
// for a reason a later part owns, such as a bridge whose prefix would take
// numbers of the new country (package bridges). It answers nil when it
// has nothing against the change.
type CountryCheck func(ctx context.Context, q store.Querier, old, plan *numbering.Plan) error

var countryChecks []CountryCheck

// RegisterCountryCheck adds a check that a change of the server's country
// asks under the numbering lock. Register in an init function.
func RegisterCountryCheck(c CountryCheck) { countryChecks = append(countryChecks, c) }

// noDigitFeatures are the features whose dial code takes nothing after it;
// every other code (pick-up, park, voicemail, listening in, hot desk)
// takes an extension's or a slot's digits.
var noDigitFeatures = map[string]bool{"status.available": true, "status.away": true, "status.dnd": true, "status.custom_1": true,
	"status.custom_2": true, "status.dnd_toggle": true, "forward.all_off": true, "forward.no_answer_off": true, "forward.busy_off": true, "voicemail.menu": true, engine.FeatureTake: true}

// FeatureTakesDigits reports whether a feature's dial code takes digits
// after it.
func FeatureTakesDigits(feature string) bool { return !noDigitFeatures[feature] }

// DialCodeClash is a saved dial code that clashes with the server's
// emergency numbers (numbering.Plan.CodeClash): dialling it calls the
// emergency services, so its feature never runs.
type DialCodeClash struct {
	Feature string `json:"feature"`
	Code    string `json:"code"`
}

// FeatureCodeClashes lists the saved dial codes that clash with the
// emergency numbers of the plan (the server's) and the sites' own
// countries, also behind the outside lines of the server's rules, by
// feature.
func FeatureCodeClashes(ctx context.Context, q store.Querier, plan *numbering.Plan) ([]DialCodeClash, error) {
	nr, err := newNumberReader(ctx, q, plan, nil)
	if err != nil {
		return nil, err
	}
	return featureCodeClashes(ctx, q, nr.plans, nr.rules)
}

// SetDepartmentEmergency saves a department's own emergency trunk and
// caller ID; both empty removes them.
func (s *Store) SetDepartmentEmergency(ctx context.Context, tx *store.Tx, d DepartmentEmergency) error {
	if err := checkDepartment(ctx, tx, d.DepartmentID); err != nil {
		return err
	}
	if err := checkE164(d.CallerID); err != nil {
		return err
	}
	if d.TrunkID == "" && d.CallerID == "" {
		_, err := tx.Exec(ctx, `DELETE FROM department_emergency WHERE department_id = ?`, d.DepartmentID)
		return err
	}
	var trunk *int64
	if d.TrunkID != "" {
		id, ok := parseID(d.TrunkID)
		if !ok {
			return ErrTrunkNotFound
		}
		t, err := GetTrunk(ctx, tx, id)
		if err != nil {
			return err
		}
		// Only a new choice is refused (P42a)
		var cur sql.NullInt64
		if err := tx.QueryRow(ctx, `SELECT trunk_id FROM department_emergency WHERE department_id = ?`, d.DepartmentID).Scan(&cur); err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		if !(cur.Valid && cur.Int64 == id) && !carriesCallerID(t) {
			return ErrEmergencyLineHidesCallerID
		}
		trunk = &id
	}
	_, err := tx.Exec(ctx, `INSERT INTO department_emergency (department_id, trunk_id, caller_id, updated_at) VALUES (?, ?, ?, ?)
		ON CONFLICT (department_id) DO UPDATE SET trunk_id = excluded.trunk_id, caller_id = excluded.caller_id, updated_at = excluded.updated_at`,
		d.DepartmentID, trunk, d.CallerID, store.TimeValue(s.now()))
	return err
}

// carriesCallerID reports whether a trunk can carry the emergency caller
// ID: one that sets the user in From needs P-Asserted-Identity
// (astconf.Trunk.CarriesCallerID). A trunk whose settings cannot be read
// is left to the trunk checks.
func carriesCallerID(t Trunk) bool {
	at, _, err := TrunkConfig(t, "", nil)
	return err != nil || at.CarriesCallerID()
}

// emergencyLine reports whether a trunk is the server's or a department's
// emergency line.
func emergencyLine(ctx context.Context, tx *store.Tx, id int64) (bool, error) {
	if v, err := config(ctx, tx, KeyEmergencyTrunk); err != nil {
		return false, err
	} else if v == idText(id) {
		return true, nil
	}
	n, err := count(ctx, tx, `SELECT COUNT(*) FROM department_emergency WHERE trunk_id = ?`, id)
	return n > 0, err
}
