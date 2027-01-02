package queuestore

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/neo-stk/neopbx/neopbx-server/calling"
	"github.com/neo-stk/neopbx/neopbx-server/console/access"
	"github.com/neo-stk/neopbx/neopbx-server/console/httpx"
	"github.com/neo-stk/neopbx/neopbx-server/console/store"
)

// BreakReason is a configured reason an agent may choose when taking a
// queue break. DepartmentID is null for server-wide reasons that every
// department's agents may use.
type BreakReason struct {
	ID           int64      `json:"id,string"`
	DepartmentID *string    `json:"department_id"`
	Department   *int64     `json:"-"`
	Name         string     `json:"name"`
	Position     int        `json:"position"`
	CreatedAt    httpx.Time `json:"created_at"`
	UpdatedAt    httpx.Time `json:"updated_at"`
}

// BreakState is an extension's active queue break, if any.
type BreakState struct {
	StartedAt *httpx.Time
	Reason    string
	ReasonID  *string
}

var (
	errBreakReasonInvalid  = problem(http.StatusBadRequest, "invalid_body")
	errBreakReasonNotFound = problem(http.StatusNotFound, "not_found")
)

func isDisallowedBreakRune(r rune) bool {
	return unicode.IsControl(r) || r == '\u2028' || r == '\u2029' || r == '\ufeff'
}

func checkBreakReasonName(name string) error {
	if !utf8.ValidString(name) || name != strings.TrimSpace(name) || name == "" || utf8.RuneCountInString(name) > 80 ||
		strings.ContainsFunc(name, isDisallowedBreakRune) {
		return calling.ErrNameInvalid
	}
	return nil
}

func checkBreakReasonText(reason string) (string, error) {
	if !utf8.ValidString(reason) {
		return "", errBreakReasonInvalid
	}
	reason = strings.TrimSpace(reason)
	if utf8.RuneCountInString(reason) > 120 || strings.ContainsFunc(reason, isDisallowedBreakRune) {
		return "", errBreakReasonInvalid
	}
	return reason, nil
}

func scanBreakReason(r interface{ Scan(...any) error }) (BreakReason, error) {
	var br BreakReason
	var dept sql.NullInt64
	if err := r.Scan(&br.ID, &dept, &br.Name, &br.Position, &br.CreatedAt, &br.UpdatedAt); err != nil {
		return br, err
	}
	if dept.Valid {
		v := dept.Int64
		s := strconv.FormatInt(v, 10)
		br.Department = &v
		br.DepartmentID = &s
	}
	return br, nil
}

// BreakDetails reads an extension's active break, including its reason and
// configured reason id if any. StartedAt is nil when not on break.
func BreakDetails(ctx context.Context, q store.Querier, extensionID int64) (BreakState, error) {
	var st BreakState
	var started httpx.Time
	var reasonID sql.NullInt64
	err := q.QueryRow(ctx, `SELECT started_at, reason, reason_id FROM queue_breaks WHERE extension_id = ?`, extensionID).
		Scan(&started, &st.Reason, &reasonID)
	if errors.Is(err, sql.ErrNoRows) {
		return BreakState{}, nil
	}
	if err != nil {
		return BreakState{}, err
	}
	st.StartedAt = &started
	if reasonID.Valid {
		s := strconv.FormatInt(reasonID.Int64, 10)
		st.ReasonID = &s
	}
	return st, nil
}

// SetBreakWithReason starts, updates or ends an extension's break with an
// optional reason and configured reason id. It reports whether the break
// state changed and whether a new break started (vs updated or ended).
func (s *Store) SetBreakWithReason(ctx context.Context, tx *store.Tx, extensionID int64, on bool, reason string, reasonID *int64) (changed bool, err error) {
	var curReason string
	var curReasonID sql.NullInt64
	err = tx.QueryRow(ctx, `SELECT reason, reason_id FROM queue_breaks WHERE extension_id = ?`, extensionID).Scan(&curReason, &curReasonID)
	exists := true
	if errors.Is(err, sql.ErrNoRows) {
		exists = false
		err = nil
	}
	if err != nil {
		return false, err
	}
	if !on {
		if !exists {
			return false, nil
		}
		_, err := tx.Exec(ctx, `DELETE FROM queue_breaks WHERE extension_id = ?`, extensionID)
		return err == nil, err
	}
	clean, err := checkBreakReasonText(reason)
	if err != nil {
		return false, err
	}
	var rid any
	if reasonID != nil {
		rid = *reasonID
	}
	if !exists {
		_, err := tx.Exec(ctx, `INSERT INTO queue_breaks (extension_id, started_at, reason, reason_id) VALUES (?, ?, ?, ?)`,
			extensionID, store.TimeValue(s.now()), clean, rid)
		return err == nil, err
	}
	sameID := (!curReasonID.Valid && reasonID == nil) || (curReasonID.Valid && reasonID != nil && curReasonID.Int64 == *reasonID)
	if curReason == clean && sameID {
		return false, nil
	}
	_, err = tx.Exec(ctx, `UPDATE queue_breaks SET reason = ?, reason_id = ? WHERE extension_id = ?`, clean, rid, extensionID)
	return err == nil, err
}

// GetBreakReason reads one configured break reason by id.
func GetBreakReason(ctx context.Context, q store.Querier, id int64) (BreakReason, bool, error) {
	br, err := scanBreakReason(q.QueryRow(ctx,
		`SELECT id, department_id, name, position, created_at, updated_at FROM queue_break_reasons WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return BreakReason{}, false, nil
	}
	if err != nil {
		return BreakReason{}, false, err
	}
	return br, true, nil
}

// ListBreakReasonsForDepartment returns the configured break reasons available
// to agents in departmentID (server-wide reasons plus that department's own),
// ordered by position and id.
func ListBreakReasonsForDepartment(ctx context.Context, q store.Querier, departmentID int64, limit, offset int) ([]BreakReason, int, error) {
	var total int
	if err := q.QueryRow(ctx, `SELECT COUNT(*) FROM queue_break_reasons WHERE department_id IS NULL OR department_id = ?`, departmentID).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("count break reasons: %w", err)
	}
	rows, err := q.Query(ctx,
		`SELECT id, department_id, name, position, created_at, updated_at
		FROM queue_break_reasons
		WHERE department_id IS NULL OR department_id = ?
		ORDER BY position ASC, id ASC LIMIT ? OFFSET ?`, departmentID, limit, offset)
	if err != nil {
		return nil, 0, fmt.Errorf("list break reasons: %w", err)
	}
	defer rows.Close()
	out := []BreakReason{}
	for rows.Next() {
		br, err := scanBreakReason(rows)
		if err != nil {
			return nil, 0, err
		}
		out = append(out, br)
	}
	return out, total, rows.Err()
}

// ListBreakReasons lists configured break reasons within scope. When
// departmentID is non-nil it lists only that department's reasons (within
// scope); otherwise it includes server-wide reasons (department_id IS NULL)
// whenever includeGlobal is true.
func ListBreakReasons(ctx context.Context, q store.Querier, scope access.Scope, includeGlobal bool, departmentID *int64, limit, offset int) ([]BreakReason, int, error) {
	var cond string
	var args []any
	if departmentID != nil {
		if !scope.Contains(*departmentID) {
			return []BreakReason{}, 0, nil
		}
		cond = `department_id = ?`
		args = []any{*departmentID}
	} else {
		sc, sargs := scope.SQL("department_id")
		if includeGlobal {
			cond = `(department_id IS NULL OR (` + sc + `))`
		} else {
			cond = sc
		}
		args = sargs
	}
	var total int
	if err := q.QueryRow(ctx, `SELECT COUNT(*) FROM queue_break_reasons WHERE `+cond, args...).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("count break reasons: %w", err)
	}
	rows, err := q.Query(ctx,
		`SELECT id, department_id, name, position, created_at, updated_at
		FROM queue_break_reasons
		WHERE `+cond+`
		ORDER BY position ASC, id ASC LIMIT ? OFFSET ?`, append(args, limit, offset)...)
	if err != nil {
		return nil, 0, fmt.Errorf("list break reasons: %w", err)
	}
	defer rows.Close()
	out := []BreakReason{}
	for rows.Next() {
		br, err := scanBreakReason(rows)
		if err != nil {
			return nil, 0, err
		}
		out = append(out, br)
	}
	return out, total, rows.Err()
}

// CreateBreakReason adds a configured break reason, scoped to departmentID or
// server-wide when departmentID is nil.
func (s *Store) CreateBreakReason(ctx context.Context, tx *store.Tx, departmentID *int64, name string, position int) (BreakReason, error) {
	if err := checkBreakReasonName(name); err != nil {
		return BreakReason{}, err
	}
	if !inRange(position, 0, 1000) {
		return BreakReason{}, errBreakReasonInvalid
	}
	var deptArg any
	if departmentID != nil {
		var one int
		err := tx.QueryRow(ctx, `SELECT 1 FROM departments WHERE id = ?`, *departmentID).Scan(&one)
		if errors.Is(err, sql.ErrNoRows) {
			return BreakReason{}, calling.ErrDepartmentNotFound
		}
		if err != nil {
			return BreakReason{}, err
		}
		deptArg = *departmentID
	}
	now := store.TimeValue(s.now())
	id, err := tx.Insert(ctx,
		`INSERT INTO queue_break_reasons (department_id, name, position, created_at, updated_at) VALUES (?, ?, ?, ?, ?)`,
		deptArg, name, position, now, now)
	if err != nil {
		return BreakReason{}, err
	}
	br, found, err := GetBreakReason(ctx, tx, id)
	if err != nil {
		return BreakReason{}, err
	}
	if !found {
		return BreakReason{}, errBreakReasonNotFound
	}
	return br, nil
}

// UpdateBreakReason changes a configured break reason's name and position.
func (s *Store) UpdateBreakReason(ctx context.Context, tx *store.Tx, id int64, name string, position int) (BreakReason, error) {
	if err := checkBreakReasonName(name); err != nil {
		return BreakReason{}, err
	}
	if !inRange(position, 0, 1000) {
		return BreakReason{}, errBreakReasonInvalid
	}
	if _, err := tx.Exec(ctx,
		`UPDATE queue_break_reasons SET name = ?, position = ?, updated_at = ? WHERE id = ?`,
		name, position, store.TimeValue(s.now()), id); err != nil {
		return BreakReason{}, err
	}
	br, found, err := GetBreakReason(ctx, tx, id)
	if err != nil {
		return BreakReason{}, err
	}
	if !found {
		return BreakReason{}, errBreakReasonNotFound
	}
	return br, nil
}

// DeleteBreakReason removes a configured break reason. Active breaks that
// referenced it keep their stored reason text and have reason_id cleared.
func (s *Store) DeleteBreakReason(ctx context.Context, tx *store.Tx, id int64) error {
	_, err := tx.Exec(ctx, `DELETE FROM queue_break_reasons WHERE id = ?`, id)
	return err
}
