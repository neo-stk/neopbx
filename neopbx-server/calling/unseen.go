package calling

import (
	"context"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/logging"
)

// SetUnseenAfter sets after how long without being seen a client's device
// stops counting towards the device limit and is removed
// (NEOPBX_OWN_DEVICES_UNSEEN_DAYS, decision P125). fn returns 0 for never.
// Set it before the store is used.
func (s *Store) SetUnseenAfter(fn func() time.Duration) { s.unseenAfter = fn }

// unseenSince is the time before which a client's device counts as gone,
// and false when devices never expire.
func (s *Store) unseenSince() (any, bool) {
	if s.unseenAfter == nil {
		return nil, false
	}
	d := s.unseenAfter()
	if d <= 0 {
		return nil, false
	}
	return store.TimeValue(s.now().Add(-d)), true
}

// countClientDevices counts the devices clients made on an extension that
// were seen within the unseen span (a device never seen counts from when
// it was made).
func (s *Store) countClientDevices(ctx context.Context, tx *store.Tx, extensionID int64) (int, error) {
	q := `SELECT COUNT(*) FROM devices WHERE extension_id = ? AND client_id <> ''`
	args := []any{extensionID}
	if since, ok := s.unseenSince(); ok {
		q += ` AND COALESCE(last_seen_at, created_at) > ?`
		args = append(args, since)
	}
	var n int
	err := tx.QueryRow(ctx, q, args...).Scan(&n)
	return n, err
}

// RemoveUnseenDevices removes the devices of browsers and desktop apps not
// seen for the unseen span, each with the audit entry
// device.removed_unseen. A phone app's device stays: it goes with the
// app's sign-in. It returns the removed devices; the caller applies the
// change (Changed) and closes their sockets (DevicesRemoved).
func (s *Store) RemoveUnseenDevices(ctx context.Context) ([]RemovedDevice, error) {
	since, ok := s.unseenSince()
	if !ok {
		return nil, nil
	}
	var removed []RemovedDevice
	err := s.db.InTx(ctx, func(tx *store.Tx) error {
		removed = nil
		const pick = `FROM devices d JOIN extensions e ON e.id = d.extension_id
			WHERE d.client_id <> '' AND d.app_session_id IS NULL AND COALESCE(d.last_seen_at, d.created_at) <= ?`
		rows, err := tx.Query(ctx, `SELECT d.id, d.name, e.department_id `+pick+` ORDER BY d.id`, since)
		if err != nil {
			return err
		}
		var depts []int64
		for rows.Next() {
			var d RemovedDevice
			var dept int64
			if err := rows.Scan(&d.ID, &d.Name, &dept); err != nil {
				rows.Close()
				return err
			}
			removed = append(removed, d)
			depts = append(depts, dept)
		}
		rows.Close()
		if err := rows.Err(); err != nil || len(removed) == 0 {
			return err
		}
		for i, d := range removed {
			if err := s.leaving(ctx, tx, `SELECT id FROM devices WHERE id = ?`, d.ID); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `DELETE FROM devices WHERE id = ?`, d.ID); err != nil {
				return err
			}
			if err := auditlog.Write(ctx, tx, auditlog.Actor{Via: auditlog.ViaSystem}, auditlog.Entry{Action: "device.removed_unseen",
				TargetType: "device", TargetID: idText(d.ID), DepartmentID: depts[i],
				Details: map[string]any{"name": d.Name}}); err != nil {
				return err
			}
		}
		return nil
	})
	return removed, err
}

// RunUnseenDevices runs RemoveUnseenDevices every hour until ctx ends and
// applies what it removed. The server runs it as a job.
func (s *Store) RunUnseenDevices(ctx context.Context) {
	tick := time.NewTicker(time.Hour)
	defer tick.Stop()
	for {
		removed, err := s.RemoveUnseenDevices(ctx)
		if err != nil && ctx.Err() == nil {
			logging.Logf("calling", "WARN: devices of clients not seen for long not removed yet: %v", err)
		}
		if len(removed) > 0 {
			s.Changed()
			s.DevicesRemoved(removed)
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}
