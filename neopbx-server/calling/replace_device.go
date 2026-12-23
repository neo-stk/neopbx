package calling

import (
	"context"
	"fmt"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
)

// emergencyDevices are the phone apps and SIP devices of an extension that
// were on an emergency call within the hour in which the emergency service may
// call back. A device of a phone or a DECT base is none: it stays with the
// phone, whose file brings it the new password, and rings for the call back
// as the extension's.
func emergencyDevices(ctx context.Context, tx *store.Tx, extensionID int64, now time.Time) ([]int64, error) {
	return deviceIDs(ctx, tx, `SELECT d.id FROM devices d WHERE d.extension_id = ? AND d.kind IN (?, ?)
		AND NOT EXISTS (SELECT 1 FROM phones p WHERE p.device_id = d.id)
		AND NOT EXISTS (SELECT 1 FROM phone_handsets h WHERE h.device_id = d.id)
		AND EXISTS (SELECT 1 FROM call_legs l JOIN calls c ON c.id = l.call_id
			WHERE l.device_id = CAST(d.id AS TEXT) AND (l.role = 'caller' OR l.answered_at IS NOT NULL)
			AND (c.emergency = 1 OR c.emergency_ms > 0) AND c.started_at >= ? AND (c.ended_at IS NULL OR c.ended_at >= ?))`,
		extensionID, DeviceApp, DeviceSIP, store.TimeValue(now.Add(-24*time.Hour)), store.TimeValue(now.Add(-engine.EmergencyCallBackWindow)))
}

// replaceDevice removes a device an administrator set up and gives its
// extension one like it, with a new id, so a new SIP user, and a new password.
func (s *Store) replaceDevice(ctx context.Context, tx *store.Tx, id int64) (next int64, old RemovedDevice, err error) {
	d, err := GetDevice(ctx, tx, id)
	if err != nil {
		return 0, old, err
	}
	old = RemovedDevice{ID: d.ID, Name: d.Name}
	if next, _, err = s.CreateDevice(ctx, tx, d); err != nil {
		return 0, old, err
	}
	for _, table := range []string{"device_keys", "device_media", "site_devices"} {
		if _, err := tx.Exec(ctx, `UPDATE `+table+` SET device_id = ? WHERE device_id = ?`, next, id); err != nil {
			return 0, old, fmt.Errorf("move what a device has (%s): %w", table, err)
		}
	}
	_, err = tx.Exec(ctx, `DELETE FROM devices WHERE id = ?`, id)
	return next, old, err
}
