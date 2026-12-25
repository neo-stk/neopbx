package access

import (
	"context"
	"fmt"
	"slices"

	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// OpensDoorBeyond reports whether the account can open or set up a door that g
// may not change (door.edit in the door's department). Whoever signs in as a
// person has their extension and their rights, so managing how they sign in, and
// signing in as them, takes that right too (docs/doors.md). A person's own
// account is theirs already.
func OpensDoorBeyond(ctx context.Context, q store.Querier, g *Grants, account int64) (bool, error) {
	if g != nil && g.AccountID == account {
		return false, nil
	}
	target, err := Load(ctx, q, account)
	if err != nil {
		return false, err
	}
	return DoorBeyond(ctx, q, g, target)
}

// DoorBeyond is OpensDoorBeyond with the grants of the account. It asks the
// database once, whatever the number of doors and departments.
func DoorBeyond(ctx context.Context, q store.Querier, g, target *Grants) (bool, error) {
	if g != nil && g.AccountID == target.AccountID {
		return false, nil
	}
	// The right a disabled account has once it is on again counts
	on := *target
	on.disabled = false
	mine, theirs := g.Scope("door.edit"), on.Scope("door.edit")
	if theirs.All && !mine.All || slices.ContainsFunc(theirs.IDs, func(d int64) bool { return !mine.Contains(d) }) {
		return true, nil
	}
	if mine.All {
		return false, nil
	}
	// A row of somebody who had the extension before does not count: the
	// extension opens nothing for the new one until somebody with door.edit gives
	// it. One that is switched off counts, since switching it on takes no such
	// right
	rows, err := q.Query(ctx, `SELECT DISTINCT x.department_id FROM extensions e JOIN door_people p ON p.extension_id = e.id
		JOIN extensions x ON x.id = p.door_id WHERE e.account_id = ? AND p.account_id = e.account_id`, target.AccountID)
	if err != nil {
		return false, fmt.Errorf("the doors of account %d: %w", target.AccountID, err)
	}
	defer rows.Close()
	beyond := false
	for rows.Next() {
		var department int64
		if err := rows.Scan(&department); err != nil {
			return false, err
		}
		beyond = beyond || !mine.Contains(department)
	}
	return beyond, rows.Err()
}
