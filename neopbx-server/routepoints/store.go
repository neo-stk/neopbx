// Package routepoints holds route points: internal numbers whose calls an
// application decides through the call control API (3CX's route point).
// A call that reaches one waits, hearing ringing, until an application
// routes it to a destination or a number, or rejects it; when none does
// within the route point's timeout, the call goes to the fallback
// destination, or ends when there is none. docs/call-control.md describes
// it.
package routepoints

import (
	"context"
	"database/sql"
	"errors"
	"strconv"
	"time"

	"github.com/neo-stk/neopbx/neopbx-server/calling"
	"github.com/neo-stk/neopbx/neopbx-server/console/access"
	"github.com/neo-stk/neopbx/neopbx-server/console/httpx"
	"github.com/neo-stk/neopbx/neopbx-server/console/store"
)

// Kind is the destination kind and the kind of a route point's number.
const Kind = "route_point"

// The limits of a route point's timeout.
const (
	MinTimeoutSeconds     = 1
	MaxTimeoutSeconds     = 300
	DefaultTimeoutSeconds = 10
)

// The refusals of the package, with the code the API answers.
var (
	ErrNotFound   = errors.New("route_point_not_found")
	ErrTimeout    = errors.New("route_point_timeout_invalid")
	ErrNotWaiting = errors.New("route_point_call_not_waiting")
	ErrTarget     = errors.New("route_target_invalid")
	ErrOff        = errors.New("asterisk_unavailable")
)

func init() {
	calling.RegisterDestinationKind(calling.DestinationKind{Name: Kind, Department: departmentOf, Departments: calling.DepartmentsIn("route_points")})
	calling.RegisterNumberNames(Kind, "route_points")
}

// RoutePoint is a route point as the API answers it.
type RoutePoint struct {
	ID             string               `json:"id"`
	DepartmentID   string               `json:"department_id"`
	Number         string               `json:"number"`
	Name           string               `json:"name"`
	TimeoutSeconds int                  `json:"timeout_seconds"`
	Fallback       *calling.Destination `json:"fallback"`
	CreatedAt      httpx.Time           `json:"created_at"`
	UpdatedAt      httpx.Time           `json:"updated_at"`

	id, department int64
}

// Key is the route point's id as a number.
func (p RoutePoint) Key() int64 { return p.id }

// Department is the route point's department.
func (p RoutePoint) Department() int64 { return p.department }

// Input is what a person sets on a route point.
type Input struct {
	DepartmentID   int64
	Number         string
	Name           string
	TimeoutSeconds int
	Fallback       *calling.Destination
}

func departmentOf(ctx context.Context, q store.Querier, id int64) (int64, error) {
	var dept int64
	err := q.QueryRow(ctx, `SELECT department_id FROM route_points WHERE id = ?`, id).Scan(&dept)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, calling.ErrDestinationInvalid
	}
	return dept, err
}

const columns = `id, department_id, number, name, timeout_seconds, fallback_destination_kind, fallback_destination_id, created_at, updated_at`

func scan(sc interface{ Scan(...any) error }) (RoutePoint, error) {
	var p RoutePoint
	var kind, dest string
	if err := sc.Scan(&p.id, &p.department, &p.Number, &p.Name, &p.TimeoutSeconds, &kind, &dest, &p.CreatedAt, &p.UpdatedAt); err != nil {
		return p, err
	}
	p.ID, p.DepartmentID = strconv.FormatInt(p.id, 10), strconv.FormatInt(p.department, 10)
	if kind != "" {
		p.Fallback = &calling.Destination{Kind: kind, ID: dest}
	}
	return p, nil
}

// List lists the route points the scope reaches, by number.
func List(ctx context.Context, q store.Querier, scope access.Scope, limit, offset int) ([]RoutePoint, int, error) {
	cond, args := scope.SQL("department_id")
	var total int
	if err := q.QueryRow(ctx, `SELECT COUNT(*) FROM route_points WHERE `+cond, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	rows, err := q.Query(ctx, `SELECT `+columns+` FROM route_points WHERE `+cond+` ORDER BY number, id LIMIT ? OFFSET ?`,
		append(args, limit, offset)...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	out := []RoutePoint{}
	for rows.Next() {
		p, err := scan(rows)
		if err != nil {
			return nil, 0, err
		}
		out = append(out, p)
	}
	return out, total, rows.Err()
}

// Get reads one route point.
func Get(ctx context.Context, q store.Querier, id int64) (RoutePoint, error) {
	p, err := scan(q.QueryRow(ctx, `SELECT `+columns+` FROM route_points WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return p, ErrNotFound
	}
	return p, err
}

// check checks an input against the store: the department, a name, an
// internal number that is free or the route point's own, the timeout and
// the fallback destination (in the department in multi-company mode).
func check(ctx context.Context, q store.Querier, in *Input, self int64) error {
	_, found, err := access.GetDepartment(ctx, q, in.DepartmentID)
	if err != nil {
		return err
	}
	if !found {
		return calling.ErrDepartmentInvalid
	}
	if err := calling.CheckName(in.Name); err != nil {
		return err
	}
	if in.TimeoutSeconds == 0 {
		in.TimeoutSeconds = DefaultTimeoutSeconds
	}
	if in.TimeoutSeconds < MinTimeoutSeconds || in.TimeoutSeconds > MaxTimeoutSeconds {
		return ErrTimeout
	}
	if err := calling.CheckInternalNumber(ctx, q, in.Number, in.DepartmentID); err != nil {
		return err
	}
	e, taken, err := calling.Lookup(ctx, q, in.Number)
	if err != nil {
		return err
	}
	if taken && (e.Kind != Kind || e.OwnerID != strconv.FormatInt(self, 10)) {
		return calling.ErrNumberTaken
	}
	if in.Fallback != nil && in.Fallback.IsZero() {
		in.Fallback = nil
	}
	if in.Fallback != nil {
		if in.Fallback.Kind == Kind && in.Fallback.ID == strconv.FormatInt(self, 10) {
			return calling.ErrDestinationInvalid
		}
		if err := calling.CheckDestination(ctx, q, in.Fallback, in.DepartmentID); err != nil {
			return err
		}
	}
	return nil
}

func fallbackColumns(d *calling.Destination) (string, string) {
	if d == nil {
		return "", ""
	}
	return d.Kind, d.ID
}

// Create adds a route point and reserves its number.
func Create(ctx context.Context, tx *store.Tx, in Input, now time.Time) (RoutePoint, error) {
	if err := check(ctx, tx, &in, 0); err != nil {
		return RoutePoint{}, err
	}
	kind, dest := fallbackColumns(in.Fallback)
	id, err := tx.Insert(ctx, `INSERT INTO route_points (department_id, number, name, timeout_seconds, fallback_destination_kind,
		fallback_destination_id, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		in.DepartmentID, in.Number, in.Name, in.TimeoutSeconds, kind, dest, store.TimeValue(now), store.TimeValue(now))
	if err != nil {
		return RoutePoint{}, err
	}
	if err := calling.Reserve(ctx, tx, in.Number, Kind, id, in.DepartmentID, func() time.Time { return now }); err != nil {
		return RoutePoint{}, err
	}
	return Get(ctx, tx, id)
}

// Update saves a route point and moves its number with it.
func Update(ctx context.Context, tx *store.Tx, id int64, in Input, now time.Time) (RoutePoint, error) {
	if _, err := Get(ctx, tx, id); err != nil {
		return RoutePoint{}, err
	}
	if err := check(ctx, tx, &in, id); err != nil {
		return RoutePoint{}, err
	}
	if err := calling.Move(ctx, tx, Kind, id, in.Number, in.DepartmentID); err != nil {
		return RoutePoint{}, err
	}
	kind, dest := fallbackColumns(in.Fallback)
	if _, err := tx.Exec(ctx, `UPDATE route_points SET department_id = ?, number = ?, name = ?, timeout_seconds = ?,
		fallback_destination_kind = ?, fallback_destination_id = ?, updated_at = ? WHERE id = ?`,
		in.DepartmentID, in.Number, in.Name, in.TimeoutSeconds, kind, dest, store.TimeValue(now), id); err != nil {
		return RoutePoint{}, err
	}
	return Get(ctx, tx, id)
}

// Delete removes a route point and frees its number. What pointed at it
// loses its destination.
func Delete(ctx context.Context, tx *store.Tx, id int64) (RoutePoint, error) {
	p, err := Get(ctx, tx, id)
	if err != nil {
		return p, err
	}
	if _, err := calling.ReleaseDestination(ctx, tx, calling.Destination{Kind: Kind, ID: p.ID}); err != nil {
		return p, err
	}
	if err := calling.Release(ctx, tx, Kind, id); err != nil {
		return p, err
	}
	_, err = tx.Exec(ctx, `DELETE FROM route_points WHERE id = ?`, id)
	return p, err
}
