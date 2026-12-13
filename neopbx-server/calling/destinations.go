package calling

import (
	"context"
	"fmt"
	"slices"
	"sort"
	"strconv"
	"sync"

	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// Destination is a typed reference to where a call goes: {kind, id}.
// Phase 1 knows the kind "extension"; ring groups, queues, IVR menus,
// voicemail and the rest register their kind with RegisterDestinationKind
// and a resolver in the engine's registry.
type Destination struct {
	Kind string `json:"kind"`
	ID   string `json:"id"`
}

// IsZero reports an empty destination.
func (d Destination) IsZero() bool { return d.Kind == "" && d.ID == "" }

// The destination kinds core calling registers itself. A later feature
// registers its own kind with RegisterDestinationKind.
const (
	KindExtension = "extension"
)

// DestinationKind tells the store how to check a destination of one kind.
type DestinationKind struct {
	// Name is the kind as the API and the engine write it, such as
	// "extension" or "queue".
	Name string
	// Department returns the department of the record id names, or
	// ErrDestinationInvalid when there is no such record. The store uses
	// it to check that a destination exists and, in multi-company mode,
	// that it lies in the department of what points at it.
	Department func(ctx context.Context, q store.Querier, id int64) (int64, error)
	// Departments lists the department of every record of the kind by
	// id. The engine's directory reads it for the reach rule of
	// multi-company mode (engine.Routing.Reaches): no call reaches a
	// record of another company, also when the reference to it was saved
	// before the mode was on or the record moved since.
	// TestEveryDestinationKindListsItsDepartments fails for a kind
	// without it. DepartmentsIn makes one for a table with the columns id
	// and department_id.
	Departments func(ctx context.Context, q store.Querier) (map[int64]int64, error)
	Retarget    func(ctx context.Context, tx *store.Tx, from, to Destination) error
}

// DepartmentsIn is a DestinationKind.Departments for a table with the
// columns id and department_id.
func DepartmentsIn(table string) func(ctx context.Context, q store.Querier) (map[int64]int64, error) {
	return func(ctx context.Context, q store.Querier) (map[int64]int64, error) {
		rows, err := q.Query(ctx, `SELECT id, department_id FROM `+table)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		out := map[int64]int64{}
		for rows.Next() {
			var id, dept int64
			if err := rows.Scan(&id, &dept); err != nil {
				return nil, err
			}
			out[id] = dept
		}
		return out, rows.Err()
	}
}

// RegisteredDestinationKinds lists the registered kinds by name.
func RegisteredDestinationKinds() []DestinationKind {
	destinations.RLock()
	defer destinations.RUnlock()
	out := make([]DestinationKind, 0, len(destinations.kinds))
	for _, k := range destinations.kinds {
		out = append(out, k)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// OnRelease says what happens to a reference when the destination it
// points at goes.
type OnRelease int

const (
	// ReleaseClear empties the reference: the row stays, without a
	// destination (a DID, a trunk's default destination).
	ReleaseClear OnRelease = iota
	// ReleaseDelete deletes the row that holds the reference (an inbound
	// rule, which means nothing without its destination).
	ReleaseDelete
	// ReleaseRefuse refuses the delete with ErrDestinationInUse while a
	// row points at the destination.
	ReleaseRefuse
)

// DestinationColumns names a pair of columns of a table that holds a
// destination: the kind and the id, both text.
type DestinationColumns struct {
	Table      string
	KindColumn string
	IDColumn   string
	OnRelease  OnRelease
	// Department is an SQL expression for the department of a row of
	// the table, such as "department_id" or a subquery on the row's
	// columns; "" for a table of the whole server (trunks). Move refuses
	// to move a destination to another company while rows of another
	// department point at it.
	Department string
	// Owner is the destination kind of the record a row belongs to, when
	// the row's destination is where that record sends a call on, by
	// itself or by the caller's choice (a ring group's no-answer
	// destination, a queue's overflow); OwnerID is the column of that
	// record's id, "id" when empty. Onward follows these.
	Owner   string
	OwnerID string
}

// DestinationSetting is a calling setting in server_config that holds the
// id of a record of one kind, such as the inbound fallback extension. It
// is emptied when that record goes.
type DestinationSetting struct {
	Key  string
	Kind string
}

var destinations = struct {
	sync.RWMutex
	kinds    map[string]DestinationKind
	columns  []DestinationColumns
	settings []DestinationSetting
	releases []ReleaseFunc
	onward   map[string]OnwardFunc
}{kinds: map[string]DestinationKind{}, onward: map[string]OnwardFunc{}}

// OnwardFunc lists where a record of one kind sends a call on that is not
// a pair of registered columns, such as the keys of an IVR menu kept as
// JSON or the transfers of a call flow.
type OnwardFunc func(ctx context.Context, q store.Querier, id int64) ([]Destination, error)

// RegisterOnward adds the OnwardFunc of a kind. A second call for a kind
// replaces the first.
func RegisterOnward(kind string, fn OnwardFunc) {
	destinations.Lock()
	defer destinations.Unlock()
	destinations.onward[kind] = fn
}

// Onward lists the destinations a destination can send a call on to: the
// registered columns its record owns and its OnwardFunc. A destination
// without a record of its own, or whose record is gone, sends calls
// nowhere. The list holds each destination once.
func Onward(ctx context.Context, q store.Querier, d Destination) ([]Destination, error) {
	id, err := strconv.ParseInt(d.ID, 10, 64)
	if err != nil {
		return nil, nil
	}
	destinations.RLock()
	columns := slices.Clone(destinations.columns)
	fn := destinations.onward[d.Kind]
	destinations.RUnlock()
	var out []Destination
	add := func(x Destination) {
		if !x.IsZero() && !slices.Contains(out, x) {
			out = append(out, x)
		}
	}
	for _, c := range columns {
		if c.Owner != d.Kind {
			continue
		}
		owner := c.OwnerID
		if owner == "" {
			owner = "id"
		}
		rows, err := q.Query(ctx, fmt.Sprintf(`SELECT %s, %s FROM %s WHERE %s = ?`, c.KindColumn, c.IDColumn, c.Table, owner), id)
		if err != nil {
			return nil, fmt.Errorf("onward destinations in %s: %w", c.Table, err)
		}
		for rows.Next() {
			var x Destination
			if err := rows.Scan(&x.Kind, &x.ID); err != nil {
				rows.Close()
				return nil, err
			}
			add(x)
		}
		err = rows.Err()
		rows.Close()
		if err != nil {
			return nil, err
		}
	}
	if fn != nil {
		more, err := fn(ctx, q, id)
		if err != nil {
			return nil, err
		}
		for _, x := range more {
			add(x)
		}
	}
	return out, nil
}

// ReleaseFunc lets go of references to a destination that are not a pair
// of columns, such as the keys of IVR menus kept as JSON. It runs in the
// transaction of the delete and counts what it changed.
type ReleaseFunc func(ctx context.Context, tx *store.Tx, d Destination) (Released, error)

// RegisterDestinationRelease adds a ReleaseFunc that ReleaseDestination
// runs after the columns and settings.
func RegisterDestinationRelease(fn ReleaseFunc) {
	destinations.Lock()
	defer destinations.Unlock()
	destinations.releases = append(destinations.releases, fn)
}

// RegisterDestinationKind adds a kind of destination. Call it from an init
// function of the package that owns the kind's table, so the kind is
// known before the first request. A second call for a name replaces the
// first.
func RegisterDestinationKind(k DestinationKind) {
	if k.Name == "" || k.Department == nil {
		panic("calling: a destination kind needs a name and a Department function")
	}
	destinations.Lock()
	defer destinations.Unlock()
	destinations.kinds[k.Name] = k
}

// RegisterDestinationColumns adds a pair of columns that holds a
// destination. Every table that points at destinations registers its
// columns here, so the delete of any destination clears, removes or
// refuses the rows that point at it (ReleaseDestination).
// TestEveryDestinationColumnIsRegistered fails for a pair of columns named
// *destination_kind and *destination_id that is not registered.
func RegisterDestinationColumns(c DestinationColumns) {
	if c.Table == "" || c.KindColumn == "" || c.IDColumn == "" {
		panic("calling: destination columns need a table and two columns")
	}
	destinations.Lock()
	defer destinations.Unlock()
	for i, have := range destinations.columns {
		if have.Table == c.Table && have.KindColumn == c.KindColumn {
			destinations.columns[i] = c
			return
		}
	}
	destinations.columns = append(destinations.columns, c)
}

// RegisterDestinationSetting adds a calling setting that holds the id of
// a record of one kind.
func RegisterDestinationSetting(s DestinationSetting) {
	destinations.Lock()
	defer destinations.Unlock()
	for i, have := range destinations.settings {
		if have.Key == s.Key {
			destinations.settings[i] = s
			return
		}
	}
	destinations.settings = append(destinations.settings, s)
}

// DestinationKinds lists the registered kinds by name.
func DestinationKinds() []string {
	destinations.RLock()
	defer destinations.RUnlock()
	out := make([]string, 0, len(destinations.kinds))
	for name := range destinations.kinds {
		out = append(out, name)
	}
	sort.Strings(out)
	return out
}

// RegisteredDestinationColumns lists the registered column pairs.
func RegisteredDestinationColumns() []DestinationColumns {
	destinations.RLock()
	defer destinations.RUnlock()
	return slices.Clone(destinations.columns)
}

func destinationKind(name string) (DestinationKind, bool) {
	destinations.RLock()
	defer destinations.RUnlock()
	k, ok := destinations.kinds[name]
	return k, ok
}

func init() {
	RegisterDestinationKind(DestinationKind{Name: KindExtension, Department: func(ctx context.Context, q store.Querier, id int64) (int64, error) {
		x, err := GetExtension(ctx, q, id)
		if err == ErrExtensionNotFound {
			return 0, ErrDestinationInvalid
		}
		return x.DepartmentID, err
	}, Departments: DepartmentsIn("extensions")})
	RegisterDestinationColumns(DestinationColumns{Table: "dids", KindColumn: "destination_kind", IDColumn: "destination_id", OnRelease: ReleaseClear,
		Department: "department_id"})
	RegisterDestinationColumns(DestinationColumns{Table: "trunks", KindColumn: "default_destination_kind", IDColumn: "default_destination_id", OnRelease: ReleaseClear})
	RegisterDestinationColumns(DestinationColumns{Table: "inbound_rules", KindColumn: "destination_kind", IDColumn: "destination_id", OnRelease: ReleaseDelete,
		Department: InboundRuleDepartment})
	RegisterDestinationSetting(DestinationSetting{Key: KeyFallbackExtension, Kind: KindExtension})
}

// checkDestination checks that a destination is of a known kind and names
// a record that exists.
func checkDestination(ctx context.Context, q store.Querier, d *Destination) error {
	if d == nil {
		return nil
	}
	_, err := DestinationDepartment(ctx, q, *d)
	return err
}

// DestinationDepartment is the department a destination belongs to. A
// destination of an unknown kind or without its record is
// ErrDestinationInvalid.
func DestinationDepartment(ctx context.Context, q store.Querier, d Destination) (int64, error) {
	k, ok := destinationKind(d.Kind)
	if !ok {
		return 0, ErrDestinationInvalid
	}
	id, ok := parseID(d.ID)
	if !ok {
		return 0, ErrDestinationInvalid
	}
	return k.Department(ctx, q, id)
}

// checkDestinationIn checks a destination, and in multi-company mode that
// it lies in the department.
func checkDestinationIn(ctx context.Context, q store.Querier, d *Destination, departmentID int64) error {
	if d == nil {
		return nil
	}
	dept, err := DestinationDepartment(ctx, q, *d)
	if err != nil {
		return err
	}
	multi, err := access.MultiCompany(ctx, q)
	if err != nil || !multi {
		return err
	}
	if dept != departmentID {
		return ErrDestinationInvalid
	}
	return nil
}

// Released counts what ReleaseDestination changed.
type Released struct {
	// Cleared is the number of references emptied, settings included.
	Cleared int `json:"cleared"`
	// Deleted is the number of rows removed with their reference.
	Deleted int `json:"deleted"`
}

func RetargetDestination(ctx context.Context, tx *store.Tx, from, to Destination) error {
	for _, pair := range RegisteredDestinationColumns() {
		query := fmt.Sprintf(`UPDATE %s SET %s = ?, %s = ? WHERE %s = ? AND %s = ?`,
			pair.Table, pair.KindColumn, pair.IDColumn, pair.KindColumn, pair.IDColumn)
		if _, err := tx.Exec(ctx, query, to.Kind, to.ID, from.Kind, from.ID); err != nil {
			return fmt.Errorf("retarget references in %s: %w", pair.Table, err)
		}
	}
	for _, kind := range RegisteredDestinationKinds() {
		if kind.Retarget != nil {
			if err := kind.Retarget(ctx, tx, from, to); err != nil {
				return err
			}
		}
	}
	return nil
}

// ReleaseDestination lets go of every reference to a destination that is
// being deleted, in the transaction of the delete: each registered pair
// of columns is cleared, its row deleted or the delete refused with
// ErrDestinationInUse, as the pair says, and every registered setting
// that names the record is emptied. Refusals are checked first, so a
// refused delete changes nothing.
func ReleaseDestination(ctx context.Context, tx *store.Tx, d Destination) (Released, error) {
	destinations.RLock()
	columns := slices.Clone(destinations.columns)
	settings := slices.Clone(destinations.settings)
	releases := slices.Clone(destinations.releases)
	destinations.RUnlock()
	var out Released
	for _, c := range columns {
		if c.OnRelease != ReleaseRefuse {
			continue
		}
		n, err := count(ctx, tx, fmt.Sprintf(`SELECT COUNT(*) FROM %s WHERE %s = ? AND %s = ?`, c.Table, c.KindColumn, c.IDColumn), d.Kind, d.ID)
		if err != nil {
			return out, fmt.Errorf("references in %s: %w", c.Table, err)
		}
		if n > 0 {
			return out, ErrDestinationInUse
		}
	}
	for _, c := range columns {
		var query string
		switch c.OnRelease {
		case ReleaseClear:
			query = fmt.Sprintf(`UPDATE %s SET %s = '', %s = '' WHERE %s = ? AND %s = ?`, c.Table, c.KindColumn, c.IDColumn, c.KindColumn, c.IDColumn)
		case ReleaseDelete:
			query = fmt.Sprintf(`DELETE FROM %s WHERE %s = ? AND %s = ?`, c.Table, c.KindColumn, c.IDColumn)
		default:
			continue
		}
		res, err := tx.Exec(ctx, query, d.Kind, d.ID)
		if err != nil {
			return out, fmt.Errorf("release references in %s: %w", c.Table, err)
		}
		n, _ := res.RowsAffected()
		if c.OnRelease == ReleaseClear {
			out.Cleared += int(n)
		} else {
			out.Deleted += int(n)
		}
	}
	for _, s := range settings {
		if s.Kind != d.Kind {
			continue
		}
		res, err := tx.Exec(ctx, `DELETE FROM server_config WHERE key = ? AND value = ?`, s.Key, d.ID)
		if err != nil {
			return out, fmt.Errorf("release setting %s: %w", s.Key, err)
		}
		n, _ := res.RowsAffected()
		out.Cleared += int(n)
	}
	for _, fn := range releases {
		r, err := fn(ctx, tx, d)
		if err != nil {
			return out, err
		}
		out.Cleared += r.Cleared
		out.Deleted += r.Deleted
	}
	return out, nil
}
