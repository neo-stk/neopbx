package calling

import (
	"context"

	"github.com/neo-stk/neopbx/neopbx-server/console/store"
)

// What core calling knows of the parts that own parking slots and
// conference rooms (packages parking and conferences): their kinds of
// internal numbers, the conference room as a destination and the
// columns of a slot's return destination. They are registered here, with
// the tables of core calling, because the tables exist in every store
// whether or not those packages are linked in.

// The kinds of internal numbers of parking slots and conference rooms.
const (
	KindParkSlot       = "park_slot"
	KindConferenceRoom = "conference_room"
)

func init() {
	// A conference room is a destination: DIDs, inbound rules, menus and
	// forwarding may send calls there.
	RegisterDestinationKind(DestinationKind{Name: KindConferenceRoom, Department: func(ctx context.Context, q store.Querier, id int64) (int64, error) {
		var dept int64
		err := q.QueryRow(ctx, `SELECT department_id FROM conference_rooms WHERE id = ?`, id).Scan(&dept)
		if isNoRows(err) {
			return 0, ErrDestinationInvalid
		}
		return dept, err
	}, Departments: DepartmentsIn("conference_rooms")})
	// The number space and the destination pickers name slots and rooms.
	RegisterNumberNames(KindParkSlot, "park_slots")
	RegisterNumberNames(KindConferenceRoom, "conference_rooms")
	// A parked call whose return destination goes comes back to its
	// parker instead.
	RegisterDestinationColumns(DestinationColumns{Table: "park_slots",
		KindColumn: "return_destination_kind", IDColumn: "return_destination_id", OnRelease: ReleaseClear,
		Department: "department_id"})
}

// CheckRecordName checks the name of a record people give (a slot, a
// room), as every record of core calling is checked.
func CheckRecordName(name string) error { return checkName(name) }

// CheckDestinationFor checks a destination a later feature stores: its
// kind exists, its record exists, and in multi-company mode it lies in
// the department. A nil destination passes.
func CheckDestinationFor(ctx context.Context, q store.Querier, d *Destination, departmentID int64) error {
	return checkDestinationIn(ctx, q, d, departmentID)
}
