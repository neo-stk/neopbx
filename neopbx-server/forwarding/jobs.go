package forwarding

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/logging"
)

// Run ends temporary statuses and applies the status schedule, every
// interval, until ctx ends. Each change writes an audit entry by the
// system and sends the bus event.
func (s *Store) Run(ctx context.Context, interval time.Duration) {
	if interval <= 0 {
		interval = 20 * time.Second
	}
	t := time.NewTicker(interval)
	defer t.Stop()
	done := map[int64]string{}
	for {
		if err := s.Tick(ctx, done); err != nil && ctx.Err() == nil {
			logging.Logf("forwarding", "WARN: the status schedule: %v", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// Tick does one round of Run. done remembers the minute each schedule
// entry last ran, so an entry runs once per minute it names.
func (s *Store) Tick(ctx context.Context, done map[int64]string) error {
	now := s.now()
	type change struct {
		ext    int64
		ch     StatusChange
		action string
		entry  int64
	}
	var changes []change
	// Temporary statuses that ended.
	rows, err := s.db.Query(ctx, `SELECT extension_id, revert_to FROM extension_status WHERE until_at IS NOT NULL AND until_at <= ?`,
		store.TimeValue(now))
	if err != nil {
		return err
	}
	for rows.Next() {
		var id int64
		var revert string
		if err := rows.Scan(&id, &revert); err != nil {
			rows.Close()
			return err
		}
		if !Status(revert).Valid() {
			revert = string(Available)
		}
		changes = append(changes, change{ext: id, ch: StatusChange{Status: Status(revert), By: "expiry"}, action: "expiry"})
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	// Schedule entries due this minute, in each department's zone.
	s.mu.Lock()
	scheduleOff := s.scheduleOff
	s.mu.Unlock()
	var entries []ScheduleEntry
	if !scheduleOff {
		if entries, err = ListSchedule(ctx, s.db, 0); err != nil {
			return err
		}
	}
	if len(entries) > 0 {
		zones := map[int64]*time.Location{}
		zr, err := s.db.Query(ctx, `SELECT e.id, d.time_zone FROM extensions e JOIN departments d ON d.id = e.department_id`)
		if err != nil {
			return err
		}
		for zr.Next() {
			var id int64
			var tz string
			if err := zr.Scan(&id, &tz); err != nil {
				zr.Close()
				return err
			}
			zones[id] = zone(tz)
		}
		zr.Close()
		if err := zr.Err(); err != nil {
			return err
		}
		for _, e := range entries {
			loc, ok := zones[e.ExtensionID]
			if !ok {
				continue
			}
			local := now.In(loc)
			day := int(local.Weekday())
			if day == 0 {
				day = 7
			}
			minute := local.Format("2006-01-02 15:04")
			if at, ok := ParseClock(e.Time); !ok || at != local.Hour()*60+local.Minute() || (len(e.Days) > 0 && !slices.Contains(e.Days, day)) || done[e.ID] == minute {
				continue
			}
			done[e.ID] = minute
			changes = append(changes, change{ext: e.ExtensionID, ch: StatusChange{Status: e.Status, By: "schedule"}, action: "schedule", entry: e.ID})
		}
	}
	if s.afterTickRead != nil {
		s.afterTickRead()
	}
	changed := false
	for _, c := range changes {
		var info StatusInfo
		err := s.db.InTx(ctx, func(tx *store.Tx) error {
			if c.action == "expiry" {
				// Only while the temporary status is still the one that
				// ended: a status someone set since stays (#369). The
				// update takes the row, so nobody changes it until commit
				res, err := tx.Exec(ctx, `UPDATE extension_status SET until_at = NULL, hours_applied = '' WHERE extension_id = ? AND until_at IS NOT NULL AND until_at <= ?`,
					c.ext, store.TimeValue(now))
				if err != nil {
					return err
				}
				if n, err := res.RowsAffected(); err != nil || n == 0 {
					return errStatusChanged
				}
			}
			before, err := s.SetStatus(ctx, tx, c.ext, c.ch)
			if err != nil {
				return err
			}
			details := map[string]any{"status": string(c.ch.Status), "previous": string(before.Status), "by": c.action}
			if c.entry != 0 {
				details["schedule_entry_id"] = idText(c.entry)
			}
			if err := auditlog.Write(ctx, tx, auditlog.Actor{Via: auditlog.ViaSystem}, auditlog.Entry{Action: "extension.status_changed",
				TargetType: "extension", TargetID: idText(c.ext), DepartmentID: before.DepartmentID, Details: details}); err != nil {
				return err
			}
			info, err = s.GetStatus(ctx, tx, c.ext)
			return err
		})
		if errors.Is(err, errStatusChanged) {
			continue
		}
		if err != nil {
			logging.Logf("forwarding", "WARN: status of extension %d: %v", c.ext, err)
			continue
		}
		changed = true
		s.Publish(info, c.ch.By)
	}
	if !scheduleOff {
		byHours, err := s.applyHours(ctx, now)
		if err != nil {
			logging.Logf("forwarding", "WARN: the statuses by office hours: %v", err)
		}
		changed = changed || byHours
	}
	if changed {
		s.Changed()
	}
	return nil
}

// applyHours sets the statuses that follow the office hours of their
// department (HoursStatuses) when the hours have changed since the last
// time. A status that ends at a time holds until then.
func (s *Store) applyHours(ctx context.Context, now time.Time) (changed bool, err error) {
	s.mu.Lock()
	source := s.hours
	s.mu.Unlock()
	if source == nil {
		return false, nil
	}
	type follower struct {
		ext, schedule int64
		status        string
		applied       string
		h             HoursStatuses
	}
	var list []follower
	rows, err := s.db.Query(ctx, `SELECT s.extension_id, h.id, s.status, s.hours_applied, s.hours_open, s.hours_closed, s.hours_break
		FROM extension_status s JOIN extensions e ON e.id = s.extension_id
		JOIN schedules h ON h.department_id = e.department_id AND h.department_hours = 1
		WHERE s.hours_follow = 1 AND s.until_at IS NULL ORDER BY s.extension_id`)
	if err != nil {
		return false, err
	}
	for rows.Next() {
		var f follower
		if err := rows.Scan(&f.ext, &f.schedule, &f.status, &f.applied, &f.h.Open, &f.h.Closed, &f.h.Break); err != nil {
			rows.Close()
			return false, err
		}
		list = append(list, f)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return false, err
	}
	for _, f := range list {
		state, err := source.HoursState(ctx, idText(f.schedule), now)
		if err != nil || string(state) == f.applied {
			continue
		}
		to := f.h.For(state)
		var info StatusInfo
		set := false
		err = s.db.InTx(ctx, func(tx *store.Tx) error {
			res, err := tx.Exec(ctx, `UPDATE extension_status SET hours_applied = ? WHERE extension_id = ? AND hours_follow = 1
				AND until_at IS NULL AND hours_applied = ?`, string(state), f.ext, f.applied)
			if err != nil {
				return err
			}
			if n, err := res.RowsAffected(); err != nil || n == 0 {
				return errStatusChanged
			}
			before, err := s.GetStatus(ctx, tx, f.ext)
			if err != nil || before.Status == to {
				return err
			}
			if _, err := s.SetStatus(ctx, tx, f.ext, StatusChange{Status: to, By: ByOfficeHours}); err != nil {
				return err
			}
			if err := auditlog.Write(ctx, tx, auditlog.Actor{Via: auditlog.ViaSystem}, auditlog.Entry{Action: "extension.status_changed",
				TargetType: "extension", TargetID: idText(f.ext), DepartmentID: before.DepartmentID,
				Details: map[string]any{"status": string(to), "previous": string(before.Status), "by": ByOfficeHours, "hours": string(state)}}); err != nil {
				return err
			}
			set = true
			info, err = s.GetStatus(ctx, tx, f.ext)
			return err
		})
		if errors.Is(err, errStatusChanged) {
			continue
		}
		if err != nil {
			logging.Logf("forwarding", "WARN: status of extension %d by office hours: %v", f.ext, err)
			continue
		}
		if set {
			changed = true
			s.Publish(info, ByOfficeHours)
		}
	}
	return changed, nil
}

// errStatusChanged: the temporary status that ended was changed since.
var errStatusChanged = errors.New("forwarding: the status changed meanwhile")

// SetStatusByCode changes a status for a dial code, in the background: the
// engine's loop must not wait for the database. It writes the audit entry
// as the system on behalf of the extension.
func (s *Store) SetStatusByCode(extensionID string, st Status, code string) {
	id, err := parseExt(extensionID)
	if err != nil {
		return
	}
	saved := s.holdStatus(extensionID, st)
	go func() {
		defer saved()
		if s.beforeCodeWrite != nil {
			s.beforeCodeWrite()
		}
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		if err := s.saveByPhone(ctx, id, st, "dial_code", map[string]any{"dial_code": code}); err != nil {
			logging.Logf("forwarding", "WARN: status of extension %s by dial code: %v", extensionID, err)
		}
	}()
}

// SetStatusByMenu changes the status the person chose in the voicemail menu
// on call callID. It returns once the change is written, so the menu says
// only what holds; the engine's loop must not run it.
func (s *Store) SetStatusByMenu(ctx context.Context, extensionID int64, st Status, callID string) error {
	defer s.holdStatus(idText(extensionID), st)()
	return s.saveByPhone(ctx, extensionID, st, "voicemail_menu", map[string]any{"call_id": callID})
}

// holdStatus gives the engine the new status from the cache at once, also
// when the cache is read again before the write commits (#369). The caller
// runs what it returns after the write.
func (s *Store) holdStatus(extensionID string, st Status) (saved func()) {
	s.mu.Lock()
	s.holds++
	n := s.holds
	s.byCode[extensionID] = heldStatus{status: st, hold: n}
	s.mu.Unlock()
	return func() {
		change := s.cache.Change()
		s.mu.Lock()
		if held, ok := s.byCode[extensionID]; ok && held.hold == n {
			held.since = change
			s.byCode[extensionID] = held
		}
		s.mu.Unlock()
		s.Changed()
	}
}

// saveByPhone writes a status set by phone with its audit entry, and says
// so on the bus. by goes into both, details into the audit entry.
func (s *Store) saveByPhone(ctx context.Context, id int64, st Status, by string, details map[string]any) error {
	var info StatusInfo
	err := s.db.InTx(ctx, func(tx *store.Tx) error {
		before, err := s.SetStatus(ctx, tx, id, StatusChange{Status: st, By: by})
		if err != nil {
			return err
		}
		d := map[string]any{"status": string(st), "previous": string(before.Status), "by": by}
		for k, v := range details {
			d[k] = v
		}
		if err := auditlog.Write(ctx, tx, auditlog.Actor{Via: auditlog.ViaSystem}, auditlog.Entry{Action: "extension.status_changed",
			TargetType: "extension", TargetID: idText(id), DepartmentID: before.DepartmentID, Details: d}); err != nil {
			return err
		}
		info, err = s.GetStatus(ctx, tx, id)
		return err
	})
	if err != nil {
		return err
	}
	s.Publish(info, by)
	return nil
}

func parseExt(s string) (int64, error) { return strconv.ParseInt(s, 10, 64) }
