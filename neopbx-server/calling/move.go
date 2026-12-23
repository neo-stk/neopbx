package calling

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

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
// extension left, #1118). It says what the move did to phones.
type MoveHook func(ctx context.Context, tx *store.Tx, d Destination, dept int64) (MoveEffect, error)

// MoveEffect is what a move did to phones outside calling.
type MoveEffect struct {
	// Devices are the devices whose SIP login a hook took off a phone,
	// which still holds it: UpdateExtension gives them new passwords in
	// the same transaction (#1246).
	Devices []int64
	// Phones are the phones whose files changed, to be told to fetch them
	// again once the move is committed (#1382). Calling does not read
	// them.
	Phones []MovedPhone
	// Removed are the previous person's own devices a change of the
	// extension's account removed, and Renewed the devices an
	// administrator set up that got a new SIP password with it
	// (UpdateExtension). Added are the ones it made in place of a device
	// that left with the person after an emergency call (#2854).
	Removed []RemovedDevice
	Renewed []int64
	Added   []Device
	// Reassigned is set when the extension's person changed or went, and
	// PreviousAccount names the previous person (nil for none).
	Reassigned      bool
	PreviousAccount *int64
	// Left are the records of the old company an extension that moved to
	// another company was taken out of, and LeftKeys the number of blf
	// and intercom keys between it and the old company that went empty
	// (#512).
	Left     []LeftMembership
	LeftKeys int
	// LeftKeyDevices are the devices those keys were on: their phones
	// are told to fetch their files again.
	LeftKeyDevices []int64
	// PhoneKeys are the phones whose own blf and intercom keys to another
	// company a hook emptied (#2576).
	PhoneKeys []EmptiedPhoneKeys
}

// EmptiedPhoneKeys are the positions of a phone's own keys a move emptied,
// and the phone's department after it.
type EmptiedPhoneKeys struct {
	PhoneID      string
	DepartmentID int64
	Positions    []int
}

// RemovedDevice is a device UpdateExtension removed, for the audit.
type RemovedDevice struct {
	ID   int64
	Name string
}

type MovedPhone struct {
	ID, DeviceID string
	Version      time.Time
}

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
// returns what they did to phones.
func moved(ctx context.Context, tx *store.Tx, d Destination, dept int64) (MoveEffect, error) {
	destinations.RLock()
	hooks := slices.Clone(moveHooks.list)
	destinations.RUnlock()
	var all MoveEffect
	for _, fn := range hooks {
		e, err := fn(ctx, tx, d, dept)
		if err != nil {
			return MoveEffect{}, err
		}
		all.Devices = append(all.Devices, e.Devices...)
		all.Phones = append(all.Phones, e.Phones...)
		all.PhoneKeys = append(all.PhoneKeys, e.PhoneKeys...)
	}
	slices.Sort(all.Devices)
	all.Devices = slices.Compact(all.Devices)
	slices.SortFunc(all.Phones, func(left, right MovedPhone) int { return strings.Compare(left.ID, right.ID) })
	all.Phones = slices.Compact(all.Phones)
	return all, nil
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
