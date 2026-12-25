package access

import (
	"context"
	"fmt"

	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// OpensDoorBeyond reports whether the account's extension is on the list of a
// door and g may not change that door
// (door.edit in the door's department). Whoever signs in as the person has
// their extension, so managing how they sign in, and signing in as them, takes
// that right too (docs/doors.md). A person's own account is theirs already. A row
// of somebody who had the extension before does not count: the extension opens
// nothing for the new one until somebody with door.edit gives it. One that is
// switched off counts, since switching it on takes no such right.
func OpensDoorBeyond(ctx context.Context, q store.Querier, g *Grants, account int64) (bool, error) {
	if g != nil && g.AccountID == account {
		return false, nil
	}
	rows, err := q.Query(ctx, `SELECT DISTINCT x.department_id FROM extensions e JOIN door_people p ON p.extension_id = e.id
		JOIN extensions x ON x.id = p.door_id WHERE e.account_id = ? AND p.account_id = e.account_id`, account)
	if err != nil {
		return false, fmt.Errorf("the doors of account %d: %w", account, err)
	}
	defer rows.Close()
	beyond := false
	for rows.Next() {
		var department int64
		if err := rows.Scan(&department); err != nil {
			return false, err
		}
		beyond = beyond || !g.HasIn("door.edit", department)
	}
	return beyond, rows.Err()
}
