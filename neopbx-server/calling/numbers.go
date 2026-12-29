package calling

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// The number space: every internal number someone can dial is a row of
// numbers with the kind and id of what owns it. Extensions now, ring
// groups, queues, IVR menus, parking and conference rooms later take their
// numbers through Reserve, so no two things ever share a number.

// CheckInternalNumber checks that number can be an internal number in the
// department: 2 to 8 digits, not starting with 0, not an emergency number
// of the server's country or a site's own, and in multi-company mode within the
// department's number range.
func CheckInternalNumber(ctx context.Context, q store.Querier, number string, departmentID int64) error {
	if !reInternal.MatchString(number) {
		return ErrNumberInvalid
	}
	plan, err := Plan(ctx, q)
	if err != nil {
		return err
	}
	// Nor an emergency number of a site's own country (P156).
	nr, err := newNumberReader(ctx, q, plan, nil)
	if err != nil {
		return err
	}
	for _, p := range nr.plans {
		if _, emergency := p.Emergency(number); emergency {
			return ErrNumberInvalid
		}
	}
	if _, help := plan.HelpLine(number); help {
		// Dialling a help line must reach the help line (decision P86).
		return ErrNumberInvalid
	}
	// Nor may it read as one behind an outside line of a rule (P153). A
	// number the space holds already is left to its owner: an extension
	// whose number clashes since a rule came stays editable (P153b), and
	// another owner's number is taken anyway.
	held, err := count(ctx, q, `SELECT COUNT(*) FROM numbers WHERE number = ?`, number)
	if err != nil {
		return err
	}
	if held == 0 {
		if _, emergency := nr.emergency(number); emergency {
			return ErrNumberEmergency
		}
	}
	multi, err := access.MultiCompany(ctx, q)
	if err != nil {
		return err
	}
	if !multi {
		return nil
	}
	d, found, err := access.GetDepartment(ctx, q, departmentID)
	if err != nil {
		return err
	}
	if !found {
		return ErrDepartmentInvalid
	}
	if !InRange(number, d.NumberRangeStart, d.NumberRangeEnd) {
		return ErrNumberOutsideRange
	}
	return nil
}

// InRange reports whether number lies in a department's range. An empty
// range takes every number.
func InRange(number, start, end string) bool {
	if start == "" || end == "" {
		return true
	}
	return len(number) == len(start) && len(number) == len(end) && number >= start && number <= end
}

// NumberCheck refuses an internal number for a reason a later part owns,
// such as a number that starts with a bridge's prefix (package bridges).
// It answers nil for a number it has nothing against.
type NumberCheck func(ctx context.Context, q store.Querier, number string) error

var numberChecks []NumberCheck

// RegisterNumberCheck adds a check that Reserve and Move ask before they
// take a number. Register in an init function.
func RegisterNumberCheck(c NumberCheck) { numberChecks = append(numberChecks, c) }

func checkNumber(ctx context.Context, q store.Querier, number string) error {
	for _, c := range numberChecks {
		if err := c(ctx, q, number); err != nil {
			return err
		}
	}
	return nil
}

// Reserve takes a number for an owner. A number that is taken answers
// ErrNumberTaken.
func Reserve(ctx context.Context, tx *store.Tx, number, kind string, ownerID, departmentID int64, now timeNow) error {
	if err := checkNumber(ctx, tx, number); err != nil {
		return err
	}
	// Checked again under the lock a rule's save takes, so the two cannot
	// pass their checks at the same moment (P153).
	if err := lockNumbering(ctx, tx); err != nil {
		return err
	}
	if nr, err := newNumberReader(ctx, tx, nil, nil); err != nil {
		return err
	} else if _, emergency := nr.emergency(number); emergency {
		return ErrNumberEmergency
	}
	n, err := count(ctx, tx, `SELECT COUNT(*) FROM numbers WHERE number = ?`, number)
	if err != nil {
		return err
	}
	if n > 0 {
		return ErrNumberTaken
	}
	_, err = tx.Exec(ctx, `INSERT INTO numbers (number, kind, owner_id, department_id, created_at) VALUES (?, ?, ?, ?, ?)`,
		number, kind, ownerID, departmentID, store.TimeValue(now()))
	return err
}

// Release frees the numbers of an owner.
func Release(ctx context.Context, tx *store.Tx, kind string, ownerID int64) error {
	_, err := tx.Exec(ctx, `DELETE FROM numbers WHERE kind = ? AND owner_id = ?`, kind, ownerID)
	return err
}

// Move gives an owner's number a new number or department.
func Move(ctx context.Context, tx *store.Tx, kind string, ownerID int64, number string, departmentID int64) error {
	_, err := move(ctx, tx, kind, ownerID, number, departmentID)
	return err
}

// move is Move, and returns what the MoveHooks did to phones. Only an
// extension's move does anything there, and UpdateExtension handles it.
func move(ctx context.Context, tx *store.Tx, kind string, ownerID int64, number string, departmentID int64) (MoveEffect, error) {
	if err := checkNumber(ctx, tx, number); err != nil {
		return MoveEffect{}, err
	}
	// Checked again under the lock a rule's save takes, so the two cannot
	// pass their checks at the same moment (P153).
	if err := lockNumbering(ctx, tx); err != nil {
		return MoveEffect{}, err
	}
	// A number it holds already stays, also one that clashes: the clash
	// is listed and blocks no other change.
	var held string
	_ = tx.QueryRow(ctx, `SELECT number FROM numbers WHERE kind = ? AND owner_id = ?`, kind, ownerID).Scan(&held)
	if held != number {
		if nr, err := newNumberReader(ctx, tx, nil, nil); err != nil {
			return MoveEffect{}, err
		} else if _, emergency := nr.emergency(number); emergency {
			return MoveEffect{}, ErrNumberEmergency
		}
	}
	n, err := count(ctx, tx, `SELECT COUNT(*) FROM numbers WHERE number = ? AND NOT (kind = ? AND owner_id = ?)`, number, kind, ownerID)
	if err != nil {
		return MoveEffect{}, err
	}
	if n > 0 {
		return MoveEffect{}, ErrNumberTaken
	}
	if err := checkNumberMove(ctx, tx, kind, ownerID, departmentID); err != nil {
		return MoveEffect{}, err
	}
	var old int64
	if err := tx.QueryRow(ctx, `SELECT department_id FROM numbers WHERE kind = ? AND owner_id = ?`, kind, ownerID).Scan(&old); err != nil && !isNoRows(err) {
		return MoveEffect{}, err
	}
	if _, err = tx.Exec(ctx, `UPDATE numbers SET number = ?, department_id = ? WHERE kind = ? AND owner_id = ?`, number, departmentID, kind, ownerID); err != nil {
		return MoveEffect{}, err
	}
	if old == departmentID {
		return MoveEffect{}, nil
	}
	// The recording rule of an extension or a queue belongs to the department it
	// is in, whose people see and change it (recording.CheckRule, #2898)
	const follow = `UPDATE recording_rules SET department_id = ? WHERE `
	switch kind {
	case KindExtension:
		_, err = tx.Exec(ctx, follow+`extension_id = ?`, departmentID, ownerID)
	case "queue":
		_, err = tx.Exec(ctx, follow+`queue_id = ?`, departmentID, strconv.FormatInt(ownerID, 10))
	}
	if err != nil {
		return MoveEffect{}, err
	}
	return moved(ctx, tx, Destination{Kind: kind, ID: strconv.FormatInt(ownerID, 10)}, departmentID)
}

// NumberFilter narrows a list of the number space.
type NumberFilter struct {
	// Search matches the start of the number or a part of the owner's
	// name.
	Search       string
	Kind         string
	DepartmentID int64
}

// ListNumbers lists the numbers in scope by number, with the name of what
// owns them.
func ListNumbers(ctx context.Context, q store.Querier, scope access.Scope, f NumberFilter, limit, offset int) ([]NumberEntry, int, error) {
	cond, args := scope.SQL("n.department_id")
	if f.Search != "" {
		// The name of what owns the number: an extension's, a ring group's,
		// a queue's, an IVR menu's.
		cond += ` AND (n.number LIKE ? ESCAPE '\' OR ` + store.LowerFor(numberNameSQL(), f.Search) + ` LIKE ? ESCAPE '\')`
		args = append(args, store.EscapeLike(f.Search)+"%", "%"+store.EscapeLike(strings.ToLower(f.Search))+"%")
	}
	if f.Kind != "" {
		cond += ` AND n.kind = ?`
		args = append(args, f.Kind)
	}
	if f.DepartmentID != 0 {
		cond += ` AND n.department_id = ?`
		args = append(args, f.DepartmentID)
	}
	from := ` FROM numbers n LEFT JOIN extensions e ON n.kind = 'extension' AND e.id = n.owner_id WHERE ` + cond
	total, err := count(ctx, q, `SELECT COUNT(*)`+from, args...)
	if err != nil {
		return nil, 0, fmt.Errorf("count numbers: %w", err)
	}
	rows, err := q.Query(ctx, `SELECT n.number, n.kind, n.owner_id, n.department_id, `+numberNameSQL()+`, n.created_at`+
		from+` ORDER BY length(n.number), n.number LIMIT ? OFFSET ?`, append(args, limit, offset)...)
	if err != nil {
		return nil, 0, fmt.Errorf("list numbers: %w", err)
	}
	defer rows.Close()
	out := []NumberEntry{}
	for rows.Next() {
		var e NumberEntry
		var owner int64
		if err := rows.Scan(&e.Number, &e.Kind, &owner, &e.DepartmentID, &e.Name, &e.CreatedAt); err != nil {
			return nil, 0, err
		}
		e.OwnerID = idText(owner)
		out = append(out, e)
	}
	return out, total, rows.Err()
}

// Lookup says what owns a number; found is false for a free one.
func Lookup(ctx context.Context, q store.Querier, number string) (NumberEntry, bool, error) {
	var e NumberEntry
	var owner int64
	err := q.QueryRow(ctx, `SELECT n.number, n.kind, n.owner_id, n.department_id, `+numberNameSQL()+`, n.created_at
		FROM numbers n LEFT JOIN extensions e ON n.kind = 'extension' AND e.id = n.owner_id WHERE n.number = ?`, number).
		Scan(&e.Number, &e.Kind, &owner, &e.DepartmentID, &e.Name, &e.CreatedAt)
	if err != nil {
		if isNoRows(err) {
			return e, false, nil
		}
		return e, false, err
	}
	e.OwnerID = idText(owner)
	return e, true, nil
}

// DefaultSpaceStart and DefaultSpaceEnd bound the numbers FreeNumbers
// suggests in a department without a range of its own.
const (
	DefaultSpaceStart = "100"
	DefaultSpaceEnd   = "999"
)

// FreeNumbers suggests up to n free numbers for the department, lowest
// first: in its number range when it has one, else from 100 to 999.
func FreeNumbers(ctx context.Context, q store.Querier, departmentID int64, n int) ([]string, error) {
	d, found, err := access.GetDepartment(ctx, q, departmentID)
	if err != nil {
		return nil, err
	}
	if !found {
		return nil, ErrDepartmentInvalid
	}
	start, end := d.NumberRangeStart, d.NumberRangeEnd
	if start == "" || end == "" {
		start, end = DefaultSpaceStart, DefaultSpaceEnd
	}
	lo, err1 := strconv.Atoi(start)
	hi, err2 := strconv.Atoi(end)
	if err1 != nil || err2 != nil || len(start) != len(end) {
		return nil, ErrNumberInvalid
	}
	rows, err := q.Query(ctx, `SELECT number FROM numbers WHERE length(number) = ? AND number >= ? AND number <= ?`, len(start), start, end)
	if err != nil {
		return nil, err
	}
	taken := map[string]bool{}
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err != nil {
			rows.Close()
			return nil, err
		}
		taken[s] = true
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	plan, err := Plan(ctx, q)
	if err != nil {
		return nil, err
	}
	nr, err := newNumberReader(ctx, q, plan, nil)
	if err != nil {
		return nil, err
	}
	out := []string{}
	for i := lo; i <= hi && len(out) < n; i++ {
		s := fmt.Sprintf("%0*d", len(start), i)
		_, help := plan.HelpLine(s)
		if _, emergency := nr.emergency(s); taken[s] || emergency || help || strings.HasPrefix(s, "0") {
			continue
		}
		out = append(out, s)
	}
	return out, nil
}
