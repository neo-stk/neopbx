package calling

import (
	"context"
	"fmt"
	"slices"
	"strconv"

	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// ErrUsedByAnotherCompany refuses to move a record to another department
// in multi-company mode while records of the department it leaves still
// send calls to it (#384).
var ErrUsedByAnotherCompany = conflict("used_by_another_company")

// InboundRuleDepartment is the department of a row of inbound_rules: its
// DID's.
const InboundRuleDepartment = "(SELECT d.department_id FROM dids d WHERE d.id = inbound_rules.did_id)"

// ExtensionDepartment is the department of a row of a table with the
// column extension_id: its extension's.
func ExtensionDepartment(table string) string {
	return "(SELECT x.department_id FROM extensions x WHERE x.id = " + table + ".extension_id)"
}

// MoveCheck counts references to a destination that are no pair of
// columns (the keys of IVR menus, kept as JSON) held by records outside
// the department dept.
type MoveCheck func(ctx context.Context, q store.Querier, d Destination, dept int64) (int, error)

var moveChecks struct {
	list []MoveCheck
}

// MoveHook runs in the transaction that moves a destination's number to
// the department dept, after the move: a part outside calling keeps its
// own rows in step (a DECT handset leaves a base of the department its
// extension left, #1118). It returns the devices whose SIP login it took
// off a phone, which still holds it: UpdateExtension gives them new
// passwords in the same transaction (#1246).
type MoveHook func(ctx context.Context, tx *store.Tx, d Destination, dept int64) ([]int64, error)

var moveHooks struct {
	list []MoveHook
}

// RegisterMoveHook adds a MoveHook. Call it from an init function.
func RegisterMoveHook(fn MoveHook) {
	destinations.Lock()
	defer destinations.Unlock()
	moveHooks.list = append(moveHooks.list, fn)
}

// moved runs the MoveHooks for a move of the destination to dept and
// returns the devices whose SIP login they took off a phone.
func moved(ctx context.Context, tx *store.Tx, d Destination, dept int64) ([]int64, error) {
	destinations.RLock()
	hooks := slices.Clone(moveHooks.list)
	destinations.RUnlock()
	var left []int64
	for _, fn := range hooks {
		ids, err := fn(ctx, tx, d, dept)
		if err != nil {
			return nil, err
		}
		left = append(left, ids...)
	}
	slices.Sort(left)
	return slices.Compact(left), nil
}

// RegisterMoveCheck adds a MoveCheck that CheckMove runs after the
// registered columns. Call it from an init function.
func RegisterMoveCheck(fn MoveCheck) {
	destinations.Lock()
	defer destinations.Unlock()
	moveChecks.list = append(moveChecks.list, fn)
}

// CheckMove refuses, in multi-company mode, to move the destination d to
// the department dept while a record of another department points at it:
// a DID, an inbound rule, office hours, a forward, a menu, a queue or a
// ring group of the company it leaves would else send calls into
// another company, or lose them there. Outside multi-company mode every
// move is allowed. Move runs it for every kind that owns an internal
// number.
func CheckMove(ctx context.Context, q store.Querier, d Destination, dept int64) error {
	multi, err := access.MultiCompany(ctx, q)
	if err != nil || !multi {
		return err
	}
	destinations.RLock()
	columns := slices.Clone(destinations.columns)
	checks := slices.Clone(moveChecks.list)
	destinations.RUnlock()
	for _, c := range columns {
		if c.Department == "" {
			continue
		}
		n, err := count(ctx, q, fmt.Sprintf(`SELECT COUNT(*) FROM %s WHERE %s = ? AND %s = ? AND %s <> ?`,
			c.Table, c.KindColumn, c.IDColumn, c.Department), d.Kind, d.ID, dept)
		if err != nil {
			return fmt.Errorf("references in %s: %w", c.Table, err)
		}
		if n > 0 {
			return ErrUsedByAnotherCompany
		}
	}
	for _, fn := range checks {
		n, err := fn(ctx, q, d, dept)
		if err != nil {
			return err
		}
		if n > 0 {
			return ErrUsedByAnotherCompany
		}
	}
	return nil
}

// checkNumberMove runs CheckMove when Move changes the department of a
// number's owner.
func checkNumberMove(ctx context.Context, tx *store.Tx, kind string, ownerID, dept int64) error {
	var old int64
	if err := tx.QueryRow(ctx, `SELECT department_id FROM numbers WHERE kind = ? AND owner_id = ?`, kind, ownerID).Scan(&old); err != nil {
		// No number yet: nothing points at it by number.
		return nil
	}
	if old == dept {
		return nil
	}
	return CheckMove(ctx, tx, Destination{Kind: kind, ID: strconv.FormatInt(ownerID, 10)}, dept)
}
