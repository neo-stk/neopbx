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
// passwords: the base holds the old ones (#1246), and the bases it took
// them off, so the server tells them to fetch their files (#1382).
//
// The phones' own keys across companies go empty in the same step
// (keys_move.go).
func init() { calling.RegisterMoveHook(extensionMoved) }

func extensionMoved(ctx context.Context, tx *store.Tx, d calling.Destination, dept int64) (calling.MoveEffect, error) {
	if d.Kind != calling.KindExtension {
		return calling.MoveEffect{}, nil
	}
	ext, err := strconv.ParseInt(d.ID, 10, 64)
	if err != nil {
		return calling.MoveEffect{}, nil
	}
	// One version for both, which the server compares before it tells a
	// phone (calling.MovedPhone)
	version := time.Now().UTC().Truncate(time.Millisecond)
	keys, err := emptyKeysAcross(ctx, tx, ext, dept, version)
	if err != nil {
		return calling.MoveEffect{}, err
	}
	e, err := dropHandsetsAcross(ctx, tx, ext, dept, version)
	e.PhoneKeys = keys
	return e, err
}

func dropHandsetsAcross(ctx context.Context, tx *store.Tx, ext, dept int64, version time.Time) (calling.MoveEffect, error) {
	var none calling.MoveEffect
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
		store.TimeValue(version), ext, ext, ext, dept, ext, dept)
	if err != nil {
		return none, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return none, nil
	}
	across := `(device_id IN (SELECT id FROM devices WHERE extension_id = ?)
			OR phone_id IN (SELECT p.id FROM phones p WHERE p.device_id IN (SELECT id FROM devices WHERE extension_id = ?)))
		AND ` + deptOf("phone_handsets.device_id") + ` <> ` + deptOf("(SELECT p.device_id FROM phones p WHERE p.id = phone_handsets.phone_id)")
	args := []any{ext, ext, ext, dept, ext, dept}
	rows, err := tx.Query(ctx, `SELECT device_id, phone_id, (SELECT p.device_id FROM phones p WHERE p.id = phone_handsets.phone_id)
		FROM phone_handsets WHERE `+across, args...)
	if err != nil {
		return none, err
	}
	var e calling.MoveEffect
	for rows.Next() {
		var id, phone, primary int64
		if err := rows.Scan(&id, &phone, &primary); err != nil {
			rows.Close()
			return none, err
		}
		e.Devices = append(e.Devices, id)
		e.Phones = append(e.Phones, calling.MovedPhone{ID: strconv.FormatInt(phone, 10), DeviceID: strconv.FormatInt(primary, 10), Version: version})
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return none, err
	}
	_, err = tx.Exec(ctx, `DELETE FROM phone_handsets WHERE `+across, args...)
	return e, err
}
