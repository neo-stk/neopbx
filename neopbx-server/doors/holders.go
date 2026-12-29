package doors

import (
	"context"
	"fmt"

	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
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
//
// The door station's own extension takes the same right: its login and its
// phone's file bring the code, and the department it is in says who may set
// it up (mayMove).

// ErrOpensDoor refuses to hand out an extension of a door's list.
var ErrOpensDoor = problem(403, "extension_opens_door")

func init() {
	calling.RegisterHolderChange(mayGive)
	calling.RegisterDepartmentChange(mayMove)
}

// needsRight answers ErrOpensDoor when a door lists the extension or is the
// extension, and the request's account may not change that door. A change
// nobody stands behind (a background job) may not. outsideOnly asks only for
// doors that list it and let the number its calls go on to open them.
func needsRight(ctx context.Context, q store.Querier, extension int64, outsideOnly bool) error {
	return needsRightIn(ctx, q, rights(ctx), extension, outsideOnly)
}

// rights is where the request's account may change doors.
func rights(ctx context.Context) access.Scope {
	if who := authn.FromContext(ctx); who != nil {
		return who.Grants.Scope("door.edit")
	}
	return access.Scope{}
}

// needsRightIn is needsRight for an account that may change the doors of may.
func needsRightIn(ctx context.Context, q store.Querier, may access.Scope, extension int64, outsideOnly bool) error {
	query, args := `SELECT DISTINCT x.department_id FROM doors d JOIN extensions x ON x.id = d.extension_id WHERE d.extension_id = ? OR
		EXISTS (SELECT 1 FROM door_people p WHERE p.door_id = d.extension_id AND p.extension_id = ?)`, []any{extension, extension}
	if outsideOnly {
		query, args = `SELECT DISTINCT x.department_id FROM door_people p JOIN doors d ON d.extension_id = p.door_id JOIN extensions x ON x.id = p.door_id
			WHERE p.extension_id = ? AND d.outside = 1`, []any{extension}
	}
	return mayChange(ctx, q, may, query, args...)
}

// mayMove refuses to take a door station to another department without the
// right in the one it is in: the other's administrators set it up from then on.
func mayMove(ctx context.Context, tx *store.Tx, extension int64) error {
	return mayChange(ctx, tx, rights(ctx), `SELECT x.department_id FROM doors d JOIN extensions x ON x.id = d.extension_id WHERE d.extension_id = ?`, extension)
}

// mayChange answers ErrOpensDoor when may lacks a department the query
// answers.
func mayChange(ctx context.Context, q store.Querier, may access.Scope, query string, args ...any) error {
	rows, err := q.Query(ctx, query, args...)
	if err != nil {
		return fmt.Errorf("the doors of an extension: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var department int64
		if err := rows.Scan(&department); err != nil {
			return err
		}
		if !may.Contains(department) {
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
	if err != nil {
		return err
	}
	if !mine {
		return needsRight(ctx, q, extension, outsideOnly)
	}
	// An admin signed in as the person leaves nothing behind there that their
	// own door right does not cover
	if who := authn.FromContext(ctx); who.Impersonator != nil {
		return needsRightIn(ctx, q, who.Grants.OwnScope("door.edit"), extension, outsideOnly)
	}
	return nil
}
