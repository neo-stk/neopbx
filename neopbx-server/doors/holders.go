package doors

import (
	"context"
	"fmt"

	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/authn"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// Whoever has an extension of a door's list opens the door, so whoever hands
// one out decides who gets into the building. That takes door.edit in the
// door's department next to the right it needs anyway, whatever the way:
//
//   - giving the extension to a person (mayGive, which every change of an
//     extension's person runs through);
//   - acting for it without being its person: a login at a shared phone
//     without their PIN, a PIN set for them, a new phone, the SIP login of
//     one it has (MayActFor);
//   - sending its calls to another phone number, while a door lets that
//     number open it (MayForward).

// ErrOpensDoor refuses to hand out an extension of a door's list.
var ErrOpensDoor = problem(403, "extension_opens_door")

func init() { calling.RegisterHolderChange(mayGive) }

// needsRight answers ErrOpensDoor when a door lists the extension and the
// request's account may not change that door. A change nobody stands behind
// (a background job) may not.
func needsRight(ctx context.Context, q store.Querier, extension int64, outsideOnly bool) error {
	query := `SELECT DISTINCT x.department_id FROM door_people p JOIN doors d ON d.extension_id = p.door_id JOIN extensions x ON x.id = p.door_id
		WHERE p.extension_id = ?`
	if outsideOnly {
		query += ` AND d.outside = 1`
	}
	rows, err := q.Query(ctx, query, extension)
	if err != nil {
		return fmt.Errorf("the doors of an extension: %w", err)
	}
	defer rows.Close()
	who := authn.FromContext(ctx)
	for rows.Next() {
		var department int64
		if err := rows.Scan(&department); err != nil {
			return err
		}
		if who == nil || !who.Grants.HasIn("door.edit", department) {
			return ErrOpensDoor
		}
	}
	return rows.Err()
}

// mayGive is the calling.HolderChange of doors. The doors then know the new
// person, so the extension opens them again.
func mayGive(ctx context.Context, tx *store.Tx, extension, account int64) error {
	if err := needsRight(ctx, tx, extension, false); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `UPDATE door_people SET account_id = ? WHERE extension_id = ?`, account, extension)
	return err
}

// own reports whether the extension is the request's person's.
func own(ctx context.Context, q store.Querier, extension int64) (bool, error) {
	who := authn.FromContext(ctx)
	if who == nil {
		return false, nil
	}
	var n int
	err := q.QueryRow(ctx, `SELECT COUNT(*) FROM extensions WHERE id = ? AND account_id = ?`, extension, who.Account.ID).Scan(&n)
	return n > 0, err
}

// MayActFor refuses a request that lets somebody act as an extension of a
// door's list. A person's own extension is theirs already.
func MayActFor(ctx context.Context, q store.Querier, extension int64) error {
	return unlessOwn(ctx, q, extension, false)
}

// MayForward refuses to change where the calls of an extension go while a
// door that lists it lets the number they go on to open it (outside).
func MayForward(ctx context.Context, q store.Querier, extension int64) error {
	return unlessOwn(ctx, q, extension, true)
}

func unlessOwn(ctx context.Context, q store.Querier, extension int64, outsideOnly bool) error {
	mine, err := own(ctx, q, extension)
	if err != nil || mine {
		return err
	}
	return needsRight(ctx, q, extension, outsideOnly)
}
