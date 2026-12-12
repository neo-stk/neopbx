package dbstore

import (
	"context"
	"strconv"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// A handset shares its base's department (docs/provisioning.md, "DECT
// bases"). When an extension moves to another department, its devices
// move with it: a handset on one of them leaves a base of the department
// it left, and a base on one of them leaves the handsets of the
// department it left, in the transaction of the move (#1118). So no
// department holds a device on another department's base. The hook
// returns the devices it took off, so calling gives them new SIP
// passwords: the base holds the old ones (#1246).
func init() { calling.RegisterMoveHook(dropHandsetsAcross) }

func dropHandsetsAcross(ctx context.Context, tx *store.Tx, d calling.Destination, dept int64) ([]int64, error) {
	if d.Kind != calling.KindExtension {
		return nil, nil
	}
	ext, err := strconv.ParseInt(d.ID, 10, 64)
	if err != nil {
		return nil, nil
	}
	// The department of a device as it is after the move: the moved
	// extension's devices are in dept already, before calling writes the
	// extension's own row
	deptOf := func(device string) string {
		return `(SELECT CASE WHEN dv.extension_id = ? THEN ? ELSE ex.department_id END
			FROM devices dv JOIN extensions ex ON ex.id = dv.extension_id WHERE dv.id = ` + device + `)`
	}
	res, err := tx.Exec(ctx, `UPDATE phones SET updated_at = ? WHERE id IN (
			SELECT h.phone_id FROM phone_handsets h JOIN phones p ON p.id = h.phone_id
			WHERE (h.device_id IN (SELECT id FROM devices WHERE extension_id = ?) OR p.device_id IN (SELECT id FROM devices WHERE extension_id = ?))
			AND `+deptOf("h.device_id")+` <> `+deptOf("p.device_id")+`)`,
		store.TimeValue(time.Now().UTC()), ext, ext, ext, dept, ext, dept)
	if err != nil {
		return nil, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return nil, nil
	}
	across := `(device_id IN (SELECT id FROM devices WHERE extension_id = ?)
			OR phone_id IN (SELECT p.id FROM phones p WHERE p.device_id IN (SELECT id FROM devices WHERE extension_id = ?)))
		AND ` + deptOf("phone_handsets.device_id") + ` <> ` + deptOf("(SELECT p.device_id FROM phones p WHERE p.id = phone_handsets.phone_id)")
	args := []any{ext, ext, ext, dept, ext, dept}
	rows, err := tx.Query(ctx, `SELECT device_id FROM phone_handsets WHERE `+across, args...)
	if err != nil {
		return nil, err
	}
	var left []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return nil, err
		}
		left = append(left, id)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	_, err = tx.Exec(ctx, `DELETE FROM phone_handsets WHERE `+across, args...)
	return left, err
}
